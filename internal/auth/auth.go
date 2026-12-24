// Package auth signs people in with Google (OpenID Connect, authorization-code
// flow with PKCE) and keeps them signed in with a signed cookie.
//
// Only verified accounts of one Google Workspace domain get in. Sessions are
// stateless HMAC-signed cookies, so there is no session table to keep or leak;
// the cost is that a session can't be revoked before it expires (keep the TTL
// short). The ID token comes straight from Google's token endpoint over TLS in
// exchange for our one-time code and client secret, which is why its signature
// need not be re-verified (OpenID Connect Core, 3.1.3.7); its claims are.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Cookie names and paths.
const (
	SessionCookie = "dt_session"
	oauthCookie   = "dt_oauth"
	oauthTTL      = 10 * time.Minute

	LoginPath    = "/auth/login"
	CallbackPath = "/auth/google/callback"
	LogoutPath   = "/auth/logout"

	googleAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL = "https://oauth2.googleapis.com/token"
	googleIssuer   = "https://accounts.google.com"

	secretFile = "session.key"
	minSecret  = 32
)

// Failure codes shown on the login page as /?auth_error=<code>.
const (
	ErrDenied  = "denied"  // the person cancelled at Google
	ErrDomain  = "domain"  // not an account of the allowed domain
	ErrExpired = "expired" // the sign-in took too long or the browser lost its cookie
	ErrFailed  = "failed"  // anything else
)

// Config configures an Authenticator.
type Config struct {
	ClientID     string
	ClientSecret string
	Domain       string // allowed email domain, e.g. coditas.com
	// Issuer selects the OpenID Connect provider. Empty = Google. Any other
	// value (e.g. https://potato.coditas.org) needs AuthEndpoint and
	// TokenEndpoint, and ID tokens must carry exactly this "iss".
	Issuer     string
	PublicURL  string // https base URL of this server; the redirect URI is PublicURL + CallbackPath
	Secret     []byte // HMAC key for cookies, at least 32 bytes
	SessionTTL time.Duration

	// Provider endpoints: default to Google's when Issuer is empty.
	AuthEndpoint  string
	TokenEndpoint string
	HTTPClient    *http.Client
	Now           func() time.Time
}

// User is a signed-in person. ID is the provider's stable account id (the "sub" claim).
type User struct {
	ID      string
	Email   string
	Name    string
	Picture string
}

// Authenticator handles the sign-in routes and reads sessions.
type Authenticator struct {
	cfg    Config
	secure bool
	log    func(msg string, args ...any)
}

// New validates cfg and returns an Authenticator. logf may be nil.
func New(cfg Config, logf func(msg string, args ...any)) (*Authenticator, error) {
	switch {
	case cfg.ClientID == "" || cfg.ClientSecret == "":
		return nil, errors.New("auth: client id and secret are required")
	case cfg.Domain == "" || strings.ContainsAny(cfg.Domain, "@/ "):
		return nil, errors.New("auth: a bare allowed domain such as coditas.com is required")
	case len(cfg.Secret) < minSecret:
		return nil, fmt.Errorf("auth: session secret must be at least %d bytes", minSecret)
	}
	u, err := url.Parse(cfg.PublicURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("auth: PublicURL must be an absolute URL")
	}
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	cfg.Domain = strings.ToLower(cfg.Domain)
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 12 * time.Hour
	}
	cfg.Issuer = strings.TrimRight(cfg.Issuer, "/")
	if cfg.Issuer == "" || cfg.Issuer == googleIssuer {
		cfg.Issuer = ""
		if cfg.AuthEndpoint == "" {
			cfg.AuthEndpoint = googleAuthURL
		}
		if cfg.TokenEndpoint == "" {
			cfg.TokenEndpoint = googleTokenURL
		}
	} else {
		for name, v := range map[string]string{"issuer": cfg.Issuer, "authorization endpoint": cfg.AuthEndpoint, "token endpoint": cfg.TokenEndpoint} {
			if pu, err := url.Parse(v); err != nil || pu.Host == "" || (pu.Scheme != "https" && !(pu.Scheme == "http" && isLoopback(pu.Hostname()))) {
				return nil, fmt.Errorf("auth: the OpenID Connect %s must be an https URL, got %q", name, v)
			}
		}
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Authenticator{cfg: cfg, secure: u.Scheme == "https", log: logf}, nil
}

// google reports whether the provider is Google (the default).
func (a *Authenticator) google() bool { return a.cfg.Issuer == "" }

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// LoadOrCreateSecret returns the cookie-signing key kept in dir/session.key.
func LoadOrCreateSecret(dir string) ([]byte, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, secretFile)
	if b, err := os.ReadFile(path); err == nil {
		if len(b) < minSecret {
			return nil, fmt.Errorf("%s is corrupt (too short): delete it to generate a new one", path)
		}
		return b, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	b := make([]byte, 48)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return LoadOrCreateSecret(dir)
		}
		return nil, err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return nil, err
	}
	return b, f.Close()
}

// ---- signed cookies --------------------------------------------------------

type sessionClaims struct {
	Sub     string `json:"s"`
	Email   string `json:"e"`
	Name    string `json:"n,omitempty"`
	Picture string `json:"p,omitempty"`
	Exp     int64  `json:"x"`
}

type oauthClaims struct {
	State    string `json:"st"`
	Nonce    string `json:"no"`
	Verifier string `json:"cv"`
	Exp      int64  `json:"x"`
}

func (a *Authenticator) sign(v any) (string, error) {
	payload, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	p := base64.RawURLEncoding.EncodeToString(payload)
	return p + "." + base64.RawURLEncoding.EncodeToString(a.mac(p)), nil
}

func (a *Authenticator) mac(p string) []byte {
	h := hmac.New(sha256.New, a.cfg.Secret)
	h.Write([]byte(p))
	return h.Sum(nil)
}

func (a *Authenticator) verify(token string, out any) bool {
	p, sig, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	want, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || subtle.ConstantTimeCompare(want, a.mac(p)) != 1 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(p)
	return err == nil && json.Unmarshal(raw, out) == nil
}

func (a *Authenticator) setCookie(w http.ResponseWriter, name, value, path string, ttl time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: path, HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode}
	if ttl > 0 {
		c.MaxAge = int(ttl / time.Second)
		c.Expires = a.cfg.Now().Add(ttl)
	} else {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// ---- routes ----------------------------------------------------------------

func randToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("auth: no randomness: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Login starts the sign-in at the provider.
func (a *Authenticator) Login(w http.ResponseWriter, r *http.Request) {
	oc := oauthClaims{State: randToken(24), Nonce: randToken(24), Verifier: randToken(48), Exp: a.cfg.Now().Add(oauthTTL).Unix()}
	tok, err := a.sign(oc)
	if err != nil {
		http.Error(w, "sign-in unavailable", http.StatusInternalServerError)
		return
	}
	a.setCookie(w, oauthCookie, tok, "/auth/", oauthTTL)
	sum := sha256.Sum256([]byte(oc.Verifier))
	q := url.Values{
		"client_id":             {a.cfg.ClientID},
		"redirect_uri":          {a.cfg.PublicURL + CallbackPath},
		"response_type":         {"code"},
		"scope":                 {"openid email profile"},
		"state":                 {oc.State},
		"nonce":                 {oc.Nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	if a.google() {
		q.Set("hd", a.cfg.Domain) // a hint for Google's account chooser; enforced again below
		q.Set("prompt", "select_account")
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, a.cfg.AuthEndpoint+"?"+q.Encode(), http.StatusFound)
}

// Callback completes the sign-in and starts the session.
func (a *Authenticator) Callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(code string, args ...any) {
		a.log("sign-in failed", append([]any{"reason", code}, args...)...)
		a.setCookie(w, oauthCookie, "", "/auth/", 0)
		http.Redirect(w, r, "/?auth_error="+code, http.StatusFound)
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		if e == "access_denied" {
			fail(ErrDenied)
		} else {
			fail(ErrFailed, "provider_error", e)
		}
		return
	}
	c, err := r.Cookie(oauthCookie)
	var oc oauthClaims
	if err != nil || !a.verify(c.Value, &oc) || a.cfg.Now().Unix() > oc.Exp {
		fail(ErrExpired)
		return
	}
	state := q.Get("state")
	if state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(oc.State)) != 1 || q.Get("code") == "" {
		fail(ErrFailed, "why", "state")
		return
	}
	claims, err := a.exchange(r.Context(), q.Get("code"), oc)
	if err != nil {
		fail(ErrFailed, "why", err.Error())
		return
	}
	if err := a.checkClaims(claims, oc.Nonce); err != nil {
		code := ErrFailed
		if errors.Is(err, errDomain) {
			code = ErrDomain
		}
		fail(code, "why", err.Error())
		return
	}
	sess, err := a.sign(sessionClaims{Sub: claims.Sub, Email: strings.ToLower(claims.Email), Name: claims.Name, Picture: claims.Picture,
		Exp: a.cfg.Now().Add(a.cfg.SessionTTL).Unix()})
	if err != nil {
		fail(ErrFailed)
		return
	}
	a.setCookie(w, oauthCookie, "", "/auth/", 0)
	a.setCookie(w, SessionCookie, sess, "/", a.cfg.SessionTTL)
	a.log("signed in", "user", ShortID(claims.Sub))
	http.Redirect(w, r, "/", http.StatusFound)
}

// Logout ends the session. The caller enforces the CSRF header.
func (a *Authenticator) Logout(w http.ResponseWriter, _ *http.Request) {
	a.setCookie(w, SessionCookie, "", "/", 0)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// User returns the signed-in person of a request.
func (a *Authenticator) User(r *http.Request) (User, bool) {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return User{}, false
	}
	var s sessionClaims
	if !a.verify(c.Value, &s) || s.Sub == "" || a.cfg.Now().Unix() > s.Exp {
		return User{}, false
	}
	return User{ID: s.Sub, Email: s.Email, Name: s.Name, Picture: s.Picture}, true
}

// ShortID is a log-safe handle for an account id.
func ShortID(sub string) string {
	sum := sha256.Sum256([]byte(sub))
	return fmt.Sprintf("%x", sum[:4])
}

// ---- token exchange --------------------------------------------------------

type idClaims struct {
	Iss           string          `json:"iss"`
	Aud           json.RawMessage `json:"aud"`
	Exp           int64           `json:"exp"`
	Sub           string          `json:"sub"`
	Email         string          `json:"email"`
	EmailVerified *bool           `json:"email_verified"`
	Hd            string          `json:"hd"`
	Name          string          `json:"name"`
	Picture       string          `json:"picture"`
	Nonce         string          `json:"nonce"`
}

var errDomain = errors.New("account is not in the allowed domain")

func (a *Authenticator) exchange(ctx context.Context, code string, oc oauthClaims) (idClaims, error) {
	form := url.Values{
		"code":          {code},
		"client_id":     {a.cfg.ClientID},
		"client_secret": {a.cfg.ClientSecret},
		"redirect_uri":  {a.cfg.PublicURL + CallbackPath},
		"grant_type":    {"authorization_code"},
		"code_verifier": {oc.Verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return idClaims{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := a.cfg.HTTPClient.Do(req)
	if err != nil {
		return idClaims{}, errors.New("token request failed")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return idClaims{}, fmt.Errorf("token endpoint answered %d", resp.StatusCode)
	}
	var tr struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tr); err != nil || tr.IDToken == "" {
		return idClaims{}, errors.New("token response has no id_token")
	}
	parts := strings.Split(tr.IDToken, ".")
	if len(parts) != 3 {
		return idClaims{}, errors.New("malformed id_token")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return idClaims{}, errors.New("malformed id_token payload")
	}
	var c idClaims
	if err := json.Unmarshal(raw, &c); err != nil {
		return idClaims{}, errors.New("malformed id_token claims")
	}
	return c, nil
}

func (a *Authenticator) checkClaims(c idClaims, nonce string) error {
	google := a.google()
	if google {
		if c.Iss != googleIssuer && c.Iss != "accounts.google.com" {
			return errors.New("unexpected issuer")
		}
	} else if strings.TrimRight(c.Iss, "/") != a.cfg.Issuer {
		return errors.New("unexpected issuer")
	}
	if !audMatches(c.Aud, a.cfg.ClientID) {
		return errors.New("token was issued for another client")
	}
	if a.cfg.Now().Unix() >= c.Exp {
		return errors.New("token expired")
	}
	// Google always echoes the nonce. Other providers may leave it out; the
	// code flow is still bound to this browser by state + PKCE, and the token
	// comes straight from the provider over TLS. A nonce that is present must match.
	if c.Nonce != "" || google {
		if subtle.ConstantTimeCompare([]byte(c.Nonce), []byte(nonce)) != 1 {
			return errors.New("nonce mismatch")
		}
	}
	// Google must say the email is verified; other providers must not say it isn't.
	verified := c.EmailVerified != nil && *c.EmailVerified
	if c.Sub == "" || c.Email == "" || (google && !verified) || (c.EmailVerified != nil && !*c.EmailVerified) {
		return errors.New("email is missing or not verified")
	}
	email := strings.ToLower(c.Email)
	if !strings.HasSuffix(email, "@"+a.cfg.Domain) {
		return errDomain
	}
	// Google's hd claim proves a Workspace account, not just an address in the domain.
	if google && !strings.EqualFold(c.Hd, a.cfg.Domain) {
		return errDomain
	}
	return nil
}

func audMatches(raw json.RawMessage, want string) bool {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one == want
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		for _, a := range many {
			if a == want {
				return true
			}
		}
	}
	return false
}

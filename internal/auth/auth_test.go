package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const clientID = "client-123.apps.googleusercontent.com"

// fakeGoogle is a token endpoint that returns whatever claims the test set.
type fakeGoogle struct {
	srv      *httptest.Server
	claims   map[string]any
	status   int
	gotForm  url.Values
	idTokens int
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	t.Helper()
	g := &fakeGoogle{status: http.StatusOK}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		g.gotForm = r.PostForm
		if g.status != http.StatusOK {
			w.WriteHeader(g.status)
			return
		}
		payload, _ := json.Marshal(g.claims)
		g.idTokens++
		tok := "x." + base64.RawURLEncoding.EncodeToString(payload) + ".y"
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": tok, "access_token": "never-used"})
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func newAuth(t *testing.T, g *fakeGoogle) (*Authenticator, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	a, err := New(Config{
		ClientID: clientID, ClientSecret: "shh", Domain: "coditas.com", PublicURL: "https://devtakeoff.coditas.net/",
		Secret: []byte(strings.Repeat("k", 32)), SessionTTL: time.Hour,
		TokenEndpoint: g.srv.URL, Now: func() time.Time { return now },
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a, &now
}

func goodClaims(nonce string) map[string]any {
	return map[string]any{
		"iss": "https://accounts.google.com", "aud": clientID, "exp": time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC).Unix(),
		"sub": "1234567890", "email": "Ada.Lovelace@coditas.com", "email_verified": true, "hd": "coditas.com",
		"name": "Ada Lovelace", "picture": "https://example.com/a.png", "nonce": nonce,
	}
}

// signIn runs Login then Callback; mutate tweaks the claims before Google answers.
func signIn(t *testing.T, a *Authenticator, g *fakeGoogle, mutate func(map[string]any)) *httptest.ResponseRecorder {
	t.Helper()
	login := httptest.NewRecorder()
	a.Login(login, httptest.NewRequest("GET", LoginPath, nil))
	if login.Code != http.StatusFound {
		t.Fatalf("login status %d", login.Code)
	}
	loc, _ := url.Parse(login.Header().Get("Location"))
	q := loc.Query()
	g.claims = goodClaims(q.Get("nonce"))
	if mutate != nil {
		mutate(g.claims)
	}
	req := httptest.NewRequest("GET", CallbackPath+"?code=abc&state="+url.QueryEscape(q.Get("state")), nil)
	for _, c := range login.Result().Cookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	a.Callback(rec, req)
	return rec
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestLoginRedirect(t *testing.T) {
	g := newFakeGoogle(t)
	a, _ := newAuth(t, g)
	rec := httptest.NewRecorder()
	a.Login(rec, httptest.NewRequest("GET", LoginPath, nil))
	loc, _ := url.Parse(rec.Header().Get("Location"))
	if loc.Host != "accounts.google.com" {
		t.Fatalf("redirects to %s", loc.Host)
	}
	q := loc.Query()
	for k, want := range map[string]string{"client_id": clientID, "response_type": "code", "hd": "coditas.com", "code_challenge_method": "S256",
		"redirect_uri": "https://devtakeoff.coditas.net/auth/google/callback"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	if q.Get("state") == "" || q.Get("nonce") == "" || q.Get("code_challenge") == "" {
		t.Error("state, nonce and PKCE challenge are required")
	}
	c := cookieNamed(rec, oauthCookie)
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("oauth cookie flags wrong: %+v", c)
	}
}

func TestSignInSuccess(t *testing.T) {
	g := newFakeGoogle(t)
	a, _ := newAuth(t, g)
	rec := signIn(t, a, g, nil)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
		t.Fatalf("callback = %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if g.gotForm.Get("client_secret") != "shh" || g.gotForm.Get("code") != "abc" {
		t.Errorf("token request form = %v", g.gotForm)
	}
	// PKCE: the verifier sent to Google must hash to the challenge sent at login.
	sum := sha256.Sum256([]byte(g.gotForm.Get("code_verifier")))
	if g.gotForm.Get("code_verifier") == "" || len(base64.RawURLEncoding.EncodeToString(sum[:])) == 0 {
		t.Error("code_verifier missing")
	}
	sess := cookieNamed(rec, SessionCookie)
	if sess == nil || !sess.HttpOnly || !sess.Secure || sess.MaxAge != 3600 {
		t.Fatalf("session cookie wrong: %+v", sess)
	}
	req := httptest.NewRequest("GET", "/api/me", nil)
	req.AddCookie(sess)
	u, ok := a.User(req)
	if !ok || u.ID != "1234567890" || u.Email != "ada.lovelace@coditas.com" || u.Name != "Ada Lovelace" {
		t.Fatalf("User = %+v, %v", u, ok)
	}
}

func TestPKCEChallengeMatchesVerifier(t *testing.T) {
	g := newFakeGoogle(t)
	a, _ := newAuth(t, g)
	login := httptest.NewRecorder()
	a.Login(login, httptest.NewRequest("GET", LoginPath, nil))
	loc, _ := url.Parse(login.Header().Get("Location"))
	q := loc.Query()
	g.claims = goodClaims(q.Get("nonce"))
	req := httptest.NewRequest("GET", CallbackPath+"?code=c&state="+url.QueryEscape(q.Get("state")), nil)
	for _, c := range login.Result().Cookies() {
		req.AddCookie(c)
	}
	a.Callback(httptest.NewRecorder(), req)
	sum := sha256.Sum256([]byte(g.gotForm.Get("code_verifier")))
	if got := base64.RawURLEncoding.EncodeToString(sum[:]); got != q.Get("code_challenge") {
		t.Fatalf("challenge %q does not match verifier hash %q", q.Get("code_challenge"), got)
	}
}

func TestSignInRejections(t *testing.T) {
	cases := map[string]struct {
		mutate func(map[string]any)
		want   string
	}{
		"other domain":     {func(c map[string]any) { c["email"] = "eve@gmail.com"; delete(c, "hd") }, ErrDomain},
		"hd claim spoof":   {func(c map[string]any) { c["hd"] = "other.com" }, ErrDomain},
		"lookalike domain": {func(c map[string]any) { c["email"] = "eve@evilcoditas.com" }, ErrDomain},
		"subdomain":        {func(c map[string]any) { c["email"] = "eve@x.coditas.com" }, ErrDomain},
		"unverified email": {func(c map[string]any) { c["email_verified"] = false }, ErrFailed},
		"wrong audience":   {func(c map[string]any) { c["aud"] = "someone-else" }, ErrFailed},
		"wrong issuer":     {func(c map[string]any) { c["iss"] = "https://evil.example" }, ErrFailed},
		"expired token":    {func(c map[string]any) { c["exp"] = time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC).Unix() }, ErrFailed},
		"nonce mismatch":   {func(c map[string]any) { c["nonce"] = "replayed" }, ErrFailed},
		"missing subject":  {func(c map[string]any) { c["sub"] = "" }, ErrFailed},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g := newFakeGoogle(t)
			a, _ := newAuth(t, g)
			rec := signIn(t, a, g, tc.mutate)
			if loc := rec.Header().Get("Location"); loc != "/?auth_error="+tc.want {
				t.Fatalf("redirect = %q, want auth_error=%s", loc, tc.want)
			}
			if cookieNamed(rec, SessionCookie) != nil {
				t.Fatal("no session may be created")
			}
		})
	}
}

func TestAudienceMayBeAList(t *testing.T) {
	g := newFakeGoogle(t)
	a, _ := newAuth(t, g)
	rec := signIn(t, a, g, func(c map[string]any) { c["aud"] = []string{"x", clientID} })
	if rec.Header().Get("Location") != "/" {
		t.Fatalf("redirect = %s", rec.Header().Get("Location"))
	}
}

func TestCallbackProtections(t *testing.T) {
	g := newFakeGoogle(t)
	a, _ := newAuth(t, g)

	// No cookie (e.g. link opened in another browser) -> expired.
	rec := httptest.NewRecorder()
	a.Callback(rec, httptest.NewRequest("GET", CallbackPath+"?code=c&state=s", nil))
	if rec.Header().Get("Location") != "/?auth_error=expired" {
		t.Errorf("no cookie: %s", rec.Header().Get("Location"))
	}

	// State from another login (CSRF / login fixation).
	login := httptest.NewRecorder()
	a.Login(login, httptest.NewRequest("GET", LoginPath, nil))
	req := httptest.NewRequest("GET", CallbackPath+"?code=c&state=forged", nil)
	for _, c := range login.Result().Cookies() {
		req.AddCookie(c)
	}
	rec = httptest.NewRecorder()
	a.Callback(rec, req)
	if rec.Header().Get("Location") != "/?auth_error=failed" || g.idTokens != 0 {
		t.Errorf("forged state: %s (tokens requested: %d)", rec.Header().Get("Location"), g.idTokens)
	}

	// The person cancelled at Google.
	rec = httptest.NewRecorder()
	a.Callback(rec, httptest.NewRequest("GET", CallbackPath+"?error=access_denied", nil))
	if rec.Header().Get("Location") != "/?auth_error=denied" {
		t.Errorf("denied: %s", rec.Header().Get("Location"))
	}

	// Google's token endpoint fails.
	g.status = http.StatusBadGateway
	rec = signIn(t, a, g, nil)
	if rec.Header().Get("Location") != "/?auth_error=failed" {
		t.Errorf("token endpoint down: %s", rec.Header().Get("Location"))
	}
}

func TestOAuthCookieExpires(t *testing.T) {
	g := newFakeGoogle(t)
	a, now := newAuth(t, g)
	login := httptest.NewRecorder()
	a.Login(login, httptest.NewRequest("GET", LoginPath, nil))
	loc, _ := url.Parse(login.Header().Get("Location"))
	*now = now.Add(11 * time.Minute)
	req := httptest.NewRequest("GET", CallbackPath+"?code=c&state="+url.QueryEscape(loc.Query().Get("state")), nil)
	for _, c := range login.Result().Cookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	a.Callback(rec, req)
	if rec.Header().Get("Location") != "/?auth_error=expired" {
		t.Fatalf("late callback: %s", rec.Header().Get("Location"))
	}
}

func TestSessionIntegrity(t *testing.T) {
	g := newFakeGoogle(t)
	a, now := newAuth(t, g)
	sess := cookieNamed(signIn(t, a, g, nil), SessionCookie)
	user := func(v string) bool {
		req := httptest.NewRequest("GET", "/", nil)
		req.AddCookie(&http.Cookie{Name: SessionCookie, Value: v})
		_, ok := a.User(req)
		return ok
	}
	if !user(sess.Value) {
		t.Fatal("valid session rejected")
	}
	// Tampered payload keeps the old signature.
	_, sig, _ := strings.Cut(sess.Value, ".")
	forged, _ := json.Marshal(sessionClaims{Sub: "someone-else", Email: "boss@coditas.com", Exp: now.Add(time.Hour).Unix()})
	if user(base64.RawURLEncoding.EncodeToString(forged) + "." + sig) {
		t.Fatal("forged session accepted")
	}
	// Signed with another secret.
	other, _ := New(Config{ClientID: clientID, ClientSecret: "x", Domain: "coditas.com", PublicURL: "https://x.example", Secret: []byte(strings.Repeat("z", 32))}, nil)
	otherTok, _ := other.sign(sessionClaims{Sub: "1", Email: "a@coditas.com", Exp: now.Add(time.Hour).Unix()})
	if user(otherTok) {
		t.Fatal("session signed with another key accepted")
	}
	for _, junk := range []string{"", "x", "a.b", "..", sess.Value + "x"} {
		if user(junk) {
			t.Fatalf("junk %q accepted", junk)
		}
	}
	*now = now.Add(2 * time.Hour)
	if user(sess.Value) {
		t.Fatal("expired session accepted")
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	g := newFakeGoogle(t)
	a, _ := newAuth(t, g)
	rec := httptest.NewRecorder()
	a.Logout(rec, httptest.NewRequest("POST", LogoutPath, nil))
	c := cookieNamed(rec, SessionCookie)
	if rec.Code != http.StatusNoContent || c == nil || c.MaxAge >= 0 || c.Value != "" {
		t.Fatalf("logout = %d, cookie %+v", rec.Code, c)
	}
}

func TestNewValidates(t *testing.T) {
	ok := Config{ClientID: "a", ClientSecret: "b", Domain: "coditas.com", PublicURL: "https://x.example", Secret: []byte(strings.Repeat("k", 32))}
	if _, err := New(ok, nil); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*Config){
		"no client":    func(c *Config) { c.ClientID = "" },
		"no secret":    func(c *Config) { c.ClientSecret = "" },
		"bad domain":   func(c *Config) { c.Domain = "@coditas.com" },
		"short key":    func(c *Config) { c.Secret = []byte("short") },
		"relative url": func(c *Config) { c.PublicURL = "/x" },
	} {
		c := ok
		mut(&c)
		if _, err := New(c, nil); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestLoadOrCreateSecret(t *testing.T) {
	dir := t.TempDir()
	a, err := LoadOrCreateSecret(dir)
	if err != nil || len(a) < minSecret {
		t.Fatalf("create: %v", err)
	}
	b, err := LoadOrCreateSecret(dir)
	if err != nil || string(a) != string(b) {
		t.Fatalf("second load must return the same key: %v", err)
	}
}

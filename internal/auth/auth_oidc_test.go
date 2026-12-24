package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const potatoIssuer = "https://potato.coditas.org"

// newPotatoAuth is an Authenticator for a non-Google OpenID Connect provider.
func newPotatoAuth(t *testing.T, g *fakeGoogle) *Authenticator {
	t.Helper()
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	a, err := New(Config{
		ClientID: clientID, ClientSecret: "shh", Domain: "coditas.com", PublicURL: "https://devtakeoff.coditas.net",
		Secret: []byte(strings.Repeat("k", 32)), SessionTTL: time.Hour,
		Issuer: potatoIssuer + "/", AuthEndpoint: potatoIssuer + "/auth", TokenEndpoint: g.srv.URL,
		Now: func() time.Time { return now },
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// potatoClaims turns Google-shaped claims into what Potato sends: its issuer, no hd.
func potatoClaims(c map[string]any) {
	c["iss"] = potatoIssuer
	delete(c, "hd")
}

func TestOIDCLoginRedirect(t *testing.T) {
	a := newPotatoAuth(t, newFakeGoogle(t))
	rec := httptest.NewRecorder()
	a.Login(rec, httptest.NewRequest("GET", LoginPath, nil))
	loc, _ := url.Parse(rec.Header().Get("Location"))
	if loc.Host != "potato.coditas.org" || loc.Path != "/auth" {
		t.Fatalf("redirects to %s", loc)
	}
	q := loc.Query()
	if q.Get("client_id") != clientID || q.Get("redirect_uri") != "https://devtakeoff.coditas.net/auth/google/callback" ||
		q.Get("scope") != "openid email profile" || q.Get("code_challenge_method") != "S256" {
		t.Errorf("query = %v", q)
	}
	if q.Has("hd") || q.Has("prompt") {
		t.Errorf("Google-only parameters sent to another provider: %v", q)
	}
}

func TestOIDCSignInSuccess(t *testing.T) {
	cases := map[string]func(map[string]any){
		"with nonce":             potatoClaims,
		"without nonce":          func(c map[string]any) { potatoClaims(c); delete(c, "nonce") },
		"without email_verified": func(c map[string]any) { potatoClaims(c); delete(c, "email_verified") },
		"issuer with slash":      func(c map[string]any) { potatoClaims(c); c["iss"] = potatoIssuer + "/" },
		"audience list":          func(c map[string]any) { potatoClaims(c); c["aud"] = []string{"other", clientID} },
		"hd present but ignored": func(c map[string]any) { potatoClaims(c); c["hd"] = "something.else" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			g := newFakeGoogle(t)
			a := newPotatoAuth(t, g)
			rec := signIn(t, a, g, mutate)
			if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
				t.Fatalf("callback = %d %s", rec.Code, rec.Header().Get("Location"))
			}
			if cookieNamed(rec, SessionCookie) == nil {
				t.Fatal("no session")
			}
		})
	}
}

func TestOIDCSignInRejections(t *testing.T) {
	cases := map[string]struct {
		mutate func(map[string]any)
		want   string
	}{
		"google issuer":      {func(c map[string]any) { potatoClaims(c); c["iss"] = "https://accounts.google.com" }, ErrFailed},
		"other issuer":       {func(c map[string]any) { potatoClaims(c); c["iss"] = "https://evil.example" }, ErrFailed},
		"other domain":       {func(c map[string]any) { potatoClaims(c); c["email"] = "eve@gmail.com" }, ErrDomain},
		"lookalike domain":   {func(c map[string]any) { potatoClaims(c); c["email"] = "eve@evilcoditas.com" }, ErrDomain},
		"email not verified": {func(c map[string]any) { potatoClaims(c); c["email_verified"] = false }, ErrFailed},
		"wrong audience":     {func(c map[string]any) { potatoClaims(c); c["aud"] = "someone-else" }, ErrFailed},
		"nonce mismatch":     {func(c map[string]any) { potatoClaims(c); c["nonce"] = "replayed" }, ErrFailed},
		"expired": {func(c map[string]any) {
			potatoClaims(c)
			c["exp"] = time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC).Unix()
		}, ErrFailed},
		"no email": {func(c map[string]any) { potatoClaims(c); delete(c, "email") }, ErrFailed},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g := newFakeGoogle(t)
			a := newPotatoAuth(t, g)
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

// Google stays strict: the nonce, email_verified and hd claims are required.
func TestGoogleStaysStrict(t *testing.T) {
	cases := map[string]func(map[string]any){
		"missing nonce":          func(c map[string]any) { delete(c, "nonce") },
		"missing email_verified": func(c map[string]any) { delete(c, "email_verified") },
		"missing hd":             func(c map[string]any) { delete(c, "hd") },
		"potato issuer":          func(c map[string]any) { c["iss"] = potatoIssuer },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			g := newFakeGoogle(t)
			a, _ := newAuth(t, g)
			rec := signIn(t, a, g, mutate)
			if cookieNamed(rec, SessionCookie) != nil {
				t.Fatalf("Google sign-in accepted with %s", name)
			}
		})
	}
}

func TestNewValidatesOIDC(t *testing.T) {
	base := Config{ClientID: "a", ClientSecret: "b", Domain: "coditas.com", PublicURL: "https://x.example", Secret: []byte(strings.Repeat("k", 32))}
	bad := map[string]func(*Config){
		"no endpoints":      func(c *Config) { c.Issuer = potatoIssuer },
		"no token endpoint": func(c *Config) { c.Issuer = potatoIssuer; c.AuthEndpoint = potatoIssuer + "/auth" },
		"http endpoint": func(c *Config) {
			c.Issuer = potatoIssuer
			c.AuthEndpoint = "http://potato.coditas.org/auth"
			c.TokenEndpoint = potatoIssuer + "/auth/token"
		},
		"http issuer": func(c *Config) {
			c.Issuer = "http://potato.coditas.org"
			c.AuthEndpoint = potatoIssuer + "/auth"
			c.TokenEndpoint = potatoIssuer + "/auth/token"
		},
	}
	for name, mutate := range bad {
		c := base
		mutate(&c)
		if _, err := New(c, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := base
	ok.Issuer, ok.AuthEndpoint, ok.TokenEndpoint = potatoIssuer, potatoIssuer+"/auth", potatoIssuer+"/auth/token"
	if _, err := New(ok, nil); err != nil {
		t.Errorf("valid OIDC config rejected: %v", err)
	}
	// The Google issuer by name means Google, with Google's endpoints.
	g := base
	g.Issuer = "https://accounts.google.com/"
	a, err := New(g, nil)
	if err != nil || !a.google() || a.cfg.AuthEndpoint != googleAuthURL {
		t.Errorf("Google issuer: %v %+v", err, a)
	}
}

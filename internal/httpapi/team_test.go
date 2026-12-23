package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/analyzer"
	"github.com/devtakeoff/devtakeoff/internal/auth"
	"github.com/devtakeoff/devtakeoff/internal/crypto"
	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/gitclone"
	"github.com/devtakeoff/devtakeoff/internal/process"
	"github.com/devtakeoff/devtakeoff/internal/service"
	"github.com/devtakeoff/devtakeoff/internal/store"
	"github.com/devtakeoff/devtakeoff/internal/workspace"
)

const teamClientID = "team-client.apps.googleusercontent.com"

// fakeCloner "downloads" the sample shop (plus a marker file naming the repo)
// instead of calling git, so the tests need no network.
type fakeCloner struct {
	shop string
	mu   sync.Mutex
	n    int
}

func (f *fakeCloner) Hosts() []string  { return []string{"github.com"} }
func (f *fakeCloner) Available() error { return nil }
func (f *fakeCloner) Parse(raw string) (gitclone.Repo, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host != "github.com" {
		return gitclone.Repo{}, &gitclone.Error{Kind: gitclone.KindHost, Msg: "repositories can only be cloned from: github.com"}
	}
	p := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	return gitclone.Repo{URL: "https://github.com/" + p, Host: u.Host, Name: filepath.Base(p)}, nil
}
func (f *fakeCloner) Clone(_ context.Context, repo gitclone.Repo, ref, token, dest string) error {
	f.mu.Lock()
	f.n++
	n := f.n
	f.mu.Unlock()
	if token == "bad-token" {
		return &gitclone.Error{Kind: gitclone.KindAuth, Msg: "the access token was rejected or can't read this repository"}
	}
	if err := copyTree(f.shop, dest); err != nil {
		return err
	}
	_ = os.MkdirAll(filepath.Join(dest, ".git"), 0o700)
	return os.WriteFile(filepath.Join(dest, "CLONE_N.txt"), []byte(repo.URL+"#"+string(rune('0'+n))), 0o600)
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o600)
	})
}

// fakeGoogle answers the token exchange with the claims of the next sign-in.
type fakeGoogle struct {
	srv    *httptest.Server
	mu     sync.Mutex
	claims map[string]any
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	g := &fakeGoogle{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		payload, _ := json.Marshal(g.claims)
		g.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": "x." + base64.RawURLEncoding.EncodeToString(payload) + ".y"})
	}))
	t.Cleanup(g.srv.Close)
	return g
}

type teamEnv struct {
	t      *testing.T
	srv    *httptest.Server
	google *fakeGoogle
	mgr    *workspace.Manager
	root   string
	shop   string
}

type teamOpts struct {
	maxProjects int
	secrets     bool
	idleTTL     time.Duration
}

func newTeamEnv(t *testing.T, o teamOpts) *teamEnv {
	t.Helper()
	root := t.TempDir()
	shop := copySampleShop(t)
	cloner := &fakeCloner{shop: shop}
	g := newFakeGoogle(t)

	factory := func(_ context.Context, dir string) (*service.Service, func(), error) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, err
		}
		key, err := crypto.LoadOrCreateKey(dir)
		if err != nil {
			return nil, nil, err
		}
		sealer, _ := crypto.New(key)
		st, err := store.Open(context.Background(), filepath.Join(dir, "devtakeoff.db"))
		if err != nil {
			return nil, nil, err
		}
		repos := filepath.Join(dir, "repos")
		if err := os.MkdirAll(repos, 0o700); err != nil {
			return nil, nil, err
		}
		repos, _ = filepath.EvalSymlinks(repos)
		mgr := process.NewManager(process.Options{})
		svc := service.New(st, sealer, analyzer.Default(), mgr, nil, service.Options{
			Mode: domain.ModeTeam, Version: "test", AllowedRoots: []string{repos}, Cloner: cloner,
			MaxProjects: o.maxProjects, TeamSecrets: o.secrets,
		})
		return svc, func() { svc.Close(); mgr.Shutdown(context.Background()); st.Close() }, nil
	}
	mgr, err := workspace.New(root, factory, workspace.Options{IdleTTL: o.idleTTL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Close)
	public, _, err := mgr.Acquire(context.Background(), workspace.PublicKey)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewUnstartedServer(nil)
	login, err := auth.New(auth.Config{
		ClientID: teamClientID, ClientSecret: "s", Domain: "coditas.com", PublicURL: "http://" + srv.Listener.Addr().String(),
		Secret: bytes.Repeat([]byte("k"), 32), SessionTTL: time.Hour, TokenEndpoint: g.srv.URL, AuthEndpoint: "https://accounts.example/auth",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = New(Deps{
		Service: public, AllowedHosts: []string{"127.0.0.1"}, Login: login, Workspaces: mgr,
		Static: fstest.MapFS{"index.html": {Data: []byte("<html>dashboard</html>")}},
	})
	srv.Start()
	t.Cleanup(srv.Close)
	return &teamEnv{t: t, srv: srv, google: g, mgr: mgr, root: root, shop: shop}
}

// person is a browser with its own cookie jar.
type person struct {
	e      *teamEnv
	client *http.Client
	sub    string
}

func (e *teamEnv) browser() *person {
	jar, _ := cookiejar.New(nil)
	return &person{e: e, client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// signIn runs the whole Google flow; claims override the defaults.
func (p *person) signIn(sub, email string, override map[string]any) string {
	p.e.t.Helper()
	p.sub = sub
	resp, err := p.client.Get(p.e.srv.URL + auth.LoginPath)
	if err != nil {
		p.e.t.Fatal(err)
	}
	resp.Body.Close()
	loc, _ := url.Parse(resp.Header.Get("Location"))
	claims := map[string]any{
		"iss": "https://accounts.google.com", "aud": teamClientID, "exp": time.Now().Add(time.Hour).Unix(), "sub": sub,
		"email": email, "email_verified": true, "hd": "coditas.com", "name": strings.Split(email, "@")[0], "nonce": loc.Query().Get("nonce"),
	}
	for k, v := range override {
		claims[k] = v
	}
	p.e.google.mu.Lock()
	p.e.google.claims = claims
	p.e.google.mu.Unlock()
	resp, err = p.client.Get(p.e.srv.URL + auth.CallbackPath + "?code=c&state=" + url.QueryEscape(loc.Query().Get("state")))
	if err != nil {
		p.e.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.Header.Get("Location")
}

func (p *person) do(method, path string, body any, out any) int {
	p.e.t.Helper()
	return p.doWith(method, path, body, out, func(r *http.Request) { r.Header.Set(CSRFHeader, "1") })
}

func (p *person) doWith(method, path string, body any, out any, mod func(*http.Request)) int {
	p.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, p.e.srv.URL+path, rd)
	if mod != nil {
		mod(req)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		p.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			p.e.t.Fatalf("%s %s: decode %q: %v", method, path, data, err)
		}
	}
	return resp.StatusCode
}

func (p *person) errCode(method, path string, body any) (int, string) {
	p.e.t.Helper()
	var ae apiErr
	st := p.do(method, path, body, &ae)
	return st, ae.Error.Code
}

func (p *person) clone(rawURL, name string) domain.Project {
	p.e.t.Helper()
	var pr domain.Project
	if st := p.do("POST", "/api/projects/clone", map[string]string{"url": rawURL, "name": name}, &pr); st != http.StatusCreated {
		p.e.t.Fatalf("clone %s: status %d", rawURL, st)
	}
	return pr
}

func TestTeamRequiresLogin(t *testing.T) {
	e := newTeamEnv(t, teamOpts{})
	anon := e.browser()
	for _, path := range []string{"/api/projects", "/api/projects/1", "/api/me", "/api/projects/1/variables", "/api/fs/browse"} {
		if st, code := anon.errCode("GET", path, nil); st != 401 || code != "UNAUTHENTICATED" {
			t.Errorf("GET %s anonymous = %d %s, want 401 UNAUTHENTICATED", path, st, code)
		}
	}
	if st, _ := anon.errCode("POST", "/api/projects/clone", map[string]string{"url": "https://github.com/acme/shop"}); st != 401 {
		t.Errorf("anonymous clone = %d", st)
	}
	var info domain.AppInfo
	if st := anon.do("GET", "/api/info", nil, &info); st != 200 || info.Mode != "team" || !info.CanClone || info.ExecutionEnabled || !info.SecretsDisabled {
		t.Errorf("/api/info = %d %+v", st, info)
	}
	if st := anon.do("GET", "/health", nil, nil); st != 200 {
		t.Errorf("/health = %d", st)
	}
	resp, _ := anon.client.Get(e.srv.URL + "/")
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "dashboard") {
		t.Error("the dashboard must load before login so it can show the sign-in page")
	}
	// A forged or garbage session is no session.
	if st := anon.doWith("GET", "/api/projects", nil, nil, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: "eyJzIjoiYWRhIn0.AAAA"})
	}); st != 401 {
		t.Errorf("forged session = %d", st)
	}
}

func TestTeamEveryoneSeesOnlyTheirOwnProjects(t *testing.T) {
	e := newTeamEnv(t, teamOpts{})
	ada, grace := e.browser(), e.browser()
	if loc := ada.signIn("sub-ada", "ada@coditas.com", nil); loc != "/" {
		t.Fatalf("ada sign-in -> %s", loc)
	}
	if loc := grace.signIn("sub-grace", "grace@coditas.com", nil); loc != "/" {
		t.Fatalf("grace sign-in -> %s", loc)
	}
	var me domain.UserInfo
	if st := ada.do("GET", "/api/me", nil, &me); st != 200 || me.Email != "ada@coditas.com" {
		t.Fatalf("ada /api/me = %d %+v", st, me)
	}

	a := ada.clone("https://github.com/acme/ada-shop", "ada-shop")
	g := grace.clone("https://github.com/acme/grace-shop", "grace-shop")
	if a.ID != g.ID {
		t.Logf("note: ids differ (%d vs %d)", a.ID, g.ID)
	}

	var adas, graces []domain.Project
	ada.do("GET", "/api/projects", nil, &adas)
	grace.do("GET", "/api/projects", nil, &graces)
	if len(adas) != 1 || adas[0].Name != "ada-shop" || len(graces) != 1 || graces[0].Name != "grace-shop" {
		t.Fatalf("lists leak: ada=%v grace=%v", names(adas), names(graces))
	}

	// Each database numbers its rows from 1, so the same id means a different project:
	// ada's id must never resolve to grace's data and vice versa.
	if a.ID != 1 || g.ID != 1 {
		t.Fatalf("expected both first projects to have id 1, got %d and %d", a.ID, g.ID)
	}
	var viaGrace domain.Project
	grace.do("GET", "/api/projects/1", nil, &viaGrace)
	if viaGrace.Name != "grace-shop" {
		t.Fatalf("grace opened %q with id 1", viaGrace.Name)
	}
	// A second project of ada's has an id grace doesn't have: 404, not ada's data.
	a2 := ada.clone("https://github.com/acme/ada-api", "ada-api")
	for _, path := range []string{"", "/variables", "/profiles", "/services", "/dependencies", "/variables/matrix", "/settings"} {
		if st, code := grace.errCode("GET", "/api/projects/"+itoa(a2.ID)+path, nil); st != 404 {
			t.Errorf("grace GET project %d%s = %d %s, want 404", a2.ID, path, st, code)
		}
	}
	if st, _ := grace.errCode("DELETE", "/api/projects/"+itoa(a2.ID), nil); st != 404 {
		t.Errorf("grace DELETE ada's project = %d", st)
	}
	if st, _ := grace.errCode("POST", "/api/projects/"+itoa(a2.ID)+"/sync", map[string]string{}); st != 404 {
		t.Errorf("grace sync ada's project = %d", st)
	}
	var still []domain.Project
	ada.do("GET", "/api/projects", nil, &still)
	if len(still) != 2 {
		t.Fatalf("ada lost projects: %v", names(still))
	}

	// On disk: separate workspaces, each with its own database and key, and clones only inside their owner's folder.
	adaDir, graceDir := e.mgr.Dir(workspace.Key("sub-ada")), e.mgr.Dir(workspace.Key("sub-grace"))
	if adaDir == graceDir {
		t.Fatal("same workspace folder")
	}
	for _, d := range []string{adaDir, graceDir} {
		for _, f := range []string{"devtakeoff.db", crypto.KeyFileName} {
			if _, err := os.Stat(filepath.Join(d, f)); err != nil {
				t.Errorf("%s missing in %s", f, d)
			}
		}
	}
	if !strings.HasPrefix(evalLinks(t, a.Path), evalLinks(t, adaDir)+string(filepath.Separator)) {
		t.Errorf("ada's clone %s is outside her workspace %s", a.Path, adaDir)
	}
	if strings.HasPrefix(evalLinks(t, g.Path), evalLinks(t, adaDir)) {
		t.Errorf("grace's clone %s is inside ada's workspace", g.Path)
	}
	ka, _ := os.ReadFile(filepath.Join(adaDir, crypto.KeyFileName))
	kg, _ := os.ReadFile(filepath.Join(graceDir, crypto.KeyFileName))
	if bytes.Equal(ka, kg) {
		t.Error("people must not share an encryption key")
	}
}

func TestTeamIdleWorkspaceReopensWithItsData(t *testing.T) {
	e := newTeamEnv(t, teamOpts{idleTTL: 60 * time.Millisecond})
	ada, grace := e.browser(), e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)
	grace.signIn("sub-grace", "grace@coditas.com", nil)
	ada.clone("https://github.com/acme/ada-shop", "ada-shop")
	grace.clone("https://github.com/acme/grace-shop", "grace-shop")
	deadline := time.Now().Add(3 * time.Second)
	for e.mgr.Active() > 1 { // only the public workspace stays open
		if time.Now().After(deadline) {
			t.Fatalf("idle workspaces were not closed (%d open)", e.mgr.Active())
		}
		time.Sleep(20 * time.Millisecond)
	}
	var adas, graces []domain.Project
	ada.do("GET", "/api/projects", nil, &adas)
	grace.do("GET", "/api/projects", nil, &graces)
	if len(adas) != 1 || adas[0].Name != "ada-shop" || len(graces) != 1 || graces[0].Name != "grace-shop" {
		t.Fatalf("after reopening: ada=%v grace=%v", names(adas), names(graces))
	}
}

func TestTeamSignInRestrictions(t *testing.T) {
	e := newTeamEnv(t, teamOpts{})
	eve := e.browser()
	if loc := eve.signIn("sub-eve", "eve@gmail.com", map[string]any{"hd": ""}); loc != "/?auth_error=domain" {
		t.Fatalf("personal account -> %s", loc)
	}
	if st, _ := eve.errCode("GET", "/api/projects", nil); st != 401 {
		t.Fatalf("rejected account got in: %d", st)
	}
	mallory := e.browser()
	if loc := mallory.signIn("sub-m", "mallory@coditas.com", map[string]any{"email_verified": false}); loc != "/?auth_error=failed" {
		t.Fatalf("unverified -> %s", loc)
	}
}

func TestTeamCSRFAndLogout(t *testing.T) {
	e := newTeamEnv(t, teamOpts{})
	ada := e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)
	body := map[string]string{"url": "https://github.com/acme/ada-shop"}

	if st := ada.doWith("POST", "/api/projects/clone", body, nil, nil); st != 403 {
		t.Errorf("no CSRF header = %d, want 403", st)
	}
	var ae apiErr
	st := ada.doWith("POST", "/api/projects/clone", body, &ae, func(r *http.Request) {
		r.Header.Set(CSRFHeader, "1")
		r.Header.Set("Origin", "https://evil.example")
	})
	if st != 403 || ae.Error.Code != "CROSS_ORIGIN" {
		t.Errorf("foreign Origin = %d %s", st, ae.Error.Code)
	}
	if st := ada.doWith("POST", "/api/projects/clone", body, nil, func(r *http.Request) {
		r.Header.Set(CSRFHeader, "1")
		r.Header.Set("Origin", e.srv.URL)
	}); st != 201 {
		t.Errorf("same Origin = %d, want 201", st)
	}

	if st := ada.doWith("POST", auth.LogoutPath, nil, nil, nil); st != 403 {
		t.Errorf("logout without header = %d", st)
	}
	if st := ada.do("POST", auth.LogoutPath, nil, nil); st != 204 {
		t.Fatalf("logout = %d", st)
	}
	if st, _ := ada.errCode("GET", "/api/projects", nil); st != 401 {
		t.Errorf("after logout = %d, want 401", st)
	}
}

func TestTeamServerStaysSafe(t *testing.T) {
	e := newTeamEnv(t, teamOpts{})
	ada := e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)
	p := ada.clone("https://github.com/acme/ada-shop", "ada-shop")
	base := "/api/projects/" + itoa(p.ID)

	var svcs []domain.Service
	ada.do("GET", base+"/services", nil, &svcs)
	if len(svcs) == 0 {
		t.Fatal("analysis found no services in the cloned project")
	}
	for _, tc := range []struct{ method, path, code string }{
		{"POST", base + "/services/" + itoa(svcs[0].ID) + "/start", "EXECUTION_DISABLED"},
		{"POST", base + "/services/start-all", "EXECUTION_DISABLED"},
		{"POST", "/api/projects", "IMPORT_PATH_DISABLED"},
	} {
		body := any(map[string]any{"confirm": true, "serviceIds": []int64{svcs[0].ID}, "path": "/etc"})
		if st, code := ada.errCode(tc.method, tc.path, body); st != 403 || code != tc.code {
			t.Errorf("%s %s = %d %s, want 403 %s", tc.method, tc.path, st, code, tc.code)
		}
	}
	// Secrets are refused unless the admins turned them on.
	var profiles []domain.Profile
	ada.do("GET", base+"/profiles", nil, &profiles)
	secret := map[string]any{"value": "hunter2", "secret": true}
	if st, code := ada.errCode("PUT", base+"/profiles/"+itoa(profiles[0].ID)+"/variables/DB_PASSWORD", secret); st != 403 || code != "SECRETS_DISABLED" {
		t.Errorf("secret value = %d %s, want 403 SECRETS_DISABLED", st, code)
	}
	// The folder browser can't be used to wander the server.
	for _, path := range []string{"/", "/etc", e.root} {
		if st, _ := ada.errCode("GET", "/api/fs/browse?path="+url.QueryEscape(path), nil); st == 200 {
			t.Errorf("browse %s allowed", path)
		}
	}
}

func TestTeamCloneErrorsAndLimits(t *testing.T) {
	e := newTeamEnv(t, teamOpts{maxProjects: 1})
	ada := e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)

	if st, code := ada.errCode("POST", "/api/projects/clone", map[string]string{"url": "https://evil.example/a/b"}); st != 400 || code != "GIT_HOST_NOT_ALLOWED" {
		t.Errorf("foreign host = %d %s", st, code)
	}
	if st, code := ada.errCode("POST", "/api/projects/clone", map[string]string{"url": "https://github.com/acme/private", "token": "bad-token"}); st != 422 || code != "CLONE_FAILED" {
		t.Errorf("bad token = %d %s", st, code)
	}
	var left []domain.Project
	ada.do("GET", "/api/projects", nil, &left)
	if len(left) != 0 {
		t.Fatal("failed clone left a project behind")
	}
	ada.clone("https://github.com/acme/ada-shop", "")
	if st, code := ada.errCode("POST", "/api/projects/clone", map[string]string{"url": "https://github.com/acme/ada-shop"}); st != 403 || code != "PROJECT_LIMIT" {
		t.Errorf("second project = %d %s, want 403 PROJECT_LIMIT", st, code)
	}
	// The limit is per person.
	grace := e.browser()
	grace.signIn("sub-grace", "grace@coditas.com", nil)
	grace.clone("https://github.com/acme/ada-shop", "")
}

func TestTeamDuplicateSyncAndDelete(t *testing.T) {
	e := newTeamEnv(t, teamOpts{})
	ada := e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)
	p := ada.clone("https://github.com/acme/ada-shop.git", "")
	if p.Name != "ada-shop" || p.Repo == nil || p.Repo.URL != "https://github.com/acme/ada-shop" || p.Repo.SyncedAt.IsZero() {
		t.Fatalf("project = %+v repo=%+v", p, p.Repo)
	}
	if st, code := ada.errCode("POST", "/api/projects/clone", map[string]string{"url": "https://github.com/acme/ada-shop"}); st != 409 || code != "ALREADY_EXISTS" {
		t.Errorf("duplicate = %d %s", st, code)
	}
	before, _ := os.ReadFile(filepath.Join(p.Path, "CLONE_N.txt"))
	time.Sleep(10 * time.Millisecond)
	var synced domain.Project
	if st := ada.do("POST", "/api/projects/"+itoa(p.ID)+"/sync", map[string]string{}, &synced); st != 200 {
		t.Fatalf("sync = %d", st)
	}
	after, _ := os.ReadFile(filepath.Join(p.Path, "CLONE_N.txt"))
	if bytes.Equal(before, after) || !synced.Repo.SyncedAt.After(p.Repo.SyncedAt) {
		t.Errorf("sync did not replace the files / bump syncedAt (%q -> %q)", before, after)
	}
	entries, _ := os.ReadDir(filepath.Dir(p.Path))
	if len(entries) != 1 {
		t.Errorf("sync left temp folders behind: %d entries", len(entries))
	}
	if st := ada.do("DELETE", "/api/projects/"+itoa(p.ID), nil, nil); st != 204 {
		t.Fatalf("delete = %d", st)
	}
	if _, err := os.Stat(p.Path); !os.IsNotExist(err) {
		t.Error("deleting a project must delete its downloaded copy")
	}
}

func TestTeamSecretsOptIn(t *testing.T) {
	e := newTeamEnv(t, teamOpts{secrets: true})
	ada := e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)
	var info domain.AppInfo
	ada.do("GET", "/api/info", nil, &info)
	if info.SecretsDisabled {
		t.Fatal("secretsDisabled must be false when the admins enabled team secrets")
	}
	p := ada.clone("https://github.com/acme/ada-shop", "")
	var profiles []domain.Profile
	ada.do("GET", "/api/projects/"+itoa(p.ID)+"/profiles", nil, &profiles)
	path := "/api/projects/" + itoa(p.ID) + "/profiles/" + itoa(profiles[0].ID) + "/variables/DB_PASSWORD"
	if st := ada.do("PUT", path, map[string]any{"value": "hunter2", "secret": true}, nil); st != 200 {
		t.Fatalf("store secret = %d", st)
	}
	var rev struct {
		Value string `json:"value"`
	}
	if st := ada.do("GET", path+"/reveal", nil, &rev); st != 200 || rev.Value != "hunter2" {
		t.Fatalf("reveal = %d %+v", st, rev)
	}
	// The value is sealed on disk with her own key, not stored in the clear.
	raw, _ := os.ReadFile(filepath.Join(e.mgr.Dir(workspace.Key("sub-ada")), "devtakeoff.db"))
	wal, _ := os.ReadFile(filepath.Join(e.mgr.Dir(workspace.Key("sub-ada")), "devtakeoff.db-wal"))
	if bytes.Contains(raw, []byte("hunter2")) || bytes.Contains(wal, []byte("hunter2")) {
		t.Error("secret stored in plaintext")
	}
}

func names(ps []domain.Project) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

func itoa(n int64) string { return strings.TrimSpace(strings.Trim(jsonNum(n), "\"")) }

func jsonNum(n int64) string { b, _ := json.Marshal(n); return string(b) }

func evalLinks(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

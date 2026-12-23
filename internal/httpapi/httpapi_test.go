package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/analyzer"
	"github.com/devtakeoff/devtakeoff/internal/crypto"
	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/process"
	"github.com/devtakeoff/devtakeoff/internal/service"
	"github.com/devtakeoff/devtakeoff/internal/store"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

type env struct {
	t      *testing.T
	srv    *httptest.Server
	dbPath string
	shop   string
	svc    *service.Service
	logs   *syncBuffer
}

// syncBuffer is a goroutine-safe log sink.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// copySampleShop copies examples/sample-shop into a temp dir so tests can modify files.
func copySampleShop(t *testing.T) string {
	_, file, _, _ := runtime.Caller(0)
	src := filepath.Join(filepath.Dir(file), "..", "..", "examples", "sample-shop")
	dst := filepath.Join(t.TempDir(), "sample-shop")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func newEnv(t *testing.T, mode string, static fs.FS) *env {
	t.Helper()
	dataDir := t.TempDir()
	shop := copySampleShop(t)
	key, err := crypto.LoadOrCreateKey(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	sealer, _ := crypto.New(key)
	dbPath := filepath.Join(dataDir, "devtakeoff.db")
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr := process.NewManager(process.Options{StartupGrace: 100 * time.Millisecond})
	var roots []string
	if mode == domain.ModeHosted {
		roots = []string{filepath.Dir(shop)}
	}
	svc := service.New(st, sealer, analyzer.Default(), mgr, nil, service.Options{
		Mode: mode, Version: "test", AllowedRoots: roots,
		PortInUse: func(int) bool { return false },
		ShellEnv:  func() []string { return []string{"HOME=/home/test", "KAFKA_BROKERS=shell-broker:9092"} },
	})
	token := testToken
	if mode == domain.ModeHosted {
		token = ""
	}
	logs := &syncBuffer{}
	h := New(Deps{Service: svc, Logger: slog.New(slog.NewTextHandler(logs, nil)), AllowedHosts: []string{"127.0.0.1", "localhost", "devtakeoff.coditas.net"}, AuthToken: token, Static: static})
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		svc.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		mgr.Shutdown(ctx)
		st.Close()
	})
	return &env{t: t, srv: srv, dbPath: dbPath, shop: shop, svc: svc, logs: logs}
}

// do sends an authenticated request with the CSRF header and decodes JSON into out.
func (e *env) do(method, path string, body any, out any) int {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set(CSRFHeader, "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if c := resp.Header.Values("Set-Cookie"); len(c) > 0 {
		e.t.Fatalf("%s %s: Set-Cookie must never be sent", method, path)
	}
	data, _ := io.ReadAll(resp.Body)
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			e.t.Fatalf("%s %s: decode %q: %v", method, path, data, err)
		}
	}
	return resp.StatusCode
}

type apiErr struct {
	Error struct {
		Code    string                   `json:"code"`
		Message string                   `json:"message"`
		Hint    string                   `json:"hint"`
		Report  *domain.ValidationReport `json:"report"`
	} `json:"error"`
}

func TestSecurityMiddleware(t *testing.T) {
	static := fstest.MapFS{"index.html": {Data: []byte("<html>dashboard</html>")}, "assets/app.js": {Data: []byte("js")}}
	e := newEnv(t, domain.ModeLocal, static)
	get := func(path string, mod func(*http.Request)) (*http.Response, string) {
		req, _ := http.NewRequest(http.MethodGet, e.srv.URL+path, nil)
		if mod != nil {
			mod(req)
		}
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, string(b)
	}
	// Health is open.
	if resp, body := get("/health", nil); resp.StatusCode != 200 || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("health: %d %s", resp.StatusCode, body)
	}
	// API needs the token.
	resp, body := get("/api/info", nil)
	if resp.StatusCode != 401 || !strings.Contains(body, "UNAUTHENTICATED") {
		t.Fatalf("no token: %d %s", resp.StatusCode, body)
	}
	if resp, _ := get("/api/info", func(r *http.Request) { r.Header.Set("Authorization", "Bearer wrong") }); resp.StatusCode != 401 {
		t.Fatalf("wrong bearer: %d", resp.StatusCode)
	}
	if resp, _ := get("/api/info", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+testToken) }); resp.StatusCode != 200 {
		t.Fatalf("bearer: %d", resp.StatusCode)
	}
	// Auth v2: no login link, no cookies. /?token= just serves the SPA.
	resp, body = get("/?token="+testToken, nil)
	if resp.StatusCode != 200 || body != "<html>dashboard</html>" || len(resp.Cookies()) != 0 || resp.Header.Get("Set-Cookie") != "" {
		t.Fatalf("legacy login link: %d %v", resp.StatusCode, resp.Header)
	}
	if resp, _ := get("/api/info", func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "devtakeoff_session", Value: testToken})
	}); resp.StatusCode != 401 {
		t.Fatalf("cookie must not authenticate: %d", resp.StatusCode)
	}
	if resp, _ := get("/api/info?token="+testToken, nil); resp.StatusCode != 401 {
		t.Fatalf("query token must not authenticate: %d", resp.StatusCode)
	}
	// CSRF header required on mutations.
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/projects", strings.NewReader(`{"path":"/tmp"}`))
	req.Header.Set("Authorization", "Bearer "+testToken)
	r2, _ := http.DefaultClient.Do(req)
	b2, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if r2.StatusCode != 403 || !strings.Contains(string(b2), "CSRF_HEADER_MISSING") {
		t.Fatalf("csrf: %d %s", r2.StatusCode, b2)
	}
	// Host allow-list (DNS rebinding), including the lab host.
	if resp, body := get("/api/info", func(r *http.Request) {
		r.Host = "evil.example.com"
		r.Header.Set("Authorization", "Bearer "+testToken)
	}); resp.StatusCode != 403 || !strings.Contains(body, "HOST_NOT_ALLOWED") {
		t.Fatalf("host: %d %s", resp.StatusCode, body)
	}
	if resp, _ := get("/api/info", func(r *http.Request) {
		r.Host = "devtakeoff.coditas.net"
		r.Header.Set("Authorization", "Bearer "+testToken)
	}); resp.StatusCode != 200 {
		t.Fatalf("lab host: %d", resp.StatusCode)
	}
	if resp, _ := get("/health", func(r *http.Request) { r.Host = "10.0.0.5:7777" }); resp.StatusCode != 200 {
		t.Fatalf("health must ignore host: %d", resp.StatusCode)
	}
	// SPA: index, assets, fallback; unknown API path is JSON 404.
	if _, body := get("/", nil); body != "<html>dashboard</html>" {
		t.Fatalf("index: %q", body)
	}
	if _, body := get("/environment", nil); body != "<html>dashboard</html>" {
		t.Fatalf("fallback: %q", body)
	}
	if _, body := get("/assets/app.js", nil); body != "js" {
		t.Fatalf("asset: %q", body)
	}
	if resp, body := get("/api/nope", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+testToken) }); resp.StatusCode != 404 || !strings.Contains(body, "NOT_FOUND") {
		t.Fatalf("api 404: %d %s", resp.StatusCode, body)
	}
}

func TestFrontendNotBuiltPage(t *testing.T) {
	e := newEnv(t, domain.ModeLocal, fstest.MapFS{".gitkeep": {}})
	resp, err := http.Get(e.srv.URL + "/anything")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Frontend not built") {
		t.Fatalf("%s", b)
	}
}

func findService(t *testing.T, svcs []domain.Service, name string) domain.Service {
	t.Helper()
	for _, s := range svcs {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("service %s not found", name)
	return domain.Service{}
}

func resolvedByName(vars []domain.ResolvedVariable) map[string]domain.ResolvedVariable {
	m := map[string]domain.ResolvedVariable{}
	for _, v := range vars {
		m[v.Name] = v
	}
	return m
}

func TestSampleShopEndToEnd(t *testing.T) {
	e := newEnv(t, domain.ModeLocal, nil)
	var p domain.Project
	if code := e.do("POST", "/api/projects", map[string]string{"path": e.shop}, &p); code != 201 {
		t.Fatalf("import: %d", code)
	}
	if code := e.do("POST", "/api/projects", map[string]string{"path": e.shop}, nil); code != 409 {
		t.Fatalf("duplicate import: %d", code)
	}
	base := fmt.Sprintf("/api/projects/%d", p.ID)

	// Variables.
	var vars []domain.DiscoveredVariable
	e.do("GET", base+"/variables", nil, &vars)
	names := map[string]domain.DiscoveredVariable{}
	for _, v := range vars {
		names[v.Name] = v
	}
	for _, n := range []string{"GATEWAY_PORT", "ORDERS_URL", "DATABASE_URL", "REDIS_URL", "SMTP_PASSWORD", "KAFKA_BROKERS"} {
		if _, ok := names[n]; !ok {
			t.Errorf("variable %s not discovered", n)
		}
	}
	if !names["SMTP_PASSWORD"].Secret || names["SMTP_PASSWORD"].ExampleValue != nil {
		t.Errorf("SMTP_PASSWORD = %+v", names["SMTP_PASSWORD"])
	}
	// docker-compose environment: of infra images (postgres, bitnami/kafka) is
	// container config, not project variables.
	for n := range names {
		if strings.HasPrefix(n, "KAFKA_CFG_") || n == "POSTGRES_USER" || n == "POSTGRES_DB" {
			t.Errorf("infra container variable %s discovered", n)
		}
	}
	// POSTGRES_PASSWORD remains only as the ${POSTGRES_PASSWORD:-shop} reference.
	if v, ok := names["POSTGRES_PASSWORD"]; ok {
		for _, m := range v.Methods {
			if m != domain.MethodYAML {
				t.Errorf("POSTGRES_PASSWORD method %s", m)
			}
		}
		for _, u := range v.Usages {
			if !strings.Contains(u.Snippet, "${POSTGRES_PASSWORD") {
				t.Errorf("POSTGRES_PASSWORD discovered from %q", u.Snippet)
			}
		}
	}

	// Services.
	var svcs []domain.Service
	e.do("GET", base+"/services", nil, &svcs)
	if len(svcs) != 3 {
		t.Fatalf("services = %+v", svcs)
	}
	orders := findService(t, svcs, "orders")
	if orders.Port == nil || *orders.Port != 8081 || orders.CommandApproved || orders.WorkDir != "services/orders" {
		t.Fatalf("orders = %+v", orders)
	}

	// Environments: Dev/UAT/QA with auto-linked files.
	var profiles []domain.Profile
	e.do("GET", base+"/profiles", nil, &profiles)
	if len(profiles) != 3 {
		t.Fatalf("profiles = %+v", profiles)
	}
	byKey := map[string]domain.Profile{}
	for _, pr := range profiles {
		byKey[pr.EnvKey] = pr
		if !pr.Builtin {
			t.Errorf("%s not builtin", pr.EnvKey)
		}
	}
	dev, uat, qa := byKey["dev"], byKey["uat"], byKey["qa"]
	if p.ActiveProfileID == nil || *p.ActiveProfileID != dev.ID {
		t.Fatalf("dev must be active: %+v", p)
	}
	for key, want := range map[string]string{"dev": ".env.dev", "uat": ".env.uat", "qa": ".env.qa"} {
		if lf := byKey[key].LinkedFiles; len(lf) != 1 || lf[0] != want {
			t.Errorf("%s linked = %v", key, lf)
		}
	}
	var sugg []domain.ProfileSuggestion
	e.do("GET", base+"/profiles/suggestions", nil, &sugg)
	if len(sugg) != 3 {
		t.Fatalf("suggestions = %+v", sugg)
	}
	var cands []domain.LinkCandidate
	e.do("GET", fmt.Sprintf("%s/profiles/%d/linked-files/candidates", base, uat.ID), nil, &cands)
	linked := 0
	for _, c := range cands {
		if c.Linked {
			linked++
			if c.File != ".env.uat" || !c.Exists {
				t.Errorf("candidate = %+v", c)
			}
		}
	}
	if linked != 1 || len(cands) < 4 {
		t.Fatalf("candidates = %+v", cands)
	}
	if code := e.do("DELETE", fmt.Sprintf("%s/profiles/%d", base, dev.ID), nil, nil); code != 409 {
		t.Fatalf("builtin delete: %d", code)
	}

	// Resolved values come from the linked file.
	uatResolved := fmt.Sprintf("%s/profiles/%d/resolved", base, uat.ID)
	var rv []domain.ResolvedVariable
	e.do("GET", uatResolved, nil, &rv)
	r := resolvedByName(rv)
	if v := r["ORDERS_PORT"]; v.Source != domain.SourceFile || v.File != ".env.uat" || v.Value == nil || *v.Value != "9081" {
		t.Fatalf("UAT ORDERS_PORT = %+v", v)
	}
	if v := r["KAFKA_BROKERS"]; v.Source != domain.SourceFile || len(v.Shadowed) != 1 || v.Shadowed[0].Source != domain.SourceShell {
		t.Fatalf("KAFKA_BROKERS = %+v", v)
	}
	if v := r["SMTP_PASSWORD"]; v.Source != domain.SourceNone || !v.Secret || v.Value != nil {
		t.Fatalf("SMTP_PASSWORD = %+v", v)
	}
	if _, ok := r["HOME"]; ok {
		t.Fatal("unrelated shell variables must not be listed")
	}

	// A local override wins; deleting it falls back to the file.
	varURL := fmt.Sprintf("%s/profiles/%d/variables/ORDERS_PORT", base, uat.ID)
	if code := e.do("PUT", varURL, map[string]string{"value": "9999"}, nil); code != 200 {
		t.Fatalf("local override: %d", code)
	}
	e.do("GET", uatResolved, nil, &rv)
	if v := resolvedByName(rv)["ORDERS_PORT"]; v.Source != domain.SourceLocal || *v.Value != "9999" || !v.HasLocalOverride || len(v.Shadowed) != 1 {
		t.Fatalf("override = %+v", v)
	}
	if code := e.do("DELETE", varURL, nil, nil); code != 204 {
		t.Fatalf("delete override: %d", code)
	}
	e.do("GET", uatResolved, nil, &rv)
	if v := resolvedByName(rv)["ORDERS_PORT"]; v.Source != domain.SourceFile || *v.Value != "9081" {
		t.Fatalf("fallback = %+v", v)
	}

	// Editing the file on disk changes the resolved value without any import,
	// and the value never reaches the database.
	const fileValue = "postgres://shop@uat-db-moved.internal:5432/shop_uat_xyz987"
	envUAT := filepath.Join(e.shop, ".env.uat")
	data, _ := os.ReadFile(envUAT)
	newData := strings.Replace(string(data), "postgres://shop@uat-db.internal:5432/shop_uat?sslmode=require", fileValue, 1)
	if err := os.WriteFile(envUAT, []byte(newData), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(envUAT, future, future)
	e.do("GET", uatResolved, nil, &rv)
	if v := resolvedByName(rv)["DATABASE_URL"]; v.Value == nil || *v.Value != fileValue {
		t.Fatalf("file change not picked up: %+v", v)
	}

	// Secrets: local values are sealed; matrix/diff never include them.
	const secret = "smtp-s3cr3t-value-123"
	if code := e.do("PUT", fmt.Sprintf("%s/profiles/%d/variables/SMTP_PASSWORD", base, dev.ID), map[string]string{"value": secret}, nil); code != 200 {
		t.Fatalf("put secret: %d", code)
	}
	var pvars []domain.ProfileVariable
	e.do("GET", fmt.Sprintf("%s/profiles/%d/variables", base, dev.ID), nil, &pvars)
	if len(pvars) != 1 || pvars[0].Value != nil || pvars[0].Masked == nil || !pvars[0].Secret {
		t.Fatalf("masked list = %+v", pvars)
	}
	var reveal map[string]string
	e.do("GET", fmt.Sprintf("%s/profiles/%d/variables/SMTP_PASSWORD/reveal", base, dev.ID), nil, &reveal)
	if reveal["value"] != secret {
		t.Fatalf("reveal = %v", reveal)
	}
	e.do("GET", fmt.Sprintf("%s/profiles/%d/resolved/ORDERS_PORT/reveal", base, qa.ID), nil, &reveal)
	if reveal["value"] != "7081" {
		t.Fatalf("resolved reveal = %v", reveal)
	}

	// QA: port override on orders and its own approval.
	ovURL := fmt.Sprintf("%s/profiles/%d/services/%d/override", base, qa.ID, orders.ID)
	if code := e.do("GET", ovURL, nil, nil); code != 404 {
		t.Fatalf("missing override must be 404, got %d", code)
	}
	if code := e.do("PUT", ovURL, map[string]any{"port": 7085, "args": []string{"-env=qa"}}, nil); code != 200 {
		t.Fatalf("put override: %d", code)
	}
	var ec domain.EffectiveConfig
	e.do("GET", fmt.Sprintf("%s/profiles/%d/effective-config", base, qa.ID), nil, &ec)
	var eOrders domain.EffectiveService
	for _, s := range ec.Services {
		if s.Name == "orders" {
			eOrders = s
		}
	}
	if ec.EnvKey != "qa" || *eOrders.Port != 7085 || *eOrders.HealthURL != "http://127.0.0.1:7085/health" || len(eOrders.Overridden) != 2 {
		t.Fatalf("effective orders = %+v", eOrders)
	}
	// Approve orders in Dev only.
	if code := e.do("POST", fmt.Sprintf("%s/services/%d/approve", base, orders.ID), map[string]any{"approved": true, "profileId": dev.ID}, nil); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	startURL := fmt.Sprintf("%s/services/%d/start", base, orders.ID)
	var ae apiErr
	if code := e.do("POST", startURL, map[string]any{"confirm": true, "profileId": qa.ID}, &ae); code != 409 || ae.Error.Code != "COMMAND_NOT_APPROVED" {
		t.Fatalf("QA start without QA approval: %d %+v", code, ae)
	}
	var approved domain.Service
	e.do("POST", fmt.Sprintf("%s/services/%d/approve", base, orders.ID), map[string]any{"approved": true, "profileId": qa.ID}, &approved)
	if !approved.CommandApproved {
		t.Fatal("QA approval not reflected")
	}
	var devSvcs []domain.Service
	e.do("GET", fmt.Sprintf("%s/services?profileId=%d", base, uat.ID), nil, &devSvcs)
	if findService(t, devSvcs, "orders").CommandApproved != true {
		t.Fatal("UAT uses the same effective command as Dev, so it is approved")
	}
	// Changing the QA override's args invalidates only the QA approval.
	e.do("PUT", ovURL, map[string]any{"port": 7085, "args": []string{"-env=qa2"}}, nil)
	e.do("GET", fmt.Sprintf("%s/services?profileId=%d", base, qa.ID), nil, &devSvcs)
	if findService(t, devSvcs, "orders").CommandApproved {
		t.Fatal("QA approval should be invalidated by the args change")
	}
	e.do("GET", fmt.Sprintf("%s/services?profileId=%d", base, dev.ID), nil, &devSvcs)
	if !findService(t, devSvcs, "orders").CommandApproved {
		t.Fatal("Dev approval must survive")
	}
	// Confirmation is required.
	if code := e.do("POST", startURL, map[string]any{"profileId": dev.ID}, &ae); code != 400 || ae.Error.Code != "CONFIRMATION_REQUIRED" {
		t.Fatalf("no confirm: %d %+v", code, ae)
	}

	// Validation blocks a start; report under error.report; no value echoed.
	const badURL = "not-a-database-url-qwerty"
	e.do("PUT", fmt.Sprintf("%s/profiles/%d/variables/DATABASE_URL", base, dev.ID), map[string]string{"value": badURL}, nil)
	ae = apiErr{}
	code := e.do("POST", startURL, map[string]any{"confirm": true}, &ae)
	if code != 409 || ae.Error.Code != "VALIDATION_FAILED" || ae.Error.Report == nil || ae.Error.Report.CanLaunch {
		t.Fatalf("validation block: %d %+v", code, ae)
	}
	raw, _ := json.Marshal(ae)
	if strings.Contains(string(raw), badURL) {
		t.Fatal("validation response leaked the value")
	}
	var rep domain.ValidationReport
	e.do("GET", base+"/validation", nil, &rep)
	found := false
	for _, is := range rep.Issues {
		if is.Code == domain.CodeInvalidDBURL && is.Variable == "DATABASE_URL" {
			found = true
		}
		if strings.Contains(is.Message, badURL) || strings.Contains(is.Hint, badURL) {
			t.Fatalf("issue leaks value: %+v", is)
		}
	}
	if !found {
		t.Fatalf("INVALID_DB_URL missing: %+v", rep.Issues)
	}

	// Plan (comma-joined ids) in dependency order.
	var plan service.PlanResult
	e.do("GET", fmt.Sprintf("%s/services/plan?serviceIds=%d,%d", base, orders.ID, findService(t, svcs, "notifier").ID), nil, &plan)
	if len(plan.Order) != 2 {
		t.Fatalf("plan = %+v", plan)
	}

	// Matrix: never secret values; sources per environment.
	var m domain.VariableMatrix
	e.do("GET", base+"/variables/matrix", nil, &m)
	if len(m.Environments) != 3 {
		t.Fatalf("matrix envs = %+v", m.Environments)
	}
	for _, row := range m.Rows {
		if row.Name == "SMTP_PASSWORD" {
			if !row.Secret || row.Status["dev"] != domain.CellSet || row.Sources["dev"] != domain.SourceLocal {
				t.Fatalf("SMTP row = %+v", row)
			}
			for k, v := range row.Values {
				if v != nil {
					t.Fatalf("secret value in matrix for %s", k)
				}
			}
		}
		if row.Name == "ORDERS_PORT" && (row.Status["qa"] != domain.CellSet || row.Sources["qa"] != domain.SourceFile) {
			t.Fatalf("ORDERS_PORT row = %+v", row)
		}
		for k, v := range row.Values {
			if v != nil {
				t.Fatalf("matrix must not carry values (%s/%s)", row.Name, k)
			}
		}
	}
	mb, _ := json.Marshal(m)
	if strings.Contains(string(mb), secret) {
		t.Fatal("matrix leaked a secret")
	}
	var diff domain.ProfileDiff
	e.do("GET", fmt.Sprintf("%s/profiles/diff?left=%d&right=%d", base, dev.ID, qa.ID), nil, &diff)
	db, _ := json.Marshal(diff)
	if strings.Contains(string(db), secret) || len(diff.Config) == 0 {
		t.Fatalf("diff = %s", db)
	}

	// Approvals are bound to what was shown (expectedHash).
	var qaSvcs []domain.Service
	e.do("GET", fmt.Sprintf("%s/services?profileId=%d", base, qa.ID), nil, &qaSvcs)
	qaOrders := findService(t, qaSvcs, "orders")
	if qaOrders.CommandHash == "" {
		t.Fatal("commandHash missing")
	}
	ae = apiErr{}
	if code := e.do("POST", fmt.Sprintf("%s/services/%d/approve", base, orders.ID), map[string]any{"approved": true, "profileId": qa.ID, "expectedHash": "stale"}, &ae); code != 409 || ae.Error.Code != "APPROVAL_STALE" {
		t.Fatalf("stale approval: %d %+v", code, ae)
	}
	if code := e.do("POST", fmt.Sprintf("%s/services/%d/approve", base, orders.ID), map[string]any{"approved": true, "profileId": qa.ID, "expectedHash": qaOrders.CommandHash}, &approved); code != 200 || !approved.CommandApproved {
		t.Fatalf("approve with hash: %d", code)
	}
	// An execution-affecting variable added to a linked file revokes the approval
	// and is reported before launch.
	envQA := filepath.Join(e.shop, ".env.qa")
	qaData, _ := os.ReadFile(envQA)
	_ = os.WriteFile(envQA, append(qaData, []byte("LD_PRELOAD=/tmp/not-really.so\n")...), 0o644)
	future2 := time.Now().Add(4 * time.Second)
	_ = os.Chtimes(envQA, future2, future2)
	e.do("GET", fmt.Sprintf("%s/services?profileId=%d", base, qa.ID), nil, &qaSvcs)
	if findService(t, qaSvcs, "orders").CommandApproved {
		t.Fatal("LD_PRELOAD from a file must require re-approval")
	}
	e.do("GET", fmt.Sprintf("%s/services/plan?serviceIds=%d&profileId=%d", base, orders.ID, qa.ID), nil, &plan)
	if len(plan.ExecRisk) != 1 || plan.ExecRisk[0] != "LD_PRELOAD" {
		t.Fatalf("plan execRisk = %+v", plan.ExecRisk)
	}
	var sawRisk, sawPort bool
	for _, le := range plan.LaunchEnv["orders"] {
		if le.Name == "LD_PRELOAD" && le.ExecRisk && le.Source == domain.SourceFile && le.File == ".env.qa" {
			sawRisk = true
		}
		if le.Name == "ORDERS_PORT" && le.Value != nil && *le.Value == "7085" {
			sawPort = true
		}
	}
	if !sawRisk || !sawPort {
		t.Fatalf("launchEnv = %+v", plan.LaunchEnv["orders"])
	}
	e.do("GET", fmt.Sprintf("%s/services/plan?serviceIds=%d&profileId=%d", base, orders.ID, dev.ID), nil, &plan)
	for _, le := range plan.LaunchEnv["orders"] {
		if le.Name == "SMTP_PASSWORD" && le.Value != nil {
			t.Fatal("secret value in launchEnv")
		}
	}
	_ = os.WriteFile(envQA, qaData, 0o644)
	// start-all needs the explicit list the user confirmed.
	if code := e.do("POST", base+"/services/start-all", map[string]any{"confirm": true}, &ae); code != 400 {
		t.Fatalf("start-all without ids: %d", code)
	}
	// A secret-looking name can't be downgraded.
	f := false
	var smtp domain.DiscoveredVariable
	e.do("PATCH", base+"/variables/SMTP_PASSWORD", map[string]any{"secret": f}, &smtp)
	if !smtp.Secret {
		t.Fatal("secret downgraded")
	}

	// Custom environment: create with envKey, delete allowed.
	var staging domain.Profile
	if code := e.do("POST", base+"/profiles", map[string]any{"name": "Staging", "envKey": "staging", "copyFromId": uat.ID}, &staging); code != 201 || staging.EnvKey != "staging" {
		t.Fatalf("create env: %d %+v", code, staging)
	}
	var updated domain.Profile
	e.do("PUT", fmt.Sprintf("%s/profiles/%d/linked-files", base, staging.ID), map[string]any{"files": []string{".env", ".env.uat"}}, &updated)
	if len(updated.LinkedFiles) != 2 {
		t.Fatalf("linked-files = %+v", updated)
	}
	if code := e.do("PUT", fmt.Sprintf("%s/profiles/%d/linked-files", base, staging.ID), map[string]any{"files": []string{"../outside/.env"}}, nil); code != 400 {
		t.Fatalf("escape link: %d", code)
	}
	if code := e.do("DELETE", fmt.Sprintf("%s/profiles/%d", base, staging.ID), nil, nil); code != 204 {
		t.Fatalf("delete custom: %d", code)
	}

	// Copy-import is for pasted content only.
	var imp service.ImportResult
	e.do("POST", fmt.Sprintf("%s/profiles/%d/import", base, qa.ID), map[string]any{"content": "EXTRA_FLAG=1\nGATEWAY_PORT=7080\n"}, &imp)
	if imp.Imported != 2 {
		t.Fatalf("import = %+v", imp)
	}
	if code := e.do("POST", fmt.Sprintf("%s/profiles/%d/import", base, qa.ID), map[string]any{"filePath": ".env.qa"}, nil); code != 400 {
		t.Fatalf("file import should be refused: %d", code)
	}

	// Export: confirm required; refuses non-ignored targets inside git repos.
	if code := e.do("POST", fmt.Sprintf("%s/profiles/%d/export", base, dev.ID), map[string]any{"fileName": ".env.export"}, nil); code != 400 {
		t.Fatalf("export without confirm: %d", code)
	}
	if err := os.Mkdir(filepath.Join(e.shop, ".git"), 0o755); err == nil {
		ae = apiErr{}
		code := e.do("POST", fmt.Sprintf("%s/profiles/%d/export", base, dev.ID), map[string]any{"fileName": ".env.export", "confirm": true}, &ae)
		if code != 409 || ae.Error.Code != "EXPORT_NOT_IGNORED" {
			t.Fatalf("export tracked: %d %+v", code, ae)
		}
		_ = os.WriteFile(filepath.Join(e.shop, ".gitignore"), []byte(".env.export\n"), 0o644)
		var out map[string]string
		if code := e.do("POST", fmt.Sprintf("%s/profiles/%d/export", base, dev.ID), map[string]any{"fileName": ".env.export", "confirm": true}, &out); code != 200 {
			t.Fatalf("export ignored file: %d", code)
		}
		st, err := os.Stat(out["path"])
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("export file: %v %v", st, err)
		}
	}

	// The database never contains file values or plaintext local values.
	for _, f := range []string{e.dbPath, e.dbPath + "-wal"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, needle := range []string{fileValue, secret, badURL, "uat-db.internal", "9081"} {
			if bytes.Contains(b, []byte(needle)) {
				t.Fatalf("%s contains plaintext %q", filepath.Base(f), needle)
			}
		}
	}

	// Delete removes metadata only.
	if code := e.do("DELETE", base, nil, nil); code != 204 {
		t.Fatalf("delete project: %d", code)
	}
	if _, err := os.Stat(filepath.Join(e.shop, "go.mod")); err != nil {
		t.Fatal("project files must not be touched")
	}
}

func TestHostedMode(t *testing.T) {
	e := newEnv(t, domain.ModeHosted, nil)
	var info domain.AppInfo
	e.do("GET", "/api/info", nil, &info)
	if info.ExecutionEnabled || info.Mode != "hosted" {
		t.Fatalf("info = %+v", info)
	}
	var ae apiErr
	// The demo is read-only: projects come from seeds only.
	if code := e.do("POST", "/api/projects", map[string]string{"path": e.shop}, &ae); code != 403 || ae.Error.Code != "READ_ONLY_DEMO" {
		t.Fatalf("hosted import: %d %+v", code, ae)
	}
	e.svc.Seed(context.Background(), []string{e.shop})
	e.svc.Seed(context.Background(), []string{e.shop}) // re-seeding starts fresh
	var projects []domain.Project
	e.do("GET", "/api/projects", nil, &projects)
	if len(projects) != 1 {
		t.Fatalf("seeded projects = %d", len(projects))
	}
	p := projects[0]
	base := fmt.Sprintf("/api/projects/%d", p.ID)
	var svcs []domain.Service
	e.do("GET", base+"/services", nil, &svcs)
	orders := findService(t, svcs, "orders")
	if code := e.do("POST", fmt.Sprintf("%s/services/%d/start", base, orders.ID), map[string]any{"confirm": true}, &ae); code != 403 || ae.Error.Code != "EXECUTION_DISABLED" {
		t.Fatalf("hosted start: %d %+v", code, ae)
	}
	if code := e.do("POST", base+"/services/start-all", map[string]any{"confirm": true}, &ae); code != 403 {
		t.Fatalf("hosted start-all: %d", code)
	}
	var profiles []domain.Profile
	e.do("GET", base+"/profiles", nil, &profiles)
	dev := profiles[0]
	if code := e.do("PUT", fmt.Sprintf("%s/profiles/%d/variables/SMTP_PASSWORD", base, dev.ID), map[string]string{"value": "x"}, &ae); code != 403 || ae.Error.Code != "SECRETS_DISABLED" {
		t.Fatalf("hosted secret write: %d %+v", code, ae)
	}
	if code := e.do("PUT", fmt.Sprintf("%s/profiles/%d/variables/PLAIN_FLAG", base, dev.ID), map[string]any{"value": "x", "secret": true}, nil); code != 403 {
		t.Fatalf("hosted secret-flag write: %d", code)
	}
	if code := e.do("PUT", fmt.Sprintf("%s/profiles/%d/variables/PLAIN_FLAG", base, dev.ID), map[string]string{"value": "x"}, nil); code != 200 {
		t.Fatalf("hosted plain write: %d", code)
	}
	if code := e.do("PATCH", base+"/variables/SMTP_PASSWORD", map[string]any{"secret": false}, nil); code != 403 {
		t.Fatalf("hosted secret downgrade: %d", code)
	}
	if code := e.do("PUT", fmt.Sprintf("%s/profiles/%d/variables/PLAIN_FLAG", base, dev.ID), map[string]any{"value": "y", "secret": false}, nil); code != 403 {
		t.Fatalf("hosted secret:false write: %d", code)
	}
	if code := e.do("GET", fmt.Sprintf("%s/profiles/%d/variables/PLAIN_FLAG/reveal", base, dev.ID), nil, nil); code != 403 {
		t.Fatalf("hosted reveal: %d", code)
	}
	if code := e.do("GET", fmt.Sprintf("%s/profiles/%d/resolved/ORDERS_PORT/reveal", base, dev.ID), nil, nil); code != 403 {
		t.Fatalf("hosted resolved reveal: %d", code)
	}
	var imp service.ImportResult
	e.do("POST", fmt.Sprintf("%s/profiles/%d/import", base, dev.ID), map[string]any{"content": "API_TOKEN=abc\nLOG_LEVEL=debug\n"}, &imp)
	if imp.Imported != 1 || imp.Skipped != 1 || len(imp.SkippedSecrets) != 1 || imp.SkippedSecrets[0] != "API_TOKEN" {
		t.Fatalf("hosted import = %+v", imp)
	}
	if code := e.do("POST", fmt.Sprintf("%s/profiles/%d/export", base, dev.ID), map[string]any{"fileName": ".env.x", "confirm": true}, nil); code != 403 {
		t.Fatalf("hosted export: %d", code)
	}
	// The server's own environment is never used in hosted mode.
	var rv []domain.ResolvedVariable
	e.do("GET", fmt.Sprintf("%s/profiles/%d/resolved?q=KAFKA_BROKERS", base, dev.ID), nil, &rv)
	if len(rv) != 1 || rv[0].Source != domain.SourceFile || len(rv[0].Shadowed) != 0 {
		t.Fatalf("hosted shell layer leaked: %+v", rv)
	}
	// Analysis, validation and plan still work.
	var rep domain.ValidationReport
	if code := e.do("GET", base+"/validation", nil, &rep); code != 200 {
		t.Fatalf("validation: %d", code)
	}
	// No port/network probes in the demo: an info issue explains why.
	localOnly := false
	for _, is := range rep.Issues {
		if is.Code == "CHECKS_LOCAL_ONLY" {
			localOnly = true
		}
		if is.Code == domain.CodeDepUnreachable || is.Code == "PORT_IN_USE" {
			t.Fatalf("hosted validation probed: %+v", is)
		}
	}
	if !localOnly {
		t.Fatal("missing CHECKS_LOCAL_ONLY info issue")
	}
	if code := e.do("GET", base+"/services/plan?serviceIds="+fmt.Sprint(orders.ID), nil, nil); code != 200 {
		t.Fatalf("plan: %d", code)
	}
	// Analyze is rate limited per project (one run per 30s).
	if code := e.do("POST", base+"/analyze", nil, &ae); code != 200 {
		t.Fatalf("first analyze: %d %+v", code, ae)
	}
	if code := e.do("POST", base+"/analyze", nil, &ae); code != 429 {
		t.Fatalf("second analyze: %d", code)
	}
	var deps []domain.Dependency
	e.do("GET", base+"/dependencies", nil, &deps)
	if len(deps) == 0 {
		t.Fatal("no dependencies")
	}
	depBase := fmt.Sprintf("%s/dependencies/%d", base, deps[0].ID)
	svcBase := fmt.Sprintf("%s/services/%d", base, orders.ID)
	envBase := fmt.Sprintf("%s/profiles/%d", base, dev.ID)
	if code := e.do("POST", depBase+"/check", nil, &ae); code != 403 || ae.Error.Code != "EXECUTION_DISABLED" {
		t.Fatalf("hosted dependency check: %d %+v", code, ae)
	}
	readOnly := []struct {
		method, path string
		body         any
	}{
		{"DELETE", base, nil},
		{"PUT", base + "/settings", map[string]any{"startOrder": "parallel"}},
		{"POST", base + "/services", map[string]any{"name": "x", "command": "echo"}},
		{"PUT", svcBase, map[string]any{"command": "echo hi"}},
		{"DELETE", svcBase, nil},
		{"POST", svcBase + "/approve", map[string]any{"approved": true}},
		{"POST", base + "/dependencies", map[string]any{"name": "x", "kind": "redis", "host": "10.0.0.1", "port": 6379}},
		{"PUT", depBase, map[string]any{"host": "169.254.169.254", "port": 80}},
		{"DELETE", depBase, nil},
		{"POST", depBase + "/approve", map[string]any{"approved": true}},
		{"PUT", fmt.Sprintf("%s/services/%d/override", envBase, orders.ID), map[string]any{"port": 9999}},
		{"DELETE", fmt.Sprintf("%s/services/%d/override", envBase, orders.ID), nil},
		{"PUT", envBase + "/linked-files", map[string]any{"files": []string{".env"}}},
		{"POST", base + "/profiles", map[string]any{"name": "Mine", "envKey": "mine"}},
		{"DELETE", envBase, nil},
	}
	for _, c := range readOnly {
		ae = apiErr{}
		if code := e.do(c.method, c.path, c.body, &ae); code != 403 || ae.Error.Code != "READ_ONLY_DEMO" {
			t.Fatalf("%s %s: %d %+v", c.method, c.path, code, ae)
		}
	}
	// Local values are capped in size.
	big := strings.Repeat("x", service.HostedMaxValueBytes+1)
	if code := e.do("PUT", envBase+"/variables/PLAIN_BIG", map[string]string{"value": big}, nil); code != 400 {
		t.Fatalf("hosted big value: %d", code)
	}
}

// Service and override env values are sealed at rest, secret-looking keys are
// masked in responses, and a round-tripped mask keeps the stored value.
func TestServiceEnvSealedAndMasked(t *testing.T) {
	e := newEnv(t, domain.ModeLocal, nil)
	var p domain.Project
	if code := e.do("POST", "/api/projects", map[string]string{"path": e.shop}, &p); code != 201 {
		t.Fatalf("import: %d", code)
	}
	base := fmt.Sprintf("/api/projects/%d", p.ID)
	const tok, ovTok = "svc-env-token-7f3a91", "override-token-c02d55"
	var sv domain.Service
	if code := e.do("POST", base+"/services", map[string]any{"name": "worker", "command": "echo hi",
		"env": map[string]string{"API_TOKEN": tok, "LOG_LEVEL": "debug"}}, &sv); code != 201 {
		t.Fatalf("create: %d", code)
	}
	if sv.Env["API_TOKEN"] != domain.MaskedValue || sv.Env["LOG_LEVEL"] != "debug" || len(sv.EnvMasked) != 1 {
		t.Fatalf("create response not masked: %+v %v", sv.Env, sv.EnvMasked)
	}
	// Round-trip the masked response with one change.
	sv.Env["LOG_LEVEL"] = "info"
	if code := e.do("PUT", fmt.Sprintf("%s/services/%d", base, sv.ID), map[string]any{"env": sv.Env}, &sv); code != 200 {
		t.Fatalf("update: %d", code)
	}
	var profiles []domain.Profile
	e.do("GET", base+"/profiles", nil, &profiles)
	dev := profiles[0]
	ovPath := fmt.Sprintf("%s/profiles/%d/services/%d/override", base, dev.ID, sv.ID)
	var ov domain.ServiceOverride
	if code := e.do("PUT", ovPath, map[string]any{"env": map[string]string{"DB_PASSWORD": ovTok}}, &ov); code != 200 {
		t.Fatalf("override: %d", code)
	}
	if ov.Env["DB_PASSWORD"] != domain.MaskedValue || len(ov.EnvMasked) != 1 {
		t.Fatalf("override not masked: %+v", ov)
	}
	if code := e.do("PUT", ovPath, map[string]any{"env": ov.Env}, &ov); code != 200 {
		t.Fatalf("override round-trip: %d", code)
	}
	var ec domain.EffectiveConfig
	e.do("GET", fmt.Sprintf("%s/profiles/%d/effective-config", base, dev.ID), nil, &ec)
	for _, es := range ec.Services {
		if es.Name == "worker" && (es.Env["API_TOKEN"] != domain.MaskedValue || es.Env["DB_PASSWORD"] != domain.MaskedValue) {
			t.Fatalf("effective config not masked: %+v", es.Env)
		}
	}
	// Stored values survived the round-trips (checked unmasked via the service layer).
	raw, err := e.svc.RawServiceEnvForTest(context.Background(), sv.ID, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if raw["API_TOKEN"] != tok || raw["LOG_LEVEL"] != "info" || raw["DB_PASSWORD"] != ovTok {
		t.Fatalf("stored env lost values: keys=%d", len(raw))
	}
	for _, f := range []string{e.dbPath, e.dbPath + "-wal"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, needle := range []string{tok, ovTok} {
			if bytes.Contains(b, []byte(needle)) {
				t.Fatalf("%s contains plaintext service env", filepath.Base(f))
			}
		}
	}
}

// sseOpen opens an SSE URL and returns the status and the first chunk.
func sseOpen(t *testing.T, url string, hdr map[string]string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if len(resp.Header.Values("Set-Cookie")) > 0 {
		t.Fatal("Set-Cookie on SSE")
	}
	buf := make([]byte, 64)
	n, _ := resp.Body.Read(buf)
	return resp.StatusCode, string(buf[:n])
}

func TestSSETickets(t *testing.T) {
	e := newEnv(t, domain.ModeLocal, nil)
	var p domain.Project
	if code := e.do("POST", "/api/projects", map[string]string{"path": e.shop}, &p); code != 201 {
		t.Fatalf("import: %d", code)
	}
	events := fmt.Sprintf("%s/api/projects/%d/events", e.srv.URL, p.ID)
	logs := fmt.Sprintf("%s/api/projects/%d/logs/stream", e.srv.URL, p.ID)
	ticket := func() string {
		var out struct {
			Ticket       string `json:"ticket"`
			ExpiresInSec int    `json:"expiresInSec"`
		}
		if code := e.do("POST", "/api/sse-ticket", nil, &out); code != 200 || len(out.Ticket) < 40 || out.ExpiresInSec != 30 {
			t.Fatalf("ticket: %d %+v", code, out)
		}
		return out.Ticket
	}
	// Ticket endpoint needs the bearer token.
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/sse-ticket", nil)
	req.Header.Set(CSRFHeader, "1")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 401 {
		t.Fatalf("anonymous ticket: %v %v", resp, err)
	}
	// No credentials: 401. Bearer still works on SSE.
	if code, _ := sseOpen(t, events, nil); code != 401 {
		t.Fatalf("sse without ticket: %d", code)
	}
	if code, body := sseOpen(t, events, map[string]string{"Authorization": "Bearer " + testToken}); code != 200 || !strings.Contains(body, "connected") {
		t.Fatalf("sse with bearer: %d %q", code, body)
	}
	t1 := ticket()
	if code, body := sseOpen(t, events+"?ticket="+t1, nil); code != 200 || !strings.Contains(body, "connected") {
		t.Fatalf("sse with ticket: %d %q", code, body)
	}
	if code, _ := sseOpen(t, events+"?ticket="+t1, nil); code != 401 {
		t.Fatalf("ticket reuse: %d", code)
	}
	t2 := ticket()
	if code, _ := sseOpen(t, logs+"?ticket="+t2, nil); code != 200 {
		t.Fatalf("logs stream with ticket: %d", code)
	}
	// Tickets are not accepted on non-SSE routes.
	t3 := ticket()
	for _, path := range []string{"/api/projects", fmt.Sprintf("/api/projects/%d", p.ID), "/api/info"} {
		resp, err := http.Get(e.srv.URL + path + "?ticket=" + t3)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Fatalf("ticket on %s: %d", path, resp.StatusCode)
		}
	}
	// The request log never contains query strings (tickets).
	out := e.logs.String()
	if !strings.Contains(out, "/events") {
		t.Fatalf("expected request log lines, got %q", out)
	}
	for _, needle := range []string{t1, t2, t3, "ticket=", "token=", testToken} {
		if strings.Contains(out, needle) {
			t.Fatalf("log contains %q", needle)
		}
	}
}

func TestTicketStoreExpiry(t *testing.T) {
	ts := newTicketStore(30*time.Second, 2)
	now := time.Unix(1000, 0)
	ts.now = func() time.Time { return now }
	a, _ := ts.issue()
	now = now.Add(31 * time.Second)
	if ts.consume(a) {
		t.Fatal("expired ticket accepted")
	}
	b, _ := ts.issue()
	c, _ := ts.issue()
	d, _ := ts.issue() // over capacity: older entries are dropped, newest kept
	if !ts.consume(d) || ts.consume(d) {
		t.Fatal("newest ticket must work exactly once")
	}
	_, _ = b, c
	if ts.consume("") || ts.consume("nope") {
		t.Fatal("unknown ticket accepted")
	}
}

func TestIsSSERoute(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/projects/1/events": true, "/api/projects/12/logs/stream": true,
		"/api/projects/1/logs": false, "/api/projects/1/events/x": false, "/api/projects//events": false,
		"/api/projects/1/services": false, "/api/info": false,
	} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if isSSERoute(r) != want {
			t.Errorf("isSSERoute(%s) != %v", path, want)
		}
	}
	if isSSERoute(httptest.NewRequest(http.MethodPost, "/api/projects/1/events", nil)) {
		t.Error("POST must not be an SSE route")
	}
}

func TestHostedSSEAndDownloadLimit(t *testing.T) {
	e := newEnv(t, domain.ModeHosted, nil)
	e.svc.Seed(context.Background(), []string{e.shop})
	var projects []domain.Project
	e.do("GET", "/api/projects", nil, &projects)
	if len(projects) != 1 {
		t.Fatalf("projects: %d", len(projects))
	}
	// Hosted: no ticket needed, and the ticket endpoint still answers.
	if code, _ := sseOpen(t, fmt.Sprintf("%s/api/projects/%d/events", e.srv.URL, projects[0].ID), nil); code != 200 {
		t.Fatalf("hosted sse: %d", code)
	}
	if code := e.do("POST", "/api/sse-ticket", nil, nil); code != 200 {
		t.Fatalf("hosted ticket: %d", code)
	}
	dl := func(ip string) int {
		req, _ := http.NewRequest(http.MethodGet, e.srv.URL+"/download/devtakeoff_linux_amd64", nil)
		req.Header.Set("X-Forwarded-For", ip)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for i := 0; i < HostedDownloadsPerWindow; i++ {
		if code := dl("203.0.113.9"); code == 429 {
			t.Fatalf("download %d limited too early", i)
		}
	}
	if code := dl("203.0.113.9"); code != 429 {
		t.Fatalf("download over limit: %d", code)
	}
	if code := dl("198.51.100.4"); code == 429 {
		t.Fatal("other IP limited")
	}
}

func TestRateLimiterWindow(t *testing.T) {
	l := newRateLimiter(2, time.Minute)
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	if !l.allow("a") || !l.allow("a") || l.allow("a") {
		t.Fatal("limit not enforced")
	}
	now = now.Add(61 * time.Second)
	if !l.allow("a") {
		t.Fatal("window did not slide")
	}
}

// URL passwords are masked wherever values are shown; reveal returns them.
func TestURLPasswordMasking(t *testing.T) {
	e := newEnv(t, domain.ModeLocal, nil)
	var p domain.Project
	if code := e.do("POST", "/api/projects", map[string]string{"path": e.shop}, &p); code != 201 {
		t.Fatalf("import: %d", code)
	}
	base := fmt.Sprintf("/api/projects/%d", p.ID)
	var profiles []domain.Profile
	e.do("GET", base+"/profiles", nil, &profiles)
	dev := profiles[0]
	envBase := fmt.Sprintf("%s/profiles/%d", base, dev.ID)
	const full = "postgres://shop:pw-9d2c71@localhost:5432/shop?sslmode=disable"
	const masked = "postgres://shop:" + domain.URLPasswordMask + "@localhost:5432/shop?sslmode=disable"

	var pv domain.ProfileVariable
	if code := e.do("PUT", envBase+"/variables/DATABASE_URL", map[string]any{"value": full, "secret": false}, &pv); code != 200 {
		t.Fatalf("put: %d", code)
	}
	if pv.Secret || pv.Value == nil || *pv.Value != masked {
		t.Fatalf("put response = %+v", pv)
	}
	var rv []domain.ResolvedVariable
	e.do("GET", envBase+"/resolved?q=DATABASE_URL", nil, &rv)
	if len(rv) != 1 || rv[0].Value == nil || *rv[0].Value != masked {
		t.Fatalf("resolved = %+v", rv)
	}
	var plan service.PlanResult
	var svcs []domain.Service
	e.do("GET", base+"/services", nil, &svcs)
	ids := make([]string, 0, len(svcs))
	for _, s := range svcs {
		ids = append(ids, fmt.Sprint(s.ID))
	}
	if code := e.do("GET", base+"/services/plan?profileId="+fmt.Sprint(dev.ID)+"&serviceIds="+strings.Join(ids, ","), nil, &plan); code != 200 {
		t.Fatalf("plan: %d", code)
	}
	seen := false
	for _, entries := range plan.LaunchEnv {
		for _, en := range entries {
			if en.Name == "DATABASE_URL" {
				seen = true
				if en.Value == nil || *en.Value != masked {
					t.Fatalf("launchEnv DATABASE_URL = %+v", en)
				}
			}
		}
	}
	if !seen {
		t.Fatal("DATABASE_URL not in any launchEnv")
	}
	// Effective (service) env masks URL passwords too.
	sv := svcs[0]
	if code := e.do("PUT", fmt.Sprintf("%s/services/%d", base, sv.ID), map[string]any{"env": map[string]string{"CACHE_URL": "redis://:cachepw-1@localhost:6379/0"}}, &sv); code != 200 {
		t.Fatalf("update: %d", code)
	}
	if sv.Env["CACHE_URL"] != "redis://:"+domain.URLPasswordMask+"@localhost:6379/0" {
		t.Fatalf("service env = %v", sv.Env)
	}
	var ec domain.EffectiveConfig
	e.do("GET", envBase+"/effective-config", nil, &ec)
	for _, es := range ec.Services {
		if es.ID == sv.ID && strings.Contains(es.Env["CACHE_URL"], "cachepw-1") {
			t.Fatal("effective env shows URL password")
		}
	}
	// Round-tripping masked values keeps the real passwords.
	e.do("PUT", fmt.Sprintf("%s/services/%d", base, sv.ID), map[string]any{"env": sv.Env}, &sv)
	e.do("PUT", envBase+"/variables/DATABASE_URL", map[string]any{"value": masked}, &pv)
	var rev map[string]string
	if code := e.do("GET", envBase+"/resolved/DATABASE_URL/reveal", nil, &rev); code != 200 || rev["value"] != full {
		t.Fatalf("reveal: %d %v", code, rev)
	}
	raw, err := e.svc.RawServiceEnvForTest(context.Background(), sv.ID, dev.ID)
	if err != nil || raw["CACHE_URL"] != "redis://:cachepw-1@localhost:6379/0" {
		t.Fatalf("service env lost its password: %v", err)
	}
	// Environment list counts.
	e.do("GET", base+"/profiles", nil, &profiles)
	if d := profiles[0]; d.LocalCount != 1 || d.VariableCount != 1 || d.LinkedCount != len(d.LinkedFiles) || d.LinkedCount == 0 {
		t.Fatalf("counts: local=%d linked=%d files=%v", d.LocalCount, d.LinkedCount, d.LinkedFiles)
	}
}

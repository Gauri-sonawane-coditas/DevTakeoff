package golang

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func writeTree(t *testing.T, files map[string]string) (string, []string) {
	t.Helper()
	root := t.TempDir()
	var list []string
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		list = append(list, name)
	}
	sort.Strings(list)
	return root, list
}

func analyze(t *testing.T, files map[string]string) *domain.Analysis {
	t.Helper()
	root, list := writeTree(t, files)
	res, err := New().Analyze(context.Background(), root, list)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func refsByName(a *domain.Analysis) map[string][]domain.VarRef {
	out := map[string][]domain.VarRef{}
	for _, r := range a.Refs {
		out[r.Name] = append(out[r.Name], r)
	}
	return out
}

const goMod = "module example.com/app\n\ngo 1.22\n\nrequire (\n\tgithub.com/gin-gonic/gin v1.9.0\n\tgithub.com/joho/godotenv v1.5.1 // indirect\n)\n"

func TestEnvDiscovery(t *testing.T) {
	a := analyze(t, map[string]string{
		"go.mod": goMod,
		"cmd/api/main.go": `package main

import (
	"fmt"
	o "os"
	"syscall"

	"example.com/app/internal/config"
)

const keyPort = "API_PORT"
const prefix = "APP_"
const keyName = prefix + "NAME"

func main() {
	port := o.Getenv(keyPort)
	if port == "" {
		port = "8080"
	}
	name := o.Getenv(keyName)
	db, ok := o.LookupEnv("DATABASE_URL")
	if !ok {
		panic("DATABASE_URL is required")
	}
	v, _ := syscall.Getenv("SYSCALL_VAR")
	for _, kv := range o.Environ() {
		fmt.Println(kv)
	}
	dynamic := "X"
	_ = o.Getenv(dynamic)
	_ = config.Get("FROM_WRAPPER", "default")
	_ = config.KeyTimeout
	_ = o.Getenv(config.KeyTimeout)
	fmt.Println(port, name, db, v, "/health")
}
`,
		"internal/config/config.go": `package config

import "os"

const KeyTimeout = "REQUEST_TIMEOUT"

// Get returns key or def.
func Get(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}
`,
		"cmd/worker/main.go": `package main

import "os"

func main() {
	if v, ok := os.LookupEnv("WORKER_QUEUE"); ok {
		_ = v
	}
	_ = os.Getenv("API_PORT")
}
`,
		"broken/bad.go":       "package broken\n\nfunc {",
		"cmd/api/api_test.go": "package main\n\nimport \"os\"\n\nvar _ = os.Getenv(\"TEST_ONLY\")\n",
	})

	refs := refsByName(a)
	want := map[string]struct {
		method     string
		hasDefault bool
		count      int
	}{
		"API_PORT":        {domain.MethodGetenv, true, 2},
		"APP_NAME":        {domain.MethodGetenv, false, 1},
		"DATABASE_URL":    {domain.MethodLookupEnv, false, 1},
		"SYSCALL_VAR":     {domain.MethodSyscallGetenv, false, 1},
		"FROM_WRAPPER":    {domain.MethodLookupEnv, true, 1},
		"REQUEST_TIMEOUT": {domain.MethodGetenv, false, 1},
		"WORKER_QUEUE":    {domain.MethodLookupEnv, false, 1},
	}
	for name, w := range want {
		rs := refs[name]
		if len(rs) != w.count {
			t.Errorf("%s: %d refs, want %d (%+v)", name, len(rs), w.count, rs)
			continue
		}
		r := rs[0]
		if r.Method != w.method || r.Kind != domain.RefReference {
			t.Errorf("%s: method %s kind %s", name, r.Method, r.Kind)
		}
		if name != "API_PORT" && r.HasDefault != w.hasDefault {
			t.Errorf("%s: hasDefault = %v want %v", name, r.HasDefault, w.hasDefault)
		}
	}
	if !refs["API_PORT"][0].HasDefault && !refs["API_PORT"][1].HasDefault {
		t.Errorf("API_PORT fallback not detected: %+v", refs["API_PORT"])
	}
	if _, ok := refs["TEST_ONLY"]; ok {
		t.Error("_test.go files must be ignored")
	}
	if _, ok := refs["key"]; ok {
		t.Error("wrapper parameter reported as variable name")
	}
	// Position + snippet + service attribution.
	r := refs["DATABASE_URL"][0]
	if r.File != "cmd/api/main.go" || r.Line != 21 || r.Column < 2 || !strings.Contains(r.Snippet, `LookupEnv("DATABASE_URL")`) || r.Service != "api" {
		t.Errorf("unexpected usage: %+v", r)
	}
	// os.Environ and the non-constant Getenv are dynamic.
	var methods []string
	for _, d := range a.Dynamic {
		methods = append(methods, d.Method)
	}
	sort.Strings(methods)
	if strings.Join(methods, ",") != "os.Environ,os.Getenv" {
		t.Errorf("dynamic usages = %v", methods)
	}
	// Syntax error file skipped with a warning.
	found := false
	for _, w := range a.Warnings {
		if strings.Contains(w, "broken/bad.go") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected warning for broken file, got %v", a.Warnings)
	}
	// Services.
	if len(a.Services) != 2 {
		t.Fatalf("services = %+v", a.Services)
	}
	api := a.Services[0]
	if api.Name != "api" || api.WorkDir != "cmd/api" || api.Command != "go run ." || api.EntryPoint != "cmd/api/main.go" || api.HealthPath != "/health" {
		t.Errorf("api service = %+v", api)
	}
	if len(api.PortVars) != 1 || api.PortVars[0] != "API_PORT" {
		t.Errorf("port vars = %v", api.PortVars)
	}
	// Stack.
	names := map[string]string{}
	for _, s := range a.Stack {
		names[s.Name] = s.Kind
	}
	if names["Go"] != domain.StackLanguage || names["Gin"] != domain.StackFramework || names["godotenv"] != domain.StackConfigLibrary {
		t.Errorf("stack = %+v", a.Stack)
	}
	if a.Stack[0].Version != "1.22" {
		t.Errorf("go version = %q", a.Stack[0].Version)
	}
}

func TestDotImportAndRootService(t *testing.T) {
	a := analyze(t, map[string]string{
		"go.mod": "module github.com/acme/tool\n",
		"main.go": `package main

import . "os"

func main() { _ = Getenv("DOT_VAR") }
`,
	})
	if len(refsByName(a)["DOT_VAR"]) != 1 {
		t.Fatalf("dot import not handled: %+v", a.Refs)
	}
	if len(a.Services) != 1 || a.Services[0].Name != "tool" || a.Services[0].WorkDir != "." {
		t.Fatalf("services = %+v", a.Services)
	}
}

func TestParseGoMod(t *testing.T) {
	m := ParseGoMod([]byte("module \"x.io/m\" // comment\ngo 1.21\nrequire github.com/a/b v1.0.0\nrequire (\n  github.com/c/d v0.1.0\n)\n"))
	if m.Path != "x.io/m" || m.GoVersion != "1.21" || strings.Join(m.Requires, ",") != "github.com/a/b,github.com/c/d" {
		t.Fatalf("%+v", m)
	}
}

func TestShadowedOSIsIgnored(t *testing.T) {
	a := analyze(t, map[string]string{
		"main.go": `package main

type fake struct{}

func (fake) Getenv(string) string { return "" }

func main() {
	os := fake{}
	_ = os.Getenv("NOT_REAL")
}
`,
	})
	if len(a.Refs) != 0 {
		t.Fatalf("expected no refs without os import, got %+v", a.Refs)
	}
}

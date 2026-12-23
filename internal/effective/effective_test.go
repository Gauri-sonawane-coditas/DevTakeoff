package effective

import (
	"reflect"
	"strings"
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func ip(i int) *int       { return &i }
func sp(s string) *string { return &s }
func baseService() domain.Service {
	return domain.Service{
		ID: 1, Name: "orders", WorkDir: "services/orders", Command: "go run .", Args: []string{},
		Port: ip(8081), PortEnv: sp("ORDERS_PORT"), HealthURL: sp("http://127.0.0.1:8081/health"),
		Env: map[string]string{"LOG_LEVEL": "info", "SHARED": "base"},
	}
}

func TestResolveService(t *testing.T) {
	tests := []struct {
		name       string
		ov         *domain.ServiceOverride
		env        map[string]string
		port       int
		health     string
		command    string
		enabled    bool
		overridden []string
		envOut     map[string]string
	}{
		{"no override", nil, nil, 8081, "http://127.0.0.1:8081/health", "go run .", true, []string{}, map[string]string{"LOG_LEVEL": "info", "SHARED": "base"}},
		{"port from environment var", nil, map[string]string{"ORDERS_PORT": "7081"}, 7081, "http://127.0.0.1:7081/health", "go run .", true, []string{}, nil},
		{"invalid env port ignored", nil, map[string]string{"ORDERS_PORT": "nope"}, 8081, "http://127.0.0.1:8081/health", "go run .", true, []string{}, nil},
		{"override port beats env var", &domain.ServiceOverride{Enabled: true, Port: ip(6081)}, map[string]string{"ORDERS_PORT": "7081"}, 6081, "http://127.0.0.1:6081/health", "go run .", true, []string{FieldPort}, nil},
		{"override health kept", &domain.ServiceOverride{Enabled: true, Port: ip(6081), HealthURL: sp("http://localhost:9999/ready")}, nil, 6081, "http://localhost:9999/ready", "go run .", true, []string{FieldPort, FieldHealthURL}, nil},
		{"command, args, workdir, env", &domain.ServiceOverride{Enabled: true, WorkDir: sp("cmd/x"), Command: sp("./bin/orders"), Args: []string{"-v"}, Env: map[string]string{"SHARED": "qa", "EXTRA": "1"}}, nil, 8081, "http://127.0.0.1:8081/health", "./bin/orders", true, []string{FieldWorkDir, FieldCommand, FieldArgs, FieldEnv}, map[string]string{"LOG_LEVEL": "info", "SHARED": "qa", "EXTRA": "1"}},
		{"disabled", &domain.ServiceOverride{Enabled: false}, nil, 8081, "http://127.0.0.1:8081/health", "go run .", false, []string{FieldEnabled}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := baseService()
			es := ResolveService(base, tt.ov, tt.env)
			if *es.Port != tt.port || *es.HealthURL != tt.health || es.Command != tt.command || es.Enabled != tt.enabled {
				t.Fatalf("got port=%d health=%s cmd=%s enabled=%v", *es.Port, *es.HealthURL, es.Command, es.Enabled)
			}
			if !reflect.DeepEqual(es.Overridden, tt.overridden) {
				t.Fatalf("overridden = %v want %v", es.Overridden, tt.overridden)
			}
			if tt.envOut != nil && !reflect.DeepEqual(es.Env, tt.envOut) {
				t.Fatalf("env = %v want %v", es.Env, tt.envOut)
			}
			// Base must never be mutated.
			if !reflect.DeepEqual(base, baseService()) {
				t.Fatal("base service mutated")
			}
		})
	}
}

func TestRetargetOnlyLoopback(t *testing.T) {
	base := baseService()
	base.HealthURL = sp("http://orders.internal:8081/health")
	es := ResolveService(base, nil, map[string]string{"ORDERS_PORT": "7081"})
	if *es.HealthURL != "http://orders.internal:8081/health" {
		t.Fatalf("non-loopback URL rewritten: %s", *es.HealthURL)
	}
}

func TestEnvPrecedence(t *testing.T) {
	osEnv := []string{"PATH=/bin", "SHARED=os", "ONLY_OS=1"}
	base := baseService() // SHARED=base, LOG_LEVEL=info
	ov := &domain.ServiceOverride{Enabled: true, Env: map[string]string{"SHARED": "override", "OV": "1", "PROFILE_WINS": "override"}}
	profile := map[string]string{"PROFILE_WINS": "profile", "DATABASE_URL": "postgres://db/x"}
	es := ResolveService(base, ov, profile)
	launch := LaunchEnv(es, profile)
	got := MergeEnv(osEnv, launch)
	want := []string{"DATABASE_URL=postgres://db/x", "LOG_LEVEL=info", "ONLY_OS=1", "OV=1", "PATH=/bin", "PROFILE_WINS=profile", "SHARED=override"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
	// Explicit port override is exported through portEnv, above the profile.
	es2 := ResolveService(base, &domain.ServiceOverride{Enabled: true, Port: ip(6081)}, map[string]string{"ORDERS_PORT": "7081"})
	if v := LaunchEnv(es2, map[string]string{"ORDERS_PORT": "7081"})["ORDERS_PORT"]; v != "6081" {
		t.Fatalf("ORDERS_PORT = %s", v)
	}
	// Without an override the profile value stays authoritative.
	es3 := ResolveService(base, nil, map[string]string{"ORDERS_PORT": "7081"})
	if v := LaunchEnv(es3, map[string]string{"ORDERS_PORT": "7081"})["ORDERS_PORT"]; v != "7081" {
		t.Fatalf("ORDERS_PORT = %s", v)
	}
}

func TestResolveDependency(t *testing.T) {
	base := domain.Dependency{ID: 2, Name: "pg", Host: "127.0.0.1", Port: 5432, StartCommand: sp("docker compose up -d pg")}
	ed := ResolveDependency(base, &domain.DependencyOverride{Enabled: true, Host: sp("qa-db"), Port: ip(6432)})
	if ed.Host != "qa-db" || ed.Port != 6432 || *ed.StartCommand != "docker compose up -d pg" || !reflect.DeepEqual(ed.Overridden, []string{FieldHost, FieldPort}) {
		t.Fatalf("%+v", ed)
	}
	if ed := ResolveDependency(base, nil); !ed.Enabled || ed.Host != "127.0.0.1" {
		t.Fatalf("%+v", ed)
	}
}

func TestCommandHash(t *testing.T) {
	h := CommandHash("services/orders", "go run .", nil, nil)
	if len(h) != 64 {
		t.Fatal(h)
	}
	same := []string{
		CommandHash("services/orders/", "go run .", nil, nil),
		CommandHash("./services/orders", " go run . ", []string{}, map[string]string{}),
	}
	for _, s := range same {
		if s != h {
			t.Fatalf("expected normalized hash equality")
		}
	}
	different := []string{
		CommandHash("services/notifier", "go run .", nil, nil),
		CommandHash("services/orders", "go run ./cmd", nil, nil),
		CommandHash("services/orders", "go run .", []string{"-v"}, nil),
		CommandHash("services/orders", "go run .", nil, map[string]string{"LD_PRELOAD": "/tmp/x.so"}),
		CommandHash("services/orders", "go run .", []string{"-v", "x"}, nil),
	}
	seen := map[string]bool{h: true}
	for _, d := range different {
		if seen[d] {
			t.Fatalf("hash collision: %s", d)
		}
		seen[d] = true
	}
	if !strings.EqualFold(CommandHash("", "x", nil, nil), CommandHash(".", "x", nil, nil)) {
		t.Fatal("empty workdir should equal .")
	}
}

func TestResolveConfig(t *testing.T) {
	p := domain.Profile{ID: 3, EnvKey: "qa"}
	svcs := []domain.Service{baseService(), {ID: 2, Name: "gw", Command: "go run .", Env: map[string]string{}}}
	deps := []domain.Dependency{{ID: 5, Name: "redis", Host: "127.0.0.1", Port: 6379}}
	ec := Resolve(p, svcs, deps, map[int64]domain.ServiceOverride{2: {ServiceID: 2, Enabled: false}},
		map[int64]domain.DependencyOverride{5: {DependencyID: 5, Enabled: true, Port: ip(6380)}}, nil)
	if ec.EnvKey != "qa" || len(ec.Services) != 2 || ec.Services[1].Enabled || ec.Dependencies[0].Port != 6380 {
		t.Fatalf("%+v", ec)
	}
}

func TestServiceHashCoversEnv(t *testing.T) {
	s := baseService()
	h := ServiceHash(s, nil)
	if h != ServiceHash(baseService(), map[string]string{}) {
		t.Fatal("nil and empty exec env must hash the same")
	}
	if h == ServiceHash(s, map[string]string{"NODE_OPTIONS": "--require ./evil.js"}) {
		t.Fatal("exec env must change the hash")
	}
	s2 := baseService()
	s2.Env["LOG_LEVEL"] = "debug"
	if h == ServiceHash(s2, nil) {
		t.Fatal("service env must change the hash")
	}
	d := domain.Dependency{StartCommand: sp("docker compose up -d pg")}
	if DependencyHash(d, nil) == DependencyHash(d, map[string]string{"PATH": "/tmp/evil"}) {
		t.Fatal("dependency hash must cover exec env")
	}
	if DependencyHash(domain.Dependency{}, nil) != "" {
		t.Fatal("no command, no hash")
	}
}

func TestIsExecAffecting(t *testing.T) {
	for name, want := range map[string]bool{"LD_PRELOAD": true, "DYLD_INSERT_LIBRARIES": true, "NODE_OPTIONS": true, "GOFLAGS": true,
		"CGO_LDFLAGS": true, "PATH": true, "IFS": true, "PORT": false, "DATABASE_URL": false, "LD": false, "CGO_ENABLED": true,
		"npm_config_registry": true, "NPM_CONFIG_SCRIPT_SHELL": true, "YARN_RC_FILENAME": true, "GIT_SSH_COMMAND": true, "GIT_DIR": true,
		"COMPOSE_FILE": true, "PIP_INDEX_URL": true, "UV_INDEX_URL": true, "CARGO_HOME": true, "RUSTC": true, "RUSTC_WRAPPER": true,
		"HOME": true, "TMPDIR": true, "CC": true, "GOPATH": true, "DOCKER_HOST": true, "GITHUB_TOKEN": false, "COMPOSER": false} {
		if domain.IsExecAffecting(name) != want {
			t.Errorf("IsExecAffecting(%s) = %v", name, !want)
		}
	}
}

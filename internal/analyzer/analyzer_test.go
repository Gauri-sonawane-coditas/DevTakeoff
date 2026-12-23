package analyzer

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func sampleShop(t *testing.T) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "examples", "sample-shop")
}

func TestAnalyzeSampleShop(t *testing.T) {
	res, err := Default().Analyze(context.Background(), sampleShop(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Services) != 3 {
		t.Fatalf("services = %+v", res.Services)
	}
	ports := map[string]int{}
	for _, s := range res.Services {
		if s.Port == nil {
			t.Fatalf("no port inferred for %s (%v)", s.Name, s.PortVars)
		}
		ports[s.Name] = *s.Port
		if s.HealthPath != "/health" {
			t.Errorf("%s health path = %q", s.Name, s.HealthPath)
		}
	}
	if ports["api-gateway"] != 8080 || ports["orders"] != 8081 || ports["notifier"] != 8082 {
		t.Fatalf("ports = %v", ports)
	}
	names := map[string]bool{}
	for _, r := range res.Refs {
		if r.Kind == domain.RefReference && r.Method != domain.MethodYAML {
			names[r.Name] = true
		}
	}
	for _, n := range []string{"GATEWAY_PORT", "ORDERS_URL", "ORDERS_PORT", "DATABASE_URL", "REDIS_URL", "SMTP_PASSWORD", "SMTP_HOST", "KAFKA_BROKERS", "DEBUG", "NOTIFIER_PORT"} {
		if !names[n] {
			t.Errorf("missing code reference for %s", n)
		}
	}
	if len(res.Dependencies) != 3 {
		t.Fatalf("deps = %+v", res.Dependencies)
	}
	envFiles := 0
	for _, cf := range res.ConfigFiles {
		if cf.EnvKey != nil {
			envFiles++
		}
	}
	if envFiles != 3 {
		t.Fatalf("expected 3 env-specific files, got %+v", res.ConfigFiles)
	}
}

func TestScanSkipsHeavyDirs(t *testing.T) {
	files, _, err := Scan(context.Background(), filepath.Join(sampleShop(t), ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if filepath.Base(filepath.Dir(f)) == "node_modules" {
			t.Fatalf("node_modules not skipped: %s", f)
		}
	}
}

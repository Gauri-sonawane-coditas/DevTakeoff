package resolve

import (
	"reflect"
	"testing"
)

func TestAutoLink(t *testing.T) {
	files := []string{
		".env", ".env.example", ".env.dev", ".env.development.local", ".env.uat", ".env.staging", ".env.qa",
		"test.env", ".env.local", "config/qa.env", "services/api/.env.qa", "config.yaml", ".env.sample", "staging.env",
	}
	tests := map[string][]string{
		"dev":     {".env", ".env.dev", ".env.local", ".env.development.local"},
		"uat":     {".env", ".env.staging", ".env.uat", "staging.env", ".env.local"},
		"qa":      {".env", ".env.qa", "config/qa.env", "test.env", ".env.local"},
		"staging": {".env", ".env.staging", "staging.env", ".env.local"},
		"perf":    {".env", ".env.local"},
	}
	for env, want := range tests {
		if got := AutoLink(files, env); !reflect.DeepEqual(got, want) {
			t.Errorf("AutoLink(%s) = %v want %v", env, got, want)
		}
	}
	if got := AutoLink(nil, "dev"); got == nil || len(got) != 0 {
		t.Fatalf("empty = %#v", got)
	}
}

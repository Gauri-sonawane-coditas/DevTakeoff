package envdiscovery

import (
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func strp(s string) *string { return &s }
func boolp(b bool) *bool    { return &b }

func TestBuildStatuses(t *testing.T) {
	refs := []domain.VarRef{
		{Name: "PORT", Kind: domain.RefReference, Method: domain.MethodGetenv, File: "main.go", Line: 3, Service: "api"},
		{Name: "PORT", Kind: domain.RefDefinition, Method: domain.MethodDotenv, File: ".env.example", Line: 1, Value: strp("8080"), HasValue: true},
		{Name: "PORT", Kind: domain.RefDefinition, Method: domain.MethodDotenv, File: ".env.qa", Line: 1, Value: strp("7080"), HasValue: true},
		{Name: "DB_URL", Kind: domain.RefReference, Method: domain.MethodLookupEnv, File: "main.go", Line: 4, HasDefault: true},
		{Name: "API_TOKEN", Kind: domain.RefReference, Method: domain.MethodGetenv, File: "main.go", Line: 5},
		{Name: "API_TOKEN", Kind: domain.RefDefinition, Method: domain.MethodDotenv, File: ".env", Line: 2, HasValue: true, Snippet: "API_TOKEN=••••••"},
		{Name: "LEFTOVER", Kind: domain.RefDefinition, Method: domain.MethodDotenv, File: ".env", Line: 3, Value: strp("x"), HasValue: true, Snippet: "LEFTOVER=x"},
		{Name: "EMPTY", Kind: domain.RefReference, Method: domain.MethodGetenv, File: "main.go", Line: 6},
		{Name: "MARKED", Kind: domain.RefDefinition, Method: domain.MethodDotenv, File: ".env", Line: 4, Value: strp("visible"), HasValue: true, Snippet: "MARKED=visible"},
	}
	meta := map[string]domain.VariableMeta{
		"PORT":   {ID: 7, Name: "PORT", Required: domain.RequiredRequired},
		"MARKED": {ID: 8, Name: "MARKED", Secret: boolp(true)},
	}
	profile := map[string]ProfileValue{
		"PORT":      {Value: "8080"},
		"API_TOKEN": {Value: "t0k3n", Secret: true},
		"EMPTY":     {Value: "  "},
		"MANUAL":    {Value: "1"},
	}
	vars := Build(Input{Refs: refs, Meta: meta, Profile: profile})
	got := map[string]domain.DiscoveredVariable{}
	for _, v := range vars {
		got[v.Name] = v
	}
	tests := []struct {
		name, status, required string
		secret, hasDefault     bool
		example                *string
	}{
		{"PORT", domain.StatusOK, domain.RequiredRequired, false, true, strp("8080")},
		{"DB_URL", domain.StatusMissing, domain.RequiredUnknown, false, true, nil},
		{"API_TOKEN", domain.StatusOK, domain.RequiredUnknown, true, true, nil},
		{"LEFTOVER", domain.StatusUnused, domain.RequiredUnknown, false, true, strp("x")},
		{"EMPTY", domain.StatusMissing, domain.RequiredUnknown, false, false, nil},
		{"MANUAL", domain.StatusUnused, domain.RequiredUnknown, false, false, nil},
		{"MARKED", domain.StatusUnused, domain.RequiredUnknown, true, true, nil},
	}
	for _, tt := range tests {
		v, ok := got[tt.name]
		if !ok {
			t.Fatalf("%s missing from inventory", tt.name)
		}
		if v.Status != tt.status || v.Required != tt.required || v.Secret != tt.secret || v.HasDefault != tt.hasDefault {
			t.Errorf("%s: %+v", tt.name, v)
		}
		if (v.ExampleValue == nil) != (tt.example == nil) || (v.ExampleValue != nil && *v.ExampleValue != *tt.example) {
			t.Errorf("%s: example = %v", tt.name, v.ExampleValue)
		}
	}
	if got["PORT"].ID != 7 || len(got["PORT"].Sources) != 3 || len(got["PORT"].Methods) != 2 {
		t.Errorf("PORT = %+v", got["PORT"])
	}
	if got["MANUAL"].Methods[0] != domain.MethodManual {
		t.Errorf("MANUAL methods = %v", got["MANUAL"].Methods)
	}
	if s := got["MARKED"].Usages[0].Snippet; s != "MARKED="+domain.MaskedValue {
		t.Errorf("user-marked secret snippet not masked: %q", s)
	}
	// Without an environment everything referenced is missing.
	for _, v := range Build(Input{Refs: refs}) {
		if v.Name == "PORT" && v.Status != domain.StatusMissing {
			t.Errorf("PORT without profile = %s", v.Status)
		}
	}
}

func TestRelevantTo(t *testing.T) {
	v := domain.DiscoveredVariable{Usages: []domain.Usage{{Service: "orders"}}}
	if RelevantTo(v, map[string]bool{"gateway": true}) {
		t.Fatal("orders-only var should not be relevant to gateway")
	}
	if !RelevantTo(v, map[string]bool{"orders": true}) {
		t.Fatal("should be relevant")
	}
	shared := domain.DiscoveredVariable{Usages: []domain.Usage{{File: "config.yaml"}}}
	if !RelevantTo(shared, map[string]bool{"gateway": true}) {
		t.Fatal("shared var should be relevant")
	}
}

func TestSecretCannotBeDowngraded(t *testing.T) {
	f, tr := false, true
	if !IsSecret("SMTP_PASSWORD", &domain.VariableMeta{Secret: &f}, false) {
		t.Fatal("name-matched secret downgraded")
	}
	if !IsSecret("PLAIN", &domain.VariableMeta{Secret: &tr}, false) || !IsSecret("PLAIN", nil, true) {
		t.Fatal("upgrade must work")
	}
	if IsSecret("PLAIN", &domain.VariableMeta{Secret: &f}, false) {
		t.Fatal("plain variable")
	}
}

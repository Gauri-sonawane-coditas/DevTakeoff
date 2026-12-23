package validation

import (
	"strings"
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func TestCheckValue(t *testing.T) {
	tests := []struct {
		name, value, code string
	}{
		{"DATABASE_URL", "postgres://u@localhost:5432/db", ""},
		{"DATABASE_URL", "db-host:5432", domain.CodeInvalidDBURL},
		{"DATABASE_URL", "http://localhost", domain.CodeInvalidDBURL},
		{"DB_URL", "mysql://root@db:3306/app", ""},
		{"ORDERS_DB_URL", "postgres:///nohost", domain.CodeInvalidDBURL},
		{"MYSQL_DSN", "user:pw@tcp(localhost:3306)/app", ""},
		{"PG_DSN", "host=localhost user=x dbname=y", ""},
		{"PG_DSN", "garbage", domain.CodeInvalidDBURL},
		{"REDIS_URL", "redis://localhost:6379/0", ""},
		{"REDIS_URL", "localhost:6379", domain.CodeInvalidDBURL},
		{"MONGO_URI", "mongodb+srv://cluster.example.net/db", ""},
		{"SQLITE_DATABASE_URL", "sqlite:///tmp/x.db", ""},
		{"ORDERS_URL", "http://localhost:8081", ""},
		{"ORDERS_URL", "localhost:8081", domain.CodeInvalidURL},
		{"CALLBACK_URI", "/relative", domain.CodeInvalidURL},
		{"PORT", "8080", ""},
		{"GATEWAY_PORT", "0", domain.CodeInvalidPort},
		{"GATEWAY_PORT", "70000", domain.CodeInvalidPort},
		{"GATEWAY_PORT", "http", domain.CodeInvalidPort},
		{"DEBUG", "true", ""},
		{"DEBUG", "yes", domain.CodeInvalidBool},
		{"ENABLE_CACHE", "1", ""},
		{"CACHE_ENABLED", "maybe", domain.CodeInvalidBool},
		{"REQUEST_TIMEOUT", "30s", ""},
		{"REQUEST_TIMEOUT", "30", ""},
		{"REQUEST_TIMEOUT", "soon", domain.CodeInvalidNumber},
		{"POOL_SIZE", "ten", domain.CodeInvalidNumber},
		{"ORDERS_URL", "${BASE}/orders", ""},
		{"GREETING", "anything goes", ""},
	}
	for _, tt := range tests {
		is := CheckValue(tt.name, tt.value)
		got := ""
		if is != nil {
			got = is.Code
			if len(tt.value) >= 6 && (strings.Contains(is.Message, tt.value) || strings.Contains(is.Hint, tt.value)) {
				t.Errorf("%s: message leaks value: %q", tt.name, is.Message)
			}
		}
		if got != tt.code {
			t.Errorf("CheckValue(%s=%q) = %q want %q", tt.name, tt.value, got, tt.code)
		}
	}
}

func v(name, required, status string, hasDefault bool) domain.DiscoveredVariable {
	return domain.DiscoveredVariable{Name: name, Required: required, Status: status, HasDefault: hasDefault}
}

func codes(r domain.ValidationReport) map[string]string {
	out := map[string]string{}
	for _, is := range r.Issues {
		key := is.Code + ":" + is.Variable + is.Service
		out[key] = is.Severity
	}
	return out
}

func TestVariableRules(t *testing.T) {
	in := Input{
		ProfileID: 1,
		Variables: []domain.DiscoveredVariable{
			v("REQ_MISSING", domain.RequiredRequired, domain.StatusMissing, false),
			v("REQ_EMPTY", domain.RequiredRequired, domain.StatusMissing, false),
			v("UNK_MISSING", domain.RequiredUnknown, domain.StatusMissing, false),
			v("UNK_DEFAULT", domain.RequiredUnknown, domain.StatusMissing, true),
			v("UNK_EMPTY", domain.RequiredUnknown, domain.StatusMissing, false),
			v("OPT_MISSING", domain.RequiredOptional, domain.StatusMissing, false),
			v("OPT_EMPTY", domain.RequiredOptional, domain.StatusMissing, false),
			v("API_PORT", domain.RequiredUnknown, domain.StatusOK, false),
			v("LEFTOVER", domain.RequiredUnknown, domain.StatusUnused, false),
		},
		Values: map[string]Value{
			"REQ_EMPTY": {Value: ""}, "UNK_EMPTY": {Value: " "}, "OPT_EMPTY": {Value: ""},
			"API_PORT": {Value: "99999"}, "LEFTOVER": {Value: "x"}, "EXTRA_URL": {Value: "nope", Secret: true},
		},
		Definitions: []domain.VarRef{
			{Name: "A", Kind: domain.RefDefinition, File: ".env", Line: 1},
			{Name: "A", Kind: domain.RefDefinition, File: ".env", Line: 5},
			{Name: "A", Kind: domain.RefDefinition, File: ".env.qa", Line: 1},
			{Name: "B", Kind: domain.RefReference, File: "main.go", Line: 1},
			{Name: "B", Kind: domain.RefReference, File: "main.go", Line: 2},
		},
		Dynamic: []domain.Usage{{File: "main.go", Line: 9, Method: domain.MethodEnviron}},
	}
	r := Validate(in)
	want := map[string]string{
		"MISSING_REQUIRED:REQ_MISSING": domain.SeverityError,
		"EMPTY_VALUE:REQ_EMPTY":        domain.SeverityError,
		"MISSING_UNKNOWN:UNK_MISSING":  domain.SeverityWarning,
		"EMPTY_VALUE:UNK_EMPTY":        domain.SeverityWarning,
		"EMPTY_VALUE:OPT_EMPTY":        domain.SeverityInfo,
		"INVALID_PORT:API_PORT":        domain.SeverityError,
		"UNUSED_VARIABLE:LEFTOVER":     domain.SeverityInfo,
		"INVALID_URL:EXTRA_URL":        domain.SeverityError,
		"DUPLICATE_DEFINITION:A":       domain.SeverityWarning,
		"DYNAMIC_ENV:":                 domain.SeverityInfo,
	}
	got := codes(r)
	for k, sev := range want {
		if got[k] != sev {
			t.Errorf("%s: severity %q want %q", k, got[k], sev)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected issues: %v", got)
	}
	if r.Errors != 4 || r.Warnings != 3 || r.CanLaunch {
		t.Errorf("counts errors=%d warnings=%d canLaunch=%v", r.Errors, r.Warnings, r.CanLaunch)
	}
	if r.Issues[0].Severity != domain.SeverityError || r.Issues[len(r.Issues)-1].Severity != domain.SeverityInfo {
		t.Error("issues not sorted by severity")
	}
	for _, is := range r.Issues {
		if is.Message == "" || is.Hint == "" {
			t.Errorf("issue without message/hint: %+v", is)
		}
	}
}

func ip(i int) *int { return &i }

func svc(name string, port *int, enabled bool, dependsOn ...string) domain.EffectiveService {
	return domain.EffectiveService{Service: domain.Service{Name: name, Port: port, DependsOn: dependsOn}, Enabled: enabled}
}

func TestServiceRules(t *testing.T) {
	inUse := func(p int) bool { return p == 9000 || p == 8081 }
	in := Input{
		Services: []domain.EffectiveService{
			svc("gw", ip(8080), true, "orders", "ghost"),
			svc("orders", ip(8081), true, "postgres"),
			svc("dup", ip(8080), true),
			svc("busy", ip(9000), true),
			svc("off", ip(8080), false),
		},
		Dependencies: []domain.EffectiveDependency{
			{Dependency: domain.Dependency{Name: "postgres", Port: 5432, Status: domain.DepUnreachable}, Enabled: true},
			{Dependency: domain.Dependency{Name: "kafka", Port: 9092}, Enabled: false},
		},
		PortInUse: inUse,
		Running:   map[string]bool{"orders": true},
	}
	got := codes(Validate(in))
	want := map[string]string{
		"PORT_CONFLICT:dup":        domain.SeverityError,
		"PORT_IN_USE:busy":         domain.SeverityWarning,
		"UNKNOWN_DEPENDENCY:gw":    domain.SeverityWarning,
		"DEP_UNREACHABLE:postgres": domain.SeverityWarning,
		"DISABLED_IN_ENV:off":      domain.SeverityInfo,
		"DISABLED_IN_ENV:kafka":    domain.SeverityInfo,
	}
	for k, sev := range want {
		if got[k] != sev {
			t.Errorf("%s: %q want %q (all: %v)", k, got[k], sev, got)
		}
	}
	if _, ok := got["PORT_IN_USE:orders"]; ok {
		t.Error("running service flagged as port in use")
	}
	in.Launch = true
	if got := codes(Validate(in)); got["PORT_IN_USE:busy"] != domain.SeverityError {
		t.Error("PORT_IN_USE must block at launch")
	}
}

func TestCycleAndServiceDependencyPortConflict(t *testing.T) {
	in := Input{
		Services: []domain.EffectiveService{svc("a", ip(5432), true, "b"), svc("b", nil, true, "a")},
		Dependencies: []domain.EffectiveDependency{
			{Dependency: domain.Dependency{Name: "pg", Port: 5432}, Enabled: true},
		},
	}
	r := Validate(in)
	got := codes(r)
	if got["DEP_CYCLE:"] != domain.SeverityError || got["PORT_CONFLICT:a"] != domain.SeverityError {
		t.Fatalf("issues: %v", got)
	}
	if r.CanLaunch {
		t.Fatal("cycle must block launch")
	}
	if ok := Validate(Input{}); !ok.CanLaunch || len(ok.Issues) != 0 {
		t.Fatalf("empty input: %+v", ok)
	}
}

func TestFileIssues(t *testing.T) {
	r := Validate(Input{MissingLinkedFiles: []string{".env.qa"}, SecretsInFiles: []FileSecret{{Name: "API_TOKEN", File: ".env.uat"}}})
	got := codes(r)
	for _, is := range r.Issues {
		if is.File == "" {
			t.Fatalf("file not set: %+v", is)
		}
	}
	if got["LINKED_FILE_MISSING:"] != domain.SeverityWarning || got["SECRET_IN_FILE:API_TOKEN"] != domain.SeverityWarning || !r.CanLaunch {
		t.Fatalf("%v", got)
	}
}

func TestMessagesNeverEchoValues(t *testing.T) {
	secret := "postgres-not-a-url-s3cr3t-pa55"
	r := Validate(Input{
		Variables: []domain.DiscoveredVariable{v("DATABASE_URL", domain.RequiredRequired, domain.StatusOK, false)},
		Values:    map[string]Value{"DATABASE_URL": {Value: secret, Secret: true}},
	})
	if r.Errors != 1 {
		t.Fatalf("%+v", r)
	}
	for _, is := range r.Issues {
		if strings.Contains(is.Message+is.Hint, secret) {
			t.Fatalf("value leaked: %+v", is)
		}
	}
}

func TestExecEnvFromFile(t *testing.T) {
	r := Validate(Input{ExecEnvFromFiles: []FileSecret{{Name: "LD_PRELOAD", File: ".env"}}})
	if len(r.ExecRisk) != 1 || r.ExecRisk[0] != "LD_PRELOAD" || codes(r)["EXEC_ENV_FROM_FILE:LD_PRELOAD"] != domain.SeverityWarning {
		t.Fatalf("%+v", r)
	}
	if r.Issues[0].File != ".env" {
		t.Fatalf("file not set: %+v", r.Issues[0])
	}
	if r := Validate(Input{}); r.ExecRisk == nil {
		t.Fatal("execRisk must be an empty list, not null")
	}
}

package configfiles

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func TestParseDotenv(t *testing.T) {
	src := `# comment
PLAIN=value
export EXPORTED=yes
QUOTED="hello world"  # trailing
SINGLE='it is $literal'
ESCAPED="line1\nline2 \"q\""
INLINE=abc # comment
HASH=abc#notcomment
EMPTY=
SPACED = spaced value
MULTI="first
second"
not a definition
1BAD=x
`
	entries, warnings := ParseDotenv([]byte(src))
	got := map[string]string{}
	lines := map[string]int{}
	for _, e := range entries {
		got[e.Key] = e.Value
		lines[e.Key] = e.Line
	}
	want := map[string]string{
		"PLAIN": "value", "EXPORTED": "yes", "QUOTED": "hello world", "SINGLE": "it is $literal",
		"ESCAPED": "line1\nline2 \"q\"", "INLINE": "abc", "HASH": "abc#notcomment", "EMPTY": "",
		"SPACED": "spaced value", "MULTI": "first\nsecond",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
	if lines["PLAIN"] != 2 || lines["MULTI"] != 11 {
		t.Fatalf("lines = %v", lines)
	}
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestFindRefs(t *testing.T) {
	src := "a: ${DB_URL}\nb: ${LEVEL:-info} and $HOME_DIR\n# c: ${COMMENTED}\nd: $${ESCAPED} $lower\ne: ${REQ:?must be set}\n"
	refs := FindRefs([]byte(src), "#")
	var names []string
	for _, r := range refs {
		names = append(names, r.Name)
	}
	if strings.Join(names, ",") != "DB_URL,LEVEL,HOME_DIR,REQ" {
		t.Fatalf("names = %v", names)
	}
	if refs[0].Line != 1 || refs[0].Column != 4 || refs[0].HasDefault {
		t.Fatalf("ref0 = %+v", refs[0])
	}
	if !refs[1].HasDefault || refs[3].HasDefault {
		t.Fatalf("defaults: %+v %+v", refs[1], refs[3])
	}
}

func TestParseYAMLLines(t *testing.T) {
	src := `services:
  db:
    image: "postgres:16"   # comment
    ports:
      - "5432:5432"
    command: |
      key: not-a-key
  web:
    environment:
      - KEY=value
`
	lines := ParseYAMLLines([]byte(src))
	var got []string
	for _, l := range lines {
		got = append(got, strings.Join(l.Path, ".")+"|"+l.Key+"|"+l.Value)
	}
	want := []string{
		"|services|", "services|db|", "services.db|image|postgres:16", "services.db|ports|",
		"services.db.ports||5432:5432", "services.db|command||", "services|web|",
		"services.web|environment|", "services.web.environment||KEY=value",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestParseTOMLAndJSON(t *testing.T) {
	toml := "title = \"x\"\n[env]\nPORT = \"8080\" # c\n[server.environment]\nHOST = 'localhost'\n"
	entries := ParseTOMLLines([]byte(toml))
	if len(entries) != 3 || entries[1].Section != "env" || entries[1].Value != "8080" || entries[2].Section != "server.environment" {
		t.Fatalf("toml = %+v", entries)
	}
	js := `{"configurations":[{"name":"api","env":{"API_KEY":"x","PORT":8080,"bad key":"y"}}],"url":"${BASE_URL}"}`
	je, err := JSONEnvEntries([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	if len(je) != 2 || je[0].Key != "API_KEY" || je[1].Value != "8080" {
		t.Fatalf("json = %+v", je)
	}
	if _, err := JSONEnvEntries([]byte("{bad")); err == nil {
		t.Fatal("expected JSON error")
	}
}

func TestHostPort(t *testing.T) {
	tests := map[string]int{"5432": 5432, "5433:5432": 5433, "127.0.0.1:6380:6379": 6380, "\"9092:9092/tcp\"": 9092, "8000-8005:8000-8005": 8000, "x": 0}
	for in, want := range tests {
		if got := hostPort(in); got != want {
			t.Errorf("hostPort(%q) = %d want %d", in, got, want)
		}
	}
}

func TestEnvKeyFor(t *testing.T) {
	tests := map[string]string{
		".env":                       "",
		".env.example":               "",
		".env.dev":                   "dev",
		".env.development":           "dev",
		".env.local":                 "dev",
		"svc/.env.UAT":               "uat",
		".env.staging":               "uat",
		"config/stage.yaml":          "uat",
		"config.preprod.yaml":        "uat",
		".env.qa":                    "qa",
		"test.env":                   "qa",
		"application-testing.yml":    "qa",
		"settings.qa.toml":           "qa",
		"settings.dev.json":          "dev",
		".env.dev.example":           "",
		"config.yaml":                "",
		"docker-compose.yml":         "",
		"main.go":                    "",
		"config/production.yaml":     "",
		"package.json":               "",
		"deploy/values-staging.yaml": "uat",
	}
	for in, want := range tests {
		if got := EnvKeyFor(in); got != want {
			t.Errorf("EnvKeyFor(%q) = %q want %q", in, got, want)
		}
	}
}

func TestAnalyzeComposeAndFiles(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"docker-compose.yml": `services:
  pg:
    image: postgres:16
    ports: ["5433:5432"]
    environment:
      POSTGRES_PASSWORD: ${PG_PASS:-secret}
      POSTGRES_DB: shop
  cache:
    image: redis:7
    ports:
      - "6380:6379"
  app:
    build: .
`,
		".env":         "API_TOKEN=abc123\nPORT=8080\nPORT=9090\n",
		".env.qa":      "PORT=7070\n",
		"config.json":  `{"db":"${DATABASE_URL}"}`,
		"app.toml":     "[env]\nLOG_LEVEL = \"info\"\n",
		"package.json": `{"name":"x"}`,
	}
	var list []string
	for name, c := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
		list = append(list, name)
	}
	sort.Strings(list)
	res, err := New().Analyze(context.Background(), root, list)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Dependencies) != 2 {
		t.Fatalf("deps = %+v", res.Dependencies)
	}
	byName := map[string]domain.DetectedDependency{}
	for _, d := range res.Dependencies {
		byName[d.Name] = d
	}
	if byName["cache"].Kind != domain.DepRedis || byName["cache"].Port != 6380 || byName["cache"].StartCommand != "docker compose up -d cache" {
		t.Fatalf("cache = %+v", byName["cache"])
	}
	// Flow-style ports are not parsed; default port is used.
	if byName["pg"].Kind != domain.DepPostgres || byName["pg"].Port != 5432 {
		t.Fatalf("pg = %+v", byName["pg"])
	}
	refs := map[string][]domain.VarRef{}
	for _, r := range res.Refs {
		refs[r.Name] = append(refs[r.Name], r)
	}
	tok := refs["API_TOKEN"][0]
	if tok.Value != nil || strings.Contains(tok.Snippet, "abc123") || !tok.HasValue {
		t.Fatalf("secret leaked or flags wrong: %+v", tok)
	}
	if len(refs["PORT"]) != 3 || *refs["PORT"][0].Value != "8080" {
		t.Fatalf("PORT refs = %+v", refs["PORT"])
	}
	if r := refs["PG_PASS"]; len(r) != 1 || r[0].Kind != domain.RefReference || !r[0].HasDefault {
		t.Fatalf("PG_PASS = %+v", r)
	}
	// environment: of infrastructure images configures the container, not the project.
	if r := refs["POSTGRES_DB"]; len(r) != 0 {
		t.Fatalf("POSTGRES_DB = %+v", r)
	}
	if r := refs["POSTGRES_PASSWORD"]; len(r) != 0 {
		t.Fatalf("POSTGRES_PASSWORD = %+v", r)
	}
	if len(refs["DATABASE_URL"]) != 1 || len(refs["LOG_LEVEL"]) != 1 {
		t.Fatalf("json/toml refs missing: %+v", res.Refs)
	}
	var qa *domain.ConfigFile
	for i, cf := range res.ConfigFiles {
		if cf.Path == ".env.qa" {
			qa = &res.ConfigFiles[i]
		}
		if cf.Path == "package.json" && cf.VariableCount != 0 {
			t.Fatalf("package.json = %+v", cf)
		}
	}
	if qa == nil || qa.EnvKey == nil || *qa.EnvKey != "qa" || qa.Format != domain.MethodDotenv {
		t.Fatalf("qa config file = %+v", qa)
	}
}

func TestExtractValues(t *testing.T) {
	e, err := ExtractValues(".env.qa", []byte("A=1\nSECRET_TOKEN=xyz\n"))
	if err != nil || len(e) != 2 || e[1].Value != "xyz" {
		t.Fatalf("%+v %v", e, err)
	}
	e, err = ExtractValues("config/qa.yaml", []byte("env:\n  PORT: \"7000\"\n  REF: ${X}\nother: 1\n"))
	if err != nil || len(e) != 1 || e[0].Key != "PORT" || e[0].Value != "7000" {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := ExtractValues("main.go", nil); err == nil {
		t.Fatal("expected error for non-config file")
	}
}

func TestRedactSnippet(t *testing.T) {
	cases := map[string]string{
		`url: postgres://app:hunter2@${DB_HOST}:5432/shop`: `url: …${DB_HOST}…`,
		`DATABASE_URL=${DB_URL}`:                           `DATABASE_URL=${DB_URL}`,
		`password: ${DB_PASSWORD:-s3cr3t}`:                 `password: ${DB_PASSWORD:-…}`,
		`- "redis://:pa55@cache:6379"`:                     `- "redis://:••••@cache:6379"`,
		`  api_key: "abc${SUFFIX}"`:                        `  api_key: …${SUFFIX}…`,
		`$HOME/bin`:                                        `$HOME/bin`,
	}
	for in, want := range cases {
		if got := RedactSnippet(in); got != want {
			t.Errorf("RedactSnippet(%q) = %q want %q", in, got, want)
		}
	}
	refs := FindRefs([]byte("db:\n  url: postgres://u:topsecret@${DB_HOST}/x\n"), "#")
	if len(refs) != 1 || strings.Contains(refs[0].Snippet, "topsecret") || strings.Contains(refs[0].Snippet, "postgres") {
		t.Fatalf("refs = %+v", refs)
	}
}

func TestComposeInfraEnvIsNotProjectConfig(t *testing.T) {
	for img, want := range map[string]bool{
		"postgres:16-alpine": true, "bitnami/kafka:3.7": true, "confluentinc/cp-kafka:7.6.0": true,
		"docker.io/library/redis@sha256:abc": true, "localhost:5000/minio/minio": true, "mailhog/mailhog": true,
		"myorg/orders-api:1.0": false, "node:20": false, "": false,
	} {
		if got := IsInfraImage(img); got != want {
			t.Errorf("IsInfraImage(%q) = %v", img, got)
		}
	}
	data := []byte(`services:
  db:
    image: postgres:16
    environment:
      POSTGRES_USER: shop
      POSTGRES_PASSWORD: ${DB_PASSWORD:-x}
  kafka:
    image: bitnami/kafka:3.7
    environment:
      - KAFKA_CFG_NODE_ID=0
  api:
    image: myorg/api
    environment:
      API_MODE: dev
`)
	refs := yamlRefs("docker-compose.yml", data)
	names := map[string]string{}
	for _, r := range refs {
		names[r.Name] = r.Kind
	}
	for _, n := range []string{"POSTGRES_USER", "POSTGRES_PASSWORD", "KAFKA_CFG_NODE_ID"} {
		if _, ok := names[n]; ok {
			t.Errorf("%s must not be discovered", n)
		}
	}
	if names["DB_PASSWORD"] != domain.RefReference || names["API_MODE"] != domain.RefDefinition {
		t.Errorf("refs = %v", names)
	}
}

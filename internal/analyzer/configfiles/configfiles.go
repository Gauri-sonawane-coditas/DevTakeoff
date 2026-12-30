// Package configfiles discovers variables in .env, YAML, JSON and TOML files
// and suggests infrastructure dependencies from docker-compose files.
package configfiles

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// MaxFileSize is the largest config file that is read.
const MaxFileSize = 1 << 20

// Analyzer analyzes configuration files. It applies to every project.
type Analyzer struct{}

// New returns the config file analyzer.
func New() *Analyzer { return &Analyzer{} }

// Name implements analyzer.Analyzer.
func (*Analyzer) Name() string { return "config-files" }

// Detect always applies.
func (*Analyzer) Detect([]string) bool { return true }

var skipFiles = map[string]bool{
	"package-lock.json": true, "npm-shrinkwrap.json": true, "yarn.lock": true, "pnpm-lock.yaml": true,
	"composer.lock": true, "Cargo.lock": true, "go.sum": true, "tsconfig.json": true,
	"tsconfig.app.json": true, "tsconfig.node.json": true, "jsconfig.json": true,
	// API descriptions, usually generated: big, and never configuration.
	"swagger.json": true, "swagger.yaml": true, "swagger.yml": true,
	"openapi.json": true, "openapi.yaml": true, "openapi.yml": true,
}

// Format returns the config format of a file path, or "" if not a config file.
func Format(p string) string {
	base := path.Base(p)
	lower := strings.ToLower(base)
	switch {
	case skipFiles[base] || strings.HasSuffix(lower, ".min.json"):
		return ""
	case lower == ".env" || strings.HasPrefix(lower, ".env.") || strings.HasSuffix(lower, ".env"):
		return domain.MethodDotenv
	case strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml"):
		return domain.MethodYAML
	case strings.HasSuffix(lower, ".json"):
		return domain.MethodJSON
	case strings.HasSuffix(lower, ".toml"):
		return domain.MethodTOML
	}
	return ""
}

// IsCompose reports whether p is a docker-compose file.
func IsCompose(p string) bool {
	b := strings.ToLower(path.Base(p))
	return (strings.HasPrefix(b, "docker-compose") || strings.HasPrefix(b, "compose")) &&
		(strings.HasSuffix(b, ".yml") || strings.HasSuffix(b, ".yaml"))
}

// Analyze implements analyzer.Analyzer.
func (a *Analyzer) Analyze(ctx context.Context, root string, files []string) (*domain.Analysis, error) {
	out := &domain.Analysis{}
	composeSeen := false
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		format := Format(f)
		if format == "" {
			continue
		}
		abs := filepath.Join(root, filepath.FromSlash(f))
		st, err := os.Stat(abs)
		if err != nil {
			continue
		}
		if st.Size() > MaxFileSize {
			out.Warnings = append(out.Warnings, fmt.Sprintf("skipped %s: larger than %d bytes", f, MaxFileSize))
			continue
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("cannot read %s: %v", f, err))
			continue
		}
		var refs []domain.VarRef
		switch format {
		case domain.MethodDotenv:
			refs = dotenvRefs(f, data, out)
		case domain.MethodYAML:
			refs = yamlRefs(f, data)
			if IsCompose(f) {
				composeSeen = true
				out.Dependencies = append(out.Dependencies, composeDependencies(f, data)...)
			}
		case domain.MethodJSON:
			refs = jsonRefs(f, data, out)
		case domain.MethodTOML:
			refs = tomlRefs(f, data)
		}
		names := map[string]bool{}
		for _, r := range refs {
			names[r.Name] = true
		}
		cf := domain.ConfigFile{Path: f, Format: format, VariableCount: len(names)}
		if k := EnvKeyFor(f); k != "" {
			cf.EnvKey = &k
		}
		out.ConfigFiles = append(out.ConfigFiles, cf)
		out.Refs = append(out.Refs, refs...)
	}
	if composeSeen {
		out.Stack = append(out.Stack, domain.StackItem{Name: "Docker Compose", Kind: domain.StackInfra, Evidence: "docker-compose file"})
	}
	for _, d := range out.Dependencies {
		out.Stack = append(out.Stack, domain.StackItem{Name: d.Kind, Kind: domain.StackInfra, Evidence: d.Evidence})
	}
	return out, nil
}

// ExtractValues returns every KEY=VALUE definition in a config file,
// including secret values, for importing into an environment. Dotenv files
// contribute all entries; YAML/JSON/TOML contribute env-like blocks only.
func ExtractValues(file string, data []byte) ([]Entry, error) {
	switch Format(file) {
	case domain.MethodDotenv:
		entries, _ := ParseDotenv(data)
		return entries, nil
	case domain.MethodJSON:
		return JSONEnvEntries(data)
	case domain.MethodYAML:
		var out []Entry
		for _, l := range ParseYAMLLines(data) {
			if len(l.Path) == 0 || !isEnvKey(l.Path[len(l.Path)-1]) {
				continue
			}
			if l.IsItem && l.Key == "" {
				if k, v, ok := strings.Cut(l.Value, "="); ok && dotenvKeyRe.MatchString(k) {
					out = append(out, Entry{Key: k, Value: v, Line: l.Line})
				}
			} else if !l.IsItem && l.Key != "" && dotenvKeyRe.MatchString(l.Key) && !strings.Contains(l.Value, "${") {
				out = append(out, Entry{Key: l.Key, Value: l.Value, Line: l.Line})
			}
		}
		return out, nil
	case domain.MethodTOML:
		var out []Entry
		for _, e := range ParseTOMLLines(data) {
			sec := strings.ToLower(e.Section)
			if i := strings.LastIndexByte(sec, '.'); i >= 0 {
				sec = sec[i+1:]
			}
			if isEnvKey(sec) && dotenvKeyRe.MatchString(e.Key) {
				out = append(out, Entry{Key: e.Key, Value: e.Value, Line: e.Line})
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("%s is not a supported config file", file)
}

func definition(file, method, key, value string, line int, snippetPrefix string) domain.VarRef {
	ref := domain.VarRef{
		Name: key, Kind: domain.RefDefinition, Method: method, File: file, Line: line, Column: 1,
		HasValue: value != "",
	}
	if domain.IsSecretName(key) {
		ref.Snippet = snippetPrefix + key + "=" + domain.MaskedValue
	} else {
		v := value
		ref.Value = &v
		shown := domain.MaskURLPasswords(value)
		if len(shown) > 120 {
			shown = shown[:120] + "…"
		}
		ref.Snippet = snippetPrefix + key + "=" + shown
	}
	return ref
}

func dotenvRefs(file string, data []byte, out *domain.Analysis) []domain.VarRef {
	entries, warnings := ParseDotenv(data)
	for _, w := range warnings {
		out.Warnings = append(out.Warnings, file+": "+w)
	}
	refs := make([]domain.VarRef, 0, len(entries))
	for _, e := range entries {
		refs = append(refs, definition(file, domain.MethodDotenv, e.Key, e.Value, e.Line, ""))
	}
	return refs
}

func fileRefs(file, method string, data []byte, comment string) []domain.VarRef {
	var refs []domain.VarRef
	for _, r := range FindRefs(data, comment) {
		refs = append(refs, domain.VarRef{
			Name: r.Name, Kind: domain.RefReference, Method: method, File: file,
			Line: r.Line, Column: r.Column, Snippet: r.Snippet, HasDefault: r.HasDefault,
		})
	}
	return refs
}

func yamlRefs(file string, data []byte) []domain.VarRef {
	refs := fileRefs(file, domain.MethodYAML, data, "#")
	var infra map[string]bool
	if IsCompose(file) {
		infra = composeInfraServices(data)
	}
	for _, l := range ParseYAMLLines(data) {
		if len(l.Path) == 0 {
			continue
		}
		if len(l.Path) >= 2 && l.Path[0] == "services" && infra[l.Path[1]] {
			// environment: of an infrastructure container configures that
			// container, not the project (its ${VAR} references still count).
			continue
		}
		parent := strings.ToLower(l.Path[len(l.Path)-1])
		if !isEnvKey(parent) {
			continue
		}
		switch {
		case l.IsItem && l.Key == "" && l.Value != "":
			// - KEY=value
			k, v, _ := strings.Cut(l.Value, "=")
			if dotenvKeyRe.MatchString(k) {
				refs = append(refs, definition(file, domain.MethodYAML, k, v, l.Line, "environment: "))
			}
		case l.IsItem && l.Key == "name" && l.Value != "":
			// Kubernetes style: - name: KEY
			if dotenvKeyRe.MatchString(l.Value) {
				refs = append(refs, definition(file, domain.MethodYAML, l.Value, "", l.Line, "env: "))
			}
		case !l.IsItem && l.Key != "" && l.Key != "value" && l.Key != "valueFrom" && dotenvKeyRe.MatchString(l.Key):
			v := l.Value
			if strings.Contains(v, "${") {
				v = "" // value comes from the host environment
			}
			refs = append(refs, definition(file, domain.MethodYAML, l.Key, v, l.Line, "environment: "))
		}
	}
	return refs
}

func jsonRefs(file string, data []byte, out *domain.Analysis) []domain.VarRef {
	refs := fileRefs(file, domain.MethodJSON, data, "")
	entries, err := JSONEnvEntries(data)
	if err != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf("%s: invalid JSON: %v", file, err))
		return refs
	}
	for _, e := range entries {
		refs = append(refs, definition(file, domain.MethodJSON, e.Key, e.Value, e.Line, "env: "))
	}
	return refs
}

func tomlRefs(file string, data []byte) []domain.VarRef {
	refs := fileRefs(file, domain.MethodTOML, data, "#")
	for _, e := range ParseTOMLLines(data) {
		sec := strings.ToLower(e.Section)
		last := sec
		if i := strings.LastIndexByte(sec, '.'); i >= 0 {
			last = sec[i+1:]
		}
		if isEnvKey(last) && dotenvKeyRe.MatchString(e.Key) {
			refs = append(refs, definition(file, domain.MethodTOML, e.Key, e.Value, e.Line, "["+e.Section+"] "))
		}
	}
	return refs
}

// infraImages are container images whose environment: keys configure the
// container itself (matched on the image's last path component, without tag).
var infraImages = map[string]bool{
	"postgres": true, "mysql": true, "mariadb": true, "redis": true, "kafka": true,
	"zookeeper": true, "mongo": true, "rabbitmq": true, "elasticsearch": true,
	"localstack": true, "minio": true, "mailhog": true,
}

// IsInfraImage reports whether a compose image is known infrastructure,
// e.g. postgres:16-alpine, bitnami/kafka:3.7, confluentinc/cp-kafka:7.6.
func IsInfraImage(image string) bool {
	img := strings.ToLower(strings.TrimSpace(image))
	if i := strings.IndexByte(img, '@'); i >= 0 {
		img = img[:i]
	}
	if i := strings.LastIndexByte(img, ':'); i > strings.LastIndexByte(img, '/') {
		img = img[:i]
	}
	parts := strings.Split(img, "/")
	for _, p := range parts[:len(parts)-1] {
		if p == "confluentinc" {
			return true
		}
	}
	return infraImages[parts[len(parts)-1]]
}

// composeInfraServices returns the compose services whose image is infrastructure.
func composeInfraServices(data []byte) map[string]bool {
	out := map[string]bool{}
	for _, l := range ParseYAMLLines(data) {
		if len(l.Path) == 2 && l.Path[0] == "services" && l.Key == "image" && IsInfraImage(l.Value) {
			out[l.Path[1]] = true
		}
	}
	return out
}

type depKind struct {
	match       []string
	kind        string
	defaultPort int
}

var depKinds = []depKind{
	{[]string{"postgres", "postgis", "timescale"}, domain.DepPostgres, 5432},
	{[]string{"redis", "valkey", "keydb"}, domain.DepRedis, 6379},
	{[]string{"kafka", "redpanda"}, domain.DepKafka, 9092},
	{[]string{"mysql", "mariadb"}, domain.DepMySQL, 3306},
	{[]string{"mongo"}, domain.DepMongoDB, 27017},
}

// composeDependencies turns infra services of a compose file into dependencies.
func composeDependencies(file string, data []byte) []domain.DetectedDependency {
	type svc struct {
		image string
		ports []string
		line  int
	}
	services := map[string]*svc{}
	var order []string
	for _, l := range ParseYAMLLines(data) {
		if len(l.Path) == 1 && l.Path[0] == "services" && l.Key != "" && !l.IsItem {
			if _, ok := services[l.Key]; !ok {
				services[l.Key] = &svc{line: l.Line}
				order = append(order, l.Key)
			}
			continue
		}
		if len(l.Path) < 2 || l.Path[0] != "services" {
			continue
		}
		s := services[l.Path[1]]
		if s == nil {
			continue
		}
		switch {
		case len(l.Path) == 2 && l.Key == "image":
			s.image = l.Value
		case len(l.Path) == 3 && l.Path[2] == "ports" && l.IsItem && l.Key == "":
			s.ports = append(s.ports, l.Value)
		case len(l.Path) == 3 && l.Path[2] == "ports" && l.Key == "published":
			s.ports = append(s.ports, l.Value)
		}
	}
	var deps []domain.DetectedDependency
	for _, name := range order {
		s := services[name]
		probe := strings.ToLower(s.image + " " + name)
		for _, dk := range depKinds {
			if !containsAny(probe, dk.match) {
				continue
			}
			port := dk.defaultPort
			for _, p := range s.ports {
				if hp := hostPort(p); hp > 0 {
					port = hp
					break
				}
			}
			cmd := "docker compose up -d " + name
			if file != "docker-compose.yml" && file != "compose.yml" && file != "docker-compose.yaml" && file != "compose.yaml" {
				cmd = "docker compose -f " + file + " up -d " + name
			}
			deps = append(deps, domain.DetectedDependency{
				Name: name, Kind: dk.kind, Host: "127.0.0.1", Port: port, StartCommand: cmd,
				Evidence: fmt.Sprintf("%s:%d (image %s)", file, s.line, s.image),
			})
			break
		}
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].Name < deps[j].Name })
	return deps
}

// hostPort extracts the host side of a compose port mapping such as
// "5432", "5432:5432", "127.0.0.1:5432:5432" or "6379:6379/tcp".
func hostPort(mapping string) int {
	m := strings.Trim(mapping, `"' `)
	if i := strings.IndexByte(m, '/'); i >= 0 {
		m = m[:i]
	}
	parts := strings.Split(m, ":")
	p := parts[0]
	if len(parts) >= 2 {
		p = parts[len(parts)-2]
	}
	if i := strings.IndexByte(p, '-'); i >= 0 { // ranges: take the first
		p = p[:i]
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return 0
	}
	return n
}

func containsAny(s string, subs []string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

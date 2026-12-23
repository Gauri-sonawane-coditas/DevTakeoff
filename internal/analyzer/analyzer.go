// Package analyzer discovers a project's stack, services, config files and
// environment variables. Language support is pluggable: implement Analyzer
// and register it in Default (or pass it to NewRegistry).
package analyzer

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/analyzer/configfiles"
	"github.com/devtakeoff/devtakeoff/internal/analyzer/golang"
	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// Analyzer analyzes one aspect (usually one language) of a project.
type Analyzer interface {
	// Name identifies the analyzer (e.g. "go").
	Name() string
	// Detect reports whether the analyzer applies to the given file list
	// (slash-separated paths relative to the project root).
	Detect(files []string) bool
	// Analyze inspects the project and returns partial results.
	Analyze(ctx context.Context, root string, files []string) (*domain.Analysis, error)
}

// MaxFiles caps how many files a scan considers.
const MaxFiles = 50000

// skipDirs are never descended into.
var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"testdata": true, "__pycache__": true, "venv": true, "bin": true, "obj": true,
}

// SkipDir reports whether a directory name should be ignored by scans and watchers.
func SkipDir(name string) bool {
	return skipDirs[name] || (strings.HasPrefix(name, ".") && name != ".")
}

// Scan lists the project's files (relative, slash separated), skipping heavy
// and hidden directories. Hidden files are skipped except .env files.
func Scan(ctx context.Context, root string) ([]string, []string, error) {
	var files, warnings []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			warnings = append(warnings, fmt.Sprintf("skipped %s: %v", p, err))
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && SkipDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(name, ".env") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		if len(files) >= MaxFiles {
			warnings = append(warnings, fmt.Sprintf("file limit (%d) reached; remaining files were not analyzed", MaxFiles))
			return filepath.SkipAll
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, warnings, err
	}
	sort.Strings(files)
	return files, warnings, nil
}

// Registry runs a set of analyzers and merges their results.
type Registry struct {
	analyzers []Analyzer
}

// NewRegistry builds a registry.
func NewRegistry(analyzers ...Analyzer) *Registry {
	return &Registry{analyzers: analyzers}
}

// Default returns the registry with all built-in analyzers.
func Default() *Registry {
	return NewRegistry(golang.New(), configfiles.New(), toolsAnalyzer{})
}

// Analyze scans root and runs every applicable analyzer.
func (r *Registry) Analyze(ctx context.Context, root string) (*domain.Analysis, error) {
	st, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("stat project: %w", err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}
	files, warnings, err := Scan(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("scan project: %w", err)
	}
	out := &domain.Analysis{Warnings: warnings}
	for _, a := range r.analyzers {
		if !a.Detect(files) {
			continue
		}
		res, err := a.Analyze(ctx, root, files)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s analyzer: %v", a.Name(), err))
			continue
		}
		merge(out, res)
	}
	postProcess(out)
	return out, nil
}

func merge(dst, src *domain.Analysis) {
	if src == nil {
		return
	}
	dst.Stack = append(dst.Stack, src.Stack...)
	dst.ConfigFiles = append(dst.ConfigFiles, src.ConfigFiles...)
	dst.Services = append(dst.Services, src.Services...)
	dst.Dependencies = append(dst.Dependencies, src.Dependencies...)
	dst.Refs = append(dst.Refs, src.Refs...)
	dst.Dynamic = append(dst.Dynamic, src.Dynamic...)
	dst.Warnings = append(dst.Warnings, src.Warnings...)
}

// postProcess infers service ports from dotenv values and makes the output
// deterministic.
func postProcess(a *domain.Analysis) {
	// Candidate values from definitions. Shared files win over env-specific
	// ones (base config), and real files win over examples.
	type cand struct {
		value string
		rank  int
	}
	rank := func(file string) int {
		switch {
		case configfiles.EnvKeyFor(file) == "" && !isExampleFile(file):
			return 0
		case configfiles.EnvKeyFor(file) == "":
			return 1
		case configfiles.EnvKeyFor(file) == configfiles.EnvDev:
			return 2
		}
		return 3
	}
	values := map[string]cand{}
	for _, ref := range a.Refs {
		if ref.Kind != domain.RefDefinition || ref.Value == nil || *ref.Value == "" {
			continue
		}
		r := rank(ref.File)
		if c, ok := values[ref.Name]; !ok || r < c.rank {
			values[ref.Name] = cand{*ref.Value, r}
		}
	}
	for i := range a.Services {
		s := &a.Services[i]
		if s.Port != nil || len(s.PortVars) == 0 {
			continue
		}
		vars := append([]string(nil), s.PortVars...)
		token := strings.ToUpper(strings.NewReplacer("-", "_", " ", "_").Replace(s.Name))
		sort.SliceStable(vars, func(x, y int) bool {
			return strings.Contains(vars[x], token) && !strings.Contains(vars[y], token)
		})
		for _, v := range vars {
			if c, ok := values[v]; ok {
				if n, err := strconv.Atoi(strings.TrimSpace(c.value)); err == nil && n > 0 && n < 65536 {
					s.Port = &n
					s.PortEnv = v
					break
				}
			}
		}
		if s.PortEnv == "" {
			s.PortEnv = vars[0]
		}
	}
	// Dedupe stack items by name+kind.
	seen := map[string]bool{}
	var stack []domain.StackItem
	for _, s := range a.Stack {
		k := s.Kind + "|" + s.Name
		if seen[k] {
			continue
		}
		seen[k] = true
		stack = append(stack, s)
	}
	a.Stack = stack
	sort.SliceStable(a.Refs, func(i, j int) bool {
		if a.Refs[i].Name != a.Refs[j].Name {
			return a.Refs[i].Name < a.Refs[j].Name
		}
		if a.Refs[i].File != a.Refs[j].File {
			return a.Refs[i].File < a.Refs[j].File
		}
		return a.Refs[i].Line < a.Refs[j].Line
	})
	sort.SliceStable(a.ConfigFiles, func(i, j int) bool { return a.ConfigFiles[i].Path < a.ConfigFiles[j].Path })
	sort.SliceStable(a.Services, func(i, j int) bool { return a.Services[i].Name < a.Services[j].Name })
	sort.SliceStable(a.Dependencies, func(i, j int) bool { return a.Dependencies[i].Name < a.Dependencies[j].Name })
}

func isExampleFile(p string) bool {
	b := strings.ToLower(path.Base(p))
	return strings.Contains(b, "example") || strings.Contains(b, "sample") || strings.Contains(b, "template") || strings.HasSuffix(b, ".dist")
}

// toolsAnalyzer reports non-Go project files so developers see the full
// picture even for languages without a dedicated analyzer yet.
type toolsAnalyzer struct{}

func (toolsAnalyzer) Name() string               { return "tools" }
func (toolsAnalyzer) Detect(files []string) bool { return true }

func (toolsAnalyzer) Analyze(_ context.Context, _ string, files []string) (*domain.Analysis, error) {
	out := &domain.Analysis{}
	add := func(name, kind, evidence string) {
		out.Stack = append(out.Stack, domain.StackItem{Name: name, Kind: kind, Evidence: evidence})
	}
	for _, f := range files {
		base := path.Base(f)
		switch {
		case base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") || strings.HasSuffix(base, ".Dockerfile"):
			add("Docker", domain.StackInfra, f)
		case base == "Makefile" || base == "makefile" || base == "GNUmakefile":
			add("Make", domain.StackTool, f)
		case base == "package.json":
			add("Node.js", domain.StackLanguage, f+" (no Node analyzer yet; services must be added manually)")
		case base == "requirements.txt" || base == "pyproject.toml" || base == "Pipfile":
			add("Python", domain.StackLanguage, f+" (no Python analyzer yet; services must be added manually)")
		case base == "Cargo.toml":
			add("Rust", domain.StackLanguage, f+" (no Rust analyzer yet)")
		case base == "pom.xml" || base == "build.gradle" || base == "build.gradle.kts":
			add("Java", domain.StackLanguage, f+" (no JVM analyzer yet)")
		case base == "Procfile":
			add("Procfile", domain.StackTool, f)
		}
	}
	return out, nil
}

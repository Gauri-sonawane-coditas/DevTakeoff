// Package golang analyzes Go projects: go.mod files, main packages (services)
// and environment variable usage via go/parser + go/ast.
package golang

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// MaxFileSize is the largest Go file that is parsed.
const MaxFileSize = 2 << 20

// Analyzer is the Go language analyzer.
type Analyzer struct{}

// New returns a Go analyzer.
func New() *Analyzer { return &Analyzer{} }

// Name implements analyzer.Analyzer.
func (*Analyzer) Name() string { return "go" }

// Detect reports whether the project has a go.mod or Go files.
func (*Analyzer) Detect(files []string) bool {
	for _, f := range files {
		if path.Base(f) == "go.mod" || strings.HasSuffix(f, ".go") {
			return true
		}
	}
	return false
}

// Module is a parsed go.mod file.
type Module struct {
	Dir       string // relative dir of go.mod ("." for root)
	Path      string
	GoVersion string
	Requires  []string
}

// ParseGoMod extracts the module path, go version and required modules.
func ParseGoMod(data []byte) Module {
	var m Module
	inRequire := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch {
		case inRequire:
			if line == ")" {
				inRequire = false
				continue
			}
			if f := strings.Fields(line); len(f) >= 1 {
				m.Requires = append(m.Requires, strings.Trim(f[0], `"`))
			}
		case strings.HasPrefix(line, "module "):
			m.Path = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "module ")), `"`)
		case strings.HasPrefix(line, "go "):
			m.GoVersion = strings.TrimSpace(strings.TrimPrefix(line, "go "))
		case strings.HasPrefix(line, "require ("), line == "require(":
			inRequire = true
		case strings.HasPrefix(line, "require "):
			if f := strings.Fields(strings.TrimPrefix(line, "require ")); len(f) >= 1 {
				m.Requires = append(m.Requires, strings.Trim(f[0], `"`))
			}
		}
	}
	return m
}

type knownLib struct {
	prefix string
	name   string
	kind   string
}

var knownLibs = []knownLib{
	{"github.com/gin-gonic/gin", "Gin", domain.StackFramework},
	{"github.com/labstack/echo", "Echo", domain.StackFramework},
	{"github.com/gofiber/fiber", "Fiber", domain.StackFramework},
	{"github.com/go-chi/chi", "chi", domain.StackFramework},
	{"github.com/gorilla/mux", "Gorilla Mux", domain.StackFramework},
	{"google.golang.org/grpc", "gRPC", domain.StackFramework},
	{"github.com/grpc-ecosystem/grpc-gateway", "gRPC-Gateway", domain.StackFramework},
	{"github.com/spf13/cobra", "Cobra", domain.StackFramework},
	{"gorm.io/gorm", "GORM", domain.StackFramework},
	{"github.com/spf13/viper", "Viper", domain.StackConfigLibrary},
	{"github.com/kelseyhightower/envconfig", "envconfig", domain.StackConfigLibrary},
	{"github.com/joho/godotenv", "godotenv", domain.StackConfigLibrary},
	{"github.com/knadh/koanf", "koanf", domain.StackConfigLibrary},
	{"github.com/ilyakaznacheev/cleanenv", "cleanenv", domain.StackConfigLibrary},
	{"github.com/caarlos0/env", "caarlos0/env", domain.StackConfigLibrary},
	{"github.com/sethvargo/go-envconfig", "go-envconfig", domain.StackConfigLibrary},
	{"github.com/jackc/pgx", "pgx (PostgreSQL)", domain.StackTool},
	{"github.com/lib/pq", "pq (PostgreSQL)", domain.StackTool},
	{"github.com/go-sql-driver/mysql", "MySQL driver", domain.StackTool},
	{"github.com/redis/go-redis", "go-redis", domain.StackTool},
	{"github.com/go-redis/redis", "go-redis", domain.StackTool},
	{"github.com/segmentio/kafka-go", "kafka-go", domain.StackTool},
	{"github.com/IBM/sarama", "Sarama (Kafka)", domain.StackTool},
	{"github.com/Shopify/sarama", "Sarama (Kafka)", domain.StackTool},
	{"github.com/confluentinc/confluent-kafka-go", "Confluent Kafka", domain.StackTool},
	{"go.mongodb.org/mongo-driver", "MongoDB driver", domain.StackTool},
}

// pkgInfo groups the files of one package in one directory.
type pkgInfo struct {
	dir        string // relative, slash separated
	name       string
	importPath string
	files      []*fileInfo
}

type fileInfo struct {
	rel   string
	ast   *ast.File
	src   []byte
	lines []string
}

// wrapper describes a function that forwards one of its parameters to an
// env lookup, e.g. func getEnv(key, def string) string.
type wrapper struct {
	paramIndex int
	method     string
	hasDefault bool
}

type analysis struct {
	fset     *token.FileSet
	modules  []Module
	pkgs     []*pkgInfo
	consts   map[string]string  // "importpath.Name" -> value
	wrappers map[string]wrapper // "importpath.Func" -> wrapper
	out      *domain.Analysis
}

// Analyze implements analyzer.Analyzer.
func (a *Analyzer) Analyze(ctx context.Context, root string, files []string) (*domain.Analysis, error) {
	an := &analysis{
		fset:     token.NewFileSet(),
		consts:   map[string]string{},
		wrappers: map[string]wrapper{},
		out:      &domain.Analysis{},
	}
	an.loadModules(root, files)
	if err := an.parse(ctx, root, files); err != nil {
		return nil, err
	}
	an.collectConsts()
	an.collectWrappers()
	services := an.detectServices()
	an.findEnvUsage(services)
	an.out.Services = services
	return an.out, nil
}

func (an *analysis) loadModules(root string, files []string) {
	var versions []string
	for _, f := range files {
		if path.Base(f) != "go.mod" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			an.out.Warnings = append(an.out.Warnings, fmt.Sprintf("cannot read %s: %v", f, err))
			continue
		}
		m := ParseGoMod(data)
		m.Dir = path.Dir(f)
		an.modules = append(an.modules, m)
		if m.GoVersion != "" {
			versions = append(versions, m.GoVersion)
		}
		for _, req := range m.Requires {
			for _, lib := range knownLibs {
				if strings.HasPrefix(req, lib.prefix) {
					an.out.Stack = append(an.out.Stack, domain.StackItem{Name: lib.name, Kind: lib.kind, Evidence: f + ": " + req})
				}
			}
		}
	}
	// Deepest module first so lookups find the nearest go.mod.
	sort.Slice(an.modules, func(i, j int) bool { return len(an.modules[i].Dir) > len(an.modules[j].Dir) })
	item := domain.StackItem{Name: "Go", Kind: domain.StackLanguage, Evidence: "*.go files"}
	if len(an.modules) > 0 {
		item.Evidence = "go.mod"
		if len(an.modules) > 1 {
			item.Evidence = fmt.Sprintf("%d go.mod files", len(an.modules))
		}
	}
	if len(versions) > 0 {
		sort.Strings(versions)
		item.Version = versions[len(versions)-1]
	}
	an.out.Stack = append([]domain.StackItem{item}, an.out.Stack...)
}

func (an *analysis) moduleFor(dir string) (Module, bool) {
	for _, m := range an.modules {
		if m.Dir == "." || dir == m.Dir || strings.HasPrefix(dir, m.Dir+"/") {
			return m, true
		}
	}
	return Module{}, false
}

func (an *analysis) importPathFor(dir string) string {
	m, ok := an.moduleFor(dir)
	if !ok {
		return "local/" + dir
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(dir, m.Dir), "/")
	if m.Dir == "." {
		rel = dir
	}
	if rel == "." || rel == "" {
		return m.Path
	}
	return m.Path + "/" + rel
}

func (an *analysis) parse(ctx context.Context, root string, files []string) error {
	byKey := map[string]*pkgInfo{}
	for _, f := range files {
		if !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		abs := filepath.Join(root, filepath.FromSlash(f))
		st, err := os.Stat(abs)
		if err != nil || st.Size() > MaxFileSize {
			continue
		}
		src, err := os.ReadFile(abs)
		if err != nil {
			an.out.Warnings = append(an.out.Warnings, fmt.Sprintf("cannot read %s: %v", f, err))
			continue
		}
		file, err := parser.ParseFile(an.fset, f, src, parser.SkipObjectResolution)
		if err != nil {
			// Skip files that do not parse; keep analyzing the rest.
			an.out.Warnings = append(an.out.Warnings, fmt.Sprintf("skipped %s: syntax error: %v", f, firstLine(err.Error())))
			continue
		}
		dir := path.Dir(f)
		k := dir + "|" + file.Name.Name
		p := byKey[k]
		if p == nil {
			p = &pkgInfo{dir: dir, name: file.Name.Name, importPath: an.importPathFor(dir)}
			byKey[k] = p
			an.pkgs = append(an.pkgs, p)
		}
		p.files = append(p.files, &fileInfo{rel: f, ast: file, src: src, lines: strings.Split(string(src), "\n")})
	}
	sort.Slice(an.pkgs, func(i, j int) bool { return an.pkgs[i].dir < an.pkgs[j].dir })
	return nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// importNames maps local import names to import paths for a file.
func importNames(f *ast.File) (names map[string]string, dotImports []string) {
	names = map[string]string{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		local := path.Base(p)
		if imp.Name != nil {
			local = imp.Name.Name
		}
		switch local {
		case "_":
			continue
		case ".":
			dotImports = append(dotImports, p)
			continue
		}
		names[local] = p
	}
	return names, dotImports
}

// collectConsts records string constants (package-level and local) per
// package, folding concatenations of other constants until a fixpoint.
func (an *analysis) collectConsts() {
	type pending struct {
		key  string
		expr ast.Expr
		pkg  *pkgInfo
		imps map[string]string
	}
	var todo []pending
	for _, p := range an.pkgs {
		for _, f := range p.files {
			imps, _ := importNames(f.ast)
			ast.Inspect(f.ast, func(n ast.Node) bool {
				gd, ok := n.(*ast.GenDecl)
				if !ok || gd.Tok != token.CONST {
					return true
				}
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, name := range vs.Names {
						if i < len(vs.Values) {
							todo = append(todo, pending{p.importPath + "." + name.Name, vs.Values[i], p, imps})
						}
					}
				}
				return true
			})
		}
	}
	for changed := true; changed; {
		changed = false
		for _, t := range todo {
			if _, done := an.consts[t.key]; done {
				continue
			}
			if v, ok := an.resolveString(t.expr, t.pkg, t.imps); ok {
				an.consts[t.key] = v
				changed = true
			}
		}
	}
}

// resolveString statically evaluates a string expression made of literals,
// constants (same or imported package) and + concatenation.
func (an *analysis) resolveString(e ast.Expr, p *pkgInfo, imps map[string]string) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.ParenExpr:
		return an.resolveString(x.X, p, imps)
	case *ast.Ident:
		v, ok := an.consts[p.importPath+"."+x.Name]
		return v, ok
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			if ip, ok := imps[id.Name]; ok {
				v, ok := an.consts[ip+"."+x.Sel.Name]
				return v, ok
			}
		}
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		l, ok1 := an.resolveString(x.X, p, imps)
		r, ok2 := an.resolveString(x.Y, p, imps)
		return l + r, ok1 && ok2
	}
	return "", false
}

// envCall classifies a call as a direct env access. It returns the method
// and whether the call is a direct os/syscall call.
func envCallMethod(call *ast.CallExpr, imps map[string]string, dotImports []string) (string, bool) {
	var pkgPath, fn string
	switch f := call.Fun.(type) {
	case *ast.SelectorExpr:
		id, ok := f.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		pkgPath, ok = imps[id.Name]
		if !ok {
			return "", false
		}
		fn = f.Sel.Name
	case *ast.Ident:
		for _, d := range dotImports {
			if d == "os" || d == "syscall" {
				pkgPath, fn = d, f.Name
			}
		}
		if pkgPath == "" {
			return "", false
		}
	default:
		return "", false
	}
	switch {
	case pkgPath == "os" && fn == "Getenv":
		return domain.MethodGetenv, true
	case pkgPath == "os" && fn == "LookupEnv":
		return domain.MethodLookupEnv, true
	case pkgPath == "os" && fn == "Environ":
		return domain.MethodEnviron, true
	case pkgPath == "syscall" && fn == "Getenv":
		return domain.MethodSyscallGetenv, true
	}
	return "", false
}

// collectWrappers finds functions that pass a parameter straight into an env
// lookup so that calls like getEnv("PORT", "8080") are discovered too.
func (an *analysis) collectWrappers() {
	for _, p := range an.pkgs {
		for _, f := range p.files {
			imps, dots := importNames(f.ast)
			for _, decl := range f.ast.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil || fd.Recv != nil {
					continue
				}
				params := paramNames(fd.Type)
				if len(params) == 0 {
					continue
				}
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok || len(call.Args) == 0 {
						return true
					}
					method, ok := envCallMethod(call, imps, dots)
					if !ok || method == domain.MethodEnviron {
						return true
					}
					id, ok := call.Args[0].(*ast.Ident)
					if !ok {
						return true
					}
					for i, pn := range params {
						if pn == id.Name {
							an.wrappers[p.importPath+"."+fd.Name.Name] = wrapper{
								paramIndex: i, method: method, hasDefault: len(params) > 1 || method == domain.MethodLookupEnv,
							}
						}
					}
					return true
				})
			}
		}
	}
}

func paramNames(ft *ast.FuncType) []string {
	var names []string
	if ft.Params == nil {
		return nil
	}
	for _, field := range ft.Params.List {
		if len(field.Names) == 0 {
			names = append(names, "_")
			continue
		}
		for _, n := range field.Names {
			names = append(names, n.Name)
		}
	}
	return names
}

// detectServices finds main packages with a func main.
func (an *analysis) detectServices() []domain.DetectedService {
	var services []domain.DetectedService
	used := map[string]int{}
	for _, p := range an.pkgs {
		if p.name != "main" {
			continue
		}
		var entry string
		for _, f := range p.files {
			for _, d := range f.ast.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == "main" {
					entry = f.rel
				}
			}
		}
		if entry == "" {
			continue
		}
		name := serviceName(p, an)
		used[name]++
		if used[name] > 1 {
			name = strings.ReplaceAll(strings.Trim(p.dir, "/"), "/", "-")
		}
		svc := domain.DetectedService{
			Name:       name,
			Language:   "go",
			WorkDir:    p.dir,
			Command:    "go run .",
			Args:       []string{},
			EntryPoint: entry,
			HealthPath: healthPath(p),
		}
		services = append(services, svc)
	}
	return services
}

func serviceName(p *pkgInfo, an *analysis) string {
	if p.dir == "." {
		if m, ok := an.moduleFor("."); ok && m.Path != "" {
			return path.Base(m.Path)
		}
		return "app"
	}
	return path.Base(p.dir)
}

var healthPaths = []string{"/health", "/healthz", "/livez", "/readyz", "/ready", "/ping"}

func healthPath(p *pkgInfo) string {
	found := map[string]bool{}
	for _, f := range p.files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			// Accept "GET /health" style Go 1.22 patterns too.
			if i := strings.LastIndexByte(s, ' '); i >= 0 {
				s = s[i+1:]
			}
			found[s] = true
			return true
		})
	}
	for _, hp := range healthPaths {
		if found[hp] {
			return hp
		}
	}
	return ""
}

// findEnvUsage walks every file and records env references.
func (an *analysis) findEnvUsage(services []domain.DetectedService) {
	svcFor := func(file string) (int, string) {
		best, bestLen := -1, -1
		dir := path.Dir(file)
		for i, s := range services {
			if s.WorkDir == "." && bestLen < 0 {
				best, bestLen = i, 0
				continue
			}
			if (dir == s.WorkDir || strings.HasPrefix(dir, s.WorkDir+"/")) && len(s.WorkDir) > bestLen {
				best, bestLen = i, len(s.WorkDir)
			}
		}
		if best < 0 {
			return -1, ""
		}
		return best, services[best].Name
	}
	for _, p := range an.pkgs {
		for _, f := range p.files {
			imps, dots := importNames(f.ast)
			defaults := fallbackCalls(f.ast)
			svcIdx, svcName := svcFor(f.rel)
			// Calls inside wrapper bodies use the parameter, which is reported
			// at the call sites instead.
			inWrapper := map[*ast.CallExpr]bool{}
			for _, decl := range f.ast.Decls {
				if fd, ok := decl.(*ast.FuncDecl); ok && fd.Body != nil {
					if _, isW := an.wrappers[p.importPath+"."+fd.Name.Name]; isW && fd.Recv == nil {
						ast.Inspect(fd.Body, func(n ast.Node) bool {
							if c, ok := n.(*ast.CallExpr); ok {
								inWrapper[c] = true
							}
							return true
						})
					}
				}
			}
			ast.Inspect(f.ast, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				pos := an.fset.Position(call.Pos())
				usage := domain.Usage{File: f.rel, Line: pos.Line, Column: pos.Column, Snippet: domain.MaskURLPasswords(snippet(f.lines, pos.Line)), Service: svcName}
				method, direct := envCallMethod(call, imps, dots)
				var keyArg ast.Expr
				hasDefault := false
				switch {
				case direct && method == domain.MethodEnviron:
					usage.Method = method
					an.out.Dynamic = append(an.out.Dynamic, usage)
					return true
				case direct:
					if inWrapper[call] {
						return true
					}
					if len(call.Args) > 0 {
						keyArg = call.Args[0]
					}
					hasDefault = defaults[call]
				default:
					w, wk := an.wrapperFor(call, p, imps)
					if !wk {
						return true
					}
					method = w.method
					if w.paramIndex < len(call.Args) {
						keyArg = call.Args[w.paramIndex]
					}
					hasDefault = w.hasDefault || defaults[call]
				}
				usage.Method = method
				name, ok := "", false
				if keyArg != nil {
					name, ok = an.resolveString(keyArg, p, imps)
				}
				if !ok || name == "" {
					an.out.Dynamic = append(an.out.Dynamic, usage)
					return true
				}
				an.out.Refs = append(an.out.Refs, domain.VarRef{
					Name: name, Kind: domain.RefReference, Method: method, File: f.rel,
					Line: pos.Line, Column: pos.Column, Snippet: usage.Snippet, Service: svcName, HasDefault: hasDefault,
				})
				if svcIdx >= 0 && strings.HasSuffix(name, "PORT") {
					s := &services[svcIdx]
					if !contains(s.PortVars, name) {
						s.PortVars = append(s.PortVars, name)
					}
				}
				return true
			})
		}
	}
}

func (an *analysis) wrapperFor(call *ast.CallExpr, p *pkgInfo, imps map[string]string) (wrapper, bool) {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		w, ok := an.wrappers[p.importPath+"."+f.Name]
		return w, ok
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			if ip, ok := imps[id.Name]; ok {
				w, ok := an.wrappers[ip+"."+f.Sel.Name]
				return w, ok
			}
		}
	}
	return wrapper{}, false
}

// fallbackCalls finds env calls whose result gets a fallback value, e.g.
//
//	v := os.Getenv("X"); if v == "" { v = "default" }
//	v, ok := os.LookupEnv("X"); if !ok { v = "default" }
//
// A branch that panics, exits or calls log.Fatal is treated as "required".
func fallbackCalls(f *ast.File) map[*ast.CallExpr]bool {
	out := map[*ast.CallExpr]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		blk, ok := n.(*ast.BlockStmt)
		if !ok {
			return true
		}
		for i, st := range blk.List {
			switch s := st.(type) {
			case *ast.AssignStmt:
				call, lhs := assignedCall(s)
				if call == nil {
					continue
				}
				if i+1 < len(blk.List) {
					if ifs, ok := blk.List[i+1].(*ast.IfStmt); ok && mentions(ifs.Cond, lhs) {
						out[call] = branchProvidesDefault(ifs, lhs[0])
					}
				}
			case *ast.IfStmt:
				if as, ok := s.Init.(*ast.AssignStmt); ok {
					if call, lhs := assignedCall(as); call != nil {
						out[call] = branchProvidesDefault(s, lhs[0]) || s.Else != nil && !terminates(s.Else)
					}
				}
			}
		}
		return true
	})
	return out
}

func assignedCall(s *ast.AssignStmt) (*ast.CallExpr, []string) {
	if len(s.Rhs) != 1 {
		return nil, nil
	}
	call, ok := s.Rhs[0].(*ast.CallExpr)
	if !ok {
		return nil, nil
	}
	var names []string
	for _, l := range s.Lhs {
		if id, ok := l.(*ast.Ident); ok {
			names = append(names, id.Name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	return call, names
}

func mentions(e ast.Expr, names []string) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && contains(names, id.Name) {
			found = true
		}
		return !found
	})
	return found
}

func branchProvidesDefault(ifs *ast.IfStmt, target string) bool {
	if terminates(ifs.Body) {
		return false
	}
	assigns := false
	ast.Inspect(ifs.Body, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok {
			for _, l := range as.Lhs {
				if id, ok := l.(*ast.Ident); ok && id.Name == target {
					assigns = true
				}
			}
		}
		if rs, ok := n.(*ast.ReturnStmt); ok && len(rs.Results) > 0 {
			// return "default" style fallbacks
			if _, isLit := rs.Results[0].(*ast.BasicLit); isLit {
				assigns = true
			}
		}
		return true
	})
	return assigns
}

// terminates reports whether a block panics, exits or log.Fatal's.
func terminates(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return !found
		}
		switch f := call.Fun.(type) {
		case *ast.Ident:
			if f.Name == "panic" {
				found = true
			}
		case *ast.SelectorExpr:
			if strings.HasPrefix(f.Sel.Name, "Fatal") || f.Sel.Name == "Exit" || strings.HasPrefix(f.Sel.Name, "Panic") {
				found = true
			}
		}
		return !found
	})
	return found
}

func snippet(lines []string, line int) string {
	if line < 1 || line > len(lines) {
		return ""
	}
	s := strings.TrimSpace(lines[line-1])
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

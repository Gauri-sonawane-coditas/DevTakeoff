package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/analyzer"
	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// ImportInput is the body of POST /api/projects.
type ImportInput struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// ListProjects returns all projects.
func (s *Service) ListProjects(ctx context.Context) ([]domain.Project, error) {
	return s.store.ListProjects(ctx)
}

// GetProject returns a project.
func (s *Service) GetProject(ctx context.Context, id int64) (domain.Project, error) {
	return s.store.GetProject(ctx, id)
}

// ImportProject registers a directory, creates the Dev/UAT/QA environments
// and runs the first analysis. Refused in the read-only hosted demo.
func (s *Service) ImportProject(ctx context.Context, in ImportInput) (domain.Project, error) {
	if err := s.readOnly(); err != nil {
		return domain.Project{}, err
	}
	if s.Team() {
		return domain.Project{}, domain.NewError(domain.ErrForbidden, "IMPORT_PATH_DISABLED",
			"The team server can't read folders from your computer", "Use \"Scan a folder on my computer\" (or add it from git) instead.")
	}
	return s.importProject(ctx, in)
}

func (s *Service) importProject(ctx context.Context, in ImportInput) (domain.Project, error) {
	path, err := s.resolveAllowedPath(in.Path)
	if err != nil {
		return domain.Project{}, err
	}
	if _, err := s.store.GetProjectByPath(ctx, path); err == nil {
		return domain.Project{}, domain.NewError(domain.ErrConflict, "ALREADY_EXISTS", "this project is already imported", "Open it from the project list.")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = filepath.Base(path)
	}
	p := &domain.Project{Name: name, Path: path, Stack: []domain.StackItem{}}
	if err := s.store.CreateProject(ctx, p); err != nil {
		return domain.Project{}, wrapInternal("create project", err)
	}
	var active *int64
	for _, b := range domain.BuiltinEnvs {
		pr := &domain.Profile{ProjectID: p.ID, Name: b.Name, EnvKey: b.EnvKey, Builtin: true, Color: b.Color,
			Description: "Built-in " + b.Name + " environment"}
		if err := s.store.CreateProfile(ctx, pr); err != nil {
			_ = s.store.DeleteProject(ctx, p.ID)
			return domain.Project{}, wrapInternal("create environments", err)
		}
		if active == nil {
			id := pr.ID
			active = &id
		}
	}
	p.ActiveProfileID = active
	if err := s.store.UpdateProject(ctx, *p); err != nil {
		_ = s.store.DeleteProject(ctx, p.ID)
		return domain.Project{}, wrapInternal("activate environment", err)
	}
	if err := s.store.PutSettings(ctx, s.defaultSettings(p.ID)); err != nil {
		_ = s.store.DeleteProject(ctx, p.ID)
		return domain.Project{}, wrapInternal("save settings", err)
	}
	proj, err := s.analyze(ctx, p.ID)
	if err != nil {
		_ = s.store.DeleteProject(ctx, p.ID)
		return domain.Project{}, err
	}
	s.startWatching(ctx, proj)
	return proj, nil
}

// Analyze re-scans a project. Auto-detected services are added; existing
// services keep user edits. New dependencies are added. In hosted mode a
// project can be re-analyzed at most once every 30s.
func (s *Service) Analyze(ctx context.Context, id int64) (domain.Project, error) {
	if s.Hosted() {
		s.rateMu.Lock()
		last, seen := s.lastAnalyze[id]
		if seen && time.Since(last) < HostedAnalyzeEvery {
			s.rateMu.Unlock()
			return domain.Project{}, domain.NewError(domain.ErrRateLimited, "RATE_LIMITED",
				"this project was analyzed moments ago", "Try again in 30 seconds.")
		}
		s.lastAnalyze[id] = time.Now()
		s.rateMu.Unlock()
	}
	return s.analyze(ctx, id)
}

func (s *Service) analyze(ctx context.Context, id int64) (domain.Project, error) {
	s.analyzeMu.Lock()
	defer s.analyzeMu.Unlock()
	p, err := s.store.GetProject(ctx, id)
	if err != nil {
		return p, err
	}
	if _, err := os.Stat(p.Path); err != nil {
		return p, domain.NewError(domain.ErrUnprocessable, "PATH_NOT_FOUND", "the project directory no longer exists", "Remove the project or restore the directory.")
	}
	a, err := s.analyzer.Analyze(ctx, p.Path)
	if err != nil {
		return p, domain.NewError(domain.ErrUnprocessable, "ANALYSIS_FAILED", "could not analyze the project: "+err.Error(), "Check that the directory is readable.")
	}
	for _, w := range a.Warnings {
		s.log.Debug("analysis warning", "project", id, "warning", w)
	}
	stripFileValues(a)
	if err := s.store.SaveAnalysis(ctx, id, a, time.Now().UTC()); err != nil {
		return p, wrapInternal("save analysis", err)
	}
	names := map[string]bool{}
	for _, r := range a.Refs {
		names[r.Name] = true
	}
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	sort.Strings(list)
	if err := s.store.EnsureVariables(ctx, id, list); err != nil {
		return p, wrapInternal("save variables", err)
	}
	if err := s.upsertDetected(ctx, id, a); err != nil {
		return p, err
	}
	if err := s.autoLink(ctx, id, a); err != nil {
		return p, wrapInternal("link env files", err)
	}
	return s.store.GetProject(ctx, id)
}

func (s *Service) upsertDetected(ctx context.Context, projectID int64, a *domain.Analysis) error {
	existing, err := s.store.ListServices(ctx, projectID)
	if err != nil {
		return err
	}
	byEntry, byName := map[string]domain.Service{}, map[string]domain.Service{}
	for _, sv := range existing {
		if sv.EntryPoint != nil {
			byEntry[*sv.EntryPoint] = sv
		}
		byName[sv.Name] = sv
	}
	for _, d := range a.Services {
		if sv, ok := byEntry[d.EntryPoint]; ok {
			if sv.PortEnv == nil && d.PortEnv != "" {
				pe := d.PortEnv
				sv.PortEnv = &pe
				if err := s.store.UpdateService(ctx, sv); err != nil {
					return wrapInternal("update service", err)
				}
			}
			continue
		}
		name := d.Name
		if _, taken := byName[name]; taken {
			continue // a manual service already uses this name; keep the user's
		}
		ep := d.EntryPoint
		sv := domain.Service{
			ProjectID: projectID, Name: name, WorkDir: d.WorkDir, Command: d.Command, Args: d.Args,
			Port: d.Port, AutoDetected: true, EntryPoint: &ep, Env: map[string]string{}, DependsOn: []string{},
		}
		if d.PortEnv != "" {
			pe := d.PortEnv
			sv.PortEnv = &pe
		}
		if d.Port != nil && d.HealthPath != "" {
			u := fmt.Sprintf("http://127.0.0.1:%d%s", *d.Port, d.HealthPath)
			sv.HealthURL = &u
		}
		if err := s.store.CreateService(ctx, &sv); err != nil {
			return wrapInternal("create service", err)
		}
		byName[name] = sv
	}
	deps, err := s.store.ListDependencies(ctx, projectID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, d := range deps {
		have[d.Name] = true
	}
	for _, d := range a.Dependencies {
		if have[d.Name] {
			continue
		}
		dep := domain.Dependency{ProjectID: projectID, Name: d.Name, Kind: d.Kind, Host: d.Host, Port: d.Port, Status: domain.DepUnknown}
		if d.StartCommand != "" {
			c := d.StartCommand
			dep.StartCommand = &c
		}
		if err := s.store.CreateDependency(ctx, &dep); err != nil {
			return wrapInternal("create dependency", err)
		}
	}
	return nil
}

// ProjectDetail returns a project with config files and summary counts.
func (s *Service) ProjectDetail(ctx context.Context, id int64) (domain.ProjectDetail, error) {
	p, err := s.store.GetProject(ctx, id)
	if err != nil {
		return domain.ProjectDetail{}, err
	}
	a, err := s.store.GetAnalysis(ctx, id)
	if err != nil {
		return domain.ProjectDetail{}, err
	}
	d := domain.ProjectDetail{Project: p, ConfigFiles: a.ConfigFiles}
	if d.ConfigFiles == nil {
		d.ConfigFiles = []domain.ConfigFile{}
	}
	svcs, err := s.store.ListServices(ctx, id)
	if err != nil {
		return d, err
	}
	d.Summary.Services = len(svcs)
	for _, sv := range svcs {
		if st := s.runner.Status(id, sv.Name).Status; st == domain.RunRunning || st == domain.RunStarting {
			d.Summary.Running++
		}
	}
	vars, err := s.ListVariables(ctx, id, "", "")
	if err != nil {
		return d, err
	}
	d.Summary.Variables = len(vars)
	for _, v := range vars {
		if v.Status == domain.StatusMissing {
			d.Summary.Missing++
		}
	}
	if rep, err := s.Validate(ctx, id, nil); err == nil {
		d.Summary.Errors, d.Summary.Warnings = rep.Errors, rep.Warnings
	}
	return d, nil
}

// DeleteProject stops the project's processes and removes DevTakeoff's
// metadata. Project files are never touched, except the downloaded copy of a
// cloned project on the team server (it lives in the person's own workspace).
func (s *Service) DeleteProject(ctx context.Context, id int64) error {
	if err := s.readOnly(); err != nil {
		return err
	}
	p, err := s.store.GetProject(ctx, id)
	if err != nil {
		return err
	}
	s.runner.StopProject(id)
	if s.watcher != nil {
		s.watcher.Unwatch(id)
	}
	svcs, _ := s.store.ListServices(ctx, id)
	for _, sv := range svcs {
		s.runner.Forget(id, sv.Name)
	}
	s.runner.Logs().Clear(id, nil)
	if err := s.store.DeleteProject(ctx, id); err != nil {
		return err
	}
	if p.Repo != nil || p.Upload != nil {
		s.removeClone(p.Path)
	}
	return nil
}

// Browse lists sub-directories (for the project picker).
func (s *Service) Browse(ctx context.Context, path string) (domain.FSListing, error) {
	if strings.TrimSpace(path) == "" {
		if len(s.opts.AllowedRoots) > 0 {
			out := domain.FSListing{Path: "", Parent: "", Entries: []domain.FSEntry{}}
			for _, r := range s.opts.AllowedRoots {
				out.Entries = append(out.Entries, domain.FSEntry{Name: r, Path: r, IsDir: true, IsProject: isProjectDir(r)})
			}
			return out, nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return domain.FSListing{}, domain.Invalid("path is required", "")
		}
		path = home
	}
	real, err := s.resolveAllowedPath(path)
	if err != nil {
		return domain.FSListing{}, err
	}
	entries, err := os.ReadDir(real)
	if err != nil {
		return domain.FSListing{}, domain.NewError(domain.ErrForbidden, "PATH_NOT_READABLE", "cannot read this directory", "Check its permissions.")
	}
	out := domain.FSListing{Path: real, Entries: []domain.FSEntry{}}
	if parent := filepath.Dir(real); parent != real && s.pathAllowed(parent) {
		out.Parent = parent
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || analyzer.SkipDir(e.Name()) {
			continue
		}
		p := filepath.Join(real, e.Name())
		out.Entries = append(out.Entries, domain.FSEntry{Name: e.Name(), Path: p, IsDir: true, IsProject: isProjectDir(p)})
	}
	return out, nil
}

func isProjectDir(p string) bool {
	for _, marker := range []string{"go.mod", "package.json", ".git", "docker-compose.yml", "pyproject.toml"} {
		if _, err := os.Stat(filepath.Join(p, marker)); err == nil {
			return true
		}
	}
	return false
}

// Seed imports the given directories when no project exists yet (hosted
// demo). Env-specific files are auto-linked by the analysis.
func (s *Service) Seed(ctx context.Context, paths []string) {
	existing, err := s.store.ListProjects(ctx)
	if err != nil {
		return
	}
	if len(existing) > 0 {
		if !s.Demo() {
			return
		}
		// The hosted demo starts fresh on every boot.
		for _, p := range existing {
			if err := s.store.DeleteProject(ctx, p.ID); err != nil {
				s.log.Warn("reset demo project", "project", p.Name, "err", err)
			}
		}
	}
	for _, path := range paths {
		p, err := s.importProject(ctx, ImportInput{Path: path})
		if err != nil {
			s.log.Warn("seed project import failed", "path", path, "err", err)
			continue
		}
		s.log.Info("seeded demo project", "name", p.Name)
	}
}

// StartWatchers starts file watchers for all projects with watchFiles on.
func (s *Service) StartWatchers(ctx context.Context) {
	projects, err := s.store.ListProjects(ctx)
	if err != nil {
		return
	}
	for _, p := range projects {
		s.startWatching(ctx, p)
	}
}

func (s *Service) startWatching(ctx context.Context, p domain.Project) {
	if s.watcher == nil {
		return
	}
	st, err := s.GetSettings(ctx, p.ID)
	if err != nil || !st.WatchFiles {
		return
	}
	id := p.ID
	if err := s.watcher.Watch(id, p.Path, func(paths []string) { s.onFilesChanged(id, paths) }); err != nil {
		s.log.Warn("file watching unavailable", "project", p.Name, "err", err)
	}
}

// stripFileValues removes values read from project files before the analysis
// is persisted: file values are read live and never stored in SQLite. Only
// documentation files (.env.example, *.sample, *.template) keep their values,
// which feed exampleValue.
func stripFileValues(a *domain.Analysis) {
	for i := range a.Refs {
		r := &a.Refs[i]
		if r.Kind != domain.RefDefinition || isExampleFile(r.File) {
			continue
		}
		r.Value = nil
		r.Snippet = r.Name + "=…"
	}
}

func isExampleFile(p string) bool {
	b := strings.ToLower(filepath.Base(p))
	for _, w := range []string{"example", "sample", "template"} {
		if strings.Contains(b, w) {
			return true
		}
	}
	return false
}

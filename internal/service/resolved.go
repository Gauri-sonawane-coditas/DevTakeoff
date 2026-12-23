package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/analyzer/configfiles"
	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/envdiscovery"
	"github.com/devtakeoff/devtakeoff/internal/resolve"
)

// EventEnvFileChanged is sent when a linked env file changes on disk.
const EventEnvFileChanged = "env-file-changed"

// resolvedEnv is the plaintext view of an environment (memory only).
type resolvedEnv struct {
	values       map[string]resolve.Value
	secret       map[string]bool
	missingFiles []string
}

func (r *resolvedEnv) profileValues() map[string]envdiscovery.ProfileValue {
	out := make(map[string]envdiscovery.ProfileValue, len(r.values))
	for k, v := range r.values {
		out[k] = envdiscovery.ProfileValue{Value: v.Value, Secret: r.secret[k]}
	}
	return out
}

// resolveEnv layers shell < linked files < local values for an environment.
// File values are read from disk (cached) and never persisted.
func (s *Service) resolveEnv(ctx context.Context, p domain.Project, pr domain.Profile) (*resolvedEnv, error) {
	stored, err := s.store.ListProfileVars(ctx, pr.ID)
	if err != nil {
		return nil, err
	}
	meta, err := s.store.ListVariableMeta(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	local := resolve.Layer{Source: domain.SourceLocal, Values: map[string]resolve.Entry{}}
	storedSecret := map[string]bool{}
	for _, v := range stored {
		plain, err := s.sealer.Open(v.SealedValue)
		if err != nil {
			return nil, domain.NewError(domain.ErrUnprocessable, "DECRYPT_FAILED",
				fmt.Sprintf("cannot decrypt the local value of %s", v.Name), "The data dir key file may have changed; re-enter the value.")
		}
		local.Values[v.Name] = resolve.Entry{Value: plain}
		storedSecret[v.Name] = v.Secret
	}
	out := &resolvedEnv{secret: map[string]bool{}}
	var fileLayers []resolve.Layer
	for _, f := range pr.LinkedFiles {
		vals, exists, err := s.files.Read(p.Path, f)
		if err != nil || !exists {
			if err != nil {
				s.log.Warn("linked file unreadable", "project", p.Name, "file", f, "err", err)
			}
			out.missingFiles = append(out.missingFiles, f)
			continue
		}
		fileLayers = append(fileLayers, resolve.Layer{Source: domain.SourceFile, File: f, Values: vals})
	}
	// Shell values only for names the project references or the layers define.
	wanted := map[string]bool{}
	if a, err := s.store.GetAnalysis(ctx, p.ID); err == nil {
		for _, r := range a.Refs {
			wanted[r.Name] = true
		}
	}
	for _, l := range fileLayers {
		for k := range l.Values {
			wanted[k] = true
		}
	}
	for k := range local.Values {
		wanted[k] = true
	}
	shell := resolve.Layer{Source: domain.SourceShell, Values: map[string]resolve.Entry{}}
	var shellEnv []string
	if !s.Hosted() {
		// Never expose the server's own environment in the public demo.
		shellEnv = s.opts.ShellEnv()
	}
	for _, kv := range shellEnv {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !wanted[k] || strings.HasPrefix(k, "DEVTAKEOFF_") {
			continue
		}
		shell.Values[k] = resolve.Entry{Value: v}
	}
	layers := append(append([]resolve.Layer{shell}, fileLayers...), local)
	out.values = resolve.Resolve(layers)
	for name := range out.values {
		var m *domain.VariableMeta
		if mm, ok := meta[name]; ok {
			m = &mm
		}
		out.secret[name] = envdiscovery.IsSecret(name, m, storedSecret[name])
	}
	return out, nil
}

// envValues returns the resolved values of an environment.
func (s *Service) envValues(ctx context.Context, projectID, profileID int64) (map[string]envdiscovery.ProfileValue, error) {
	p, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return nil, err
	}
	r, err := s.resolveEnv(ctx, p, pr)
	if err != nil {
		return nil, err
	}
	return r.profileValues(), nil
}

// ResolvedVariables lists every variable of an environment with its winning
// source. Secret values are masked.
func (s *Service) ResolvedVariables(ctx context.Context, projectID, profileID int64, q string) ([]domain.ResolvedVariable, error) {
	p, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return nil, err
	}
	r, err := s.resolveEnv(ctx, p, pr)
	if err != nil {
		return nil, err
	}
	inv, _, err := s.inventory(ctx, projectID, r.profileValues())
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	invSecret := map[string]bool{}
	for _, v := range inv {
		names[v.Name] = true
		invSecret[v.Name] = v.Secret
	}
	for n := range r.values {
		names[n] = true
	}
	q = strings.ToLower(strings.TrimSpace(q))
	sorted := make([]string, 0, len(names))
	for n := range names {
		if q == "" || strings.Contains(strings.ToLower(n), q) {
			sorted = append(sorted, n)
		}
	}
	sort.Strings(sorted)
	out := make([]domain.ResolvedVariable, 0, len(sorted))
	for _, n := range sorted {
		rv := domain.ResolvedVariable{Name: n, Source: domain.SourceNone, Shadowed: []domain.Shadow{}, Secret: r.secret[n] || invSecret[n]}
		if v, ok := r.values[n]; ok {
			rv.Source, rv.File, rv.Line, rv.HasLocalOverride = v.Source, v.File, v.Line, v.HasLocal
			if v.Shadowed != nil {
				rv.Shadowed = v.Shadowed
			}
			if rv.Secret {
				m := domain.MaskedValue
				rv.Masked = &m
			} else {
				val := domain.MaskURLPasswords(v.Value)
				rv.Value = &val
			}
		}
		out = append(out, rv)
	}
	return out, nil
}

// RevealResolved returns a resolved plaintext value from any source (local mode only).
func (s *Service) RevealResolved(ctx context.Context, projectID, profileID int64, name string) (string, error) {
	if s.secretsOff() {
		return "", errSecretsDisabled()
	}
	p, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return "", err
	}
	r, err := s.resolveEnv(ctx, p, pr)
	if err != nil {
		return "", err
	}
	v, ok := r.values[name]
	if !ok {
		return "", domain.NotFound("variable")
	}
	return v.Value, nil
}

// SetLinkedFiles replaces an environment's ordered linked files.
func (s *Service) SetLinkedFiles(ctx context.Context, projectID, profileID int64, files []string) (domain.Profile, error) {
	if err := s.readOnly(); err != nil {
		return domain.Profile{}, err
	}
	_, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return pr, err
	}
	seen := map[string]bool{}
	clean := []string{}
	for _, f := range files {
		c, err := resolve.CleanRel(f)
		if err != nil {
			if errors.Is(err, resolve.ErrNotDotenv) {
				return pr, domain.Invalid(f+" is not a dotenv file", "Only .env-style files can be linked.")
			}
			return pr, domain.Invalid(f+" must be a path inside the project", "Use a path relative to the project root, e.g. .env.uat")
		}
		if !seen[c] {
			seen[c] = true
			clean = append(clean, c)
		}
	}
	pr.LinkedFiles = clean
	pr.LinksCustomized = true
	if err := s.store.UpdateProfile(ctx, pr); err != nil {
		return pr, err
	}
	return s.store.GetProfile(ctx, pr.ID)
}

// LinkCandidates lists dotenv files that can be linked to an environment.
func (s *Service) LinkCandidates(ctx context.Context, projectID, profileID int64) ([]domain.LinkCandidate, error) {
	p, pr, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return nil, err
	}
	a, err := s.store.GetAnalysis(ctx, projectID)
	if err != nil {
		return nil, err
	}
	linked := map[string]bool{}
	for _, f := range pr.LinkedFiles {
		linked[f] = true
	}
	out := []domain.LinkCandidate{}
	seen := map[string]bool{}
	add := func(file string, count int) {
		if seen[file] {
			return
		}
		seen[file] = true
		c := domain.LinkCandidate{File: file, Linked: linked[file], VariableCount: count}
		if k := configfiles.EnvKeyFor(file); k != "" {
			c.EnvKey = &k
		}
		if st, err := os.Stat(filepath.Join(p.Path, filepath.FromSlash(file))); err == nil && !st.IsDir() {
			c.Exists = true
		}
		out = append(out, c)
	}
	for _, cf := range a.ConfigFiles {
		if cf.Format == domain.MethodDotenv {
			add(cf.Path, cf.VariableCount)
		}
	}
	for _, f := range pr.LinkedFiles {
		add(f, 0)
	}
	return out, nil
}

// autoLink applies the default linking rules to environments the user has
// not customized.
func (s *Service) autoLink(ctx context.Context, projectID int64, a *domain.Analysis) error {
	var files []string
	for _, cf := range a.ConfigFiles {
		if cf.Format == domain.MethodDotenv {
			files = append(files, cf.Path)
		}
	}
	profiles, err := s.store.ListProfiles(ctx, projectID)
	if err != nil {
		return err
	}
	for _, pr := range profiles {
		if pr.LinksCustomized {
			continue
		}
		links := resolve.AutoLink(files, pr.EnvKey)
		if strings.Join(links, "\x00") == strings.Join(pr.LinkedFiles, "\x00") {
			continue
		}
		pr.LinkedFiles = links
		if err := s.store.UpdateProfile(ctx, pr); err != nil {
			return err
		}
	}
	return nil
}

// onFilesChanged handles debounced fsnotify events for a project.
func (s *Service) onFilesChanged(projectID int64, paths []string) {
	ctx := s.bg
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return
	}
	profiles, _ := s.store.ListProfiles(ctx, projectID)
	for _, abs := range paths {
		s.files.Invalidate(abs)
		rel, err := filepath.Rel(p.Path, abs)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		var ids []int64
		for _, pr := range profiles {
			for _, f := range pr.LinkedFiles {
				if f == rel {
					ids = append(ids, pr.ID)
				}
			}
		}
		if len(ids) > 0 {
			s.events.publish(projectID, Event{Type: EventEnvFileChanged, Data: map[string]any{"file": rel, "profileIds": ids}})
		}
	}
	if len(paths) > 0 {
		s.markStale(projectID, paths[len(paths)-1])
	}
}

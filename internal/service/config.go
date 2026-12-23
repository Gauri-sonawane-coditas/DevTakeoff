package service

import (
	"context"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/effective"
	"github.com/devtakeoff/devtakeoff/internal/resolve"
	"github.com/devtakeoff/devtakeoff/internal/store"
)

// execEnv returns execution-affecting variables whose value comes from a
// project file or a local value (shell values are the user's own).
func (r *resolvedEnv) execEnv() map[string]string {
	out := map[string]string{}
	for name, v := range r.values {
		if domain.IsExecAffecting(name) && (v.Source == domain.SourceFile || v.Source == domain.SourceLocal) {
			out[name] = v.Value
		}
	}
	return out
}

// effectiveConfig resolves base services/dependencies with the overrides of
// pr and fills commandHash/commandApproved (per effective command, including
// execution-affecting env) and runtimes. r may be nil (resolved here).
func (s *Service) effectiveConfig(ctx context.Context, p domain.Project, pr domain.Profile, r *resolvedEnv) (domain.EffectiveConfig, error) {
	if r == nil {
		var err error
		if r, err = s.resolveEnv(ctx, p, pr); err != nil {
			return domain.EffectiveConfig{}, err
		}
	}
	vals := plainMap(r.profileValues())
	execEnv := r.execEnv()
	svcs, err := s.store.ListServices(ctx, p.ID)
	if err != nil {
		return domain.EffectiveConfig{}, err
	}
	deps, err := s.store.ListDependencies(ctx, p.ID)
	if err != nil {
		return domain.EffectiveConfig{}, err
	}
	sov, err := s.store.ListServiceOverrides(ctx, pr.ID)
	if err != nil {
		return domain.EffectiveConfig{}, err
	}
	dov, err := s.store.ListDependencyOverrides(ctx, pr.ID)
	if err != nil {
		return domain.EffectiveConfig{}, err
	}
	ec := effective.Resolve(pr, svcs, deps, sov, dov, vals)
	for i := range ec.Services {
		es := &ec.Services[i]
		es.CommandHash = effective.ServiceHash(es.Service, execEnv)
		ok, err := s.store.IsApproved(ctx, store.ApprovalService, es.ID, es.CommandHash)
		if err != nil {
			return ec, err
		}
		es.CommandApproved = ok
		es.Runtime = s.runner.Status(p.ID, es.Name)
		if es.Runtime.EnvHash != nil && es.Runtime.ProfileID == pr.ID {
			es.Runtime.EnvStale = *es.Runtime.EnvHash != resolve.Hash(effective.LaunchEnv(*es, vals))
		}
	}
	for i := range ec.Dependencies {
		ed := &ec.Dependencies[i]
		ed.WorkDir = "."
		ed.CommandHash = effective.DependencyHash(ed.Dependency, execEnv)
		ok, err := s.store.IsApproved(ctx, store.ApprovalDependency, ed.ID, ed.CommandHash)
		if err != nil {
			return ec, err
		}
		ed.CommandApproved = ok
	}
	return ec, nil
}

// envContext loads project, environment (requested or active), its decrypted
// values and the effective config.
type envContext struct {
	project domain.Project
	profile domain.Profile
	r       *resolvedEnv
	vals    map[string]string
	secrets []string
	ec      domain.EffectiveConfig
}

func (s *Service) loadEnv(ctx context.Context, projectID int64, profileID *int64) (*envContext, error) {
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	pr, err := s.profileFor(ctx, p, profileID)
	if err != nil {
		return nil, err
	}
	r, err := s.resolveEnv(ctx, p, pr)
	if err != nil {
		return nil, err
	}
	raw := r.profileValues()
	vals := plainMap(raw)
	ec, err := s.effectiveConfig(ctx, p, pr, r)
	if err != nil {
		return nil, err
	}
	return &envContext{project: p, profile: pr, r: r, vals: vals, secrets: secretValues(raw), ec: ec}, nil
}

func (e *envContext) service(id int64) (domain.EffectiveService, bool) {
	for _, s := range e.ec.Services {
		if s.ID == id {
			return s, true
		}
	}
	return domain.EffectiveService{}, false
}

func (e *envContext) dependency(id int64) (domain.EffectiveDependency, bool) {
	for _, d := range e.ec.Dependencies {
		if d.ID == id {
			return d, true
		}
	}
	return domain.EffectiveDependency{}, false
}

// EffectiveConfig returns the resolved config of an environment.
func (s *Service) EffectiveConfig(ctx context.Context, projectID, profileID int64) (domain.EffectiveConfig, error) {
	e, err := s.loadEnv(ctx, projectID, &profileID)
	if err != nil {
		return domain.EffectiveConfig{}, err
	}
	out := e.ec
	out.Services = make([]domain.EffectiveService, len(e.ec.Services))
	copy(out.Services, e.ec.Services)
	for i := range out.Services {
		maskService(&out.Services[i].Service)
	}
	return out, nil
}

// ---- overrides -------------------------------------------------------------

// ServiceOverrideInput is the body of PUT .../services/{sid}/override.
type ServiceOverrideInput struct {
	Enabled   *bool             `json:"enabled"`
	WorkDir   *string           `json:"workDir"`
	Command   *string           `json:"command"`
	Args      []string          `json:"args"`
	Port      *int              `json:"port"`
	HealthURL *string           `json:"healthUrl"`
	Env       map[string]string `json:"env"`
}

func (s *Service) checkServiceInProject(ctx context.Context, projectID, serviceID int64) (domain.Service, error) {
	sv, err := s.store.GetService(ctx, serviceID)
	if err != nil {
		return sv, err
	}
	if sv.ProjectID != projectID {
		return sv, domain.NotFound("service")
	}
	return sv, nil
}

func (s *Service) checkDependencyInProject(ctx context.Context, projectID, depID int64) (domain.Dependency, error) {
	d, err := s.store.GetDependency(ctx, depID)
	if err != nil {
		return d, err
	}
	if d.ProjectID != projectID {
		return d, domain.NotFound("dependency")
	}
	return d, nil
}

// GetServiceOverride returns the override (or an empty, enabled one).
func (s *Service) GetServiceOverride(ctx context.Context, projectID, profileID, serviceID int64) (domain.ServiceOverride, error) {
	if _, _, err := s.projectProfile(ctx, projectID, profileID); err != nil {
		return domain.ServiceOverride{}, err
	}
	if _, err := s.checkServiceInProject(ctx, projectID, serviceID); err != nil {
		return domain.ServiceOverride{}, err
	}
	// 404 NOT_FOUND means "no override yet" (contract clarification).
	o, err := s.store.GetServiceOverride(ctx, profileID, serviceID)
	if err != nil {
		return o, err
	}
	maskOverride(&o)
	return o, nil
}

// PutServiceOverride stores an environment override of a service.
func (s *Service) PutServiceOverride(ctx context.Context, projectID, profileID, serviceID int64, in ServiceOverrideInput) (domain.ServiceOverride, error) {
	if err := s.readOnly(); err != nil {
		return domain.ServiceOverride{}, err
	}
	p, _, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return domain.ServiceOverride{}, err
	}
	if _, err := s.checkServiceInProject(ctx, projectID, serviceID); err != nil {
		return domain.ServiceOverride{}, err
	}
	if in.Env != nil {
		prev, _ := s.store.GetServiceOverride(ctx, profileID, serviceID)
		keepMasked(in.Env, prev.Env)
	}
	o := domain.ServiceOverride{ProfileID: profileID, ServiceID: serviceID, Enabled: true,
		Command: trimPtr(in.Command), Args: in.Args, Port: in.Port, HealthURL: trimPtr(in.HealthURL), Env: in.Env}
	if in.Enabled != nil {
		o.Enabled = *in.Enabled
	}
	if in.WorkDir != nil {
		rel, err := projectRelPath(p.Path, *in.WorkDir)
		if err != nil {
			return o, err
		}
		o.WorkDir = &rel
	}
	if o.Port != nil && (*o.Port < 1 || *o.Port > 65535) {
		return o, domain.Invalid("port must be between 1 and 65535", "")
	}
	if o.Command != nil && *o.Command == "" {
		return o, domain.Invalid("command override must not be empty", "Send null to inherit the base command.")
	}
	for k := range o.Env {
		if !varNameRe.MatchString(k) {
			return o, domain.Invalid("invalid env override key "+k, "")
		}
		if s.secretsOff() && domain.IsSecretName(k) {
			return o, errSecretsDisabled()
		}
	}
	if err := s.store.PutServiceOverride(ctx, o); err != nil {
		return o, err
	}
	if err := s.pruneServiceApprovals(ctx, p, serviceID); err != nil {
		return o, err
	}
	saved, err := s.store.GetServiceOverride(ctx, profileID, serviceID)
	if err != nil {
		return saved, err
	}
	maskOverride(&saved)
	return saved, nil
}

// DeleteServiceOverride resets a service to its base config in an environment.
func (s *Service) DeleteServiceOverride(ctx context.Context, projectID, profileID, serviceID int64) error {
	if err := s.readOnly(); err != nil {
		return err
	}
	p, _, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return err
	}
	if _, err := s.checkServiceInProject(ctx, projectID, serviceID); err != nil {
		return err
	}
	if err := s.store.DeleteServiceOverride(ctx, profileID, serviceID); err != nil {
		return err
	}
	return s.pruneServiceApprovals(ctx, p, serviceID)
}

// DependencyOverrideInput is the body of PUT .../dependencies/{did}/override.
type DependencyOverrideInput struct {
	Enabled      *bool   `json:"enabled"`
	Host         *string `json:"host"`
	Port         *int    `json:"port"`
	StartCommand *string `json:"startCommand"`
}

// GetDependencyOverride returns the override (or an empty, enabled one).
func (s *Service) GetDependencyOverride(ctx context.Context, projectID, profileID, depID int64) (domain.DependencyOverride, error) {
	if _, _, err := s.projectProfile(ctx, projectID, profileID); err != nil {
		return domain.DependencyOverride{}, err
	}
	if _, err := s.checkDependencyInProject(ctx, projectID, depID); err != nil {
		return domain.DependencyOverride{}, err
	}
	return s.store.GetDependencyOverride(ctx, profileID, depID)
}

// PutDependencyOverride stores an environment override of a dependency.
func (s *Service) PutDependencyOverride(ctx context.Context, projectID, profileID, depID int64, in DependencyOverrideInput) (domain.DependencyOverride, error) {
	if err := s.readOnly(); err != nil {
		return domain.DependencyOverride{}, err
	}
	p, _, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return domain.DependencyOverride{}, err
	}
	if _, err := s.checkDependencyInProject(ctx, projectID, depID); err != nil {
		return domain.DependencyOverride{}, err
	}
	o := domain.DependencyOverride{ProfileID: profileID, DependencyID: depID, Enabled: true,
		Host: trimPtr(in.Host), Port: in.Port, StartCommand: trimPtr(in.StartCommand)}
	if in.Enabled != nil {
		o.Enabled = *in.Enabled
	}
	if o.Port != nil && (*o.Port < 1 || *o.Port > 65535) {
		return o, domain.Invalid("port must be between 1 and 65535", "")
	}
	if err := s.store.PutDependencyOverride(ctx, o); err != nil {
		return o, err
	}
	if err := s.pruneDependencyApprovals(ctx, p, depID); err != nil {
		return o, err
	}
	return s.store.GetDependencyOverride(ctx, profileID, depID)
}

// DeleteDependencyOverride resets a dependency to its base config.
func (s *Service) DeleteDependencyOverride(ctx context.Context, projectID, profileID, depID int64) error {
	if err := s.readOnly(); err != nil {
		return err
	}
	p, _, err := s.projectProfile(ctx, projectID, profileID)
	if err != nil {
		return err
	}
	if _, err := s.checkDependencyInProject(ctx, projectID, depID); err != nil {
		return err
	}
	if err := s.store.DeleteDependencyOverride(ctx, profileID, depID); err != nil {
		return err
	}
	return s.pruneDependencyApprovals(ctx, p, depID)
}

func trimPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	return &v
}

// pruneServiceApprovals drops approvals whose effective command no longer
// exists in any environment, so editing a command requires re-approval.
func (s *Service) pruneServiceApprovals(ctx context.Context, p domain.Project, serviceID int64) error {
	profiles, err := s.store.ListProfiles(ctx, p.ID)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, pr := range profiles {
		ec, err := s.effectiveConfig(ctx, p, pr, nil)
		if err != nil {
			return err
		}
		for _, es := range ec.Services {
			if es.ID == serviceID {
				keep[es.CommandHash] = true
			}
		}
	}
	list := make([]string, 0, len(keep))
	for h := range keep {
		list = append(list, h)
	}
	return s.store.RetainApprovals(ctx, store.ApprovalService, serviceID, list)
}

func (s *Service) pruneDependencyApprovals(ctx context.Context, p domain.Project, depID int64) error {
	profiles, err := s.store.ListProfiles(ctx, p.ID)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, pr := range profiles {
		ec, err := s.effectiveConfig(ctx, p, pr, nil)
		if err != nil {
			return err
		}
		for _, ed := range ec.Dependencies {
			if ed.ID == depID && ed.CommandHash != "" {
				keep[ed.CommandHash] = true
			}
		}
	}
	list := make([]string, 0, len(keep))
	for h := range keep {
		list = append(list, h)
	}
	return s.store.RetainApprovals(ctx, store.ApprovalDependency, depID, list)
}

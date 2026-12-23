package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/deps"
	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/effective"
	"github.com/devtakeoff/devtakeoff/internal/envdiscovery"
	"github.com/devtakeoff/devtakeoff/internal/process"
	"github.com/devtakeoff/devtakeoff/internal/resolve"
	"github.com/devtakeoff/devtakeoff/internal/store"
	"github.com/devtakeoff/devtakeoff/internal/validation"
)

// depProcessPrefix prefixes process names of dependencies started by DevTakeoff.
const depProcessPrefix = "dep:"

// decorate returns base services with commandApproved/runtime for e's environment.
func (s *Service) decorate(ctx context.Context, e *envContext) ([]domain.Service, error) {
	base, err := s.store.ListServices(ctx, e.project.ID)
	if err != nil {
		return nil, err
	}
	for i := range base {
		if es, ok := e.service(base[i].ID); ok {
			base[i].CommandApproved = es.CommandApproved
			base[i].CommandHash = es.CommandHash
			base[i].Runtime = es.Runtime
		} else {
			base[i].Runtime = s.runner.Status(e.project.ID, base[i].Name)
		}
		maskService(&base[i])
	}
	return base, nil
}

func (s *Service) decorateOne(ctx context.Context, projectID, serviceID int64, profileID *int64) (domain.Service, error) {
	e, err := s.loadEnv(ctx, projectID, profileID)
	if err != nil {
		return domain.Service{}, err
	}
	list, err := s.decorate(ctx, e)
	if err != nil {
		return domain.Service{}, err
	}
	for _, sv := range list {
		if sv.ID == serviceID {
			return sv, nil
		}
	}
	return domain.Service{}, domain.NotFound("service")
}

// ListServices returns services; commandApproved reflects the effective
// command in the given (or active) environment.
func (s *Service) ListServices(ctx context.Context, projectID int64, profileID *int64) ([]domain.Service, error) {
	e, err := s.loadEnv(ctx, projectID, profileID)
	if err != nil {
		return nil, err
	}
	return s.decorate(ctx, e)
}

// ServiceInput creates/updates a service. Nil fields are left unchanged on update.
type ServiceInput struct {
	Name      *string            `json:"name"`
	WorkDir   *string            `json:"workDir"`
	Command   *string            `json:"command"`
	Args      *[]string          `json:"args"`
	Port      **int              `json:"port"`
	HealthURL **string           `json:"healthUrl"`
	DependsOn *[]string          `json:"dependsOn"`
	Env       *map[string]string `json:"env"`
}

func (s *Service) applyServiceInput(p domain.Project, sv *domain.Service, in ServiceInput) error {
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || strings.HasPrefix(n, depProcessPrefix) || len(n) > 64 {
			return domain.Invalid("invalid service name", "Use a short name such as orders (max 64 chars).")
		}
		sv.Name = n
	}
	if in.WorkDir != nil {
		rel, err := projectRelPath(p.Path, *in.WorkDir)
		if err != nil {
			return err
		}
		sv.WorkDir = rel
	}
	if in.Command != nil {
		sv.Command = strings.TrimSpace(*in.Command)
	}
	if in.Args != nil {
		sv.Args = append([]string{}, (*in.Args)...)
	}
	if in.Port != nil {
		if *in.Port != nil && (**in.Port < 1 || **in.Port > 65535) {
			return domain.Invalid("port must be between 1 and 65535", "")
		}
		sv.Port = *in.Port
	}
	if in.HealthURL != nil {
		if h := *in.HealthURL; h != nil && strings.TrimSpace(*h) != "" {
			u, err := url.Parse(strings.TrimSpace(*h))
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return domain.Invalid("healthUrl must be an http(s) URL", "For example http://127.0.0.1:8080/health")
			}
			v := u.String()
			sv.HealthURL = &v
		} else {
			sv.HealthURL = nil
		}
	}
	if in.DependsOn != nil {
		sv.DependsOn = []string{}
		for _, d := range *in.DependsOn {
			if d = strings.TrimSpace(d); d != "" && d != sv.Name {
				sv.DependsOn = append(sv.DependsOn, d)
			}
		}
	}
	if in.Env != nil {
		old := sv.Env
		keepMasked(*in.Env, old)
		sv.Env = map[string]string{}
		for k, v := range *in.Env {
			if !varNameRe.MatchString(k) {
				return domain.Invalid("invalid env key "+k, "")
			}
			if s.secretsOff() && domain.IsSecretName(k) {
				return errSecretsDisabled()
			}
			sv.Env[k] = v
		}
	}
	if sv.Command == "" {
		return domain.Invalid("command is required", "For example: go run .")
	}
	if _, _, err := process.BuildArgv(sv.Command, nil); err != nil {
		return domain.Invalid("command is not valid: "+err.Error(), "Check quotes in the command.")
	}
	return nil
}

// CreateService adds a manual service (not approved until POST /approve).
func (s *Service) CreateService(ctx context.Context, projectID int64, in ServiceInput) (domain.Service, error) {
	if err := s.readOnly(); err != nil {
		return domain.Service{}, err
	}
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return domain.Service{}, err
	}
	sv := domain.Service{ProjectID: projectID, WorkDir: ".", Args: []string{}, DependsOn: []string{}, Env: map[string]string{}}
	if in.Name == nil {
		return sv, domain.Invalid("name is required", "")
	}
	if err := s.applyServiceInput(p, &sv, in); err != nil {
		return sv, err
	}
	if err := s.store.CreateService(ctx, &sv); err != nil {
		return sv, err
	}
	return s.decorateOne(ctx, projectID, sv.ID, nil)
}

// UpdateService edits a service. Changing the effective command invalidates
// its approval (approvals are per command hash).
func (s *Service) UpdateService(ctx context.Context, projectID, serviceID int64, in ServiceInput) (domain.Service, error) {
	if err := s.readOnly(); err != nil {
		return domain.Service{}, err
	}
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return domain.Service{}, err
	}
	sv, err := s.checkServiceInProject(ctx, projectID, serviceID)
	if err != nil {
		return sv, err
	}
	oldName := sv.Name
	if err := s.applyServiceInput(p, &sv, in); err != nil {
		return sv, err
	}
	if sv.Name != oldName {
		if rt := s.runner.Status(projectID, oldName); rt.Status != domain.RunStopped && rt.Status != domain.RunFailed {
			return sv, domain.NewError(domain.ErrConflict, "SERVICE_RUNNING", "stop the service before renaming it", "")
		}
	}
	if err := s.store.UpdateService(ctx, sv); err != nil {
		return sv, err
	}
	if sv.Name != oldName {
		s.runner.Forget(projectID, oldName)
	}
	if err := s.pruneServiceApprovals(ctx, p, serviceID); err != nil {
		return sv, err
	}
	return s.decorateOne(ctx, projectID, serviceID, nil)
}

// DeleteService stops the service and removes it.
func (s *Service) DeleteService(ctx context.Context, projectID, serviceID int64) error {
	if err := s.readOnly(); err != nil {
		return err
	}
	sv, err := s.checkServiceInProject(ctx, projectID, serviceID)
	if err != nil {
		return err
	}
	s.runner.Stop(projectID, sv.Name)
	s.runner.Forget(projectID, sv.Name)
	return s.store.DeleteService(ctx, serviceID)
}

// ApproveService approves (or revokes) the effective command of a service in
// the given (or active) environment.
func (s *Service) ApproveService(ctx context.Context, projectID, serviceID int64, approved bool, profileID *int64, expectedHash string) (domain.Service, error) {
	if err := s.readOnly(); err != nil {
		return domain.Service{}, err
	}
	if _, err := s.checkServiceInProject(ctx, projectID, serviceID); err != nil {
		return domain.Service{}, err
	}
	e, err := s.loadEnv(ctx, projectID, profileID)
	if err != nil {
		return domain.Service{}, err
	}
	es, ok := e.service(serviceID)
	if !ok {
		return domain.Service{}, domain.NotFound("service")
	}
	h := es.CommandHash
	if approved && expectedHash != "" && expectedHash != h {
		return domain.Service{}, errApprovalStale()
	}
	if approved {
		err = s.store.Approve(ctx, store.ApprovalService, serviceID, h)
		s.log.Info("command approved", "project", projectID, "service", es.Name, "environment", e.profile.EnvKey)
	} else {
		err = s.store.Revoke(ctx, store.ApprovalService, serviceID, h)
	}
	if err != nil {
		return domain.Service{}, err
	}
	pid := e.profile.ID
	return s.decorateOne(ctx, projectID, serviceID, &pid)
}

// StartInput is the body of start/restart/start-all.
type StartInput struct {
	Confirm    bool    `json:"confirm"`
	ProfileID  *int64  `json:"profileId"`
	ServiceIDs []int64 `json:"serviceIds"`
}

func errApprovalStale() error {
	return domain.NewError(domain.ErrConflict, "APPROVAL_STALE",
		"the command or its environment changed since it was shown", "Review the updated command and approve again.")
}

func errNotApproved(names []string, env string) error {
	return domain.NewError(domain.ErrConflict, "COMMAND_NOT_APPROVED",
		fmt.Sprintf("the command of %s is not approved for the %s environment", strings.Join(names, ", "), env),
		"Review the command and approve it before starting.")
}

func errValidation(rep domain.ValidationReport) error {
	e := domain.NewError(domain.ErrConflict, "VALIDATION_FAILED",
		fmt.Sprintf("configuration has %d blocking error(s)", rep.Errors), "Fix the errors listed in the report, then start again.")
	e.Details = rep
	return e
}

// launchReport validates the selected services before starting them.
func (s *Service) launchReport(ctx context.Context, e *envContext, selected []domain.EffectiveService) (domain.ValidationReport, error) {
	raw := e.r.profileValues()
	inv, a, err := s.inventory(ctx, e.project.ID, raw)
	if err != nil {
		return domain.ValidationReport{}, err
	}
	names := map[string]bool{}
	for _, sv := range selected {
		names[sv.Name] = true
	}
	var vars []domain.DiscoveredVariable
	for _, v := range inv {
		if envdiscovery.RelevantTo(v, names) {
			vars = append(vars, v)
		}
	}
	in := s.validationInput(ctx, e, raw, vars, a)
	in.Services = selected
	in.Launch = true
	in.Dynamic = nil
	return validation.Validate(in), nil
}

func (s *Service) validationInput(ctx context.Context, e *envContext, raw map[string]envdiscovery.ProfileValue, vars []domain.DiscoveredVariable, a *domain.Analysis) validation.Input {
	values := map[string]validation.Value{}
	for k, v := range raw {
		values[k] = validation.Value{Value: v.Value, Secret: v.Secret}
	}
	var defs []domain.VarRef
	for _, r := range a.Refs {
		if r.Kind == domain.RefDefinition {
			defs = append(defs, r)
		}
	}
	running := map[string]bool{}
	for _, sv := range e.ec.Services {
		if st := sv.Runtime.Status; st == domain.RunRunning || st == domain.RunStarting {
			running[sv.Name] = true
		}
	}
	var secretsInFiles []validation.FileSecret
	ignoredCache := map[string]bool{}
	names := make([]string, 0, len(e.r.values))
	for n := range e.r.values {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		v := e.r.values[n]
		if v.Source != domain.SourceFile || !e.r.secret[n] {
			continue
		}
		exposed, ok := ignoredCache[v.File]
		if !ok {
			repo, ignored := gitIgnoreStatus(ctx, e.project.Path, v.File)
			exposed = repo && !ignored
			ignoredCache[v.File] = exposed
		}
		if exposed {
			secretsInFiles = append(secretsInFiles, validation.FileSecret{Name: n, File: v.File})
		}
	}
	var execFromFiles []validation.FileSecret
	for _, n := range names {
		if v := e.r.values[n]; v.Source == domain.SourceFile && domain.IsExecAffecting(n) {
			execFromFiles = append(execFromFiles, validation.FileSecret{Name: n, File: v.File})
		}
	}
	portInUse := s.opts.PortInUse
	deps := e.ec.Dependencies
	if s.Hosted() {
		// No port or network probes on the public demo (SSRF / port scanning).
		portInUse = nil
		deps = make([]domain.EffectiveDependency, len(e.ec.Dependencies))
		copy(deps, e.ec.Dependencies)
		for i := range deps {
			deps[i].Status = domain.DepUnknown
		}
	}
	return validation.Input{
		ChecksSkipped:    s.Hosted(),
		ExecEnvFromFiles: execFromFiles,
		ProfileID:        e.profile.ID, Variables: vars, Definitions: defs, Values: values,
		Services: e.ec.Services, Dependencies: deps, Dynamic: a.Dynamic,
		PortInUse: portInUse, Running: running,
		MissingLinkedFiles: e.r.missingFiles, SecretsInFiles: secretsInFiles,
	}
}

// Validate validates an environment (default: active).
func (s *Service) Validate(ctx context.Context, projectID int64, profileID *int64) (domain.ValidationReport, error) {
	e, err := s.loadEnv(ctx, projectID, profileID)
	if err != nil {
		return domain.ValidationReport{}, err
	}
	raw := e.r.profileValues()
	inv, a, err := s.inventory(ctx, projectID, raw)
	if err != nil {
		return domain.ValidationReport{}, err
	}
	return validation.Validate(s.validationInput(ctx, e, raw, inv, a)), nil
}

func (s *Service) spec(e *envContext, es domain.EffectiveService, st domain.Settings) process.Spec {
	env := effective.LaunchEnv(es, e.vals)
	sp := process.Spec{
		Project: e.project.ID, Name: es.Name, Command: es.Command, Args: es.Args,
		Root: e.project.Path, Dir: es.WorkDir, Env: env, Secrets: append(append([]string{}, e.secrets...), envSecrets(es.Env)...),
		EnvHash: resolve.Hash(env), ProfileID: e.profile.ID,
		HealthTimeout:   time.Duration(st.HealthTimeoutSec) * time.Second,
		ShutdownTimeout: time.Duration(st.ShutdownTimeoutSec) * time.Second,
		AutoRestart:     st.AutoRestart,
	}
	if es.Port != nil {
		sp.Port = *es.Port
	}
	if es.HealthURL != nil {
		sp.HealthURL = *es.HealthURL
	}
	return sp
}

func mapStartError(err error) error {
	switch {
	case errors.Is(err, process.ErrAlreadyRunning):
		return domain.NewError(domain.ErrConflict, "ALREADY_RUNNING", "the service is already running", "Stop or restart it instead.")
	case errors.Is(err, process.ErrWorkDirOutside), errors.Is(err, process.ErrWorkDirMissing),
		errors.Is(err, process.ErrExecNotFound), errors.Is(err, process.ErrEmptyCommand), errors.Is(err, process.ErrUnterminatedQuote):
		return domain.NewError(domain.ErrUnprocessable, "START_FAILED", "could not start: "+err.Error(), "Check the service's working directory and command.")
	case errors.Is(err, process.ErrManagerClosed):
		return domain.NewError(domain.ErrConflict, "SHUTTING_DOWN", "DevTakeoff is shutting down", "")
	}
	return domain.NewError(domain.ErrUnprocessable, "START_FAILED", "could not start the service", "See the service logs for details.")
}

// StartService starts one service in an environment after confirmation,
// approval and validation.
func (s *Service) StartService(ctx context.Context, projectID, serviceID int64, in StartInput) (domain.Service, error) {
	if s.Hosted() {
		return domain.Service{}, errExecutionDisabled()
	}
	if !in.Confirm {
		return domain.Service{}, errConfirm("Starting a service")
	}
	if _, err := s.checkServiceInProject(ctx, projectID, serviceID); err != nil {
		return domain.Service{}, err
	}
	e, err := s.loadEnv(ctx, projectID, in.ProfileID)
	if err != nil {
		return domain.Service{}, err
	}
	es, ok := e.service(serviceID)
	if !ok {
		return domain.Service{}, domain.NotFound("service")
	}
	if !es.Enabled {
		return domain.Service{}, domain.NewError(domain.ErrConflict, domain.CodeDisabledInEnv,
			fmt.Sprintf("%s is disabled in the %s environment", es.Name, e.profile.Name), "Enable it in the environment override first.")
	}
	if !es.CommandApproved {
		return domain.Service{}, errNotApproved([]string{es.Name}, e.profile.Name)
	}
	rep, err := s.launchReport(ctx, e, []domain.EffectiveService{es})
	if err != nil {
		return domain.Service{}, err
	}
	if !rep.CanLaunch {
		return domain.Service{}, errValidation(rep)
	}
	st, err := s.GetSettings(ctx, projectID)
	if err != nil {
		return domain.Service{}, err
	}
	s.runner.SystemLog(projectID, es.Name, fmt.Sprintf("environment: %s (%s)", e.profile.Name, e.profile.EnvKey))
	if _, err := s.runner.Start(s.spec(e, es, st)); err != nil {
		return domain.Service{}, mapStartError(err)
	}
	pid := e.profile.ID
	return s.decorateOne(ctx, projectID, serviceID, &pid)
}

// StopService stops a service gracefully.
func (s *Service) StopService(ctx context.Context, projectID, serviceID int64) (domain.Service, error) {
	sv, err := s.checkServiceInProject(ctx, projectID, serviceID)
	if err != nil {
		return sv, err
	}
	s.runner.Stop(projectID, sv.Name)
	return s.decorateOne(ctx, projectID, serviceID, nil)
}

// RestartService stops then starts a service.
func (s *Service) RestartService(ctx context.Context, projectID, serviceID int64, in StartInput) (domain.Service, error) {
	if s.Hosted() {
		return domain.Service{}, errExecutionDisabled()
	}
	if !in.Confirm {
		return domain.Service{}, errConfirm("Restarting a service")
	}
	sv, err := s.checkServiceInProject(ctx, projectID, serviceID)
	if err != nil {
		return sv, err
	}
	s.runner.Stop(projectID, sv.Name)
	return s.StartService(ctx, projectID, serviceID, in)
}

// PlanResult is the dry-run result of start-all.
type PlanResult struct {
	Order  []string       `json:"order"`
	Issues []domain.Issue `json:"issues"`
	// ExecRisk lists execution-affecting variables read from project files (names only).
	ExecRisk []string `json:"execRisk"`
	// LaunchEnv shows, per service name, what would be injected (secrets as null).
	LaunchEnv map[string][]domain.LaunchEnvEntry `json:"launchEnv"`
}

// selection returns the enabled services selected by ids (all enabled if
// ids is empty) and the disabled ones. Services that are not listed are never
// added implicitly: what is started is exactly what the user confirmed.
func selection(e *envContext, ids []int64) (selected, disabled []domain.EffectiveService) {
	want := map[int64]bool{}
	for _, id := range ids {
		want[id] = true
	}
	for _, sv := range e.ec.Services {
		if len(ids) > 0 && !want[sv.ID] {
			continue
		}
		if !sv.Enabled {
			disabled = append(disabled, sv)
			continue
		}
		selected = append(selected, sv)
	}
	return selected, disabled
}

func order(selected []domain.EffectiveService) ([]string, error) {
	names := make([]string, 0, len(selected))
	edges := map[string][]string{}
	for _, sv := range selected {
		names = append(names, sv.Name)
		edges[sv.Name] = sv.DependsOn
	}
	return deps.TopoSort(names, edges)
}

// Plan is a dry run of start-all: order plus issues (conflicts, cycles,
// disabled services, unapproved commands...).
func (s *Service) Plan(ctx context.Context, projectID int64, ids []int64, profileID *int64) (PlanResult, error) {
	e, err := s.loadEnv(ctx, projectID, profileID)
	if err != nil {
		return PlanResult{}, err
	}
	selected, disabled := selection(e, ids)
	rep, err := s.launchReport(ctx, e, append(append([]domain.EffectiveService{}, selected...), disabled...))
	if err != nil {
		return PlanResult{}, err
	}
	issues := rep.Issues
	for _, sv := range selected {
		if !sv.CommandApproved {
			issues = append(issues, domain.Issue{Severity: domain.SeverityWarning, Code: "COMMAND_NOT_APPROVED", Service: sv.Name,
				Message: fmt.Sprintf("The command of %s is not approved for %s", sv.Name, e.profile.Name), Hint: "Approve it before starting."})
		}
	}
	ord, err := order(selected)
	if err != nil {
		ord = []string{}
	}
	res := PlanResult{Order: ord, Issues: validation.Report(e.profile.ID, issues).Issues, ExecRisk: rep.ExecRisk,
		LaunchEnv: map[string][]domain.LaunchEnvEntry{}}
	for _, sv := range selected {
		res.LaunchEnv[sv.Name] = launchEnvEntries(e, sv)
	}
	return res, nil
}

// StartAllResult is returned by start-all.
type StartAllResult struct {
	Order    []string         `json:"order"`
	Services []domain.Service `json:"services"`
}

// StartAll starts the selected services (and what they depend on) in
// dependency order. Validation is synchronous; the orchestration continues in
// the background and progress is visible through status events and logs.
func (s *Service) StartAll(ctx context.Context, projectID int64, in StartInput) (StartAllResult, error) {
	if s.Hosted() {
		return StartAllResult{}, errExecutionDisabled()
	}
	if !in.Confirm {
		return StartAllResult{}, errConfirm("Starting services")
	}
	if len(in.ServiceIDs) == 0 {
		return StartAllResult{}, domain.Invalid("serviceIds is required", "Send the ids of the services the user confirmed.")
	}
	e, err := s.loadEnv(ctx, projectID, in.ProfileID)
	if err != nil {
		return StartAllResult{}, err
	}
	selected, _ := selection(e, in.ServiceIDs)
	if len(selected) == 0 {
		return StartAllResult{}, domain.Invalid("no enabled services selected", "Enable or add services first.")
	}
	var unapproved []string
	for _, sv := range selected {
		if !sv.CommandApproved {
			unapproved = append(unapproved, sv.Name)
		}
	}
	if len(unapproved) > 0 {
		sort.Strings(unapproved)
		return StartAllResult{}, errNotApproved(unapproved, e.profile.Name)
	}
	rep, err := s.launchReport(ctx, e, selected)
	if err != nil {
		return StartAllResult{}, err
	}
	if !rep.CanLaunch {
		return StartAllResult{}, errValidation(rep)
	}
	ord, err := order(selected)
	if err != nil {
		return StartAllResult{}, domain.NewError(domain.ErrConflict, domain.CodeDepCycle, err.Error(), "Remove a dependsOn link.")
	}
	st, err := s.GetSettings(ctx, projectID)
	if err != nil {
		return StartAllResult{}, err
	}
	byName := map[string]domain.EffectiveService{}
	for _, sv := range selected {
		byName[sv.Name] = sv
	}
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		s.orchestrate(e, ord, byName, st)
	}()
	// Give quick spawns a moment so the response reflects "starting".
	time.Sleep(50 * time.Millisecond)
	svcs, err := s.decorate(ctx, e)
	if err != nil {
		return StartAllResult{}, err
	}
	return StartAllResult{Order: ord, Services: svcs}, nil
}

func (s *Service) orchestrate(e *envContext, ord []string, byName map[string]domain.EffectiveService, st domain.Settings) {
	pid := e.project.ID
	parallel := st.StartOrder == domain.StartOrderParallel
	wait := time.Duration(st.HealthTimeoutSec)*time.Second + 5*time.Second
	for _, name := range ord {
		if s.bg.Err() != nil {
			return
		}
		es := byName[name]
		if rt := s.runner.Status(pid, name); rt.Status == domain.RunRunning || rt.Status == domain.RunStarting {
			continue
		}
		if !parallel {
			blocked := ""
			for _, d := range es.DependsOn {
				if _, isSvc := byName[d]; isSvc && s.runner.Status(pid, d).Status != domain.RunRunning {
					blocked = d
					break
				}
			}
			if blocked != "" {
				s.runner.SystemLog(pid, name, fmt.Sprintf("not started: dependency %s is not running", blocked))
				continue
			}
		}
		s.runner.SystemLog(pid, name, fmt.Sprintf("environment: %s (%s)", e.profile.Name, e.profile.EnvKey))
		if _, err := s.runner.Start(s.spec(e, es, st)); err != nil {
			s.log.Warn("start-all: start failed", "service", name, "err", err)
			continue
		}
		if !parallel {
			ctx, cancel := context.WithTimeout(s.bg, wait)
			s.runner.WaitSettled(ctx, pid, name)
			cancel()
		}
	}
}

// StopAll stops every process of the project.
func (s *Service) StopAll(ctx context.Context, projectID int64) ([]domain.Service, error) {
	if _, err := s.store.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	s.runner.StopProject(projectID)
	return s.ListServices(ctx, projectID, nil)
}

// ---- dependencies ----------------------------------------------------------

// DependencyInput creates/updates a dependency.
type DependencyInput struct {
	Name         *string  `json:"name"`
	Kind         *string  `json:"kind"`
	Host         *string  `json:"host"`
	Port         *int     `json:"port"`
	StartCommand **string `json:"startCommand"`
}

func (s *Service) decorateDeps(ctx context.Context, projectID int64, profileID *int64) ([]domain.Dependency, error) {
	e, err := s.loadEnv(ctx, projectID, profileID)
	if err != nil {
		return nil, err
	}
	base, err := s.store.ListDependencies(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for i := range base {
		base[i].WorkDir = "."
		if ed, ok := e.dependency(base[i].ID); ok {
			base[i].CommandApproved = ed.CommandApproved
			base[i].CommandHash = ed.CommandHash
		}
	}
	return base, nil
}

func (s *Service) oneDep(ctx context.Context, projectID, depID int64, profileID ...*int64) (domain.Dependency, error) {
	var pid *int64
	if len(profileID) > 0 {
		pid = profileID[0]
	}
	list, err := s.decorateDeps(ctx, projectID, pid)
	if err != nil {
		return domain.Dependency{}, err
	}
	for _, d := range list {
		if d.ID == depID {
			return d, nil
		}
	}
	return domain.Dependency{}, domain.NotFound("dependency")
}

// ListDependencies returns a project's dependencies.
func (s *Service) ListDependencies(ctx context.Context, projectID int64) ([]domain.Dependency, error) {
	return s.decorateDeps(ctx, projectID, nil)
}

var depKinds = map[string]int{domain.DepPostgres: 5432, domain.DepRedis: 6379, domain.DepKafka: 9092, domain.DepMySQL: 3306, domain.DepMongoDB: 27017, domain.DepCustom: 0}

func applyDepInput(d *domain.Dependency, in DependencyInput) error {
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 64 {
			return domain.Invalid("invalid dependency name", "")
		}
		d.Name = n
	}
	if in.Kind != nil {
		if _, ok := depKinds[*in.Kind]; !ok {
			return domain.Invalid("kind must be postgres, redis, kafka, mysql, mongodb or custom", "")
		}
		d.Kind = *in.Kind
	}
	if in.Host != nil {
		d.Host = strings.TrimSpace(*in.Host)
	}
	if in.Port != nil {
		d.Port = *in.Port
	}
	if in.StartCommand != nil {
		d.StartCommand = trimPtr(*in.StartCommand)
		if d.StartCommand != nil && *d.StartCommand == "" {
			d.StartCommand = nil
		}
	}
	if d.Kind == "" {
		d.Kind = domain.DepCustom
	}
	if d.Host == "" {
		d.Host = "127.0.0.1"
	}
	if d.Port == 0 {
		d.Port = depKinds[d.Kind]
	}
	if d.Port < 1 || d.Port > 65535 {
		return domain.Invalid("port must be between 1 and 65535", "")
	}
	return nil
}

// CreateDependency adds a dependency.
func (s *Service) CreateDependency(ctx context.Context, projectID int64, in DependencyInput) (domain.Dependency, error) {
	if err := s.readOnly(); err != nil {
		return domain.Dependency{}, err
	}
	if _, err := s.store.GetProject(ctx, projectID); err != nil {
		return domain.Dependency{}, err
	}
	if in.Name == nil {
		return domain.Dependency{}, domain.Invalid("name is required", "")
	}
	d := domain.Dependency{ProjectID: projectID, Status: domain.DepUnknown}
	if err := applyDepInput(&d, in); err != nil {
		return d, err
	}
	if err := s.store.CreateDependency(ctx, &d); err != nil {
		return d, err
	}
	return s.oneDep(ctx, projectID, d.ID)
}

// UpdateDependency edits a dependency.
func (s *Service) UpdateDependency(ctx context.Context, projectID, depID int64, in DependencyInput) (domain.Dependency, error) {
	if err := s.readOnly(); err != nil {
		return domain.Dependency{}, err
	}
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return domain.Dependency{}, err
	}
	d, err := s.checkDependencyInProject(ctx, projectID, depID)
	if err != nil {
		return d, err
	}
	if err := applyDepInput(&d, in); err != nil {
		return d, err
	}
	if err := s.store.UpdateDependency(ctx, d); err != nil {
		return d, err
	}
	if err := s.pruneDependencyApprovals(ctx, p, depID); err != nil {
		return d, err
	}
	return s.oneDep(ctx, projectID, depID)
}

// DeleteDependency removes a dependency (stopping its process if DevTakeoff started one).
func (s *Service) DeleteDependency(ctx context.Context, projectID, depID int64) error {
	if err := s.readOnly(); err != nil {
		return err
	}
	d, err := s.checkDependencyInProject(ctx, projectID, depID)
	if err != nil {
		return err
	}
	s.runner.Stop(projectID, depProcessPrefix+d.Name)
	s.runner.Forget(projectID, depProcessPrefix+d.Name)
	return s.store.DeleteDependency(ctx, depID)
}

// CheckDependency probes the dependency (effective host/port of the active
// environment) over TCP and stores the result.
func (s *Service) CheckDependency(ctx context.Context, projectID, depID int64) (domain.Dependency, error) {
	if s.Hosted() {
		return domain.Dependency{}, errExecutionDisabled()
	}
	d, err := s.checkDependencyInProject(ctx, projectID, depID)
	if err != nil {
		return d, err
	}
	e, err := s.loadEnv(ctx, projectID, nil)
	if err != nil {
		return d, err
	}
	ed, _ := e.dependency(depID)
	now := time.Now().UTC()
	d.CheckedAt = &now
	if perr := s.opts.Probe(ctx, ed.Host, ed.Port, 2*time.Second); perr != nil {
		d.Status = domain.DepUnreachable
		msg := fmt.Sprintf("cannot connect to %s:%d", ed.Host, ed.Port)
		d.Error = &msg
	} else {
		d.Status = domain.DepReachable
		d.Error = nil
	}
	if err := s.store.UpdateDependency(ctx, d); err != nil {
		return d, err
	}
	return s.oneDep(ctx, projectID, depID)
}

// ApproveDependency approves the effective start command of a dependency.
func (s *Service) ApproveDependency(ctx context.Context, projectID, depID int64, approved bool, profileID *int64, expectedHash string) (domain.Dependency, error) {
	if err := s.readOnly(); err != nil {
		return domain.Dependency{}, err
	}
	if _, err := s.checkDependencyInProject(ctx, projectID, depID); err != nil {
		return domain.Dependency{}, err
	}
	e, err := s.loadEnv(ctx, projectID, profileID)
	if err != nil {
		return domain.Dependency{}, err
	}
	ed, _ := e.dependency(depID)
	h := ed.CommandHash
	if h == "" {
		return domain.Dependency{}, domain.Invalid("this dependency has no start command", "Add a start command first.")
	}
	if approved && expectedHash != "" && expectedHash != h {
		return domain.Dependency{}, errApprovalStale()
	}
	if approved {
		err = s.store.Approve(ctx, store.ApprovalDependency, depID, h)
	} else {
		err = s.store.Revoke(ctx, store.ApprovalDependency, depID, h)
	}
	if err != nil {
		return domain.Dependency{}, err
	}
	pid := e.profile.ID
	return s.oneDep(ctx, projectID, depID, &pid)
}

// StartDependency runs a dependency's approved start command via the
// process manager (logs under dep:<name>).
func (s *Service) StartDependency(ctx context.Context, projectID, depID int64, in StartInput) (domain.Dependency, error) {
	if s.Hosted() {
		return domain.Dependency{}, errExecutionDisabled()
	}
	if !in.Confirm {
		return domain.Dependency{}, errConfirm("Starting a dependency")
	}
	if _, err := s.checkDependencyInProject(ctx, projectID, depID); err != nil {
		return domain.Dependency{}, err
	}
	e, err := s.loadEnv(ctx, projectID, in.ProfileID)
	if err != nil {
		return domain.Dependency{}, err
	}
	ed, _ := e.dependency(depID)
	if !ed.Enabled {
		return domain.Dependency{}, domain.NewError(domain.ErrConflict, domain.CodeDisabledInEnv, ed.Name+" is disabled in this environment", "")
	}
	if ed.StartCommand == nil {
		return domain.Dependency{}, domain.Invalid("this dependency has no start command", "Add one, e.g. docker compose up -d "+ed.Name)
	}
	if !ed.CommandApproved {
		return domain.Dependency{}, errNotApproved([]string{ed.Name}, e.profile.Name)
	}
	st, err := s.GetSettings(ctx, projectID)
	if err != nil {
		return domain.Dependency{}, err
	}
	sp := process.Spec{
		Project: projectID, Name: depProcessPrefix + ed.Name, Command: *ed.StartCommand, Root: e.project.Path, Dir: ".",
		Env: e.vals, Secrets: e.secrets,
		HealthTimeout:   time.Duration(st.HealthTimeoutSec) * time.Second,
		ShutdownTimeout: time.Duration(st.ShutdownTimeoutSec) * time.Second,
	}
	if _, err := s.runner.Start(sp); err != nil {
		return domain.Dependency{}, mapStartError(err)
	}
	pid := e.profile.ID
	return s.oneDep(ctx, projectID, depID, &pid)
}

// ---- settings --------------------------------------------------------------

func (s *Service) defaultSettings(projectID int64) domain.Settings {
	return domain.Settings{
		ProjectID: projectID, ShutdownTimeoutSec: int(s.opts.ShutdownTimeout / time.Second), StartOrder: domain.StartOrderDependency,
		HealthTimeoutSec: int(s.opts.HealthTimeout / time.Second), AutoRestart: false, WatchFiles: !s.Hosted(),
	}
}

// GetSettings returns the project's settings (defaults if never saved).
func (s *Service) GetSettings(ctx context.Context, projectID int64) (domain.Settings, error) {
	if _, err := s.store.GetProject(ctx, projectID); err != nil {
		return domain.Settings{}, err
	}
	st, ok, err := s.store.GetSettings(ctx, projectID)
	if err != nil {
		return st, err
	}
	if !ok {
		return s.defaultSettings(projectID), nil
	}
	return st, nil
}

// PutSettings validates and saves settings, toggling the file watcher.
func (s *Service) PutSettings(ctx context.Context, projectID int64, in domain.Settings) (domain.Settings, error) {
	if err := s.readOnly(); err != nil {
		return in, err
	}
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return in, err
	}
	in.ProjectID = projectID
	if in.ShutdownTimeoutSec < 1 || in.ShutdownTimeoutSec > 600 {
		return in, domain.Invalid("shutdownTimeoutSec must be between 1 and 600", "")
	}
	if in.HealthTimeoutSec < 1 || in.HealthTimeoutSec > 600 {
		return in, domain.Invalid("healthTimeoutSec must be between 1 and 600", "")
	}
	if in.StartOrder != domain.StartOrderDependency && in.StartOrder != domain.StartOrderParallel {
		return in, domain.Invalid("startOrder must be dependency or parallel", "")
	}
	if err := s.store.PutSettings(ctx, in); err != nil {
		return in, err
	}
	if s.watcher != nil {
		if in.WatchFiles {
			s.startWatching(ctx, p)
		} else {
			s.watcher.Unwatch(projectID)
		}
	}
	return in, nil
}

// launchEnvEntries describes what would be injected into a service process.
// Values of secrets are never included.
func launchEnvEntries(e *envContext, es domain.EffectiveService) []domain.LaunchEnvEntry {
	env := effective.LaunchEnv(es, e.vals)
	names := make([]string, 0, len(env))
	for n := range env {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]domain.LaunchEnvEntry, 0, len(names))
	for _, n := range names {
		entry := domain.LaunchEnvEntry{Name: n, Source: "service"}
		secret := domain.IsSecretName(n)
		if rv, ok := e.r.values[n]; ok && rv.Value == env[n] {
			entry.Source, entry.File = rv.Source, rv.File
			secret = secret || e.r.secret[n]
		} else if es.PortEnv != nil && n == *es.PortEnv {
			entry.Source = "override"
		}
		if !secret {
			v := domain.MaskURLPasswords(env[n])
			entry.Value = &v
		}
		entry.ExecRisk = domain.IsExecAffecting(n) && entry.Source != domain.SourceShell
		out = append(out, entry)
	}
	return out
}

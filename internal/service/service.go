// Package service holds DevTakeoff's use-cases. HTTP handlers call only this
// layer; it orchestrates analyzers, repositories, the process manager,
// validation and encryption.
package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/deps"
	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/gitclone"
	"github.com/devtakeoff/devtakeoff/internal/process"
	"github.com/devtakeoff/devtakeoff/internal/resolve"
	"github.com/devtakeoff/devtakeoff/internal/store"
)

// Sealer encrypts values at rest.
type Sealer interface {
	Seal(plaintext string) (string, error)
	Open(token string) (string, error)
}

// Analyzer analyzes a project directory.
type Analyzer interface {
	Analyze(ctx context.Context, root string) (*domain.Analysis, error)
}

// Runner is the subset of the process manager used by the service layer.
type Runner interface {
	Start(spec process.Spec) (domain.ServiceRuntime, error)
	Stop(project int64, name string) domain.ServiceRuntime
	Status(project int64, name string) domain.ServiceRuntime
	WaitSettled(ctx context.Context, project int64, name string) domain.ServiceRuntime
	Forget(project int64, name string)
	StopProject(project int64)
	SystemLog(project int64, name, text string)
	Logs() *process.LogStore
	SubscribeStatus(buffer int) (<-chan domain.StatusEvent, func())
}

// Watcher watches project trees for changes (optional).
type Watcher interface {
	Watch(projectID int64, root string, onChange func(paths []string)) error
	Unwatch(projectID int64)
}

// Options configure the service layer.
type Options struct {
	Mode            string
	Version         string
	AllowedRoots    []string
	ShutdownTimeout time.Duration
	HealthTimeout   time.Duration
	// PortInUse reports whether a local port is taken (defaults to deps.PortInUse).
	PortInUse func(port int) bool
	// Probe checks TCP reachability (defaults to deps.ProbeTCP).
	Probe func(ctx context.Context, host string, port int, timeout time.Duration) error
	// ShellEnv returns DevTakeoff's own environment (defaults to os.Environ).
	ShellEnv func() []string
	// ReleaseDir holds release binaries + SHA256SUMS for /download and the
	// install scripts ("" disables them).
	ReleaseDir string
	// PublicURL (LAB_URL) is the base URL used in install commands; when
	// empty, the request's own scheme and (allow-listed) host are used.
	PublicURL string
	// PickFolder opens a native folder chooser on the host's desktop and returns
	// the chosen path (defaults to the OS dialog; tests inject a fake).
	PickFolder func(ctx context.Context, start string) (string, error)
	// RepoURL is the source repository, for display only.
	RepoURL string
	// Team mode: where projects come from and what people may store.
	Cloner      Cloner
	MaxProjects int  // per person; 0 = unlimited
	TeamSecrets bool // allow storing/revealing secret values (sealed with the person's own key)
	Logger      *slog.Logger
}

// Cloner downloads git repositories (implemented by gitclone.Cloner).
type Cloner interface {
	Parse(raw string) (gitclone.Repo, error)
	Clone(ctx context.Context, repo gitclone.Repo, ref, token, dest string) error
	Hosts() []string
	Available() error
}

// Service implements every use-case.
type Service struct {
	store    store.Store
	sealer   Sealer
	analyzer Analyzer
	runner   Runner
	watcher  Watcher
	opts     Options
	log      *slog.Logger

	events *broker

	bg       context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup

	analyzeMu sync.Mutex
	files     *resolve.FileCache

	rateMu      sync.Mutex
	lastAnalyze map[int64]time.Time

	// cloneMu serializes clone/sync per person (team mode).
	cloneMu sync.Mutex
}

// New wires the service layer. watcher may be nil.
func New(st store.Store, sealer Sealer, an Analyzer, runner Runner, watcher Watcher, opts Options) *Service {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.PortInUse == nil {
		opts.PortInUse = deps.PortInUse
	}
	if opts.Probe == nil {
		opts.Probe = deps.ProbeTCP
	}
	if opts.ShutdownTimeout <= 0 {
		opts.ShutdownTimeout = 10 * time.Second
	}
	if opts.HealthTimeout <= 0 {
		opts.HealthTimeout = 30 * time.Second
	}
	if opts.ShellEnv == nil {
		opts.ShellEnv = os.Environ
	}
	if opts.Mode == "" {
		opts.Mode = domain.ModeLocal
	}
	if sealer != nil {
		// Service/override env values are sealed at rest like variable values.
		st = sealingStore{Store: st, sealer: sealer}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		store: st, sealer: sealer, analyzer: an, runner: runner, watcher: watcher, opts: opts,
		log: opts.Logger, events: newBroker(), bg: ctx, bgCancel: cancel, files: resolve.NewFileCache(), lastAnalyze: map[int64]time.Time{},
	}
}

// Close stops background work (start-all orchestration). Processes are
// stopped by the process manager's own Shutdown.
func (s *Service) Close() {
	s.bgCancel()
	s.bgWG.Wait()
}

// Hosted reports whether this server runs for other people (the public demo or
// the team server): no command execution, no exports, no probes, and the
// server's own environment is never exposed.
func (s *Service) Hosted() bool {
	return s.opts.Mode == domain.ModeHosted || s.opts.Mode == domain.ModeTeam
}

// Demo reports whether this is the public, read-only demo.
func (s *Service) Demo() bool { return s.opts.Mode == domain.ModeHosted }

// Team reports whether this is the shared team server (login, private workspaces).
func (s *Service) Team() bool { return s.opts.Mode == domain.ModeTeam }

// secretsOff reports whether secret values can't be stored or revealed: always
// in the public demo, and on the team server unless explicitly enabled.
func (s *Service) secretsOff() bool {
	return s.Demo() || (s.Team() && !s.opts.TeamSecrets)
}

// Info returns AppInfo, with install commands based on PublicURL only.
func (s *Service) Info() domain.AppInfo { return s.InfoFor("") }

// InfoFor returns AppInfo; requestBaseURL (scheme://host of a request whose
// Host passed the allow-list) is used for install commands when PublicURL is unset.
func (s *Service) InfoFor(requestBaseURL string) domain.AppInfo {
	roots := append([]string{}, s.opts.AllowedRoots...)
	if s.Team() {
		roots = []string{} // the server's folder layout is nobody's business
	}
	info := domain.AppInfo{Mode: s.opts.Mode, Version: s.opts.Version, ExecutionEnabled: !s.Hosted(), AllowedRoots: roots,
		Install: s.installInfo(requestBaseURL), CloneHosts: []string{}, SecretsDisabled: s.secretsOff(), MaxProjects: s.opts.MaxProjects}
	info.CanUpload = s.Team()
	if s.Team() && s.opts.Cloner != nil {
		info.CanClone = true
		info.CloneHosts = s.opts.Cloner.Hosts()
	}
	return info
}

// ---- errors ----------------------------------------------------------------

func errExecutionDisabled() error {
	return domain.NewError(domain.ErrForbidden, "EXECUTION_DISABLED",
		"Running commands and writing files is disabled in this hosted demo",
		"Install DevTakeoff locally to start services: everything else works here.")
}

func errReadOnly() error {
	return domain.NewError(domain.ErrForbidden, "READ_ONLY_DEMO",
		"This public demo is read-only: you can browse, analyze, validate and try non-secret values",
		"Install DevTakeoff locally to import your own projects and change configuration.")
}

// readOnly refuses configuration changes in hosted mode.
func (s *Service) readOnly() error {
	if s.Demo() {
		return errReadOnly()
	}
	return nil
}

// Hosted-mode limits for local values.
const (
	HostedMaxValueBytes = 4 << 10
	HostedMaxLocalVars  = 200
	HostedAnalyzeEvery  = 30 * time.Second
)

func errSecretsDisabled() error {
	return domain.NewError(domain.ErrForbidden, "SECRETS_DISABLED",
		"Don't enter real secrets in the public demo: secret values can't be stored or revealed here",
		"Run DevTakeoff locally to manage secret values; they are encrypted on your machine.")
}

func errConfirm(what string) error {
	return domain.NewError(domain.ErrInvalid, "CONFIRMATION_REQUIRED",
		what+" requires explicit confirmation", `Send {"confirm": true} after the user has confirmed.`)
}

func wrapInternal(op string, err error) error {
	var de *domain.Error
	if errors.As(err, &de) {
		return err
	}
	return fmt.Errorf("%s: %w", op, err)
}

// ---- paths -----------------------------------------------------------------

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// resolveAllowedPath makes p absolute, resolves symlinks and checks it is an
// existing directory inside one of the allowed roots (if any are configured).
func (s *Service) resolveAllowedPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", domain.Invalid("path is required", "Choose a local project directory.")
	}
	if strings.HasPrefix(p, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	if !filepath.IsAbs(p) {
		return "", domain.Invalid("path must be absolute", "Use the full path, e.g. /home/me/projects/shop.")
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return "", domain.NewError(domain.ErrNotFound, "PATH_NOT_FOUND", "directory does not exist", "Check the path and try again.")
	}
	st, err := os.Stat(real)
	if err != nil || !st.IsDir() {
		return "", domain.Invalid("path is not a directory", "Select the project's root directory.")
	}
	if !s.pathAllowed(real) {
		return "", domain.NewError(domain.ErrForbidden, "PATH_NOT_ALLOWED", "this directory is outside the allowed project roots",
			"Allowed roots: "+strings.Join(s.opts.AllowedRoots, ", "))
	}
	return real, nil
}

func (s *Service) pathAllowed(real string) bool {
	if len(s.opts.AllowedRoots) == 0 {
		return !s.Hosted()
	}
	for _, r := range s.opts.AllowedRoots {
		rr, err := filepath.EvalSymlinks(r)
		if err != nil {
			continue
		}
		if within(rr, real) {
			return true
		}
	}
	return false
}

// projectRelPath validates a path relative to (or absolute inside) a project
// and returns the cleaned relative slash path.
func projectRelPath(root, p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" || p == "." {
		return ".", nil
	}
	if filepath.IsAbs(p) {
		if !within(root, filepath.Clean(p)) {
			return "", domain.Invalid("path must be inside the project", "Use a directory inside "+root+".")
		}
		rel, _ := filepath.Rel(root, filepath.Clean(p))
		return filepath.ToSlash(rel), nil
	}
	c := filepath.Clean(p)
	if c == ".." || strings.HasPrefix(c, ".."+string(filepath.Separator)) {
		return "", domain.Invalid("path must not leave the project directory", "Remove '..' from the path.")
	}
	return filepath.ToSlash(c), nil
}

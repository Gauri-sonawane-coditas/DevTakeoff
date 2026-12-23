// Package process starts, monitors and stops service processes.
//
// Every process is started in its own process group (unix) so that stopping a
// service terminates the whole tree it spawned — and nothing else. Output is
// captured line by line into per-service ring buffers with secret redaction.
package process

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// Errors returned by the manager.
var (
	ErrEmptyCommand    = errors.New("command is empty")
	ErrAlreadyRunning  = errors.New("process is already running")
	ErrWorkDirOutside  = errors.New("working directory is outside the project")
	ErrWorkDirMissing  = errors.New("working directory does not exist")
	ErrExecNotFound    = errors.New("executable not found")
	ErrManagerClosed   = errors.New("process manager is shutting down")
	errHealthTimedOut  = errors.New("health check timed out")
	maxLineBytes       = 64 * 1024
	maxJoinedLine      = 1 << 20
	defaultHealthEvery = 250 * time.Millisecond
)

// Spec describes a process to run.
type Spec struct {
	Project         int64
	Name            string
	Command         string
	Args            []string
	Root            string // project root; Dir must resolve inside it
	Dir             string // relative to Root, or absolute inside Root
	Env             map[string]string
	Secrets         []string // values redacted from logs
	Port            int
	HealthURL       string
	HealthTimeout   time.Duration
	ShutdownTimeout time.Duration
	AutoRestart     bool
	// EnvHash identifies the injected values (reported back in the runtime).
	EnvHash string
	// ProfileID is the environment the process runs in (reported back).
	ProfileID int64
}

// Options configure a Manager.
type Options struct {
	LogBufferSize      int
	StartupGrace       time.Duration // alive time needed when there is no health check
	HealthPollInterval time.Duration
	DefaultHealth      time.Duration
	DefaultShutdown    time.Duration
	MaxRestarts        int
	RestartBackoff     time.Duration
	ExcludeEnv         []string // inherited env keys not passed to children
	Logger             *slog.Logger
}

type key struct {
	project int64
	name    string
}

type proc struct {
	key key

	mu           sync.Mutex
	spec         Spec
	status       string
	pid          int
	startedAt    *time.Time
	exitCode     *int
	errMsg       string
	restarts     int
	cmd          *exec.Cmd
	done         chan struct{}
	stopping     bool
	generation   int
	cancel       context.CancelFunc
	restartTimer *time.Timer
}

// Manager owns all processes started by DevTakeoff.
type Manager struct {
	opts   Options
	logs   *LogStore
	log    *slog.Logger
	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.RWMutex
	procs  map[key]*proc
	closed bool

	subMu   sync.Mutex
	subs    map[int]chan domain.StatusEvent
	nextSub int
}

// NewManager creates a Manager.
func NewManager(opts Options) *Manager {
	if opts.StartupGrace <= 0 {
		opts.StartupGrace = time.Second
	}
	if opts.HealthPollInterval <= 0 {
		opts.HealthPollInterval = defaultHealthEvery
	}
	if opts.DefaultHealth <= 0 {
		opts.DefaultHealth = 30 * time.Second
	}
	if opts.DefaultShutdown <= 0 {
		opts.DefaultShutdown = 10 * time.Second
	}
	if opts.RestartBackoff <= 0 {
		opts.RestartBackoff = time.Second
	}
	if opts.MaxRestarts < 0 {
		opts.MaxRestarts = 0
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		opts:   opts,
		logs:   NewLogStore(opts.LogBufferSize),
		log:    opts.Logger,
		ctx:    ctx,
		cancel: cancel,
		procs:  map[key]*proc{},
		subs:   map[int]chan domain.StatusEvent{},
	}
}

// Logs returns the log store.
func (m *Manager) Logs() *LogStore { return m.logs }

// SubscribeStatus returns a channel of runtime changes and a cancel func.
func (m *Manager) SubscribeStatus(buffer int) (<-chan domain.StatusEvent, func()) {
	if buffer <= 0 {
		buffer = 64
	}
	ch := make(chan domain.StatusEvent, buffer)
	m.subMu.Lock()
	id := m.nextSub
	m.nextSub++
	m.subs[id] = ch
	m.subMu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			m.subMu.Lock()
			delete(m.subs, id)
			close(ch)
			m.subMu.Unlock()
		})
	}
}

func (m *Manager) emit(k key, rt domain.ServiceRuntime) {
	ev := domain.StatusEvent{ProjectID: k.project, Service: k.name, Runtime: rt}
	m.subMu.Lock()
	defer m.subMu.Unlock()
	for _, ch := range m.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// SystemLog appends a DevTakeoff-generated line to a service's log.
func (m *Manager) SystemLog(project int64, name, text string) {
	m.logs.Append(project, name, domain.StreamSystem, text)
}

// Status returns the runtime of a process (stopped if unknown).
func (m *Manager) Status(project int64, name string) domain.ServiceRuntime {
	p := m.get(key{project, name})
	if p == nil {
		return domain.ServiceRuntime{Status: domain.RunStopped}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.runtimeLocked()
}

func (m *Manager) get(k key) *proc {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.procs[k]
}

func (m *Manager) getOrCreate(k key) (*proc, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrManagerClosed
	}
	p := m.procs[k]
	if p == nil {
		p = &proc{key: k, status: domain.RunStopped}
		m.procs[k] = p
	}
	return p, nil
}

func (p *proc) runtimeLocked() domain.ServiceRuntime {
	rt := domain.ServiceRuntime{Status: p.status, Restarts: p.restarts, StartedAt: p.startedAt, ProfileID: p.spec.ProfileID}
	if p.spec.EnvHash != "" && isActive(p.status) {
		h := p.spec.EnvHash
		rt.EnvHash = &h
	}
	if (p.status == domain.RunStarting || p.status == domain.RunRunning || p.status == domain.RunStopping) && p.pid > 0 {
		pid := p.pid
		rt.PID = &pid
	}
	if p.exitCode != nil {
		c := *p.exitCode
		rt.ExitCode = &c
	}
	if p.errMsg != "" {
		e := p.errMsg
		rt.Error = &e
	}
	return rt
}

func isActive(status string) bool {
	return status == domain.RunStarting || status == domain.RunRunning || status == domain.RunStopping
}

// ResolveWorkDir resolves dir (relative to root or absolute) and verifies it
// exists, is a directory and stays inside root after resolving symlinks.
func ResolveWorkDir(root, dir string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("%w: project root is not set", ErrWorkDirOutside)
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve project root: %w", err)
	}
	p := dir
	if p == "" {
		p = "."
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(rootAbs, p)
	}
	p = filepath.Clean(p)
	if !within(rootAbs, p) {
		// Lexical escape, e.g. "../other".
		rootReal, rerr := filepath.EvalSymlinks(rootAbs)
		if rerr != nil || !within(rootReal, p) {
			return "", fmt.Errorf("%w: %q", ErrWorkDirOutside, dir)
		}
	}
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("%w: %q", ErrWorkDirMissing, dir)
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", fmt.Errorf("resolve project root: %w", err)
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("%w: %q", ErrWorkDirMissing, dir)
	}
	if !within(rootReal, real) {
		return "", fmt.Errorf("%w: %q resolves to %s", ErrWorkDirOutside, dir, real)
	}
	return real, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// BuildEnv merges base (KEY=VALUE pairs) with overrides; overrides win.
// Keys listed in exclude, and DEVTAKEOFF_* keys, are not inherited.
func BuildEnv(base []string, overrides map[string]string, exclude []string) []string {
	skip := map[string]bool{}
	for _, k := range exclude {
		skip[k] = true
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if _, over := overrides[k]; over || skip[k] || strings.HasPrefix(k, "DEVTAKEOFF_") {
			continue
		}
		out = append(out, kv)
	}
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+overrides[k])
	}
	return out
}

// Start launches spec. It returns once the process has been spawned (status
// "starting") or failed to spawn. Readiness is tracked asynchronously; use
// WaitSettled to block until running/failed.
func (m *Manager) Start(spec Spec) (domain.ServiceRuntime, error) {
	if strings.TrimSpace(spec.Name) == "" {
		return domain.ServiceRuntime{}, errors.New("process name is required")
	}
	k := key{spec.Project, spec.Name}
	p, err := m.getOrCreate(k)
	if err != nil {
		return domain.ServiceRuntime{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if isActive(p.status) {
		return p.runtimeLocked(), ErrAlreadyRunning
	}
	if p.restartTimer != nil {
		p.restartTimer.Stop()
		p.restartTimer = nil
	}
	p.restarts = 0
	p.spec = spec
	err = m.launchLocked(p)
	return p.runtimeLocked(), err
}

// failLocked marks p failed with msg and records a system log line.
func (m *Manager) failLocked(p *proc, msg string) {
	p.status = domain.RunFailed
	p.errMsg = msg
	p.pid = 0
	m.logs.Append(p.key.project, p.key.name, domain.StreamSystem, msg)
	m.emit(p.key, p.runtimeLocked())
}

func (m *Manager) launchLocked(p *proc) error {
	spec := p.spec
	redact := newRedactor(spec.Secrets)
	p.exitCode = nil
	p.errMsg = ""
	p.stopping = false

	if m.ctx.Err() != nil {
		return ErrManagerClosed
	}
	dir, err := ResolveWorkDir(spec.Root, spec.Dir)
	if err != nil {
		m.failLocked(p, redact("cannot start: "+err.Error()))
		return err
	}
	name, argv, err := BuildArgv(spec.Command, spec.Args)
	if err != nil {
		m.failLocked(p, redact("cannot start: invalid command: "+err.Error()))
		return err
	}
	cmd := exec.Command(name, argv...)
	if cmd.Err != nil {
		var msg string
		if errors.Is(cmd.Err, exec.ErrNotFound) {
			msg = fmt.Sprintf("cannot start: executable %q not found in PATH", name)
			err = fmt.Errorf("%w: %s", ErrExecNotFound, name)
		} else {
			msg = "cannot start: " + cmd.Err.Error()
			err = cmd.Err
		}
		m.failLocked(p, redact(msg))
		return err
	}
	cmd.Dir = dir
	cmd.Env = BuildEnv(os.Environ(), spec.Env, m.opts.ExcludeEnv)
	setSysProcAttr(cmd)

	outR, outW, err := os.Pipe()
	if err != nil {
		m.failLocked(p, "cannot start: "+err.Error())
		return err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		m.failLocked(p, "cannot start: "+err.Error())
		return err
	}
	cmd.Stdout = outW
	cmd.Stderr = errW
	if err := cmd.Start(); err != nil {
		outR.Close()
		outW.Close()
		errR.Close()
		errW.Close()
		msg := "cannot start: " + err.Error()
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			msg = fmt.Sprintf("cannot start: executable %q not found", name)
			err = fmt.Errorf("%w: %s", ErrExecNotFound, name)
		}
		m.failLocked(p, redact(msg))
		return err
	}
	// The child holds its own copies of the write ends.
	outW.Close()
	errW.Close()

	now := time.Now().UTC()
	p.cmd = cmd
	p.pid = cmd.Process.Pid
	p.startedAt = &now
	p.status = domain.RunStarting
	p.generation++
	gen := p.generation
	done := make(chan struct{})
	p.done = done
	ctx, cancel := context.WithCancel(m.ctx)
	p.cancel = cancel

	m.logs.Append(p.key.project, p.key.name, domain.StreamSystem,
		redact(fmt.Sprintf("starting %q in %s (pid %d)", displayCommand(spec), displayDir(spec.Dir), p.pid)))
	m.emit(p.key, p.runtimeLocked())

	var readers sync.WaitGroup
	readers.Add(2)
	vals := redactable(spec.Secrets)
	go m.readLines(&readers, outR, p.key, domain.StreamStdout, redact, vals)
	go m.readLines(&readers, errR, p.key, domain.StreamStderr, redact, vals)
	go m.wait(p, cmd, gen, done, &readers)
	go m.awaitReady(ctx, p, gen, spec)
	return nil
}

func displayDir(d string) string {
	if d == "" {
		return "."
	}
	return d
}

func displayCommand(spec Spec) string {
	s := spec.Command
	for _, a := range spec.Args {
		s += " " + QuoteArg(a)
	}
	return s
}

func (m *Manager) readLines(wg *sync.WaitGroup, r io.ReadCloser, k key, stream string, redact func(string) string, secrets []string) {
	defer wg.Done()
	defer r.Close()
	keep := 0
	for _, v := range secrets {
		if len(v)-1 > keep {
			keep = len(v) - 1
		}
	}
	br := bufio.NewReaderSize(r, maxLineBytes)
	// Fragments of one long line are joined (up to maxJoinedLine) before
	// redaction so a secret straddling a read boundary is still caught.
	var buf []byte
	for {
		frag, isPrefix, err := br.ReadLine()
		buf = append(buf, frag...)
		if isPrefix && err == nil {
			if len(buf) >= maxJoinedLine+keep {
				// Very long line: emit a prefix that splits no secret and keep a
				// tail that may hold the start of one.
				cut := safeCut(string(buf), secrets, keep)
				if cut > 0 {
					m.logs.Append(k.project, k.name, stream, redact(string(buf[:cut])))
					buf = append([]byte(nil), buf[cut:]...)
				}
			}
			continue
		}
		if len(buf) > 0 || err == nil {
			m.logs.Append(k.project, k.name, stream, redact(string(buf)))
		}
		buf = buf[:0]
		if err != nil {
			return
		}
	}
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if code := ee.ExitCode(); code >= 0 {
			return code
		}
		if ws, ok := signalOf(ee); ok {
			return 128 + ws
		}
	}
	return -1
}

func (m *Manager) wait(p *proc, cmd *exec.Cmd, gen int, done chan struct{}, readers *sync.WaitGroup) {
	err := cmd.Wait()
	code := exitCodeOf(err)
	pgid := cmd.Process.Pid

	// Give the readers a moment to flush the last lines so logs stay ordered.
	flushed := make(chan struct{})
	go func() { readers.Wait(); close(flushed) }()
	select {
	case <-flushed:
	case <-time.After(500 * time.Millisecond):
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.generation {
		close(done)
		return
	}
	if p.cancel != nil {
		p.cancel()
	}
	p.exitCode = &code
	prev := p.status
	switch {
	case p.stopping:
		p.status = domain.RunStopped
		p.errMsg = ""
		m.logs.Append(p.key.project, p.key.name, domain.StreamSystem, fmt.Sprintf("stopped (exit code %d)", code))
	case prev == domain.RunStarting:
		p.status = domain.RunFailed
		p.errMsg = fmt.Sprintf("exited with code %d during startup", code)
		m.logs.Append(p.key.project, p.key.name, domain.StreamSystem, p.errMsg)
	case prev == domain.RunRunning:
		p.status = domain.RunFailed
		p.errMsg = fmt.Sprintf("exited unexpectedly with code %d", code)
		m.logs.Append(p.key.project, p.key.name, domain.StreamSystem, p.errMsg)
	default:
		// Already failed (e.g. health timeout) — keep the original error.
		p.status = domain.RunFailed
	}
	p.pid = 0
	// Clean up any orphans left in the group we created (not for user stops:
	// Stop handles those with its own grace period).
	if !p.stopping && groupAlive(pgid) {
		_ = killGroup(cmd, pgid)
	}
	shouldRestart := !p.stopping && p.status == domain.RunFailed && p.spec.AutoRestart &&
		p.restarts < m.opts.MaxRestarts && m.ctx.Err() == nil
	m.emit(p.key, p.runtimeLocked())
	close(done)

	if shouldRestart {
		backoff := m.opts.RestartBackoff << p.restarts
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
		p.restarts++
		attempt := p.restarts
		m.logs.Append(p.key.project, p.key.name, domain.StreamSystem,
			fmt.Sprintf("auto-restart %d/%d in %s", attempt, m.opts.MaxRestarts, backoff))
		p.restartTimer = time.AfterFunc(backoff, func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.restartTimer == nil || p.status != domain.RunFailed || p.stopping || m.ctx.Err() != nil {
				return
			}
			p.restartTimer = nil
			_ = m.launchLocked(p)
		})
	}
}

func (m *Manager) awaitReady(ctx context.Context, p *proc, gen int, spec Spec) {
	timeout := spec.HealthTimeout
	if timeout <= 0 {
		timeout = m.opts.DefaultHealth
	}
	var err error
	switch {
	case spec.HealthURL != "":
		err = pollUntil(ctx, timeout, m.opts.HealthPollInterval, func(c context.Context) bool { return httpHealthy(c, spec.HealthURL) })
	case spec.Port > 0:
		err = pollUntil(ctx, timeout, m.opts.HealthPollInterval, func(c context.Context) bool { return tcpOpen(c, spec.Port) })
	default:
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case <-time.After(m.opts.StartupGrace):
		}
	}
	if ctx.Err() != nil {
		return // stopped, exited or manager closing
	}

	p.mu.Lock()
	if gen != p.generation || p.status != domain.RunStarting {
		p.mu.Unlock()
		return
	}
	if err == nil {
		p.status = domain.RunRunning
		m.logs.Append(p.key.project, p.key.name, domain.StreamSystem, fmt.Sprintf("running (pid %d)", p.pid))
		m.emit(p.key, p.runtimeLocked())
		p.mu.Unlock()
		return
	}
	target := spec.HealthURL
	if target == "" {
		target = "port " + strconv.Itoa(spec.Port)
	}
	msg := fmt.Sprintf("health check (%s) did not pass within %s; stopping process", target, timeout)
	p.status = domain.RunFailed
	p.errMsg = msg
	m.logs.Append(p.key.project, p.key.name, domain.StreamSystem, msg)
	m.emit(p.key, p.runtimeLocked())
	cmd, pgid, done := p.cmd, p.pid, p.done
	shutdown := p.spec.ShutdownTimeout
	p.mu.Unlock()
	m.terminate(cmd, pgid, done, shutdown, p.key)
}

func pollUntil(ctx context.Context, timeout, every time.Duration, check func(context.Context) bool) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if check(ctx) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errHealthTimedOut
		case <-tick.C:
		}
	}
}

var healthClient = &http.Client{Timeout: 2 * time.Second}

func httpHealthy(ctx context.Context, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := healthClient.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}

func tcpOpen(ctx context.Context, port int) bool {
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// terminate sends SIGTERM to the group, waits up to grace for the leader to
// exit, then SIGKILLs the group. Leftover group members are killed too.
func (m *Manager) terminate(cmd *exec.Cmd, pgid int, done <-chan struct{}, grace time.Duration, k key) {
	if grace <= 0 {
		grace = m.opts.DefaultShutdown
	}
	if pgid <= 0 || done == nil {
		return
	}
	if err := terminateGroup(cmd, pgid); err != nil {
		m.log.Warn("SIGTERM failed", "service", k.name, "pid", pgid, "err", err)
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		m.logs.Append(k.project, k.name, domain.StreamSystem,
			fmt.Sprintf("did not exit within %s; sending SIGKILL", grace))
		_ = killGroup(cmd, pgid)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			m.log.Error("process did not exit after SIGKILL", "service", k.name, "pid", pgid)
		}
	}
	if groupAlive(pgid) {
		_ = killGroup(cmd, pgid)
	}
}

// Stop gracefully stops a process (SIGTERM to its group, SIGKILL after the
// shutdown timeout). Stopping a process that is not running is a no-op.
func (m *Manager) Stop(project int64, name string) domain.ServiceRuntime {
	k := key{project, name}
	p := m.get(k)
	if p == nil {
		return domain.ServiceRuntime{Status: domain.RunStopped}
	}
	p.mu.Lock()
	if p.restartTimer != nil {
		p.restartTimer.Stop()
		p.restartTimer = nil
	}
	switch p.status {
	case domain.RunStopping:
		done := p.done
		p.mu.Unlock()
		<-done
		return m.Status(project, name)
	case domain.RunStarting, domain.RunRunning:
	default:
		rt := p.runtimeLocked()
		p.mu.Unlock()
		return rt
	}
	p.stopping = true
	p.status = domain.RunStopping
	if p.cancel != nil {
		p.cancel()
	}
	cmd, pgid, done := p.cmd, p.pid, p.done
	grace := p.spec.ShutdownTimeout
	if grace <= 0 {
		grace = m.opts.DefaultShutdown
	}
	m.logs.Append(project, name, domain.StreamSystem, fmt.Sprintf("stopping (SIGTERM to process group %d)", pgid))
	m.emit(k, p.runtimeLocked())
	p.mu.Unlock()

	m.terminate(cmd, pgid, done, grace, k)
	return m.Status(project, name)
}

// WaitSettled blocks until the process is no longer starting/stopping (or ctx ends).
func (m *Manager) WaitSettled(ctx context.Context, project int64, name string) domain.ServiceRuntime {
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for {
		rt := m.Status(project, name)
		if rt.Status != domain.RunStarting && rt.Status != domain.RunStopping {
			return rt
		}
		select {
		case <-ctx.Done():
			return rt
		case <-t.C:
		}
	}
}

// Forget removes a stopped process record (e.g. after the service is deleted).
func (m *Manager) Forget(project int64, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key{project, name}
	if p := m.procs[k]; p != nil {
		p.mu.Lock()
		active := isActive(p.status)
		if !active {
			// A pending auto-restart must not resurrect a forgotten process
			// (e.g. a service renamed or deleted during its backoff).
			if p.restartTimer != nil {
				p.restartTimer.Stop()
				p.restartTimer = nil
			}
			p.stopping = true
		}
		p.mu.Unlock()
		if !active {
			delete(m.procs, k)
		}
	}
	m.logs.Clear(project, []string{name})
}

// StopProject stops every process of a project concurrently.
func (m *Manager) StopProject(project int64) {
	m.stopWhere(func(k key) bool { return k.project == project })
}

func (m *Manager) stopWhere(match func(key) bool) {
	m.mu.RLock()
	var keys []key
	for k := range m.procs {
		if match(k) {
			keys = append(keys, k)
		}
	}
	m.mu.RUnlock()
	var wg sync.WaitGroup
	for _, k := range keys {
		wg.Add(1)
		go func(k key) {
			defer wg.Done()
			m.Stop(k.project, k.name)
		}(k)
	}
	wg.Wait()
}

// Shutdown stops all managed processes and refuses new starts.
func (m *Manager) Shutdown(ctx context.Context) {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	finished := make(chan struct{})
	go func() {
		m.stopWhere(func(key) bool { return true })
		close(finished)
	}()
	select {
	case <-finished:
	case <-ctx.Done():
		m.log.Warn("shutdown deadline reached while stopping services")
	}
	m.cancel()
}

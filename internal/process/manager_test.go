//go:build !windows

package process

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	m := NewManager(Options{
		LogBufferSize:      200,
		StartupGrace:       150 * time.Millisecond,
		HealthPollInterval: 50 * time.Millisecond,
		DefaultHealth:      3 * time.Second,
		DefaultShutdown:    2 * time.Second,
		MaxRestarts:        2,
		RestartBackoff:     20 * time.Millisecond,
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.Shutdown(ctx)
	})
	return m
}

func spec(t *testing.T, name, command string) Spec {
	return Spec{Project: 1, Name: name, Command: command, Root: t.TempDir(), Dir: "."}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func logText(m *Manager, name string) string {
	var b strings.Builder
	for _, l := range m.Logs().Query(1, LogQuery{Services: []string{name}}) {
		b.WriteString(l.Stream + ": " + l.Text + "\n")
	}
	return b.String()
}

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	if err != nil {
		return false
	}
	// A zombie still answers kill(0); check its state.
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 2 && fields[2] == "Z" {
			return false
		}
	}
	return true
}

func TestStartStopKillsWholeGroup(t *testing.T) {
	m := newTestManager(t)
	s := spec(t, "svc", `echo hi; sleep 300 & echo child=$!; wait`)
	rt, err := m.Start(s)
	if err != nil {
		t.Fatal(err)
	}
	if rt.Status != domain.RunStarting || rt.PID == nil {
		t.Fatalf("unexpected runtime after start: %+v", rt)
	}
	rt = m.WaitSettled(context.Background(), 1, "svc")
	if rt.Status != domain.RunRunning || rt.PID == nil || *rt.PID <= 0 {
		t.Fatalf("expected running with pid, got %+v", rt)
	}
	leader := *rt.PID
	var child int
	waitFor(t, "child pid in logs", func() bool {
		mm := regexp.MustCompile(`child=(\d+)`).FindStringSubmatch(logText(m, "svc"))
		if mm == nil {
			return false
		}
		child, _ = strconv.Atoi(mm[1])
		return true
	})
	if !strings.Contains(logText(m, "svc"), "stdout: hi") {
		t.Fatalf("missing stdout line:\n%s", logText(m, "svc"))
	}
	if _, err := m.Start(s); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second start err = %v", err)
	}

	rt = m.Stop(1, "svc")
	if rt.Status != domain.RunStopped || rt.PID != nil {
		t.Fatalf("after stop: %+v", rt)
	}
	waitFor(t, "leader and child gone", func() bool { return !pidAlive(leader) && !pidAlive(child) })
	if !strings.Contains(logText(m, "svc"), "stopped") {
		t.Fatalf("missing stop log:\n%s", logText(m, "svc"))
	}
	// Stopping again is a no-op.
	if rt := m.Stop(1, "svc"); rt.Status != domain.RunStopped {
		t.Fatalf("stop twice: %+v", rt)
	}
}

func TestSigkillAfterShutdownTimeout(t *testing.T) {
	m := newTestManager(t)
	s := spec(t, "stubborn", `trap '' TERM; echo ready; while true; do sleep 1; done`)
	s.ShutdownTimeout = 300 * time.Millisecond
	if _, err := m.Start(s); err != nil {
		t.Fatal(err)
	}
	rt := m.WaitSettled(context.Background(), 1, "stubborn")
	if rt.Status != domain.RunRunning {
		t.Fatalf("not running: %+v", rt)
	}
	pid := *rt.PID
	waitFor(t, "ready", func() bool { return strings.Contains(logText(m, "stubborn"), "ready") })
	start := time.Now()
	rt = m.Stop(1, "stubborn")
	if rt.Status != domain.RunStopped {
		t.Fatalf("after stop: %+v", rt)
	}
	if time.Since(start) < 300*time.Millisecond {
		t.Fatal("SIGKILL sent before shutdown timeout")
	}
	if !strings.Contains(logText(m, "stubborn"), "SIGKILL") {
		t.Fatalf("expected SIGKILL log:\n%s", logText(m, "stubborn"))
	}
	waitFor(t, "process gone", func() bool { return !pidAlive(pid) })
}

func TestUnexpectedExitMarksFailed(t *testing.T) {
	m := newTestManager(t)
	s := spec(t, "crashy", `echo working; sleep 0.5; echo dying >&2; exit 3`)
	if _, err := m.Start(s); err != nil {
		t.Fatal(err)
	}
	if rt := m.WaitSettled(context.Background(), 1, "crashy"); rt.Status != domain.RunRunning {
		t.Fatalf("expected running first: %+v", rt)
	}
	waitFor(t, "failed", func() bool { return m.Status(1, "crashy").Status == domain.RunFailed })
	rt := m.Status(1, "crashy")
	if rt.ExitCode == nil || *rt.ExitCode != 3 || rt.Error == nil || *rt.Error != "exited unexpectedly with code 3" || rt.PID != nil {
		t.Fatalf("unexpected runtime: %+v", rt)
	}
	logs := logText(m, "crashy")
	if !strings.Contains(logs, "stderr: dying") || !strings.Contains(logs, "system: exited unexpectedly with code 3") {
		t.Fatalf("logs:\n%s", logs)
	}
}

func TestExitDuringStartup(t *testing.T) {
	m := newTestManager(t)
	s := spec(t, "early", `exit 2`)
	s.Port = 1 // TCP health that never passes; process exits first
	if _, err := m.Start(s); err != nil {
		t.Fatal(err)
	}
	rt := m.WaitSettled(context.Background(), 1, "early")
	if rt.Status != domain.RunFailed || rt.Error == nil || !strings.Contains(*rt.Error, "exited with code 2 during startup") {
		t.Fatalf("runtime: %+v", rt)
	}
}

func TestExecutableNotFound(t *testing.T) {
	m := newTestManager(t)
	rt, err := m.Start(spec(t, "missing", "definitely-not-a-real-binary-xyz --flag"))
	if !errors.Is(err, ErrExecNotFound) {
		t.Fatalf("err = %v", err)
	}
	if rt.Status != domain.RunFailed || rt.Error == nil || !strings.Contains(*rt.Error, "not found") {
		t.Fatalf("runtime: %+v", rt)
	}
}

func TestWorkDirChecks(t *testing.T) {
	m := newTestManager(t)
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "svc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		dir  string
		want error
	}{
		{"../", ErrWorkDirOutside},
		{"svc/../../x", ErrWorkDirOutside},
		{outside, ErrWorkDirOutside},
		{"escape", ErrWorkDirOutside},
		{"nope", ErrWorkDirMissing},
		{"svc", nil},
		{filepath.Join(root, "svc"), nil},
		{"", nil},
	}
	for _, tt := range tests {
		_, err := ResolveWorkDir(root, tt.dir)
		if !errors.Is(err, tt.want) {
			t.Errorf("ResolveWorkDir(%q) err = %v want %v", tt.dir, err, tt.want)
		}
	}
	s := Spec{Project: 1, Name: "esc", Command: "true", Root: root, Dir: "../"}
	if _, err := m.Start(s); !errors.Is(err, ErrWorkDirOutside) {
		t.Fatalf("start err = %v", err)
	}
	if rt := m.Status(1, "esc"); rt.Status != domain.RunFailed {
		t.Fatalf("status = %+v", rt)
	}
}

func TestSecretRedactionAndEnvInjection(t *testing.T) {
	m := newTestManager(t)
	s := spec(t, "leaky", `echo "token=$API_TOKEN plain=$PLAIN"; sleep 300`)
	s.Env = map[string]string{"API_TOKEN": "s3cr3t-value", "PLAIN": "visible"}
	s.Secrets = []string{"s3cr3t-value"}
	if _, err := m.Start(s); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "output", func() bool { return strings.Contains(logText(m, "leaky"), "stdout: token") })
	logs := logText(m, "leaky")
	if strings.Contains(logs, "s3cr3t-value") {
		t.Fatalf("secret leaked:\n%s", logs)
	}
	if !strings.Contains(logs, "token=****** plain=visible") {
		t.Fatalf("logs:\n%s", logs)
	}
	m.Stop(1, "leaky")
}

func TestHTTPHealthCheck(t *testing.T) {
	m := newTestManager(t)
	var ready sync.WaitGroup
	ready.Add(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	s := spec(t, "healthy", `sleep 300`)
	s.HealthURL = srv.URL + "/health"
	if _, err := m.Start(s); err != nil {
		t.Fatal(err)
	}
	if rt := m.WaitSettled(context.Background(), 1, "healthy"); rt.Status != domain.RunRunning {
		t.Fatalf("runtime: %+v", rt)
	}
	m.Stop(1, "healthy")

	s2 := spec(t, "unhealthy", `sleep 300`)
	s2.HealthURL = srv.URL + "/missing"
	s2.HealthTimeout = 300 * time.Millisecond
	s2.ShutdownTimeout = time.Second
	if _, err := m.Start(s2); err != nil {
		t.Fatal(err)
	}
	pid := *m.Status(1, "unhealthy").PID
	rt := m.WaitSettled(context.Background(), 1, "unhealthy")
	if rt.Status != domain.RunFailed || rt.Error == nil || !strings.Contains(*rt.Error, "health check") {
		t.Fatalf("runtime: %+v", rt)
	}
	waitFor(t, "unhealthy process killed", func() bool { return !pidAlive(pid) })
	waitFor(t, "status keeps health error", func() bool {
		rt := m.Status(1, "unhealthy")
		return rt.Status == domain.RunFailed && rt.Error != nil && strings.Contains(*rt.Error, "health check") && rt.PID == nil
	})
}

func TestAutoRestart(t *testing.T) {
	m := newTestManager(t)
	s := spec(t, "flaky", `echo attempt; exit 1`)
	s.AutoRestart = true
	if _, err := m.Start(s); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "two restarts then give up", func() bool {
		rt := m.Status(1, "flaky")
		return rt.Restarts == 2 && rt.Status == domain.RunFailed &&
			strings.Count(logText(m, "flaky"), "stdout: attempt") == 3
	})
	time.Sleep(200 * time.Millisecond)
	if n := strings.Count(logText(m, "flaky"), "stdout: attempt"); n != 3 {
		t.Fatalf("expected exactly 3 attempts, got %d", n)
	}
}

func TestStatusEvents(t *testing.T) {
	m := newTestManager(t)
	ch, cancel := m.SubscribeStatus(32)
	defer cancel()
	if _, err := m.Start(spec(t, "ev", "sleep 300")); err != nil {
		t.Fatal(err)
	}
	m.WaitSettled(context.Background(), 1, "ev")
	m.Stop(1, "ev")
	var seen []string
	timeout := time.After(2 * time.Second)
	for len(seen) < 4 {
		select {
		case ev := <-ch:
			if ev.Service == "ev" {
				seen = append(seen, ev.Runtime.Status)
			}
		case <-timeout:
			t.Fatalf("events seen: %v", seen)
		}
	}
	want := []string{domain.RunStarting, domain.RunRunning, domain.RunStopping, domain.RunStopped}
	if fmt.Sprint(seen) != fmt.Sprint(want) {
		t.Fatalf("events %v want %v", seen, want)
	}
}

func TestConcurrentStartStop(t *testing.T) {
	m := newTestManager(t)
	root := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		name := fmt.Sprintf("svc-%d", i%3)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 3; j++ {
				_, _ = m.Start(Spec{Project: 1, Name: name, Command: "sleep 300", Root: root, ShutdownTimeout: time.Second})
				_ = m.Status(1, name)
				_ = m.Logs().Query(1, LogQuery{})
				m.Stop(1, name)
			}
		}()
	}
	wg.Wait()
	for i := 0; i < 3; i++ {
		if rt := m.Status(1, fmt.Sprintf("svc-%d", i)); rt.Status != domain.RunStopped {
			t.Fatalf("svc-%d: %+v", i, rt)
		}
	}
}

func TestShutdownStopsEverything(t *testing.T) {
	m := NewManager(Options{StartupGrace: 50 * time.Millisecond, DefaultShutdown: time.Second})
	root := t.TempDir()
	var pids []int
	for i := 0; i < 3; i++ {
		rt, err := m.Start(Spec{Project: int64(i), Name: "s", Command: "sleep 300", Root: root})
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, *rt.PID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.Shutdown(ctx)
	for _, pid := range pids {
		if pidAlive(pid) {
			t.Fatalf("pid %d still alive after shutdown", pid)
		}
	}
	if _, err := m.Start(Spec{Project: 9, Name: "late", Command: "true", Root: root}); !errors.Is(err, ErrManagerClosed) {
		t.Fatalf("start after shutdown err = %v", err)
	}
}

func TestBuildEnv(t *testing.T) {
	got := BuildEnv([]string{"PATH=/bin", "PORT=7777", "DEVTAKEOFF_MODE=local", "A=1"}, map[string]string{"A": "2", "B": "3"}, []string{"PORT"})
	want := []string{"PATH=/bin", "A=2", "B=3"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

// A service renamed/deleted during its auto-restart backoff must not be
// relaunched by the pending timer.
func TestForgetCancelsPendingRestart(t *testing.T) {
	m := NewManager(Options{
		LogBufferSize: 200, StartupGrace: 150 * time.Millisecond, HealthPollInterval: 50 * time.Millisecond,
		DefaultHealth: 3 * time.Second, DefaultShutdown: 2 * time.Second,
		MaxRestarts: 2, RestartBackoff: 400 * time.Millisecond,
	})
	s := spec(t, "flaky", `if [ -f first ]; then touch second; sleep 300; else touch first; exit 1; fi`)
	s.AutoRestart = true
	if _, err := m.Start(s); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "backoff scheduled", func() bool {
		m.mu.RLock()
		p := m.procs[key{1, "flaky"}]
		m.mu.RUnlock()
		if p == nil {
			return false
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.restartTimer != nil
	})
	m.Forget(1, "flaky")
	time.Sleep(700 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(s.Root, "second")); err == nil {
		t.Fatal("forgotten service was relaunched by its restart timer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.Shutdown(ctx)
	m.mu.RLock()
	n := len(m.procs)
	m.mu.RUnlock()
	if n != 0 {
		t.Fatalf("expected no tracked processes after shutdown, got %d", n)
	}
}

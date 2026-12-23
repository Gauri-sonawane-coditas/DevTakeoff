// Package workspace gives every signed-in person a private workspace: their own
// folder, SQLite database, encryption key and service.Service. Requests are
// routed to the workspace of the session's user, so one person's data is never
// reachable through another person's ids, by construction rather than by
// remembering an owner check in every query.
package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/service"
)

// PublicKey names the workspace behind unauthenticated routes (/api/info,
// downloads). It holds no user data. It can't collide with Key(), which is hex.
const PublicKey = "_public"

// Defaults.
const (
	DefaultIdleTTL   = 15 * time.Minute
	DefaultMaxActive = 200
)

// ErrBusy is returned when every workspace slot is in use.
var ErrBusy = errors.New("workspace: too many active workspaces")

// Factory opens the workspace stored in dir (creating it on first use). The
// returned func releases everything the service holds (database, processes).
type Factory func(ctx context.Context, dir string) (*service.Service, func(), error)

// Options configure a Manager.
type Options struct {
	IdleTTL   time.Duration
	MaxActive int
	Logger    *slog.Logger
	Now       func() time.Time
}

// Manager opens workspaces on demand and closes idle ones.
type Manager struct {
	root    string
	factory Factory
	opts    Options

	mu      sync.Mutex
	entries map[string]*entry
	closed  bool

	stop chan struct{}
	done chan struct{}
}

type entry struct {
	svc      *service.Service
	closeFn  func()
	refs     int
	lastUsed time.Time
}

// Key maps a Google account id to its workspace folder name.
func Key(sub string) string {
	sum := sha256.Sum256([]byte("devtakeoff-workspace\x00" + sub))
	return hex.EncodeToString(sum[:16])
}

// New returns a Manager storing workspaces under root/users.
func New(root string, f Factory, o Options) (*Manager, error) {
	if o.IdleTTL <= 0 {
		o.IdleTTL = DefaultIdleTTL
	}
	if o.MaxActive <= 0 {
		o.MaxActive = DefaultMaxActive
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if err := os.MkdirAll(filepath.Join(root, "users"), 0o700); err != nil {
		return nil, err
	}
	m := &Manager{root: root, factory: f, opts: o, entries: map[string]*entry{}, stop: make(chan struct{}), done: make(chan struct{})}
	go m.janitor()
	return m, nil
}

// Dir is the folder of a workspace key.
func (m *Manager) Dir(key string) string { return filepath.Join(m.root, "users", key) }

// Acquire returns the workspace's service and a release func the caller must
// call when the request is done. A workspace with open requests is never closed.
func (m *Manager) Acquire(ctx context.Context, key string) (*service.Service, func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, nil, errors.New("workspace: shutting down")
	}
	e, ok := m.entries[key]
	if !ok {
		for len(m.entries) >= m.opts.MaxActive {
			if !m.evictOldestIdleLocked() {
				return nil, nil, ErrBusy
			}
		}
		svc, closeFn, err := m.factory(ctx, m.Dir(key))
		if err != nil {
			return nil, nil, err
		}
		e = &entry{svc: svc, closeFn: closeFn}
		m.entries[key] = e
	}
	e.refs++
	e.lastUsed = m.opts.Now()
	var once sync.Once
	return e.svc, func() {
		once.Do(func() {
			m.mu.Lock()
			e.refs--
			e.lastUsed = m.opts.Now()
			m.mu.Unlock()
		})
	}, nil
}

// Active reports how many workspaces are open.
func (m *Manager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

func (m *Manager) evictOldestIdleLocked() bool {
	keys := make([]string, 0, len(m.entries))
	for k, e := range m.entries {
		if e.refs == 0 && k != PublicKey {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return false
	}
	sort.Slice(keys, func(i, j int) bool { return m.entries[keys[i]].lastUsed.Before(m.entries[keys[j]].lastUsed) })
	m.closeLocked(keys[0])
	return true
}

func (m *Manager) closeLocked(key string) {
	e := m.entries[key]
	delete(m.entries, key)
	if e.closeFn != nil {
		e.closeFn()
	}
}

func (m *Manager) janitor() {
	defer close(m.done)
	t := time.NewTicker(m.opts.IdleTTL / 3)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.sweep()
		}
	}
}

func (m *Manager) sweep() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.opts.Now()
	for k, e := range m.entries {
		if k != PublicKey && e.refs == 0 && now.Sub(e.lastUsed) >= m.opts.IdleTTL {
			m.opts.Logger.Debug("closing idle workspace", "workspace", k[:min(8, len(k))])
			m.closeLocked(k)
		}
	}
}

// Close stops the janitor and closes every workspace.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	close(m.stop)
	m.mu.Unlock()
	<-m.done
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.entries {
		m.closeLocked(k)
	}
}

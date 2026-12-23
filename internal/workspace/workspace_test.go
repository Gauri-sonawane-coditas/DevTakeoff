package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/service"
)

type fakeFactory struct {
	mu      sync.Mutex
	opened  map[string]int
	closed  map[string]int
	failFor string
}

func newFake() *fakeFactory { return &fakeFactory{opened: map[string]int{}, closed: map[string]int{}} }

func (f *fakeFactory) open(_ context.Context, dir string) (*service.Service, func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := filepath.Base(dir)
	if name == f.failFor {
		return nil, nil, errors.New("boom")
	}
	f.opened[name]++
	return new(service.Service), func() { f.mu.Lock(); f.closed[name]++; f.mu.Unlock() }, nil
}

func TestKey(t *testing.T) {
	a, b := Key("1001"), Key("1002")
	if a == b || a != Key("1001") {
		t.Fatal("key must be stable and distinct per account")
	}
	if len(a) != 32 || strings.ContainsAny(a, "/.\\") || a == PublicKey {
		t.Fatalf("key %q is not a safe folder name", a)
	}
}

func TestSameKeySameServiceDifferentKeysDiffer(t *testing.T) {
	f := newFake()
	m, err := New(t.TempDir(), f.open, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	s1, rel1, _ := m.Acquire(ctx, Key("ada"))
	s2, rel2, _ := m.Acquire(ctx, Key("ada"))
	s3, rel3, _ := m.Acquire(ctx, Key("grace"))
	defer rel1()
	defer rel2()
	defer rel3()
	if s1 != s2 {
		t.Fatal("one person must always get the same workspace")
	}
	if s1 == s3 {
		t.Fatal("two people must never share a workspace")
	}
	if f.opened[Key("ada")] != 1 || m.Active() != 2 {
		t.Fatalf("opened = %v, active = %d", f.opened, m.Active())
	}
}

func TestFolderUnderUsersAndPrivate(t *testing.T) {
	root := t.TempDir()
	m, _ := New(root, newFake().open, Options{})
	defer m.Close()
	if got, want := m.Dir("abc"), filepath.Join(root, "users", "abc"); got != want {
		t.Fatalf("dir = %s", got)
	}
	st, err := os.Stat(filepath.Join(root, "users"))
	if err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("users dir: %v %v", st, err)
	}
}

func TestIdleEvictionSkipsBusyWorkspaces(t *testing.T) {
	f := newFake()
	now := time.Now()
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	m, _ := New(t.TempDir(), f.open, Options{IdleTTL: time.Minute, Now: clock})
	defer m.Close()
	ctx := context.Background()
	_, relBusy, _ := m.Acquire(ctx, "busy")
	_, relIdle, _ := m.Acquire(ctx, "idle")
	relIdle()
	mu.Lock()
	now = now.Add(2 * time.Minute)
	mu.Unlock()
	m.sweep()
	if f.closed["idle"] != 1 {
		t.Fatal("idle workspace must be closed")
	}
	if f.closed["busy"] != 0 {
		t.Fatal("a workspace with an open request must stay open")
	}
	relBusy()
	m.sweep() // lastUsed was just refreshed by release
	if f.closed["busy"] != 0 {
		t.Fatal("recently used workspace must stay open")
	}
	if _, rel, _ := m.Acquire(ctx, "idle"); rel != nil {
		rel()
	}
	if f.opened["idle"] != 2 {
		t.Fatal("an evicted workspace must reopen on demand")
	}
}

func TestMaxActive(t *testing.T) {
	f := newFake()
	m, _ := New(t.TempDir(), f.open, Options{MaxActive: 2})
	defer m.Close()
	ctx := context.Background()
	_, r1, _ := m.Acquire(ctx, "a")
	_, r2, _ := m.Acquire(ctx, "b")
	if _, _, err := m.Acquire(ctx, "c"); !errors.Is(err, ErrBusy) {
		t.Fatalf("all slots busy: err = %v", err)
	}
	r1()
	if _, r3, err := m.Acquire(ctx, "c"); err != nil {
		t.Fatalf("idle slot must be reclaimed: %v", err)
	} else {
		r3()
	}
	if f.closed["a"] != 1 {
		t.Fatal("least recently used idle workspace should have been closed")
	}
	r2()
}

func TestPublicIsNeverEvicted(t *testing.T) {
	f := newFake()
	m, _ := New(t.TempDir(), f.open, Options{MaxActive: 1})
	defer m.Close()
	ctx := context.Background()
	_, rel, _ := m.Acquire(ctx, PublicKey)
	rel()
	if _, _, err := m.Acquire(ctx, "someone"); !errors.Is(err, ErrBusy) {
		t.Fatalf("public workspace must not be evicted for a user: %v", err)
	}
}

func TestFactoryErrorAndDoubleRelease(t *testing.T) {
	f := newFake()
	f.failFor = "bad"
	m, _ := New(t.TempDir(), f.open, Options{})
	defer m.Close()
	if _, _, err := m.Acquire(context.Background(), "bad"); err == nil {
		t.Fatal("factory error must propagate")
	}
	if m.Active() != 0 {
		t.Fatal("failed open must not be cached")
	}
	_, rel, _ := m.Acquire(context.Background(), "ok")
	rel()
	rel() // must not drive refs negative
	m.mu.Lock()
	refs := m.entries["ok"].refs
	m.mu.Unlock()
	if refs != 0 {
		t.Fatalf("refs = %d", refs)
	}
}

func TestCloseClosesEverything(t *testing.T) {
	f := newFake()
	m, _ := New(t.TempDir(), f.open, Options{})
	_, rel, _ := m.Acquire(context.Background(), "a")
	rel()
	m.Close()
	m.Close() // idempotent
	if f.closed["a"] != 1 {
		t.Fatal("close must release workspaces")
	}
	if _, _, err := m.Acquire(context.Background(), "a"); err == nil {
		t.Fatal("acquire after close must fail")
	}
}

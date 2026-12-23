package watch

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestRelevant(t *testing.T) {
	tests := map[string]bool{"go.mod": true, "a/main.go": true, ".env.qa": true, "config.yaml": true,
		"x.toml": true, "README.md": false, "image.png": false, "Makefile": true}
	for p, want := range tests {
		if Relevant(p) != want {
			t.Errorf("Relevant(%q) = %v", p, !want)
		}
	}
}

func TestWatchDebouncesAndIgnoresIrrelevant(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "svc"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(nil, 100*time.Millisecond)
	defer m.Close()
	var calls atomic.Int32
	if err := m.Watch(1, root, func(paths []string) {
		if len(paths) == 1 {
			calls.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(root, "README.md"), []byte("x"), 0o644)
	time.Sleep(300 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatal("irrelevant change triggered")
	}
	for i := 0; i < 5; i++ {
		_ = os.WriteFile(filepath.Join(root, "svc", "main.go"), []byte("package main"), 0o644)
		time.Sleep(10 * time.Millisecond)
	}
	deadline := time.Now().Add(3 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	if n := calls.Load(); n != 1 {
		t.Fatalf("expected 1 debounced call, got %d", n)
	}
	m.Unwatch(1)
	m.Unwatch(1) // idempotent
}

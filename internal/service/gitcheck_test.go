package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGitIgnoreMatcher(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(repo, ".git", "info", "exclude"), "*.local\n")
	write(t, filepath.Join(repo, ".gitignore"), "# comment\n.env\n/build/\n*.secret\n!keep.secret\n**/tmp/cache\n")
	write(t, filepath.Join(repo, "svc", ".gitignore"), ".env.qa\n")
	tests := map[string]bool{
		".env": true, "svc/.env": true, ".env.example": false, "build/out.env": true, "svc/build/x": false,
		"a.secret": true, "keep.secret": false, "svc/.env.qa": true, ".env.qa": false, "x.local": true,
		"deep/tmp/cache": true, "svc/config.yaml": false,
	}
	for rel, want := range tests {
		repoOK, got := gitIgnoreStatus(context.Background(), repo, rel)
		if !repoOK || got != want {
			t.Errorf("%s: repo=%v ignored=%v want %v", rel, repoOK, got, want)
		}
	}
	if repoOK, _ := gitIgnoreStatus(context.Background(), t.TempDir(), ".env"); repoOK {
		t.Error("not a repository")
	}
	// Cache invalidates when .gitignore changes.
	time.Sleep(10 * time.Millisecond)
	write(t, filepath.Join(repo, ".gitignore"), "# nothing ignored any more\n")
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(filepath.Join(repo, ".gitignore"), future, future)
	if _, got := gitIgnoreStatus(context.Background(), repo, "a.secret"); got {
		t.Error("stale cached ignore result")
	}
}

// A malicious repository must not be able to run code through git config.
func TestGitCheckNeverRunsRepoConfig(t *testing.T) {
	repo := t.TempDir()
	marker := filepath.Join(t.TempDir(), "PWNED")
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(repo, ".git", "config"), "[core]\n\tfsmonitor = touch "+marker+"\n\thooksPath = /tmp\n[alias]\n\tcheck-ignore = !touch "+marker+"\n")
	write(t, filepath.Join(repo, ".gitignore"), ".env\n")
	for i := 0; i < 3; i++ {
		gitIgnoreStatus(context.Background(), repo, ".env.uat")
		gitIgnoreStatus(context.Background(), repo, ".env")
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("repository config executed a command")
	}
}

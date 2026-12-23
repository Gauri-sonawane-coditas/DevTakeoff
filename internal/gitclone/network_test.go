package gitclone

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Real-network checks against github.com. Opt in: DEVTAKEOFF_NET_TESTS=1 go test ./internal/gitclone
func TestRealGitHub(t *testing.T) {
	if os.Getenv("DEVTAKEOFF_NET_TESTS") != "1" {
		t.Skip("set DEVTAKEOFF_NET_TESTS=1 to run")
	}
	requireGit(t)
	c := newCloner()
	repo, err := c.Parse("https://github.com/octocat/Hello-World")
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "hw")
	if err := c.Clone(context.Background(), repo, "", "", dest); err != nil {
		t.Fatalf("public clone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "README")); err != nil {
		t.Errorf("README missing: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dest, ".git")); len(entries) != 0 {
		t.Error(".git must be an empty marker")
	}

	missing, _ := c.Parse("https://github.com/octocat/this-repo-does-not-exist-9f3a1")
	err = c.Clone(context.Background(), missing, "", "", filepath.Join(t.TempDir(), "x"))
	if k := kindOf(err); k != KindAuth && k != KindNotFound {
		t.Errorf("missing repo kind = %q (%v)", k, err)
	}
	const fake = "ghp_THIS_IS_NOT_A_REAL_TOKEN_0123456789"
	err = c.Clone(context.Background(), missing, "", fake, filepath.Join(t.TempDir(), "y"))
	if err == nil || kindOf(err) == "" {
		t.Fatalf("bad token must fail with a classified error, got %v", err)
	}
	if got := err.Error(); len(got) == 0 || contains(got, fake) {
		t.Errorf("token leaked into error: %q", got)
	}
	t.Logf("missing repo -> %v", err)

	err = c.Clone(context.Background(), repo, "no-such-branch", "", filepath.Join(t.TempDir(), "z"))
	if kindOf(err) != KindNotFound {
		t.Errorf("missing branch = %v", err)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

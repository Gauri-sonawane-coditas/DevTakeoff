package gitclone

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newCloner() *Cloner {
	return New(Options{Hosts: []string{"github.com", "gitlab.com"}})
}

func kindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}

func TestParse(t *testing.T) {
	c := newCloner()
	good := map[string]string{
		"https://github.com/acme/shop":                 "https://github.com/acme/shop",
		"https://github.com/acme/shop.git":             "https://github.com/acme/shop",
		"  https://GitHub.com/acme/shop/ ":             "https://github.com/acme/shop",
		"https://github.com:443/acme/shop":             "https://github.com/acme/shop",
		"https://gitlab.com/group/sub/group2/proj.git": "https://gitlab.com/group/sub/group2/proj",
	}
	for in, want := range good {
		r, err := c.Parse(in)
		if err != nil || r.URL != want {
			t.Errorf("Parse(%q) = %+v, %v; want %s", in, r, err, want)
		}
	}
	if r, _ := c.Parse("https://github.com/acme/shop.git"); r.Name != "shop" {
		t.Errorf("name = %q", r.Name)
	}
	bad := map[string]Kind{
		"":                                   KindInvalid,
		"http://github.com/acme/shop":        KindInvalid,
		"git@github.com:acme/shop.git":       KindInvalid,
		"ssh://github.com/acme/shop":         KindInvalid,
		"file:///etc":                        KindInvalid,
		"/etc/passwd":                        KindInvalid,
		"https://user:pw@github.com/a/b":     KindInvalid,
		"https://github.com/acme":            KindInvalid,
		"https://github.com/acme/shop?x=1":   KindInvalid,
		"https://github.com/acme/shop#frag":  KindInvalid,
		"https://github.com:8443/acme/shop":  KindInvalid,
		"https://github.com/acme/../shop":    KindInvalid,
		"https://github.com/acme/sh op":      KindInvalid,
		"https://github.com/-flag/shop":      KindInvalid,
		"https://evil.example/acme/shop":     KindHost,
		"https://github.com.evil.io/acme/a":  KindHost,
		"https://169.254.169.254/latest/a/b": KindHost,
		"https://localhost/acme/shop":        KindHost,
	}
	for in, k := range bad {
		if _, err := c.Parse(in); kindOf(err) != k {
			t.Errorf("Parse(%q) kind = %q (%v), want %q", in, kindOf(err), err, k)
		}
	}
}

func TestValidateRef(t *testing.T) {
	for _, ok := range []string{"", "main", "release/1.2", "v1.0.0", "feature_x-1"} {
		if err := ValidateRef(ok); err != nil {
			t.Errorf("ref %q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"--upload-pack=x", "-b", "a..b", "a b", "x/", "a.lock", "a;rm", "$(x)", strings.Repeat("a", 101)} {
		if err := ValidateRef(bad); err == nil {
			t.Errorf("ref %q accepted", bad)
		}
	}
}

func TestClassifyHidesToken(t *testing.T) {
	const tok = "ghp_SECRET123"
	err := classify("fatal: unable to access: The requested URL returned error: 500 token="+tok, tok, "", errors.New("exit 128"))
	if strings.Contains(err.Error(), tok) {
		t.Fatalf("token leaked: %v", err)
	}
	cases := map[string]Kind{
		"fatal: Authentication failed for 'https://github.com/a/b/'":                                                   KindAuth,
		"fatal: could not read Username for 'https://github.com': terminal prompts disabled":                           KindAuth,
		"remote: Repository not found.\nfatal: repository 'x' not found":                                               KindNotFound,
		"warning: Could not find remote branch nope to clone.\nfatal: Remote branch nope not found in upstream origin": KindNotFound,
		"fatal: something odd": KindFailed,
	}
	for stderr, want := range cases {
		if got := kindOf(classify(stderr, "", "nope", errors.New("exit 128"))); got != want {
			t.Errorf("classify(%q) = %q, want %q", stderr, got, want)
		}
	}
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL="+os.DevNull)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// makeRepo builds a local repository with an .env file, a symlink that points
// outside the checkout and a second branch.
func makeRepo(t *testing.T) string {
	t.Helper()
	requireGit(t)
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("PORT=8080\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module shop\n\ngo 1.23\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "leak.env")); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "init")
	git(t, dir, "checkout", "-q", "-b", "staging")
	if err := os.WriteFile(filepath.Join(dir, ".env.uat"), []byte("PORT=9090\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "staging")
	git(t, dir, "checkout", "-q", "main")
	return dir
}

func TestCloneSanitizes(t *testing.T) {
	src := makeRepo(t)
	c := newCloner()
	c.allowFile = true
	dest := filepath.Join(t.TempDir(), "repos", "shop")
	repo, err := c.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Clone(context.Background(), repo, "", "", dest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, ".env")); err != nil || string(b) != "PORT=8080\n" {
		t.Fatalf(".env = %q, %v", b, err)
	}
	// core.symlinks=false checks a symlink out as a plain file holding its target text.
	st, err := os.Lstat(filepath.Join(dest, "leak.env"))
	if err != nil || st.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("leak.env must not be a symlink: %v, %v", st, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "leak.env")); string(b) != "/etc/passwd" {
		t.Fatalf("leak.env must only contain the link text, got %q", b)
	}
	entries, err := os.ReadDir(filepath.Join(dest, ".git"))
	if err != nil || len(entries) != 0 {
		t.Fatalf(".git must be an empty marker, got %v, %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".env.uat")); !os.IsNotExist(err) {
		t.Fatal("default branch must not contain the staging file")
	}
}

func TestSanitizeRemovesSymlinksAndHistory(t *testing.T) {
	c := newCloner()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "objects"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("A=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "link.env")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../", filepath.Join(dir, "sub", "up")); err != nil {
		t.Fatal(err)
	}
	if err := c.sanitize(dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"link.env", filepath.Join("sub", "up")} {
		if _, err := os.Lstat(filepath.Join(dir, p)); !os.IsNotExist(err) {
			t.Errorf("%s must be removed (err %v)", p, err)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, ".git")); len(entries) != 0 {
		t.Errorf(".git must be emptied, has %d entries", len(entries))
	}
	if _, err := os.Stat(filepath.Join(dir, ".env")); err != nil {
		t.Error(".env must survive")
	}
}

func TestCloneRef(t *testing.T) {
	src := makeRepo(t)
	c := newCloner()
	c.allowFile = true
	repo, _ := c.Parse(src)
	dest := filepath.Join(t.TempDir(), "r")
	if err := c.Clone(context.Background(), repo, "staging", "", dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".env.uat")); err != nil {
		t.Fatalf("staging branch file missing: %v", err)
	}
	dest2 := filepath.Join(t.TempDir(), "r2")
	err := c.Clone(context.Background(), repo, "nope", "", dest2)
	if kindOf(err) != KindNotFound {
		t.Fatalf("missing ref error = %v (kind %q)", err, kindOf(err))
	}
	if _, serr := os.Stat(dest2); !os.IsNotExist(serr) {
		t.Fatal("failed clone must leave nothing behind")
	}
}

func TestCloneLimits(t *testing.T) {
	src := makeRepo(t)
	c := New(Options{Hosts: []string{"github.com"}, MaxFiles: 1})
	c.allowFile = true
	repo, _ := c.Parse(src)
	dest := filepath.Join(t.TempDir(), "r")
	if err := c.Clone(context.Background(), repo, "", "", dest); kindOf(err) != KindTooLarge {
		t.Fatalf("expected too large, got %v", err)
	}
	if _, serr := os.Stat(dest); !os.IsNotExist(serr) {
		t.Fatal("oversized clone must be removed")
	}
}

func TestCloneBusyAndExisting(t *testing.T) {
	src := makeRepo(t)
	c := New(Options{Hosts: []string{"github.com"}, MaxConcurrent: 1})
	c.allowFile = true
	repo, _ := c.Parse(src)
	c.slots <- struct{}{} // occupy the only slot
	if err := c.Clone(context.Background(), repo, "", "", filepath.Join(t.TempDir(), "x")); kindOf(err) != KindBusy {
		t.Fatalf("expected busy, got %v", err)
	}
	<-c.slots
	existing := t.TempDir()
	if err := c.Clone(context.Background(), repo, "", "", existing); err == nil {
		t.Fatal("cloning into an existing directory must fail")
	}
	if _, err := os.Stat(existing); err != nil {
		t.Fatal("an existing destination must not be deleted")
	}
}

func TestCloneRejectsBadInputs(t *testing.T) {
	c := newCloner()
	repo := Repo{URL: "https://github.com/a/b"}
	dest := filepath.Join(t.TempDir(), "x")
	if err := c.Clone(context.Background(), repo, "--evil", "", dest); kindOf(err) != KindInvalid {
		t.Fatalf("bad ref: %v", err)
	}
	if err := c.Clone(context.Background(), repo, "", "to ken\n", dest); kindOf(err) != KindInvalid {
		t.Fatalf("bad token: %v", err)
	}
}

func TestEnvIsolated(t *testing.T) {
	t.Setenv("DEVTAKEOFF_GOOGLE_CLIENT_SECRET", "must-not-leak")
	t.Setenv("HTTPS_PROXY", "http://proxy:3128")
	env := strings.Join(gitEnv("/h", "tok"), "\n")
	if strings.Contains(env, "must-not-leak") || strings.Contains(env, "DEVTAKEOFF") {
		t.Fatal("server environment leaked into git")
	}
	if !strings.Contains(env, "HTTPS_PROXY=http://proxy:3128") || !strings.Contains(env, "GIT_TERMINAL_PROMPT=0") {
		t.Fatal("proxy / no-prompt missing")
	}
	if strings.Contains(strings.Join(gitEnv("/h", ""), "\n"), "extraHeader") {
		t.Fatal("no token, no header")
	}
	_ = time.Second
}

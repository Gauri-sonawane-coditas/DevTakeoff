// Package gitclone downloads a repository so DevTakeoff can analyze it.
//
// It is built for a shared server that clones repositories chosen by other
// people, so it is defensive: https only, a host allow-list, an isolated git
// environment (no system/global config, no prompts, no hooks, no redirects, no
// symlinks), an access token that only travels in the child's environment, hard
// limits on time, size and file count, and a sanitized result. Nothing from the
// repository is ever executed.
package gitclone

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

// Defaults for Options.
const (
	DefaultTimeout       = 90 * time.Second
	DefaultMaxBytes      = 200 << 20
	DefaultMaxFiles      = 20000
	DefaultMaxConcurrent = 3
	maxTokenLen          = 512
	maxStderr            = 8 << 10
)

// Kind classifies a failure so callers can show a useful message.
type Kind string

// Failure kinds.
const (
	KindInvalid     Kind = "invalid"     // malformed URL, ref or token
	KindHost        Kind = "host"        // host not on the allow-list
	KindBusy        Kind = "busy"        // too many clones at once
	KindUnavailable Kind = "unavailable" // git is not installed
	KindAuth        Kind = "auth"        // private repository / bad token
	KindNotFound    Kind = "notfound"    // repository, branch or tag missing
	KindTooLarge    Kind = "toolarge"
	KindTimeout     Kind = "timeout"
	KindFailed      Kind = "failed"
)

// Error is returned by Parse and Clone. Msg never contains the access token.
type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func fail(k Kind, format string, a ...any) error {
	return &Error{Kind: k, Msg: fmt.Sprintf(format, a...)}
}

// Options configure a Cloner.
type Options struct {
	Hosts         []string // allowed hosts (lower case, bare)
	Timeout       time.Duration
	MaxBytes      int64
	MaxFiles      int
	MaxConcurrent int
	GitPath       string // default: "git" from PATH
}

// Cloner clones repositories. It is safe for concurrent use and shares one
// concurrency limit across all callers.
type Cloner struct {
	opts  Options
	hosts map[string]bool
	slots chan struct{}
	// allowFile lets tests clone from a local path. Never set in production.
	allowFile bool
}

// New returns a Cloner with defaults filled in.
func New(o Options) *Cloner {
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
	}
	if o.MaxFiles <= 0 {
		o.MaxFiles = DefaultMaxFiles
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = DefaultMaxConcurrent
	}
	if o.GitPath == "" {
		o.GitPath = "git"
	}
	c := &Cloner{opts: o, hosts: map[string]bool{}, slots: make(chan struct{}, o.MaxConcurrent)}
	for _, h := range o.Hosts {
		c.hosts[strings.ToLower(strings.TrimSpace(h))] = true
	}
	return c
}

// Hosts returns the allowed hosts, sorted as configured.
func (c *Cloner) Hosts() []string { return append([]string{}, c.opts.Hosts...) }

// Available reports whether the git binary can be run.
func (c *Cloner) Available() error {
	if _, err := exec.LookPath(c.opts.GitPath); err != nil {
		return fail(KindUnavailable, "git is not installed on this server")
	}
	return nil
}

// Repo is a validated, normalized repository location.
type Repo struct {
	URL  string // https://host/owner/name, no credentials, no ".git"
	Host string
	Name string // last path segment
}

var (
	segRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	refRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,99}$`)
)

// Parse validates raw as an https repository URL on an allowed host.
func (c *Cloner) Parse(raw string) (Repo, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Repo{}, fail(KindInvalid, "enter the repository URL")
	}
	if c.allowFile && filepath.IsAbs(raw) {
		return Repo{URL: raw, Host: "local", Name: filepath.Base(raw)}, nil
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return Repo{}, fail(KindInvalid, "the URL must not contain spaces or control characters")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return Repo{}, fail(KindInvalid, "use a full https URL such as https://github.com/owner/repo")
	}
	if u.Scheme != "https" {
		return Repo{}, fail(KindInvalid, "only https:// repository URLs are supported")
	}
	if u.User != nil {
		return Repo{}, fail(KindInvalid, "don't put credentials in the URL: use the access token field")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return Repo{}, fail(KindInvalid, "the URL must not have a query or fragment")
	}
	if p := u.Port(); p != "" && p != "443" {
		return Repo{}, fail(KindInvalid, "custom ports are not supported")
	}
	host := strings.ToLower(u.Hostname())
	if !c.hosts[host] {
		return Repo{}, fail(KindHost, "repositories can only be cloned from: %s", strings.Join(c.opts.Hosts, ", "))
	}
	p := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	segs := strings.Split(p, "/")
	if len(segs) < 2 {
		return Repo{}, fail(KindInvalid, "the URL must point at a repository: https://%s/owner/repo", host)
	}
	for _, s := range segs {
		if !segRe.MatchString(s) || strings.HasSuffix(s, ".") || strings.Contains(s, "..") {
			return Repo{}, fail(KindInvalid, "the repository path contains unsupported characters")
		}
	}
	return Repo{URL: "https://" + host + "/" + p, Host: host, Name: segs[len(segs)-1]}, nil
}

// ValidateRef checks an optional branch or tag name.
func ValidateRef(ref string) error {
	if ref != "" && (!refRe.MatchString(ref) || strings.Contains(ref, "..") || strings.HasSuffix(ref, "/") || strings.HasSuffix(ref, ".lock")) {
		return fail(KindInvalid, "that branch or tag name is not valid")
	}
	return nil
}

// Clone downloads repo (branch or tag ref, default branch when empty) into
// dest, which must not exist. token is an optional personal access token; it
// is used for this call only. On any error dest is removed.
func (c *Cloner) Clone(ctx context.Context, repo Repo, ref, token, dest string) (err error) {
	if err := ValidateRef(ref); err != nil {
		return err
	}
	if token != "" && (len(token) > maxTokenLen || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r == 0x7f })) {
		return fail(KindInvalid, "the access token has unsupported characters")
	}
	if err := c.Available(); err != nil {
		return err
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	default:
		return fail(KindBusy, "the server is cloning other repositories right now")
	}
	if _, serr := os.Lstat(dest); serr == nil {
		return fail(KindFailed, "destination already exists")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return fmt.Errorf("create clone parent: %w", err)
	}
	home, err := os.MkdirTemp("", "devtakeoff-git-*")
	if err != nil {
		return fmt.Errorf("create git home: %w", err)
	}
	defer os.RemoveAll(home)
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dest)
		}
	}()

	ctx, cancel := context.WithTimeout(ctx, c.opts.Timeout)
	defer cancel()

	args := []string{
		"-c", "core.symlinks=false",
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.fsmonitor=false",
		"-c", "credential.helper=",
		"-c", "http.followRedirects=false",
		"-c", "protocol.allow=never",
		"-c", "protocol.https.allow=always",
	}
	if c.allowFile {
		args = append(args, "-c", "protocol.file.allow=always")
	}
	args = append(args, "clone", "--quiet", "--depth", "1", "--no-tags", "--single-branch", "--no-recurse-submodules")
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, "--", repo.URL, dest)

	cmd := exec.CommandContext(ctx, c.opts.GitPath, args...)
	cmd.Env = gitEnv(home, token)
	var stderr limitedBuffer
	cmd.Stderr = &stderr
	setProcessGroup(cmd)

	var tooBig atomic.Bool
	watchDone := make(chan struct{})
	go c.watchSize(ctx, dest, cancel, &tooBig, watchDone)
	runErr := cmd.Run()
	close(watchDone)

	switch {
	case tooBig.Load():
		return fail(KindTooLarge, "the repository is larger than %d MB or has more than %d files", c.opts.MaxBytes>>20, c.opts.MaxFiles)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fail(KindTimeout, "cloning took longer than %s", c.opts.Timeout)
	case runErr != nil:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return classify(stderr.String(), token, ref, runErr)
	}
	return c.sanitize(dest)
}

// watchSize cancels the clone as soon as the checkout grows past the limits.
func (c *Cloner) watchSize(ctx context.Context, dest string, cancel context.CancelFunc, tooBig *atomic.Bool, done <-chan struct{}) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case <-t.C:
			if size, files := measure(dest, c.opts.MaxBytes, c.opts.MaxFiles); size > c.opts.MaxBytes || files > c.opts.MaxFiles {
				tooBig.Store(true)
				cancel()
				return
			}
		}
	}
}

// measure sums file sizes and counts files, stopping early past the limits.
func measure(root string, maxBytes int64, maxFiles int) (size int64, files int) {
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		files++
		if info, ierr := d.Info(); ierr == nil {
			size += info.Size()
		}
		if size > maxBytes || files > maxFiles {
			return fs.SkipAll
		}
		return nil
	})
	return size, files
}

// sanitize makes the checkout safe to read: no symlinks or special files, no
// history (only an empty .git marker so ignore-file checks keep working), and
// within the size limits.
func (c *Cloner) sanitize(dest string) error {
	if err := os.RemoveAll(filepath.Join(dest, ".git")); err != nil {
		return fmt.Errorf("drop git history: %w", err)
	}
	var files int
	var size int64
	err := filepath.WalkDir(dest, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dest {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			return os.Remove(p)
		}
		if !d.IsDir() {
			files++
			if info, ierr := d.Info(); ierr == nil {
				size += info.Size()
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("sanitize checkout: %w", err)
	}
	if size > c.opts.MaxBytes || files > c.opts.MaxFiles {
		return fail(KindTooLarge, "the repository is larger than %d MB or has more than %d files", c.opts.MaxBytes>>20, c.opts.MaxFiles)
	}
	return os.Mkdir(filepath.Join(dest, ".git"), 0o700)
}

// gitEnv is the complete environment of the git child: nothing is inherited
// except what is needed to reach the network.
func gitEnv(home, token string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + home,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=" + os.DevNull,
		"GIT_LFS_SKIP_SMUDGE=1",
		"LC_ALL=C",
	}
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	if token != "" {
		// In the environment, not argv: other users can't see it in `ps`.
		basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		env = append(env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+basic)
	}
	return env
}

// classify turns git's stderr into a friendly error without leaking the token.
func classify(stderr, token, ref string, runErr error) error {
	msg := scrub(stderr, token)
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "remote branch") && strings.Contains(low, "not found"):
		return fail(KindNotFound, "branch or tag %q was not found in the repository", ref)
	case strings.Contains(low, "authentication failed"), strings.Contains(low, "terminal prompts disabled"),
		strings.Contains(low, "could not read username"), strings.Contains(low, "invalid credentials"),
		strings.Contains(low, "access denied"), strings.Contains(low, "returned error: 403"), strings.Contains(low, "returned error: 401"):
		if token == "" {
			return fail(KindAuth, "the repository is private or doesn't exist: add an access token with read access")
		}
		return fail(KindAuth, "the access token was rejected or can't read this repository")
	case strings.Contains(low, "not found"), strings.Contains(low, "returned error: 404"), strings.Contains(low, "does not appear to be a git repository"):
		return fail(KindNotFound, "repository not found: check the URL (private repositories need an access token)")
	case strings.Contains(low, "redirect"):
		return fail(KindFailed, "the repository has moved: use its new URL")
	}
	line := lastLine(msg)
	if line == "" {
		line = runErr.Error()
	}
	return fail(KindFailed, "git could not download the repository: %s", line)
}

func scrub(s, token string) string {
	if token != "" {
		s = strings.ReplaceAll(s, token, "***")
		s = strings.ReplaceAll(s, base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)), "***")
	}
	return s
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	l := strings.TrimSpace(lines[len(lines)-1])
	if len(l) > 200 {
		l = l[:200]
	}
	return l
}

// limitedBuffer keeps at most maxStderr bytes.
type limitedBuffer struct{ b bytes.Buffer }

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxStderr - l.b.Len(); room > 0 {
		if len(p) > room {
			l.b.Write(p[:room])
		} else {
			l.b.Write(p)
		}
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return l.b.String() }

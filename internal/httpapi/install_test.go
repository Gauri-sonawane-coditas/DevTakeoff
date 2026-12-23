package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/analyzer"
	"github.com/devtakeoff/devtakeoff/internal/crypto"
	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/process"
	"github.com/devtakeoff/devtakeoff/internal/service"
	"github.com/devtakeoff/devtakeoff/internal/store"
)

// fakeBinary stands in for a release binary: it answers -version.
const fakeBinary = "#!/bin/sh\necho devtakeoff test-1\n"

// writeReleaseDir creates a release directory with the given files and a
// SHA256SUMS listing them, plus an unlisted file and a secret one level up.
func writeReleaseDir(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "release")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var sums strings.Builder
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256([]byte(content))
		sums.WriteString(hex.EncodeToString(h[:]) + "  " + name + "\n")
	}
	must(t, os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "unlisted.bin"), []byte("unlisted"), 0o644))
	must(t, os.WriteFile(filepath.Join(root, "secret.txt"), []byte("top-secret"), 0o644))
	return dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// newInstallServer starts a server with the given release dir and public URL.
func newInstallServer(t *testing.T, mode, releaseDir, publicURL string) *httptest.Server {
	t.Helper()
	dataDir := t.TempDir()
	key, err := crypto.LoadOrCreateKey(dataDir)
	must(t, err)
	sealer, _ := crypto.New(key)
	st, err := store.Open(context.Background(), filepath.Join(dataDir, "devtakeoff.db"))
	must(t, err)
	mgr := process.NewManager(process.Options{StartupGrace: 100 * time.Millisecond})
	svc := service.New(st, sealer, analyzer.Default(), mgr, nil, service.Options{
		Mode: mode, Version: "1.2.3", ReleaseDir: releaseDir, PublicURL: publicURL, RepoURL: "https://git.example.com/DevTakeoff.git",
		PortInUse: func(int) bool { return false }, ShellEnv: func() []string { return nil },
	})
	token := testToken
	if mode == domain.ModeHosted {
		token = ""
	}
	srv := httptest.NewServer(New(Deps{Service: svc, AllowedHosts: []string{"127.0.0.1", "localhost", "devtakeoff.coditas.net"}, AuthToken: token}))
	t.Cleanup(func() {
		srv.Close()
		svc.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		mgr.Shutdown(ctx)
		st.Close()
	})
	return srv
}

// rawGet sends GET without following redirects or adding auth.
func rawGet(t *testing.T, srv *httptest.Server, path string, edit func(*http.Request)) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	must(t, err)
	if edit != nil {
		edit(req)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	must(t, err)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func getInfo(t *testing.T, srv *httptest.Server, edit func(*http.Request)) domain.AppInfo {
	t.Helper()
	resp, body := rawGet(t, srv, "/api/info", edit)
	if resp.StatusCode != 200 {
		t.Fatalf("/api/info: %d %s", resp.StatusCode, body)
	}
	var info domain.AppInfo
	must(t, json.Unmarshal([]byte(body), &info))
	return info
}

func TestDownloads(t *testing.T) {
	dir := writeReleaseDir(t, map[string]string{"devtakeoff_linux_amd64": "linux-binary", "devtakeoff_windows_amd64.exe": "windows-binary"})
	// A listed name that is a symlink to a file outside the dir.
	must(t, os.Symlink(filepath.Join(filepath.Dir(dir), "secret.txt"), filepath.Join(dir, "devtakeoff_darwin_arm64")))
	sums, _ := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	must(t, os.WriteFile(filepath.Join(dir, "SHA256SUMS"), append(sums, []byte(strings.Repeat("0", 64)+"  devtakeoff_darwin_arm64\n")...), 0o644))
	srv := newInstallServer(t, domain.ModeLocal, dir, "")

	// Public: no token needed, even in local mode.
	resp, body := rawGet(t, srv, "/download/devtakeoff_linux_amd64", nil)
	if resp.StatusCode != 200 || body != "linux-binary" {
		t.Fatalf("listed download: %d %q", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/octet-stream" {
		t.Fatalf("content type %q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != `attachment; filename="devtakeoff_linux_amd64"` {
		t.Fatalf("content disposition %q", cd)
	}
	if resp, body := rawGet(t, srv, "/download/SHA256SUMS", nil); resp.StatusCode != 200 || !strings.Contains(body, "devtakeoff_linux_amd64") {
		t.Fatalf("SHA256SUMS: %d", resp.StatusCode)
	}

	for _, p := range []string{
		"/download/unknown",
		"/download/unlisted.bin",
		"/download/devtakeoff_darwin_arm64", // listed symlink
		"/download/..%2fsecret.txt",
		"/download/..%2F..%2Fetc%2Fpasswd",
		"/download/%2Fetc%2Fpasswd",
		"/download/..%5Csecret.txt",
		"/download/x%5C..%5C..%5Csecret.txt",
		"/download/",
		"/download/a/b",
		"/download/release/devtakeoff_linux_amd64",
	} {
		resp, body := rawGet(t, srv, p, nil)
		if resp.StatusCode != 404 {
			t.Errorf("%s: want 404, got %d", p, resp.StatusCode)
		}
		if strings.Contains(body, "top-secret") || strings.Contains(body, "unlisted") {
			t.Errorf("%s leaked a file", p)
		}
	}
	// A literal ../ or . is cleaned by the router into a redirect (away from
	// /download for ..): it never serves a file.
	for _, p := range []string{"/download/../secret.txt", "/download/../../etc/passwd", "/download/."} {
		resp, body := rawGet(t, srv, p, nil)
		loc := resp.Header.Get("Location")
		if resp.StatusCode == 200 || strings.Contains(body, "top-secret") || (loc != "/download/" && strings.Contains(loc, "/download/")) {
			t.Errorf("%s: %d %q", p, resp.StatusCode, resp.Header.Get("Location"))
		}
	}

	// The Host allow-list still applies.
	for _, p := range []string{"/download/devtakeoff_linux_amd64", "/install.sh", "/install.ps1"} {
		if resp, _ := rawGet(t, srv, p, func(r *http.Request) { r.Host = "evil.example:80" }); resp.StatusCode != 403 {
			t.Errorf("%s with bad Host: %d", p, resp.StatusCode)
		}
	}
	// /api/info keeps the local auth rules.
	if resp, _ := rawGet(t, srv, "/api/info", nil); resp.StatusCode != 401 {
		t.Fatalf("local /api/info without token: %d", resp.StatusCode)
	}
}

func TestInstallDisabled(t *testing.T) {
	srv := newInstallServer(t, domain.ModeHosted, "", "")
	for _, p := range []string{"/download/devtakeoff_linux_amd64", "/download/SHA256SUMS", "/install.sh", "/install.ps1"} {
		if resp, _ := rawGet(t, srv, p, nil); resp.StatusCode != 404 {
			t.Errorf("%s with feature off: %d", p, resp.StatusCode)
		}
	}
	info := getInfo(t, srv, nil)
	in := info.Install
	if in.Available || in.BaseURL != nil || in.UnixCommand != nil || in.WindowsCommand != nil || in.Downloads == nil || len(in.Downloads) != 0 || in.Version != "1.2.3" {
		t.Fatalf("install = %+v", in)
	}
	if in.RepoURL == nil || *in.RepoURL != "https://git.example.com/DevTakeoff.git" {
		t.Fatalf("repo url = %v", in.RepoURL)
	}
}

func TestInstallInfoAndScripts(t *testing.T) {
	dir := writeReleaseDir(t, map[string]string{"devtakeoff_linux_amd64": "linux-binary", "devtakeoff_darwin_arm64": "mac-binary", "devtakeoff_windows_amd64.exe": "windows-binary"})
	srv := newInstallServer(t, domain.ModeHosted, dir, "")

	// Hosted: /api/info is readable without a token; the base URL comes from the request.
	info := getInfo(t, srv, nil)
	in := info.Install
	if !in.Available || in.BaseURL == nil || *in.BaseURL != srv.URL || in.Version != "1.2.3" {
		t.Fatalf("install = %+v", in)
	}
	if in.UnixCommand == nil || *in.UnixCommand != "curl -fsSL "+srv.URL+"/install.sh | sh" {
		t.Fatalf("unix command = %v", in.UnixCommand)
	}
	if in.WindowsCommand == nil || *in.WindowsCommand != "irm "+srv.URL+"/install.ps1 | iex" {
		t.Fatalf("windows command = %v", in.WindowsCommand)
	}
	if len(in.Downloads) != 3 {
		t.Fatalf("downloads = %+v", in.Downloads)
	}
	for _, d := range in.Downloads {
		h := sha256.Sum256([]byte(map[string]string{"linux": "linux-binary", "darwin": "mac-binary", "windows": "windows-binary"}[d.OS]))
		if d.SHA256 != hex.EncodeToString(h[:]) || d.URL != srv.URL+"/download/"+d.File || d.Size == 0 || d.Arch == "" {
			t.Fatalf("download = %+v", d)
		}
	}
	// A TLS-terminating proxy says https.
	if got := getInfo(t, srv, func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") }).Install.BaseURL; got == nil || !strings.HasPrefix(*got, "https://127.0.0.1:") {
		t.Fatalf("forwarded proto base = %v", got)
	}

	resp, script := rawGet(t, srv, "/install.sh", nil)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/x-shellscript") {
		t.Fatalf("install.sh: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	for _, want := range []string{"DEVTAKEOFF_BASE_URL='" + srv.URL + "'", "set -eu", "checksum mismatch", "not installing", "no checksum tool found"} {
		if !strings.Contains(script, want) {
			t.Errorf("install.sh lacks %q", want)
		}
	}
	checkShellSyntax(t, script)

	resp, ps := rawGet(t, srv, "/install.ps1", nil)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") || !strings.Contains(ps, "$BaseUrl = '"+srv.URL+"'") || !strings.Contains(ps, "Get-FileHash") {
		t.Fatalf("install.ps1: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// LAB_URL wins over the request.
	lab := newInstallServer(t, domain.ModeHosted, dir, "https://devtakeoff.coditas.net/")
	if _, script := rawGet(t, lab, "/install.sh", nil); !strings.Contains(script, "DEVTAKEOFF_BASE_URL='https://devtakeoff.coditas.net'") {
		t.Fatal("install.sh must use LAB_URL")
	}
	if got := getInfo(t, lab, nil).Install.UnixCommand; got == nil || *got != "curl -fsSL https://devtakeoff.coditas.net/install.sh | sh" {
		t.Fatalf("lab unix command = %v", got)
	}
}

func checkShellSyntax(t *testing.T, script string) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	cmd := exec.Command(sh, "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sh -n install.sh: %v\n%s", err, out)
	}
}

// TestInstallerRuns runs the generated installer against the test server:
// it installs a verified binary, and refuses a corrupted one.
func TestInstallerRuns(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("installer targets linux and darwin")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("installer targets amd64 and arm64")
	}
	for _, tool := range []string{"sh", "uname", "awk", "mktemp"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("missing " + tool)
		}
	}
	_, curlErr := exec.LookPath("curl")
	_, wgetErr := exec.LookPath("wget")
	if curlErr != nil && wgetErr != nil {
		t.Skip("no curl or wget")
	}
	name := "devtakeoff_" + runtime.GOOS + "_" + runtime.GOARCH
	dir := writeReleaseDir(t, map[string]string{name: fakeBinary})
	srv := newInstallServer(t, domain.ModeHosted, dir, "")
	_, script := rawGet(t, srv, "/install.sh", nil)

	installDir := filepath.Join(t.TempDir(), "bin")
	run := func() (string, error) {
		cmd := exec.Command("sh")
		cmd.Stdin = strings.NewReader(script)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "DEVTAKEOFF_INSTALL_DIR=" + installDir}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := run()
	if err != nil {
		t.Fatalf("installer failed: %v\n%s", err, out)
	}
	target := filepath.Join(installDir, "devtakeoff")
	st, err := os.Stat(target)
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("installed binary: %v %v", st, err)
	}
	for _, want := range []string{"Checksum OK", "Installed devtakeoff test-1", "is not on your PATH", "Next steps"} {
		if !strings.Contains(out, want) {
			t.Errorf("installer output lacks %q:\n%s", want, out)
		}
	}
	// Re-running updates in place.
	if out, err := run(); err != nil {
		t.Fatalf("re-run failed: %v\n%s", err, out)
	}

	// Corrupt the served binary: the installer must abort and keep the old one.
	must(t, os.WriteFile(filepath.Join(dir, name), []byte(fakeBinary+"# tampered\n"), 0o755))
	must(t, os.Remove(target))
	out, err = run()
	if err == nil || !strings.Contains(out, "checksum mismatch") {
		t.Fatalf("corrupted binary must abort the install: %v\n%s", err, out)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("a corrupted binary must not be installed")
	}
}

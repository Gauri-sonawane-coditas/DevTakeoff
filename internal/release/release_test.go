package release

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeRelease(t *testing.T, files map[string]string, extraSums string) string {
	t.Helper()
	dir := t.TempDir()
	var sums strings.Builder
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256([]byte(content))
		sums.WriteString(hex.EncodeToString(h[:]) + "  " + name + "\n")
	}
	sums.WriteString(extraSums)
	if err := os.WriteFile(filepath.Join(dir, SumsFile), []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"devtakeoff_linux_amd64", "devtakeoff_windows_amd64.exe", SumsFile} {
		if !ValidName(n) {
			t.Errorf("%q should be valid", n)
		}
	}
	for _, n := range []string{"", ".", "..", "../x", "a/b", `a\b`, "/etc/passwd", ".hidden", "a..b", "a b", "x\x00", "C:x"} {
		if ValidName(n) {
			t.Errorf("%q should be invalid", n)
		}
	}
}

func TestEntriesAndOpen(t *testing.T) {
	dir := writeRelease(t, map[string]string{
		"devtakeoff_linux_amd64":       "linux",
		"devtakeoff_windows_amd64.exe": "windows",
		"notes.txt":                    "notes",
	}, "0000000000000000000000000000000000000000000000000000000000000000  devtakeoff_darwin_arm64\nnot a line\n"+
		"0000000000000000000000000000000000000000000000000000000000000000  ../escape\n")
	// Present but unlisted, and a listed symlink.
	_ = os.WriteFile(filepath.Join(dir, "unlisted"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(filepath.Dir(dir), "outside"), []byte("secret"), 0o644)
	if err := os.Symlink(filepath.Join(filepath.Dir(dir), "outside"), filepath.Join(dir, "devtakeoff_darwin_arm64")); err != nil {
		t.Fatal(err)
	}

	d := New(dir)
	entries, err := d.Entries()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Entry{}
	for _, e := range entries {
		got[e.Name] = e
	}
	if len(got) != 3 {
		t.Fatalf("entries = %+v (symlink, missing and unsafe names must be skipped)", entries)
	}
	if e := got["devtakeoff_linux_amd64"]; e.OS != "linux" || e.Arch != "amd64" || e.Size != 5 || len(e.SHA256) != 64 {
		t.Fatalf("linux entry = %+v", e)
	}
	if e := got["devtakeoff_windows_amd64.exe"]; e.OS != "windows" {
		t.Fatalf("windows entry = %+v", e)
	}
	if e := got["notes.txt"]; e.OS != "" {
		t.Fatalf("non-binary entry must have no OS: %+v", e)
	}

	for _, ok := range []string{"devtakeoff_linux_amd64", SumsFile, "notes.txt"} {
		f, _, err := d.Open(ok)
		if err != nil {
			t.Fatalf("open %q: %v", ok, err)
		}
		f.Close()
	}
	for _, bad := range []string{"unlisted", "devtakeoff_darwin_arm64", "../outside", "..", "/etc/passwd", `..\outside`, "", "release_test.go"} {
		if _, _, err := d.Open(bad); !errors.Is(err, ErrNotFound) {
			t.Fatalf("open %q: want ErrNotFound, got %v", bad, err)
		}
	}

	if New("").Enabled() {
		t.Fatal("empty dir must be disabled")
	}
	if _, _, err := New("").Open("devtakeoff_linux_amd64"); !errors.Is(err, ErrNotFound) {
		t.Fatal("disabled dir must not open anything")
	}
	if _, err := New(t.TempDir()).Entries(); !errors.Is(err, ErrNotFound) {
		t.Fatal("dir without SHA256SUMS must have no entries")
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	good := map[string]string{
		"https://devtakeoff.coditas.net/": "https://devtakeoff.coditas.net",
		"http://127.0.0.1:7777":           "http://127.0.0.1:7777",
		"https://lab.example.net/dt":      "https://lab.example.net/dt",
		"http://[::1]:7777":               "http://[::1]:7777",
	}
	for in, want := range good {
		if got, err := NormalizeBaseURL(in); err != nil || got != want {
			t.Errorf("%q -> %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "ftp://x", "https://", "https://u:p@x", "https://x/?a=1", "https://x/#f", "https://x/'$(id)'", "https://x/a b", "//x", "x"} {
		if _, err := NormalizeBaseURL(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestScripts(t *testing.T) {
	const base = "https://devtakeoff.example.net"
	sh, err := ShellScript(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	s := string(sh)
	for _, want := range []string{
		"DEVTAKEOFF_BASE_URL='" + base + "'", "set -eu", `BINARY_URL="$DEVTAKEOFF_BASE_URL/download/$FILE"`,
		"checksum mismatch", "no checksum tool found", "shasum -a 256", "sha256sum", "chmod 755",
		"${DEVTAKEOFF_INSTALL_DIR:-$HOME/.local/bin}", "is not on your PATH", "\nmain \"$@\"\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("install.sh lacks %q", want)
		}
	}
	if strings.Contains(s, "sudo ") {
		t.Error("install.sh must not use sudo")
	}
	if shPath, err := exec.LookPath("sh"); err == nil {
		cmd := exec.Command(shPath, "-n")
		cmd.Stdin = strings.NewReader(s)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("sh -n: %v\n%s", err, out)
		}
	}

	ps, err := PowerShellScript(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"$BaseUrl = '" + base + "'", "Get-FileHash -Algorithm SHA256", "devtakeoff_windows_amd64.exe", "$env:LOCALAPPDATA 'DevTakeoff'", "Checksum mismatch"} {
		if !strings.Contains(string(ps), want) {
			t.Errorf("install.ps1 lacks %q", want)
		}
	}
	if _, err := ShellScript("https://x/'; rm -rf ~; '"); err == nil {
		t.Fatal("unsafe base URL must be rejected")
	}
	if UnixCommand(base) != "curl -fsSL "+base+"/install.sh | sh" || WindowsCommand(base) != "irm "+base+"/install.ps1 | iex" {
		t.Fatal("commands")
	}
}

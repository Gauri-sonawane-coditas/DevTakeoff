package service

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// pickTimeout bounds how long a native folder dialog may stay open.
const pickTimeout = 5 * time.Minute

// errPickCancelled is returned by a PickFolder implementation when the user
// closed the dialog without choosing anything.
var errPickCancelled = errors.New("folder selection cancelled")

// PickFolderResult is the outcome of the native folder dialog.
type PickFolderResult struct {
	// Path is the chosen directory ("" when the dialog was cancelled).
	Path      string `json:"path"`
	Cancelled bool   `json:"cancelled"`
}

// PickFolder opens the operating system's own folder chooser on the machine
// DevTakeoff runs on and returns the chosen, validated directory. start is
// an optional directory to open the dialog in.
//
// It is only meaningful when the browser and the server share a desktop, so
// callers must restrict it to local, same-machine requests.
func (s *Service) PickFolder(ctx context.Context, start string) (PickFolderResult, error) {
	if s.Demo() {
		return PickFolderResult{}, errReadOnly()
	}
	if s.Hosted() {
		return PickFolderResult{}, domain.NewError(domain.ErrForbidden, "PICKER_UNAVAILABLE",
			"The folder chooser only works when DevTakeoff runs on your own computer", "Use a git URL (team server) or run DevTakeoff locally.")
	}
	pick := s.opts.PickFolder
	if pick == nil {
		pick = nativePickFolder
	}
	startDir := s.pickerStartDir(start)
	ctx, cancel := context.WithTimeout(ctx, pickTimeout)
	defer cancel()

	chosen, err := pick(ctx, startDir)
	switch {
	case errors.Is(err, errPickCancelled):
		return PickFolderResult{Cancelled: true}, nil
	case err != nil:
		s.log.Warn("native folder picker failed", "err", err)
		return PickFolderResult{}, domain.NewError(domain.ErrUnprocessable, "PICKER_UNAVAILABLE",
			"Couldn't open a folder chooser on this computer",
			"Type the folder path instead, or pick it from the list below.")
	}
	real, err := s.resolveAllowedPath(chosen)
	if err != nil {
		return PickFolderResult{}, err
	}
	return PickFolderResult{Path: real}, nil
}

// pickerStartDir picks a sensible directory for the dialog to open in: the
// path already typed, else the first allowed root, else the home directory.
func (s *Service) pickerStartDir(typed string) string {
	candidates := []string{typed}
	candidates = append(candidates, s.opts.AllowedRoots...)
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, home)
	}
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if strings.HasPrefix(c, "~") {
			if home, err := os.UserHomeDir(); err == nil {
				c = filepath.Join(home, strings.TrimPrefix(c, "~"))
			}
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return ""
}

// nativePickFolder shows the platform's folder chooser: the GTK/KDE dialog on
// Linux, Finder's on macOS and the shell's on Windows.
func nativePickFolder(ctx context.Context, start string) (string, error) {
	switch runtime.GOOS {
	case "darwin":
		script := `POSIX path of (choose folder with prompt "Choose a project folder"`
		if start != "" {
			script += ` default location (POSIX file ` + appleScriptString(start) + `)`
		}
		script += `)`
		return runPicker(ctx, "osascript", "-e", script)
	case "windows":
		ps := `Add-Type -AssemblyName System.Windows.Forms;` +
			`$d = New-Object System.Windows.Forms.FolderBrowserDialog;` +
			`$d.Description = 'Choose a project folder';` +
			`$d.ShowNewFolderButton = $false;` +
			`if ($env:DEVTAKEOFF_PICK_START) { $d.SelectedPath = $env:DEVTAKEOFF_PICK_START };` +
			`$top = New-Object System.Windows.Forms.Form; $top.TopMost = $true;` +
			`if ($d.ShowDialog($top) -eq 'OK') { [Console]::Out.Write($d.SelectedPath) } else { exit 1 }`
		cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-STA", "-NonInteractive", "-Command", ps)
		cmd.Env = append(os.Environ(), "DEVTAKEOFF_PICK_START="+start)
		return collectPicker(cmd)
	default:
		if _, err := exec.LookPath("zenity"); err == nil {
			args := []string{"--file-selection", "--directory", "--title=Choose a project folder"}
			if start != "" {
				args = append(args, "--filename="+strings.TrimRight(start, "/")+"/")
			}
			return runPicker(ctx, "zenity", args...)
		}
		if _, err := exec.LookPath("kdialog"); err == nil {
			if start == "" {
				start = "."
			}
			return runPicker(ctx, "kdialog", "--title", "Choose a project folder", "--getexistingdirectory", start)
		}
		return "", errors.New("no folder chooser found (install zenity or kdialog)")
	}
}

func runPicker(ctx context.Context, name string, args ...string) (string, error) {
	return collectPicker(exec.CommandContext(ctx, name, args...))
}

// collectPicker runs a chooser and reads the path it prints. Exit status 1 is
// the convention for "user cancelled" across zenity, kdialog, osascript and
// our PowerShell script; anything else is a real failure.
func collectPicker(cmd *exec.Cmd) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			// osascript reports other failures with exit 1 too: tell them apart.
			if msg := stderr.String(); msg == "" || strings.Contains(msg, "-128") || strings.Contains(strings.ToLower(msg), "cancel") {
				return "", errPickCancelled
			}
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	out := strings.TrimSpace(stdout.String())
	if out == "" {
		return "", errPickCancelled
	}
	if len(out) > 1 {
		out = strings.TrimRight(out, "/\\")
	}
	return out, nil
}

// appleScriptString quotes s as an AppleScript string literal.
func appleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

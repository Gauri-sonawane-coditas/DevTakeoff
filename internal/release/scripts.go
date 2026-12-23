package release

import (
	"bytes"
	"embed"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"text/template"
)

//go:embed templates/install.sh.tmpl templates/install.ps1.tmpl
var templateFS embed.FS

var scripts = template.Must(template.New("").Delims("{{", "}}").ParseFS(templateFS, "templates/*.tmpl"))

// urlChars is everything a base URL may contain once validated. It leaves
// out quotes, spaces, `$`, `;`, `&`, backticks and backslashes, so the URL
// can sit inside a single-quoted shell or PowerShell string as it is.
var urlChars = regexp.MustCompile(`^[A-Za-z0-9.:/_~%\[\]-]+$`)

// ErrBadBaseURL is returned for a base URL that can't be put in a script.
var ErrBadBaseURL = errors.New("invalid public base URL")

// NormalizeBaseURL validates an absolute http(s) URL with no credentials,
// query or fragment, and returns it without a trailing slash.
func NormalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || !urlChars.MatchString(raw) {
		return "", ErrBadBaseURL
	}
	return strings.TrimRight(raw, "/"), nil
}

// UnixCommand is the one-liner that runs the shell installer.
func UnixCommand(base string) string { return "curl -fsSL " + base + "/install.sh | sh" }

// WindowsCommand is the one-liner that runs the PowerShell installer.
func WindowsCommand(base string) string { return "irm " + base + "/install.ps1 | iex" }

// ShellScript renders the POSIX sh installer for base.
func ShellScript(base string) ([]byte, error) { return render("install.sh.tmpl", base) }

// PowerShellScript renders the Windows installer for base.
func PowerShellScript(base string) ([]byte, error) { return render("install.ps1.tmpl", base) }

func render(name, base string) ([]byte, error) {
	b, err := NormalizeBaseURL(base)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := scripts.ExecuteTemplate(&buf, name, map[string]string{"BaseURL": b, "SumsFile": SumsFile}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

package httpapi

import (
	"net/http"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/service"
)

var errNoDownload = domain.NewError(domain.ErrNotFound, "NOT_FOUND", "no such download", "")

// installRoutes serves the release binaries and the install scripts. They
// are public on purpose (no auth token: the installer can't have one), but
// the Host allow-list still applies, so the base URL derived from a request
// always names an allowed host.
func (a *api) installRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /download/{file}", a.download)
	// Anything else under /download/ (nested paths) is not a download, never the SPA.
	mux.HandleFunc("/download/", func(w http.ResponseWriter, r *http.Request) { writeError(w, errNoDownload) })
	mux.HandleFunc("GET /install.sh", a.installScript(service.ScriptShell, "text/x-shellscript; charset=utf-8"))
	mux.HandleFunc("GET /install.ps1", a.installScript(service.ScriptPowerShell, "text/plain; charset=utf-8"))
}

// requestBaseURL is scheme://host of the request. X-Forwarded-Proto is
// honoured only for the exact values http and https (TLS-terminating proxy).
func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (a *api) download(w http.ResponseWriter, r *http.Request) {
	if a.downloads != nil && !a.downloads.allow(clientIP(r)) {
		writeError(w, domain.NewError(domain.ErrRateLimited, "RATE_LIMITED", "too many downloads from your address",
			"Try again in a few minutes."))
		return
	}
	name := r.PathValue("file")
	f, st, err := a.svcFor(r).OpenDownload(name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	// name is a listed, validated file name ([A-Za-z0-9._-] only).
	h.Set("Content-Disposition", `attachment; filename="`+st.Name()+`"`)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

func (a *api) installScript(kind, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		script, err := a.svcFor(r).InstallScript(kind, requestBaseURL(r))
		if err != nil {
			a.fail(w, r, err)
			return
		}
		h := w.Header()
		h.Set("Content-Type", contentType)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(script)
		}
	}
}

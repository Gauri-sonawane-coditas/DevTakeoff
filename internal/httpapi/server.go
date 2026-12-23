// Package httpapi exposes the service layer over HTTP: JSON REST, SSE,
// security middleware and the embedded dashboard. Handlers only translate
// HTTP <-> service calls; they contain no business logic.
package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/service"
)

// Header names and limits.
const (
	CSRFHeader   = "X-DevTakeoff"
	maxBodyBytes = 2 << 20
)

// HeartbeatInterval is how often SSE streams send a comment line.
var HeartbeatInterval = 15 * time.Second

// Deps configures the handler.
type Deps struct {
	Service      *service.Service
	Logger       *slog.Logger
	AllowedHosts []string // "*" disables the Host check
	// AuthToken protects /api/* (Authorization: Bearer). Empty disables auth.
	AuthToken string
	// Static is the built dashboard (contents of web/dist). May be nil.
	Static fs.FS
	// Done is closed when the server shuts down so SSE streams end.
	Done <-chan struct{}
}

type api struct {
	svc   *service.Service
	log   *slog.Logger
	hosts map[string]bool
	any   bool
	token string
	done  <-chan struct{}
	// streams caps concurrent SSE connections in hosted mode (nil locally).
	streams *streamLimiter
	// tickets are single-use SSE credentials (EventSource can't send headers).
	tickets *ticketStore
	// downloads rate-limits /download/* per IP in hosted mode (nil locally).
	downloads *rateLimiter
}

// New returns the root handler.
func New(d Deps) http.Handler {
	if d.Logger == nil {
		d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	a := &api{svc: d.Service, log: d.Logger, hosts: map[string]bool{}, token: d.AuthToken, done: d.Done}
	for _, h := range d.AllowedHosts {
		h = strings.ToLower(strings.Trim(strings.TrimSpace(h), "[]"))
		if h == "*" {
			a.any = true
		}
		a.hosts[h] = true
	}
	if a.done == nil {
		a.done = make(chan struct{})
	}
	a.tickets = newTicketStore(TicketTTL, maxTickets)
	if d.Service != nil && d.Service.Hosted() {
		a.streams = newStreamLimiter(HostedMaxStreams, HostedMaxStreamsPerIP)
		a.downloads = newRateLimiter(HostedDownloadsPerWindow, HostedDownloadWindow)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/sse-ticket", a.sseTicket)
	a.routes(mux)
	a.installRoutes(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, domain.NewError(domain.ErrNotFound, "NOT_FOUND", "no such API endpoint", ""))
	})
	mux.Handle("/", a.static(d.Static))
	return a.recoverer(a.logger(a.hostCheck(a.auth(a.csrf(mux)))))
}

// ---- middleware ------------------------------------------------------------

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (a *api) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				a.log.Error("panic in handler", "path", r.URL.Path, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				writeError(w, errors.New("internal error"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// logger logs method, path, status and duration. Never bodies or query
// strings (SSE URLs carry tickets).
func (a *api) logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/health" {
			return
		}
		a.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "duration", time.Since(start).Round(time.Microsecond).String())
	})
}

func hostOnly(hostport string) string {
	h := hostport
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		h = host
	}
	return strings.ToLower(strings.Trim(h, "[]"))
}

// hostCheck rejects unexpected Host headers (DNS-rebinding protection).
func (a *api) hostCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.any || r.URL.Path == "/health" || a.hosts[hostOnly(r.Host)] {
			next.ServeHTTP(w, r)
			return
		}
		writeError(w, domain.NewError(domain.ErrForbidden, "HOST_NOT_ALLOWED", "requests for this host name are not allowed",
			"Open DevTakeoff via http://127.0.0.1 or localhost, or add the host to DEVTAKEOFF_ALLOWED_HOSTS."))
	})
}

func (a *api) validToken(candidate string) bool {
	return candidate != "" && subtle.ConstantTimeCompare([]byte(candidate), []byte(a.token)) == 1
}

// auth protects /api/* with the local token, sent as Authorization: Bearer.
// No cookies are used (they are not isolated by port, so other localhost
// servers would receive them). The two SSE routes also accept a single-use
// ?ticket= from POST /api/sse-ticket, because EventSource can't set headers.
func (a *api) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.token == "" || !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		h := r.Header.Get("Authorization")
		if strings.HasPrefix(h, "Bearer ") && a.validToken(strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))) {
			next.ServeHTTP(w, r)
			return
		}
		if isSSERoute(r) {
			if t := r.URL.Query().Get("ticket"); t != "" && a.tickets.consume(t) {
				next.ServeHTTP(w, r)
				return
			}
		}
		writeError(w, unauthenticated())
	})
}

func unauthenticated() error {
	return domain.NewError(domain.ErrUnauthenticated, "UNAUTHENTICATED", "authentication required",
		"Open DevTakeoff from the link printed in your terminal.")
}

// csrf requires X-DevTakeoff: 1 on mutating API requests. Browsers cannot
// send custom headers cross-origin without a CORS preflight, which we never allow.
func (a *api) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get(CSRFHeader) != "1" {
				writeError(w, domain.NewError(domain.ErrForbidden, "CSRF_HEADER_MISSING", "missing "+CSRFHeader+" header",
					"API clients must send '"+CSRFHeader+": 1' on mutating requests."))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ---- JSON helpers ----------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type errorBody struct {
	Code    string                   `json:"code"`
	Message string                   `json:"message"`
	Hint    string                   `json:"hint,omitempty"`
	Report  *domain.ValidationReport `json:"report,omitempty"`
}

// statusFor maps error kinds to HTTP status codes (the only place this happens).
func statusFor(err error) int {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrUnauthenticated):
		return http.StatusUnauthorized
	case errors.Is(err, domain.ErrUnprocessable):
		return http.StatusUnprocessableEntity
	case errors.Is(err, domain.ErrRateLimited):
		return http.StatusTooManyRequests
	case errors.Is(err, domain.ErrUnavailable):
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

func writeError(w http.ResponseWriter, err error) {
	status := statusFor(err)
	body := errorBody{Code: "INTERNAL", Message: "internal server error", Hint: "Check the DevTakeoff server log."}
	var de *domain.Error
	if errors.As(err, &de) {
		body = errorBody{Code: de.Code, Message: de.Message, Hint: de.Hint}
		if rep, ok := de.Details.(domain.ValidationReport); ok {
			body.Report = &rep
		}
	}
	writeJSON(w, status, map[string]errorBody{"error": body})
}

func (a *api) fail(w http.ResponseWriter, r *http.Request, err error) {
	if statusFor(err) == http.StatusInternalServerError {
		// Error strings never contain variable values (they are sealed at rest).
		a.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	}
	writeError(w, err)
}

func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return nil // empty body = zero value
		}
		return domain.NewError(domain.ErrInvalid, "INVALID_JSON", "request body is not valid JSON", "")
	}
	return nil
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, domain.NewError(domain.ErrNotFound, "NOT_FOUND", name+" not found", "")
	}
	return id, nil
}

func queryID(r *http.Request, name string) (*int64, error) {
	v := strings.TrimSpace(r.URL.Query().Get(name))
	if v == "" {
		return nil, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		return nil, domain.Invalid(name+" must be a positive integer", "")
	}
	return &id, nil
}

// idList parses comma-joined (and/or repeated) ids.
func idList(r *http.Request, name string) ([]int64, error) {
	var out []int64
	for _, raw := range r.URL.Query()[name] {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			id, err := strconv.ParseInt(part, 10, 64)
			if err != nil || id <= 0 {
				return nil, domain.Invalid(name+" must be a comma-separated list of ids", "")
			}
			out = append(out, id)
		}
	}
	return out, nil
}

func stringList(r *http.Request, name string) []string {
	var out []string
	for _, raw := range r.URL.Query()[name] {
		for _, part := range strings.Split(raw, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

// ---- static dashboard ------------------------------------------------------

const notBuiltPage = `<!doctype html><html><head><meta charset="utf-8"><title>DevTakeoff</title></head>
<body style="font-family:system-ui;margin:3rem;max-width:40rem">
<h1>DevTakeoff</h1><p>Frontend not built: run <code>make web</code> (or <code>make build</code>) and restart.</p>
<p>The API is available under <code>/api</code>; health at <a href="/health">/health</a>.</p></body></html>`

func (a *api) static(dist fs.FS) http.Handler {
	var fileServer http.Handler
	hasIndex := false
	if dist != nil {
		if _, err := fs.Stat(dist, "index.html"); err == nil {
			hasIndex = true
			fileServer = http.FileServer(http.FS(dist))
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		if !hasIndex {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, notBuiltPage)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" && p != "index.html" {
			if st, err := fs.Stat(dist, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		// SPA fallback: every other path renders index.html.
		b, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			http.Error(w, "index.html unreadable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
	})
}

// ---- SSE -------------------------------------------------------------------

type sse struct {
	w http.ResponseWriter
	f http.Flusher
}

func newSSE(w http.ResponseWriter) (*sse, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	// Streams outlive the server's ReadTimeout; clear per-request deadlines.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, ": connected\n\n")
	f.Flush()
	return &sse{w: w, f: f}, true
}

func (s *sse) event(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, b); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}

func (s *sse) heartbeat() error {
	if _, err := io.WriteString(s.w, ": heartbeat\n\n"); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}

// streamContext ends when the client goes away or the server shuts down.
func (a *api) streamContext(r *http.Request) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	go func() {
		select {
		case <-a.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

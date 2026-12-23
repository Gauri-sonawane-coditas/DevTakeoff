package httpapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"time"
)

// SSE ticket settings.
const (
	TicketTTL  = 30 * time.Second
	maxTickets = 1024
)

// ticketStore holds single-use, short-lived SSE tickets.
type ticketStore struct {
	mu  sync.Mutex
	ttl time.Duration
	max int
	m   map[string]time.Time // ticket -> expiry
	now func() time.Time
}

func newTicketStore(ttl time.Duration, max int) *ticketStore {
	return &ticketStore{ttl: ttl, max: max, m: map[string]time.Time{}, now: time.Now}
}

// issue returns a new random ticket (32 bytes, base64url).
func (t *ticketStore) issue() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if len(t.m) >= t.max {
		for k, exp := range t.m {
			if !now.Before(exp) {
				delete(t.m, k)
			}
		}
		for k := range t.m { // still full: drop arbitrary entries
			if len(t.m) < t.max {
				break
			}
			delete(t.m, k)
		}
	}
	t.m[tok] = now.Add(t.ttl)
	return tok, nil
}

// consume validates and removes a ticket (single use).
func (t *ticketStore) consume(tok string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, exp := range t.m {
		if subtle.ConstantTimeCompare([]byte(k), []byte(tok)) == 1 {
			delete(t.m, k)
			return t.now().Before(exp)
		}
	}
	return false
}

// isSSERoute reports whether r is one of the two event-stream endpoints:
// GET /api/projects/{id}/logs/stream and GET /api/projects/{id}/events.
func isSSERoute(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/projects/")
	if !ok {
		return false
	}
	id, tail, ok := strings.Cut(rest, "/")
	if !ok || id == "" || strings.Contains(id, "/") {
		return false
	}
	return tail == "logs/stream" || tail == "events"
}

func (a *api) sseTicket(w http.ResponseWriter, r *http.Request) {
	tok, err := a.tickets.issue()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if a.token == "" {
		// Hosted/no-auth: SSE needs no ticket; don't keep state for anonymous callers.
		a.tickets.consume(tok)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticket": tok, "expiresInSec": int(TicketTTL / time.Second)})
}

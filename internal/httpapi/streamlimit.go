package httpapi

import (
	"net"
	"net/http"
	"strings"
	"sync"
)

// Hosted-mode caps on concurrent server-sent-event streams.
const (
	HostedMaxStreams      = 50
	HostedMaxStreamsPerIP = 5

	// Team mode counts streams per signed-in person (an office shares one IP).
	TeamMaxStreams        = 500
	TeamMaxStreamsPerUser = 6
)

// streamLimiter counts open SSE streams in total and per client IP.
type streamLimiter struct {
	mu       sync.Mutex
	total    int
	perIP    map[string]int
	maxTotal int
	maxPerIP int
}

func newStreamLimiter(maxTotal, maxPerIP int) *streamLimiter {
	return &streamLimiter{perIP: map[string]int{}, maxTotal: maxTotal, maxPerIP: maxPerIP}
}

func (l *streamLimiter) acquire(ip string) (func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= l.maxTotal || l.perIP[ip] >= l.maxPerIP {
		return nil, false
	}
	l.total++
	l.perIP[ip]++
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.total--
			if l.perIP[ip]--; l.perIP[ip] <= 0 {
				delete(l.perIP, ip)
			}
		})
	}, true
}

// acquireStream reserves a stream slot; on refusal it writes 503 and returns
// ok=false. Locally (no limiter) it always succeeds.
func (a *api) acquireStream(w http.ResponseWriter, r *http.Request) (func(), bool) {
	if a.streams == nil {
		return func() {}, true
	}
	key := clientIP(r)
	if u, signedIn := userFrom(r); signedIn {
		key = "user:" + u.ID
	}
	release, ok := a.streams.acquire(key)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]errorBody{"error": {
			Code: "TOO_MANY_STREAMS", Message: "too many live connections to the demo right now",
			Hint: "Close other DevTakeoff tabs or try again shortly.",
		}})
		return nil, false
	}
	return release, true
}

// clientIP is the first X-Forwarded-For entry (set by the hosting proxy),
// else the remote address host.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if ip := strings.TrimSpace(first); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

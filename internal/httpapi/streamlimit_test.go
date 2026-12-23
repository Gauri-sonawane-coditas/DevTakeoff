package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestStreamLimiter(t *testing.T) {
	l := newStreamLimiter(3, 2)
	r1, ok1 := l.acquire("1.1.1.1")
	_, ok2 := l.acquire("1.1.1.1")
	if _, ok := l.acquire("1.1.1.1"); !ok1 || !ok2 || ok {
		t.Fatal("per-IP cap not enforced")
	}
	if _, ok := l.acquire("2.2.2.2"); !ok {
		t.Fatal("other IP refused")
	}
	if _, ok := l.acquire("3.3.3.3"); ok {
		t.Fatal("total cap not enforced")
	}
	r1()
	r1() // idempotent
	if _, ok := l.acquire("3.3.3.3"); !ok {
		t.Fatal("slot not released")
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.9:5555"
	if clientIP(req) != "10.0.0.9" {
		t.Fatal(clientIP(req))
	}
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.1")
	if clientIP(req) != "203.0.113.7" {
		t.Fatal(clientIP(req))
	}
}

func TestHostedStreamCap(t *testing.T) {
	a := &api{streams: newStreamLimiter(HostedMaxStreams, HostedMaxStreamsPerIP)}
	req := httptest.NewRequest("GET", "/api/projects/1/events", nil)
	req.Header.Set("X-Forwarded-For", "198.51.100.1")
	for i := 0; i < HostedMaxStreamsPerIP; i++ {
		if _, ok := a.acquireStream(httptest.NewRecorder(), req); !ok {
			t.Fatalf("stream %d refused", i)
		}
	}
	w := httptest.NewRecorder()
	if _, ok := a.acquireStream(w, req); ok || w.Code != 503 {
		t.Fatalf("over cap: ok=%v code=%d", ok, w.Code)
	}
	// Local mode has no limiter.
	if _, ok := (&api{}).acquireStream(httptest.NewRecorder(), req); !ok {
		t.Fatal("local stream refused")
	}
}

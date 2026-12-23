package httpapi

import (
	"net"
	"net/http"
)

// isLocalClient reports whether the request came straight from this machine
// (not through a proxy), i.e. the browser and server share one desktop.
func isLocalClient(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

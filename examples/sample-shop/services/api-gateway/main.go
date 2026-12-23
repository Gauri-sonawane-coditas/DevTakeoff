// Command api-gateway exposes the public API and proxies to backend services.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/sample-shop/internal/env"
)

func main() {
	port := os.Getenv("GATEWAY_PORT")
	if port == "" {
		port = "8080"
	}
	ordersURL, err := url.Parse(env.String("ORDERS_URL", "http://localhost:8081"))
	if err != nil {
		log.Fatalf("invalid ORDERS_URL: %v", err)
	}

	proxy := httputil.NewSingleHostReverseProxy(ordersURL)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "service": "api-gateway"})
	})
	mux.Handle("/api/orders", http.StripPrefix("/api", proxy))

	srv := &http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Printf("api-gateway listening on :%s, forwarding /api/orders to %s", port, ordersURL.Redacted())
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	log.Print("api-gateway stopped")
}

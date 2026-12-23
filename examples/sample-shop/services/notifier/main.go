// Command notifier consumes order events and sends e-mails.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	envSMTPPassword = "SMTP_PASSWORD"
	envPrefix       = "SMTP_"
)

func main() {
	port := os.Getenv("NOTIFIER_PORT")
	if port == "" {
		port = "8082"
	}
	brokers := os.Getenv("KAFKA_BROKERS")
	smtpHost := os.Getenv(envPrefix + "HOST")
	smtpPassword := os.Getenv(envSMTPPassword)

	if os.Getenv("DEBUG") == "true" {
		var names []string
		for _, kv := range os.Environ() {
			names = append(names, strings.SplitN(kv, "=", 2)[0])
		}
		sort.Strings(names)
		log.Printf("debug: %d environment variables visible", len(names))
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "service": "notifier"})
	})
	srv := &http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				log.Printf("polling order events from kafka brokers %q (smtp host %q, password set: %t)",
					brokers, smtpHost, smtpPassword != "")
			}
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Printf("notifier worker started; health on :%s", port)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	log.Print("notifier stopped")
}

// Command devtakeoff runs the DevTakeoff local development environment
// manager: an HTTP API plus the embedded dashboard.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/analyzer"
	"github.com/devtakeoff/devtakeoff/internal/config"
	"github.com/devtakeoff/devtakeoff/internal/crypto"
	"github.com/devtakeoff/devtakeoff/internal/httpapi"
	"github.com/devtakeoff/devtakeoff/internal/process"
	"github.com/devtakeoff/devtakeoff/internal/service"
	"github.com/devtakeoff/devtakeoff/internal/store"
	"github.com/devtakeoff/devtakeoff/internal/watch"
	"github.com/devtakeoff/devtakeoff/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("devtakeoff", version)
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "devtakeoff:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	level := map[string]slog.Level{"debug": slog.LevelDebug, "info": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError}[cfg.LogLevel]
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.Team() {
		return runTeam(ctx, cfg, log)
	}

	// Owner-only files while creating the key, token and SQLite files
	// (including -wal/-shm). Restored before any project process starts, so
	// managed services keep the user's own umask; the 0700 data dir protects
	// anything created later.
	oldMask := setUmask(0o077)
	if err := prepareDataDir(cfg.DataDir); err != nil {
		setUmask(oldMask)
		return err
	}
	key, err := crypto.LoadOrCreateKey(cfg.DataDir)
	if err != nil {
		return err
	}
	sealer, err := crypto.New(key)
	if err != nil {
		return err
	}
	dbPath := filepath.Join(cfg.DataDir, "devtakeoff.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		setUmask(oldMask)
		return err
	}
	defer st.Close()
	err = restrictDBFiles(dbPath)
	setUmask(oldMask)
	if err != nil {
		return err
	}

	var exclude []string
	if os.Getenv("PORT") != "" {
		exclude = append(exclude, "PORT") // DevTakeoff's own port must not leak into services
	}
	mgr := process.NewManager(process.Options{
		LogBufferSize: cfg.LogBuffer, DefaultHealth: cfg.HealthTimeout, DefaultShutdown: cfg.ShutdownTimeout,
		MaxRestarts: cfg.MaxRestarts, ExcludeEnv: exclude, Logger: log,
	})
	watcher := watch.New(log, 0)
	defer watcher.Close()

	svc := service.New(st, sealer, analyzer.Default(), mgr, watcher, service.Options{
		Mode: cfg.Mode, Version: version, AllowedRoots: cfg.AllowedRoots,
		ShutdownTimeout: cfg.ShutdownTimeout, HealthTimeout: cfg.HealthTimeout, Logger: log,
		ReleaseDir: cfg.ReleaseDir, PublicURL: cfg.LabURL, RepoURL: cfg.RepoURL,
	})
	if cfg.Hosted() && len(cfg.SeedProjects) > 0 {
		svc.Seed(ctx, cfg.SeedProjects)
	}
	svc.StartWatchers(ctx)

	token := ""
	authOff := os.Getenv("DEVTAKEOFF_AUTH") == "off"
	switch {
	case cfg.Hosted():
		log.Info("hosted mode: execution, exports and secret values are disabled; auth token not used")
	case authOff && !isLoopback(cfg.Host):
		return fmt.Errorf("refusing to start: DEVTAKEOFF_AUTH=off requires DEVTAKEOFF_HOST to be a loopback address (got %q)", cfg.Host)
	case authOff:
		log.Warn("DEVTAKEOFF_AUTH=off: the API is NOT protected by a token; any local process or web page could read values")
	default:
		if token, err = crypto.LoadOrCreateToken(cfg.DataDir); err != nil {
			return err
		}
	}

	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}
	done := make(chan struct{})
	handler := httpapi.New(httpapi.Deps{
		Service: svc, Logger: log, AllowedHosts: cfg.AllowedHosts, AuthToken: token, Static: dist, Done: done,
	})
	return serve(ctx, cfg, log, handler, done, token, func(shutdownCtx context.Context) {
		svc.Close()
		mgr.Shutdown(shutdownCtx)
	})
}

// serve listens, runs handler until ctx ends or the server fails, then shuts
// down: done is closed first so SSE streams end, then cleanup stops the rest.
func serve(ctx context.Context, cfg config.Config, log *slog.Logger, handler http.Handler, done chan struct{}, token string, cleanup func(context.Context)) error {
	srv := &http.Server{
		Addr: cfg.Addr(), Handler: handler,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 120 * time.Second,
		// No WriteTimeout: log/event streams are long-lived SSE responses
		// (they clear their per-request deadlines via http.ResponseController).
	}
	ln, err := net.Listen("tcp", cfg.Addr())
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Addr(), err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	log.Info("DevTakeoff started", "version", version, "mode", cfg.Mode, "addr", cfg.Addr(), "data", cfg.DataDir)
	if token != "" {
		// Printed to the terminal only (stdout), never to the structured log.
		// The token is in the URL fragment: browsers never send it to the server.
		fmt.Printf("\n  DevTakeoff is running. Open:\n\n    %s/#token=%s\n\n", cfg.URL(), token)
	} else {
		fmt.Printf("\n  DevTakeoff is running at %s\n\n", cfg.URL())
	}

	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	log.Info("shutting down: stopping managed services")
	close(done)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout+10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	cleanup(shutdownCtx)
	log.Info("bye")
	return nil
}

// isLoopback reports whether host is localhost or a loopback IP.
func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

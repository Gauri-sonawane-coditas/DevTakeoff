package main

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/analyzer"
	"github.com/devtakeoff/devtakeoff/internal/auth"
	"github.com/devtakeoff/devtakeoff/internal/config"
	"github.com/devtakeoff/devtakeoff/internal/crypto"
	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/gitclone"
	"github.com/devtakeoff/devtakeoff/internal/httpapi"
	"github.com/devtakeoff/devtakeoff/internal/process"
	"github.com/devtakeoff/devtakeoff/internal/service"
	"github.com/devtakeoff/devtakeoff/internal/store"
	"github.com/devtakeoff/devtakeoff/internal/workspace"
	"github.com/devtakeoff/devtakeoff/web"
)

// runTeam serves the shared team deployment: sign-in (Google or another
// OpenID Connect provider), and one private
// workspace (folder, database, key, service) per signed-in person.
func runTeam(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	if err := prepareDataDir(cfg.DataDir); err != nil {
		return err
	}
	secret := []byte(cfg.SessionSecret)
	if len(secret) == 0 {
		var err error
		if secret, err = auth.LoadOrCreateSecret(cfg.DataDir); err != nil {
			return fmt.Errorf("session secret: %w", err)
		}
	}
	login, err := auth.New(auth.Config{
		ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret, Domain: cfg.EmailDomain,
		Issuer: cfg.OIDCIssuer, AuthEndpoint: cfg.OIDCAuthURL, TokenEndpoint: cfg.OIDCTokenURL,
		PublicURL: cfg.LabURL, Secret: secret, SessionTTL: cfg.SessionTTL,
	}, func(msg string, args ...any) { log.Info(msg, args...) })
	if err != nil {
		return err
	}

	cloner := gitclone.New(gitclone.Options{Hosts: cfg.GitHosts})
	if err := cloner.Available(); err != nil {
		log.Warn("git is not installed: people can sign in but can't add projects", "err", err)
	}

	mgr, err := workspace.New(cfg.DataDir, teamFactory(cfg, log, cloner), workspace.Options{Logger: log})
	if err != nil {
		return err
	}
	// The public workspace backs /api/info and the downloads. It holds no user
	// data and is never released, so it is never closed while serving.
	public, _, err := mgr.Acquire(ctx, workspace.PublicKey)
	if err != nil {
		mgr.Close()
		return fmt.Errorf("open public workspace: %w", err)
	}

	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		mgr.Close()
		return err
	}
	provider := cfg.OIDCIssuer
	if provider == "" {
		provider = "google"
	}
	log.Info("team mode: sign-in required; execution, exports and the server's environment are off",
		"provider", provider, "domain", cfg.EmailDomain, "secrets", cfg.TeamSecrets, "gitHosts", cfg.GitHosts, "maxProjects", cfg.MaxProjects)
	done := make(chan struct{})
	handler := httpapi.New(httpapi.Deps{
		Service: public, Logger: log, AllowedHosts: cfg.AllowedHosts, Static: dist, Done: done,
		Login: login, Workspaces: mgr,
	})
	return serve(ctx, cfg, log, handler, done, "", func(context.Context) { mgr.Close() })
}

// teamFactory opens one person's workspace. Everything lives under dir (0700):
// the database, the key that seals their values, and their cloned projects.
func teamFactory(cfg config.Config, log *slog.Logger, cloner service.Cloner) workspace.Factory {
	return func(_ context.Context, dir string) (*service.Service, func(), error) {
		if err := prepareDataDir(dir); err != nil {
			return nil, nil, err
		}
		key, err := crypto.LoadOrCreateKey(dir)
		if err != nil {
			return nil, nil, err
		}
		sealer, err := crypto.New(key)
		if err != nil {
			return nil, nil, err
		}
		// Not the request's context: the workspace outlives the request that opened it.
		dbPath := filepath.Join(dir, "devtakeoff.db")
		st, err := store.Open(context.Background(), dbPath)
		if err != nil {
			return nil, nil, err
		}
		if err := restrictDBFiles(dbPath); err != nil {
			st.Close()
			return nil, nil, err
		}
		repos := filepath.Join(dir, "repos")
		if err := os.MkdirAll(repos, 0o700); err != nil {
			st.Close()
			return nil, nil, err
		}
		// Resolved once, so path checks compare real paths even when the data dir is a symlink.
		if real, err := filepath.EvalSymlinks(repos); err == nil {
			repos = real
		}
		mgr := process.NewManager(process.Options{
			LogBufferSize: 10, DefaultHealth: cfg.HealthTimeout, DefaultShutdown: cfg.ShutdownTimeout,
			MaxRestarts: 0, Logger: log,
		})
		// No file watcher: cloned projects only change when synced, and a watcher per
		// person would use up the server's inotify instances.
		svc := service.New(st, sealer, analyzer.Default(), mgr, nil, service.Options{
			Mode: domain.ModeTeam, Version: version, AllowedRoots: []string{repos},
			ShutdownTimeout: cfg.ShutdownTimeout, HealthTimeout: cfg.HealthTimeout, Logger: log,
			ReleaseDir: cfg.ReleaseDir, PublicURL: cfg.LabURL, RepoURL: cfg.RepoURL,
			Cloner: cloner, MaxProjects: cfg.MaxProjects, TeamSecrets: cfg.TeamSecrets,
		})
		return svc, func() {
			svc.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			mgr.Shutdown(ctx)
			_ = st.Close()
		}, nil
	}
}

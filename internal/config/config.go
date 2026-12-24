// Package config loads DevTakeoff configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Defaults (the only place default values live).
const (
	DefaultPort            = 7777
	DefaultHost            = "127.0.0.1"
	DefaultDataDirName     = ".devtakeoff"
	DefaultShutdownTimeout = 10 * time.Second
	DefaultLogBuffer       = 5000
	DefaultHealthTimeout   = 30 * time.Second
	DefaultMaxRestarts     = 5

	DefaultEmailDomain = "coditas.com"
	DefaultSessionTTL  = 12 * time.Hour
	DefaultMaxProjects = 10
)

// DefaultGitHosts are the hosts team mode may clone from.
var DefaultGitHosts = []string{"github.com", "gitlab.com"}

// DefaultAllowedHosts is the default Host header allow-list.
var DefaultAllowedHosts = []string{"localhost", "127.0.0.1", "::1"}

// Config is the runtime configuration.
type Config struct {
	Port            int
	Host            string
	DataDir         string
	Mode            string // "local", "hosted" or "team"
	AllowedRoots    []string
	AllowedHosts    []string
	ShutdownTimeout time.Duration
	HealthTimeout   time.Duration
	LogBuffer       int
	MaxRestarts     int
	SeedProjects    []string
	LabURL          string
	LogLevel        string
	// ReleaseDir holds the release binaries and their SHA256SUMS, served at
	// /download/{file} with /install.sh and /install.ps1. Empty = off.
	ReleaseDir string
	// RepoURL is the source repository, shown in the install instructions.
	RepoURL string

	// Team mode (shared deployment with sign-in). The client id and secret
	// keep their GOOGLE names but belong to whichever provider is configured.
	GoogleClientID     string
	GoogleClientSecret string
	// OpenID Connect provider other than Google (e.g. Potato). Empty = Google.
	OIDCIssuer    string
	OIDCAuthURL   string
	OIDCTokenURL  string
	EmailDomain   string
	SessionSecret string // empty = generated and kept in the data dir
	SessionTTL    time.Duration
	GitHosts      []string
	MaxProjects   int
	TeamSecrets   bool
}

// Hosted reports whether the server runs as a public demo.
func (c Config) Hosted() bool { return c.Mode == "hosted" }

// Team reports whether the server is a shared, login-protected deployment.
func (c Config) Team() bool { return c.Mode == "team" }

// Shared reports whether the server runs for other people (no command execution).
func (c Config) Shared() bool { return c.Hosted() || c.Team() }

// Addr returns the listen address.
func (c Config) Addr() string { return net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) }

// URL returns the browser URL of the dashboard.
func (c Config) URL() string {
	host := c.Host
	if host == "0.0.0.0" || host == "::" || host == "" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(c.Port))
}

// Load reads configuration using getenv (os.Getenv in production).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Port:            DefaultPort,
		Host:            DefaultHost,
		Mode:            "local",
		ShutdownTimeout: DefaultShutdownTimeout,
		HealthTimeout:   DefaultHealthTimeout,
		LogBuffer:       DefaultLogBuffer,
		MaxRestarts:     DefaultMaxRestarts,
		LogLevel:        "info",
	}
	var errs []error

	if v := strings.TrimSpace(getenv("PORT")); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			errs = append(errs, fmt.Errorf("PORT must be a number between 1 and 65535, got %q", v))
		} else {
			cfg.Port = p
		}
	}
	if v := strings.TrimSpace(getenv("DEVTAKEOFF_HOST")); v != "" {
		cfg.Host = v
	}
	if v := strings.TrimSpace(getenv("DEVTAKEOFF_MODE")); v != "" {
		v = strings.ToLower(v)
		if v != "local" && v != "hosted" && v != "team" {
			errs = append(errs, fmt.Errorf("DEVTAKEOFF_MODE must be \"local\", \"hosted\" or \"team\", got %q", v))
		} else {
			cfg.Mode = v
		}
	}

	dataDir := strings.TrimSpace(getenv("DEVTAKEOFF_DATA_DIR"))
	if dataDir == "" {
		home := getenv("HOME")
		if home == "" {
			h, err := os.UserHomeDir()
			if err != nil {
				errs = append(errs, fmt.Errorf("cannot determine home directory for DEVTAKEOFF_DATA_DIR default: %w", err))
			}
			home = h
		}
		dataDir = filepath.Join(home, DefaultDataDirName)
	}
	if abs, err := filepath.Abs(expandHome(dataDir, getenv("HOME"))); err == nil {
		cfg.DataDir = abs
	} else {
		errs = append(errs, fmt.Errorf("DEVTAKEOFF_DATA_DIR: %w", err))
	}

	if v := strings.TrimSpace(getenv("DEVTAKEOFF_RELEASE_DIR")); v != "" {
		if abs, err := filepath.Abs(expandHome(v, getenv("HOME"))); err == nil {
			cfg.ReleaseDir = abs
		} else {
			errs = append(errs, fmt.Errorf("DEVTAKEOFF_RELEASE_DIR: %w", err))
		}
	}
	if v := strings.TrimSpace(getenv("DEVTAKEOFF_REPO_URL")); v != "" {
		if strings.ContainsFunc(v, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
			errs = append(errs, fmt.Errorf("DEVTAKEOFF_REPO_URL must not contain spaces or control characters, got %q", v))
		} else {
			cfg.RepoURL = v
		}
	}

	cfg.AllowedRoots = splitPaths(getenv("DEVTAKEOFF_ALLOWED_ROOTS"), getenv("HOME"))
	cfg.SeedProjects = splitPaths(getenv("DEVTAKEOFF_SEED_PROJECTS"), getenv("HOME"))

	if v := strings.TrimSpace(getenv("DEVTAKEOFF_ALLOWED_HOSTS")); v != "" {
		for _, h := range strings.Split(v, ",") {
			if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
				cfg.AllowedHosts = append(cfg.AllowedHosts, h)
			}
		}
	} else {
		cfg.AllowedHosts = append(cfg.AllowedHosts, DefaultAllowedHosts...)
	}
	if v := strings.TrimSpace(getenv("LAB_URL")); v != "" {
		u, err := url.Parse(v)
		if err != nil || u.Hostname() == "" {
			errs = append(errs, fmt.Errorf("LAB_URL must be an absolute URL, got %q", v))
		} else {
			cfg.LabURL = v
			cfg.AllowedHosts = append(cfg.AllowedHosts, strings.ToLower(u.Hostname()))
		}
	}

	if d, err := durationEnv(getenv, "DEVTAKEOFF_SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout); err != nil {
		errs = append(errs, err)
	} else {
		cfg.ShutdownTimeout = d
	}
	if d, err := durationEnv(getenv, "DEVTAKEOFF_HEALTH_TIMEOUT", cfg.HealthTimeout); err != nil {
		errs = append(errs, err)
	} else {
		cfg.HealthTimeout = d
	}
	if n, err := intEnv(getenv, "DEVTAKEOFF_LOG_BUFFER", cfg.LogBuffer, 10, 1_000_000); err != nil {
		errs = append(errs, err)
	} else {
		cfg.LogBuffer = n
	}
	if n, err := intEnv(getenv, "DEVTAKEOFF_MAX_RESTARTS", cfg.MaxRestarts, 0, 100); err != nil {
		errs = append(errs, err)
	} else {
		cfg.MaxRestarts = n
	}
	if v := strings.ToLower(strings.TrimSpace(getenv("DEVTAKEOFF_LOG_LEVEL"))); v != "" {
		switch v {
		case "debug", "info", "warn", "error":
			cfg.LogLevel = v
		default:
			errs = append(errs, fmt.Errorf("DEVTAKEOFF_LOG_LEVEL must be debug, info, warn or error, got %q", v))
		}
	}

	cfg.loadTeam(getenv, &errs)

	// In hosted mode without explicit roots, restrict imports to the seed projects.
	if cfg.Hosted() && len(cfg.AllowedRoots) == 0 {
		cfg.AllowedRoots = append(cfg.AllowedRoots, cfg.SeedProjects...)
	}
	return cfg, errors.Join(errs...)
}

// loadTeam reads the team-mode variables and, in team mode, requires the ones
// the login cannot work (or would be unsafe) without.
func (cfg *Config) loadTeam(getenv func(string) string, errs *[]error) {
	cfg.EmailDomain = DefaultEmailDomain
	cfg.SessionTTL = DefaultSessionTTL
	cfg.MaxProjects = DefaultMaxProjects
	cfg.GitHosts = append([]string{}, DefaultGitHosts...)
	if v := strings.ToLower(strings.TrimSpace(getenv("DEVTAKEOFF_ALLOWED_EMAIL_DOMAIN"))); v != "" {
		v = strings.TrimPrefix(v, "@")
		if strings.ContainsAny(v, " @/") || !strings.Contains(v, ".") {
			*errs = append(*errs, fmt.Errorf("DEVTAKEOFF_ALLOWED_EMAIL_DOMAIN must be a domain such as coditas.com, got %q", v))
		} else {
			cfg.EmailDomain = v
		}
	}
	cfg.GoogleClientID = strings.TrimSpace(getenv("DEVTAKEOFF_GOOGLE_CLIENT_ID"))
	cfg.GoogleClientSecret = strings.TrimSpace(getenv("DEVTAKEOFF_GOOGLE_CLIENT_SECRET"))
	cfg.OIDCIssuer = strings.TrimRight(strings.TrimSpace(getenv("DEVTAKEOFF_OIDC_ISSUER")), "/")
	cfg.OIDCAuthURL = strings.TrimSpace(getenv("DEVTAKEOFF_OIDC_AUTH_URL"))
	cfg.OIDCTokenURL = strings.TrimSpace(getenv("DEVTAKEOFF_OIDC_TOKEN_URL"))
	if cfg.OIDCIssuer != "" && (cfg.OIDCAuthURL == "" || cfg.OIDCTokenURL == "") {
		*errs = append(*errs, errors.New("DEVTAKEOFF_OIDC_ISSUER needs DEVTAKEOFF_OIDC_AUTH_URL and DEVTAKEOFF_OIDC_TOKEN_URL"))
	}
	if cfg.OIDCIssuer == "" && (cfg.OIDCAuthURL != "" || cfg.OIDCTokenURL != "") {
		*errs = append(*errs, errors.New("DEVTAKEOFF_OIDC_AUTH_URL and DEVTAKEOFF_OIDC_TOKEN_URL need DEVTAKEOFF_OIDC_ISSUER"))
	}
	cfg.SessionSecret = strings.TrimSpace(getenv("DEVTAKEOFF_SESSION_SECRET"))
	if cfg.SessionSecret != "" && len(cfg.SessionSecret) < 32 {
		*errs = append(*errs, errors.New("DEVTAKEOFF_SESSION_SECRET must be at least 32 characters"))
	}
	if d, err := durationEnv(getenv, "DEVTAKEOFF_SESSION_TTL", cfg.SessionTTL); err != nil {
		*errs = append(*errs, err)
	} else {
		cfg.SessionTTL = d
	}
	if n, err := intEnv(getenv, "DEVTAKEOFF_MAX_PROJECTS", cfg.MaxProjects, 0, 1000); err != nil {
		*errs = append(*errs, err)
	} else {
		cfg.MaxProjects = n
	}
	if v := strings.TrimSpace(getenv("DEVTAKEOFF_GIT_HOSTS")); v != "" {
		cfg.GitHosts = nil
		for _, h := range strings.Split(v, ",") {
			h = strings.ToLower(strings.TrimSpace(h))
			if h == "" {
				continue
			}
			if strings.ContainsAny(h, "/@: ") {
				*errs = append(*errs, fmt.Errorf("DEVTAKEOFF_GIT_HOSTS entries must be bare host names, got %q", h))
				continue
			}
			cfg.GitHosts = append(cfg.GitHosts, h)
		}
	}
	switch strings.ToLower(strings.TrimSpace(getenv("DEVTAKEOFF_TEAM_SECRETS"))) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		cfg.TeamSecrets = true
	default:
		*errs = append(*errs, errors.New("DEVTAKEOFF_TEAM_SECRETS must be on or off"))
	}
	if !cfg.Team() {
		return
	}
	if cfg.GoogleClientID == "" || cfg.GoogleClientSecret == "" {
		*errs = append(*errs, errors.New("team mode needs DEVTAKEOFF_GOOGLE_CLIENT_ID and DEVTAKEOFF_GOOGLE_CLIENT_SECRET (the OAuth client of the sign-in provider)"))
	}
	if cfg.LabURL == "" {
		*errs = append(*errs, errors.New("team mode needs LAB_URL: the public https URL, used for the sign-in redirect URI"))
	} else if u, err := url.Parse(cfg.LabURL); err == nil && u.Scheme != "https" && !isLoopbackHost(u.Hostname()) {
		*errs = append(*errs, fmt.Errorf("team mode needs an https LAB_URL (sessions are cookies), got %q", cfg.LabURL))
	}
	if len(cfg.GitHosts) == 0 {
		*errs = append(*errs, errors.New("DEVTAKEOFF_GIT_HOSTS must list at least one host in team mode"))
	}
}

func isLoopbackHost(h string) bool {
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func durationEnv(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		// Allow plain seconds.
		if n, nerr := strconv.Atoi(v); nerr == nil {
			d, err = time.Duration(n)*time.Second, nil
		}
	}
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration such as 10s, got %q", key, v)
	}
	return d, nil
}

func intEnv(getenv func(string) string, key string, def, min, max int) (int, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || n > max {
		return 0, fmt.Errorf("%s must be an integer between %d and %d, got %q", key, min, max, v)
	}
	return n, nil
}

func splitPaths(v, home string) []string {
	var out []string
	for _, p := range strings.Split(v, string(os.PathListSeparator)) {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		p = expandHome(p, home)
		if abs, err := filepath.Abs(p); err == nil {
			out = append(out, filepath.Clean(abs))
		}
	}
	return out
}

func expandHome(p, home string) string {
	if home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}

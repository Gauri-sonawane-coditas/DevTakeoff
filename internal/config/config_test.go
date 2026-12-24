package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"HOME": "/home/u"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != DefaultPort || cfg.Host != "127.0.0.1" || cfg.Mode != "local" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.DataDir != "/home/u/.devtakeoff" {
		t.Fatalf("data dir = %q", cfg.DataDir)
	}
	if cfg.ShutdownTimeout != 10*time.Second || cfg.LogBuffer != 5000 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if len(cfg.AllowedHosts) != 3 {
		t.Fatalf("allowed hosts = %v", cfg.AllowedHosts)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"HOME":                        "/home/u",
		"PORT":                        "8080",
		"DEVTAKEOFF_MODE":             "hosted",
		"DEVTAKEOFF_DATA_DIR":         "~/data",
		"DEVTAKEOFF_SEED_PROJECTS":    "/srv/a:/srv/b",
		"DEVTAKEOFF_SHUTDOWN_TIMEOUT": "3",
		"LAB_URL":                     "https://demo.lab.example.net/",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 || !cfg.Hosted() || cfg.DataDir != "/home/u/data" {
		t.Fatalf("unexpected: %+v", cfg)
	}
	if cfg.ShutdownTimeout != 3*time.Second {
		t.Fatalf("timeout = %v", cfg.ShutdownTimeout)
	}
	if len(cfg.AllowedRoots) != 2 || cfg.AllowedRoots[0] != "/srv/a" {
		t.Fatalf("hosted mode should default allowed roots to seeds: %v", cfg.AllowedRoots)
	}
	found := false
	for _, h := range cfg.AllowedHosts {
		if h == "demo.lab.example.net" {
			found = true
		}
	}
	if !found {
		t.Fatalf("LAB_URL host not allowed: %v", cfg.AllowedHosts)
	}
}

func TestLoadInvalid(t *testing.T) {
	cases := map[string]map[string]string{
		"port":     {"PORT": "99999"},
		"mode":     {"DEVTAKEOFF_MODE": "cloud"},
		"timeout":  {"DEVTAKEOFF_SHUTDOWN_TIMEOUT": "soon"},
		"buffer":   {"DEVTAKEOFF_LOG_BUFFER": "-1"},
		"lab url":  {"LAB_URL": "::not a url"},
		"loglevel": {"DEVTAKEOFF_LOG_LEVEL": "loud"},
	}
	for name, m := range cases {
		m["HOME"] = "/home/u"
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestLoadReleaseDir(t *testing.T) {
	cfg, err := Load(env(map[string]string{"HOME": "/home/u"}))
	if err != nil || cfg.ReleaseDir != "" || cfg.RepoURL != "" {
		t.Fatalf("release features must be off by default: %+v %v", cfg, err)
	}
	cfg, err = Load(env(map[string]string{"HOME": "/home/u", "DEVTAKEOFF_RELEASE_DIR": "release", "DEVTAKEOFF_REPO_URL": " https://git.example.com/devtakeoff.git "}))
	if err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	if cfg.ReleaseDir != filepath.Join(wd, "release") {
		t.Fatalf("relative release dir must resolve against cwd, got %q", cfg.ReleaseDir)
	}
	if cfg.RepoURL != "https://git.example.com/devtakeoff.git" {
		t.Fatalf("repo url = %q", cfg.RepoURL)
	}
	if _, err := Load(env(map[string]string{"HOME": "/home/u", "DEVTAKEOFF_REPO_URL": "https://x\n; rm -rf /"})); err == nil {
		t.Fatal("repo url with control characters must be rejected")
	}
}

func teamEnv(extra map[string]string) func(string) string {
	m := map[string]string{
		"DEVTAKEOFF_MODE": "team", "LAB_URL": "https://devtakeoff.coditas.net", "DEVTAKEOFF_DATA_DIR": "/data", "HOME": "/home/x",
		"DEVTAKEOFF_GOOGLE_CLIENT_ID": "id", "DEVTAKEOFF_GOOGLE_CLIENT_SECRET": "secret",
	}
	for k, v := range extra {
		m[k] = v
	}
	return func(k string) string { return m[k] }
}

func TestTeamModeDefaults(t *testing.T) {
	c, err := Load(teamEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Team() || !c.Shared() || c.Hosted() {
		t.Fatalf("mode flags wrong: %+v", c)
	}
	if c.EmailDomain != "coditas.com" || c.MaxProjects != 10 || c.TeamSecrets || c.SessionTTL != 12*time.Hour {
		t.Errorf("defaults: %+v", c)
	}
	if len(c.GitHosts) != 2 || c.GitHosts[0] != "github.com" {
		t.Errorf("git hosts = %v", c.GitHosts)
	}
	found := false
	for _, h := range c.AllowedHosts {
		found = found || h == "devtakeoff.coditas.net"
	}
	if !found {
		t.Errorf("LAB_URL host must be allowed: %v", c.AllowedHosts)
	}
}

func TestTeamModeRefusesToStartInsecurely(t *testing.T) {
	cases := map[string]map[string]string{
		"no client id":     {"DEVTAKEOFF_GOOGLE_CLIENT_ID": ""},
		"no client secret": {"DEVTAKEOFF_GOOGLE_CLIENT_SECRET": ""},
		"no public url":    {"LAB_URL": ""},
		"plain http url":   {"LAB_URL": "http://devtakeoff.coditas.net"},
		"short session":    {"DEVTAKEOFF_SESSION_SECRET": "too-short"},
		"bad domain":       {"DEVTAKEOFF_ALLOWED_EMAIL_DOMAIN": "a@b"},
		"bad git host":     {"DEVTAKEOFF_GIT_HOSTS": "https://github.com"},
		"bad secrets flag": {"DEVTAKEOFF_TEAM_SECRETS": "maybe"},
	}
	for name, extra := range cases {
		if _, err := Load(teamEnv(extra)); err == nil {
			t.Errorf("%s: config accepted", name)
		}
	}
	// The same settings are fine outside team mode: the login settings only matter in team mode.
	if _, err := Load(func(k string) string { return map[string]string{"DEVTAKEOFF_MODE": "local", "HOME": "/h"}[k] }); err != nil {
		t.Errorf("local mode must not need team settings: %v", err)
	}
	if _, err := Load(teamEnv(map[string]string{"LAB_URL": "http://localhost:7777"})); err != nil {
		t.Errorf("a loopback http LAB_URL is allowed for development: %v", err)
	}
}

func TestTeamModeOptions(t *testing.T) {
	c, err := Load(teamEnv(map[string]string{
		"DEVTAKEOFF_ALLOWED_EMAIL_DOMAIN": "@Example.com", "DEVTAKEOFF_GIT_HOSTS": "GitHub.com, git.example.com",
		"DEVTAKEOFF_MAX_PROJECTS": "3", "DEVTAKEOFF_TEAM_SECRETS": "on", "DEVTAKEOFF_SESSION_TTL": "2h",
		"DEVTAKEOFF_SESSION_SECRET": strings.Repeat("s", 40),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.EmailDomain != "example.com" || c.MaxProjects != 3 || !c.TeamSecrets || c.SessionTTL != 2*time.Hour ||
		strings.Join(c.GitHosts, ",") != "github.com,git.example.com" {
		t.Errorf("options not applied: %+v", c)
	}
}

func TestTeamModeOIDCProvider(t *testing.T) {
	potato := map[string]string{
		"DEVTAKEOFF_OIDC_ISSUER":    "https://potato.coditas.org/",
		"DEVTAKEOFF_OIDC_AUTH_URL":  "https://potato.coditas.org/auth",
		"DEVTAKEOFF_OIDC_TOKEN_URL": "https://potato.coditas.org/auth/token",
	}
	cfg, err := Load(teamEnv(potato))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDCIssuer != "https://potato.coditas.org" || cfg.OIDCAuthURL != potato["DEVTAKEOFF_OIDC_AUTH_URL"] || cfg.OIDCTokenURL != potato["DEVTAKEOFF_OIDC_TOKEN_URL"] {
		t.Fatalf("OIDC settings = %q %q %q", cfg.OIDCIssuer, cfg.OIDCAuthURL, cfg.OIDCTokenURL)
	}
	for name, extra := range map[string]map[string]string{
		"issuer without endpoints": {"DEVTAKEOFF_OIDC_ISSUER": "https://potato.coditas.org"},
		"endpoints without issuer": {"DEVTAKEOFF_OIDC_AUTH_URL": "https://potato.coditas.org/auth", "DEVTAKEOFF_OIDC_TOKEN_URL": "https://potato.coditas.org/auth/token"},
	} {
		if _, err := Load(teamEnv(extra)); err == nil {
			t.Errorf("%s: config accepted", name)
		}
	}
	// Default: Google.
	if cfg, err := Load(teamEnv(nil)); err != nil || cfg.OIDCIssuer != "" {
		t.Errorf("default provider: %v %q", err, cfg.OIDCIssuer)
	}
}

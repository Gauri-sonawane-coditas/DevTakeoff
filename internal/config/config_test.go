package config

import (
	"os"
	"path/filepath"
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

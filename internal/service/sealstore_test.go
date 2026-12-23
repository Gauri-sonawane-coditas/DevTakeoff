package service

import (
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func TestEnvMaskingHelpers(t *testing.T) {
	env := map[string]string{"API_TOKEN": "t0k3n-value", "LOG_LEVEL": "debug", "DB_PASSWORD": ""}
	masked, keys := maskEnv(env)
	if masked["API_TOKEN"] != domain.MaskedValue || masked["LOG_LEVEL"] != "debug" || len(keys) != 2 || env["API_TOKEN"] != "t0k3n-value" {
		t.Fatalf("maskEnv = %v %v", masked, keys)
	}
	in := map[string]string{"API_TOKEN": domain.MaskedValue, "NEW_SECRET": domain.MaskedValue, "LOG_LEVEL": domain.MaskedValue}
	keepMasked(in, env)
	if in["API_TOKEN"] != "t0k3n-value" || in["LOG_LEVEL"] != domain.MaskedValue {
		t.Fatalf("keepMasked = %v", in)
	}
	if _, ok := in["NEW_SECRET"]; ok {
		t.Fatal("a mask with no stored value must not be saved")
	}
	sec := envSecrets(env)
	if len(sec) != 1 || sec[0] != "t0k3n-value" {
		t.Fatalf("envSecrets = %v (must feed Spec.Secrets for log redaction)", sec)
	}
}

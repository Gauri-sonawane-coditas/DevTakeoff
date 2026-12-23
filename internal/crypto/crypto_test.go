package crypto

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newSealer(t *testing.T) (*Sealer, string) {
	t.Helper()
	dir := t.TempDir()
	key, err := LoadOrCreateKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(key)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestRoundTrip(t *testing.T) {
	s, _ := newSealer(t)
	for _, v := range []string{"", "hunter2", "postgres://u:p@h/db", strings.Repeat("x", 10000), "üñíçødé"} {
		tok, err := s.Seal(v)
		if err != nil {
			t.Fatal(err)
		}
		if v != "" && strings.Contains(tok, v) {
			t.Fatalf("token leaks plaintext")
		}
		got, err := s.Open(tok)
		if err != nil || got != v {
			t.Fatalf("round trip %q -> %q, %v", v, got, err)
		}
	}
}

func TestNonceUnique(t *testing.T) {
	s, _ := newSealer(t)
	a, _ := s.Seal("same")
	b, _ := s.Seal("same")
	if a == b {
		t.Fatal("expected different ciphertexts for the same plaintext")
	}
}

func TestTamperDetection(t *testing.T) {
	s, _ := newSealer(t)
	tok, _ := s.Seal("secret-value")
	raw := []byte(tok)
	raw[len(raw)-3] ^= 0x01
	for _, bad := range []string{string(raw), "v1:!!!", "plain", "v1:AAAA", tok[:len(tok)-4]} {
		if _, err := s.Open(bad); !errors.Is(err, ErrTampered) {
			t.Errorf("Open(%q) err = %v, want ErrTampered", bad, err)
		}
	}
	// A different key must not open the token.
	other, _ := newSealer(t)
	if _, err := other.Open(tok); !errors.Is(err, ErrTampered) {
		t.Fatalf("other key opened token: %v", err)
	}
}

func TestKeyFilePersistsWith0600(t *testing.T) {
	dir := t.TempDir()
	k1, err := LoadOrCreateKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, KeyFileName))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %v", st.Mode().Perm())
	}
	k2, err := LoadOrCreateKey(dir)
	if err != nil || string(k1) != string(k2) {
		t.Fatalf("key not stable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, KeyFileName), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateKey(dir); err == nil {
		t.Fatal("expected error for corrupt key")
	}
}

func TestTokenFile(t *testing.T) {
	dir := t.TempDir()
	tok, err := LoadOrCreateToken(dir)
	if err != nil || len(tok) != 64 {
		t.Fatalf("%q %v", tok, err)
	}
	st, _ := os.Stat(filepath.Join(dir, TokenFileName))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("perm %v", st.Mode().Perm())
	}
	again, _ := LoadOrCreateToken(dir)
	if again != tok {
		t.Fatal("token not stable")
	}
}

//go:build unix

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/store"
)

func mode(t *testing.T, p string) os.FileMode {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func TestDataDirAndDBModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "devtakeoff.db")
	for _, f := range []string{db, db + "-wal", db + "-shm"} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(f, 0o644)
	}
	if err := prepareDataDir(dir); err != nil {
		t.Fatal(err)
	}
	if m := mode(t, dir); m != 0o700 {
		t.Fatalf("data dir mode %o", m)
	}
	if err := restrictDBFiles(db); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{db, db + "-wal", db + "-shm"} {
		if m := mode(t, f); m != 0o600 {
			t.Fatalf("%s mode %o", filepath.Base(f), m)
		}
	}
	if err := restrictDBFiles(filepath.Join(dir, "missing.db")); err != nil {
		t.Fatalf("missing files must be ignored: %v", err)
	}
}

func TestUmaskMakesSQLiteFilesPrivate(t *testing.T) {
	old := setUmask(0o077)
	defer setUmask(old)
	dir := filepath.Join(t.TempDir(), "fresh")
	if err := prepareDataDir(dir); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "devtakeoff.db")
	st, err := store.Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if m := mode(t, dir); m != 0o700 {
		t.Fatalf("data dir mode %o", m)
	}
	for _, f := range []string{db, db + "-wal", db + "-shm"} {
		if _, err := os.Stat(f); err != nil {
			continue // -wal/-shm may not exist yet
		}
		if m := mode(t, f); m&0o077 != 0 {
			t.Fatalf("%s mode %o", filepath.Base(f), m)
		}
	}
}

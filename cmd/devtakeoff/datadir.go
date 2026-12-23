package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// prepareDataDir creates the data dir (0700) and tightens it when it is
// group/other accessible.
func prepareDataDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	st, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if st.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("restrict data dir: %w", err)
		}
	}
	return nil
}

// restrictDBFiles makes the database and its -wal/-shm files owner-only.
func restrictDBFiles(dbPath string) error {
	for _, f := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		st, err := os.Stat(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if st.Mode().Perm()&0o077 != 0 {
			if err := os.Chmod(f, 0o600); err != nil {
				return fmt.Errorf("restrict %s: %w", f, err)
			}
		}
	}
	return nil
}

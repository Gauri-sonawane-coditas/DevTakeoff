// Package release serves the prebuilt DevTakeoff binaries of a release
// directory and renders the install scripts that download them.
//
// The directory holds devtakeoff_<os>_<arch>[.exe] files and a SHA256SUMS
// file in sha256sum format. Only names listed in SHA256SUMS (plus
// SHA256SUMS itself) can ever be opened, and only as regular files directly
// inside the directory: the list is the allow-list.
package release

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// SumsFile is the checksum list in the release directory.
const SumsFile = "SHA256SUMS"

// maxSumsBytes caps how much of SHA256SUMS is read.
const maxSumsBytes = 64 << 10

// ErrNotFound is returned for any name that is not a listed regular file.
var ErrNotFound = errors.New("release file not found")

// Entry is one listed release file.
type Entry struct {
	Name   string
	SHA256 string
	Size   int64
	OS     string // empty when the name doesn't follow devtakeoff_<os>_<arch>
	Arch   string
}

var (
	// safeName is the only shape a served file name may have.
	safeName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	hexSum     = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	binaryName = regexp.MustCompile(`^devtakeoff_(linux|darwin|windows)_(amd64|arm64)(\.exe)?$`)
)

// Dir is a release directory. The zero value (empty path) is disabled.
type Dir struct {
	path string
}

// New returns the release directory at path ("" disables the feature).
func New(path string) *Dir { return &Dir{path: path} }

// Enabled reports whether a release directory is configured.
func (d *Dir) Enabled() bool { return d != nil && d.path != "" }

// ValidName reports whether name may be served at all: a plain file name,
// no separators, no traversal, no hidden files.
func ValidName(name string) bool {
	return safeName.MatchString(name) && !strings.Contains(name, "..") && filepath.Base(name) == name
}

// Entries returns the files listed in SHA256SUMS that exist as regular
// files, in the order they are listed.
func (d *Dir) Entries() ([]Entry, error) {
	if !d.Enabled() {
		return nil, ErrNotFound
	}
	sums, err := d.sums()
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(sums))
	for _, e := range sums {
		st, err := d.lstat(e.Name)
		if err != nil {
			continue
		}
		e.Size = st.Size()
		if m := binaryName.FindStringSubmatch(e.Name); m != nil && (m[1] == "windows") == (m[3] == ".exe") {
			e.OS, e.Arch = m[1], m[2]
		}
		out = append(out, e)
	}
	return out, nil
}

// Open opens a listed file for reading. Any other name gets ErrNotFound.
func (d *Dir) Open(name string) (*os.File, os.FileInfo, error) {
	if !d.Enabled() || !ValidName(name) {
		return nil, nil, ErrNotFound
	}
	if name != SumsFile {
		sums, err := d.sums()
		if err != nil {
			return nil, nil, err
		}
		listed := false
		for _, e := range sums {
			if e.Name == name {
				listed = true
				break
			}
		}
		if !listed {
			return nil, nil, ErrNotFound
		}
	}
	if _, err := d.lstat(name); err != nil {
		return nil, nil, err
	}
	f, err := os.Open(filepath.Join(d.path, name))
	if err != nil {
		return nil, nil, ErrNotFound
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, nil, ErrNotFound
	}
	return f, st, nil
}

// lstat accepts only regular files (no symlinks, dirs or devices).
func (d *Dir) lstat(name string) (os.FileInfo, error) {
	st, err := os.Lstat(filepath.Join(d.path, name))
	if err != nil || !st.Mode().IsRegular() {
		return nil, ErrNotFound
	}
	return st, nil
}

// sums parses SHA256SUMS ("<hex>  <name>" or "<hex> *<name>" per line).
// Lines with an unsafe or duplicate name are ignored.
func (d *Dir) sums() ([]Entry, error) {
	if _, err := d.lstat(SumsFile); err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(d.path, SumsFile))
	if err != nil {
		return nil, ErrNotFound
	}
	defer f.Close()
	var out []Entry
	seen := map[string]bool{}
	sc := bufio.NewScanner(io.LimitReader(f, maxSumsBytes))
	for sc.Scan() {
		sum, name, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if !ok || !hexSum.MatchString(sum) {
			continue
		}
		name = strings.TrimPrefix(strings.TrimLeft(name, " "), "*")
		if !ValidName(name) || name == SumsFile || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, Entry{Name: name, SHA256: strings.ToLower(sum)})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", SumsFile, err)
	}
	return out, nil
}

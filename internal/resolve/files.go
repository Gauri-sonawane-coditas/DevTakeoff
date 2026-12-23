package resolve

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/analyzer/configfiles"
)

// MaxFileSize caps linked files.
const MaxFileSize = 1 << 20

// Errors returned by FileCache.Read.
var (
	ErrOutsideProject = errors.New("linked file is outside the project")
	ErrNotDotenv      = errors.New("only dotenv files can be linked")
	ErrTooLarge       = errors.New("linked file is larger than 1 MiB")
)

type cached struct {
	modTime time.Time
	size    int64
	values  map[string]Entry
}

// FileCache reads linked dotenv files read-only, caching parsed content
// until fsnotify invalidates it (or size/mtime change).
type FileCache struct {
	mu      sync.Mutex
	entries map[string]cached // key: resolved absolute path
}

// NewFileCache returns an empty cache.
func NewFileCache() *FileCache { return &FileCache{entries: map[string]cached{}} }

// CleanRel validates a project-relative linked-file path.
func CleanRel(rel string) (string, error) {
	rel = strings.TrimSpace(filepath.ToSlash(rel))
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") {
		return "", ErrOutsideProject
	}
	c := filepath.ToSlash(filepath.Clean(rel))
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", ErrOutsideProject
	}
	if configfiles.Format(c) != "dotenv" {
		return "", ErrNotDotenv
	}
	return c, nil
}

// Read returns the values of root/rel. exists=false (and no error) when the
// file does not exist. The path must stay inside root after resolving symlinks.
func (c *FileCache) Read(root, rel string) (values map[string]Entry, exists bool, err error) {
	clean, err := CleanRel(rel)
	if err != nil {
		return nil, false, err
	}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, false, fmt.Errorf("resolve project root: %w", err)
	}
	real, err := filepath.EvalSymlinks(filepath.Join(rootReal, filepath.FromSlash(clean)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if r, rerr := filepath.Rel(rootReal, real); rerr != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return nil, true, ErrOutsideProject
	}
	st, err := os.Stat(real)
	if err != nil {
		return nil, false, nil
	}
	if st.IsDir() {
		return nil, true, ErrNotDotenv
	}
	if st.Size() > MaxFileSize {
		return nil, true, ErrTooLarge
	}
	c.mu.Lock()
	if e, ok := c.entries[real]; ok && e.modTime.Equal(st.ModTime()) && e.size == st.Size() {
		c.mu.Unlock()
		return e.values, true, nil
	}
	c.mu.Unlock()
	data, err := os.ReadFile(real)
	if err != nil {
		return nil, true, err
	}
	parsed, _ := configfiles.ParseDotenv(data)
	vals := make(map[string]Entry, len(parsed))
	for _, e := range parsed {
		vals[e.Key] = Entry{Value: e.Value, Line: e.Line} // later duplicates win, like dotenv loaders
	}
	c.mu.Lock()
	c.entries[real] = cached{modTime: st.ModTime(), size: st.Size(), values: vals}
	c.mu.Unlock()
	return vals, true, nil
}

// Invalidate drops the cached content of an absolute path (fsnotify hook).
func (c *FileCache) Invalidate(abs string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		delete(c.entries, real)
	}
}

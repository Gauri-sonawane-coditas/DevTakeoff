// Package watch marks projects stale when relevant files change, using
// fsnotify. Watching is best effort: hitting the OS watch limit only logs a
// warning.
package watch

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/devtakeoff/devtakeoff/internal/analyzer"
	"github.com/devtakeoff/devtakeoff/internal/analyzer/configfiles"
)

// DefaultDebounce groups bursts of changes (e.g. git checkout) into one event.
const DefaultDebounce = 750 * time.Millisecond

// MaxWatchedDirs caps directories watched per project.
const MaxWatchedDirs = 4000

// Relevant reports whether a changed file can affect the analysis.
func Relevant(path string) bool {
	base := filepath.Base(path)
	switch {
	case base == "go.mod" || strings.HasSuffix(base, ".go"):
		return true
	case strings.HasPrefix(base, ".env"):
		return true
	case configfiles.Format(path) != "":
		return true
	case base == "Dockerfile" || base == "Makefile" || base == "package.json":
		return true
	}
	return false
}

// Manager watches multiple project trees.
type Manager struct {
	log      *slog.Logger
	debounce time.Duration

	mu       sync.Mutex
	projects map[int64]*projectWatch
}

type projectWatch struct {
	w    *fsnotify.Watcher
	done chan struct{}
	wg   sync.WaitGroup
}

// New returns a watch manager.
func New(log *slog.Logger, debounce time.Duration) *Manager {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if debounce <= 0 {
		debounce = DefaultDebounce
	}
	return &Manager{log: log, debounce: debounce, projects: map[int64]*projectWatch{}}
}

// Watch starts watching root for project id; onChange is called (debounced)
// with the relevant paths that changed. Re-watching replaces the old watch.
func (m *Manager) Watch(id int64, root string, onChange func(paths []string)) error {
	m.Unwatch(id)
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	pw := &projectWatch{w: w, done: make(chan struct{})}
	count, limitHit := 0, false
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && p != root {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if p != root && analyzer.SkipDir(d.Name()) {
			return filepath.SkipDir
		}
		if count >= MaxWatchedDirs {
			limitHit = true
			return filepath.SkipAll
		}
		if err := w.Add(p); err != nil {
			limitHit = true
			m.log.Warn("cannot watch directory (OS watch limit reached?)", "dir", p, "err", err)
			return filepath.SkipAll
		}
		count++
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, filepath.SkipAll) {
		m.log.Warn("walking project for watch failed", "err", walkErr)
	}
	if limitHit {
		m.log.Warn("file watching is partial for this project", "root", root, "dirs", count)
	}
	pw.wg.Add(1)
	go m.loop(pw, onChange)
	m.mu.Lock()
	m.projects[id] = pw
	m.mu.Unlock()
	return nil
}

func (m *Manager) loop(pw *projectWatch, onChange func([]string)) {
	defer pw.wg.Done()
	var timer *time.Timer
	var timerC <-chan time.Time
	pending := map[string]bool{}
	for {
		select {
		case <-pw.done:
			if timer != nil {
				timer.Stop()
			}
			return
		case ev, ok := <-pw.w.Events:
			if !ok {
				return
			}
			if ev.Has(fsnotify.Create) {
				// Watch new directories so files created inside them are seen.
				if fi, err := statDir(ev.Name); err == nil && fi && !analyzer.SkipDir(filepath.Base(ev.Name)) {
					_ = pw.w.Add(ev.Name)
				}
			}
			if !Relevant(ev.Name) || ev.Op == fsnotify.Chmod {
				continue
			}
			pending[ev.Name] = true
			if timer == nil {
				timer = time.NewTimer(m.debounce)
			} else {
				timer.Reset(m.debounce)
			}
			timerC = timer.C
		case <-timerC:
			timerC = nil
			paths := make([]string, 0, len(pending))
			for p := range pending {
				paths = append(paths, p)
			}
			sort.Strings(paths)
			pending = map[string]bool{}
			onChange(paths)
		case err, ok := <-pw.w.Errors:
			if !ok {
				return
			}
			m.log.Warn("file watcher error", "err", err)
		}
	}
}

// Unwatch stops watching a project.
func (m *Manager) Unwatch(id int64) {
	m.mu.Lock()
	pw := m.projects[id]
	delete(m.projects, id)
	m.mu.Unlock()
	if pw == nil {
		return
	}
	close(pw.done)
	_ = pw.w.Close()
	pw.wg.Wait()
}

// Close stops all watches.
func (m *Manager) Close() {
	m.mu.Lock()
	ids := make([]int64, 0, len(m.projects))
	for id := range m.projects {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Unwatch(id)
	}
}

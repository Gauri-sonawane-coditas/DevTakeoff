package service

import (
	"bufio"
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// gitIgnoreStatus reports whether root is inside a git repository and
// whether rel (slash path relative to root) is ignored.
//
// It deliberately never runs the git binary: a cloned repository's
// .git/config can make git execute arbitrary commands (core.fsmonitor,
// hooks...). Instead it applies .gitignore files (from the repository root
// down to the file's directory) and .git/info/exclude with a built-in matcher
// that supports the common syntax (comments, negation, anchors, trailing "/",
// "*", "?", "[...]" and "**/" prefixes).
func gitIgnoreStatus(_ context.Context, root, rel string) (repo, ignored bool) {
	gitRoot := findGitRoot(root)
	if gitRoot == "" {
		return false, false
	}
	return true, ignoreCache.lookup(gitRoot, root, rel)
}

type ignoreKey struct {
	root, rel string
}

type ignoreEntry struct {
	stamp   string
	ignored bool
}

// ignoreResults caches results per (project, file) and invalidates them when
// the file or any consulted ignore file changes (mtime/size stamp).
type ignoreResults struct {
	mu      sync.Mutex
	entries map[ignoreKey]ignoreEntry
}

var ignoreCache = &ignoreResults{entries: map[ignoreKey]ignoreEntry{}}

func (c *ignoreResults) lookup(gitRoot, root, rel string) bool {
	files := ignoreFiles(gitRoot, root, rel)
	stamp := statStamp(filepath.Join(root, filepath.FromSlash(rel)))
	for _, f := range files {
		stamp += "|" + statStamp(f.path)
	}
	k := ignoreKey{root: root, rel: rel}
	c.mu.Lock()
	if e, ok := c.entries[k]; ok && e.stamp == stamp {
		c.mu.Unlock()
		return e.ignored
	}
	c.mu.Unlock()
	ignored := matchIgnoreFiles(gitRoot, root, rel, files)
	c.mu.Lock()
	c.entries[k] = ignoreEntry{stamp: stamp, ignored: ignored}
	c.mu.Unlock()
	return ignored
}

func statStamp(p string) string {
	st, err := os.Stat(p)
	if err != nil {
		return "-"
	}
	return st.ModTime().UTC().Format(time.RFC3339Nano) + "/" + itoa(st.Size())
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func findGitRoot(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

type ignoreFile struct {
	path   string
	prefix string // directory of the ignore file relative to the git root ("" for root)
}

// ignoreFiles lists the ignore files that apply to rel, lowest precedence first.
func ignoreFiles(gitRoot, root, rel string) []ignoreFile {
	files := []ignoreFile{{path: filepath.Join(gitRoot, ".git", "info", "exclude")}}
	target := filepath.Join(root, filepath.FromSlash(rel))
	dirRel, err := filepath.Rel(gitRoot, filepath.Dir(target))
	if err != nil {
		return files
	}
	parts := []string{}
	if dirRel != "." {
		parts = strings.Split(filepath.ToSlash(dirRel), "/")
	}
	for i := 0; i <= len(parts); i++ {
		prefix := strings.Join(parts[:i], "/")
		files = append(files, ignoreFile{path: filepath.Join(gitRoot, filepath.FromSlash(prefix), ".gitignore"), prefix: prefix})
	}
	return files
}

func matchIgnoreFiles(gitRoot, root, rel string, files []ignoreFile) bool {
	full, err := filepath.Rel(gitRoot, filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return false
	}
	target := filepath.ToSlash(full)
	ignored := false
	for _, f := range files {
		fh, err := os.Open(f.path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(fh)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), " \t\r")
			if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
				continue
			}
			neg := strings.HasPrefix(line, "!")
			line = strings.TrimPrefix(line, "!")
			if matchPattern(line, f.prefix, target) {
				ignored = !neg
			}
		}
		fh.Close()
	}
	return ignored
}

func matchPattern(pat, prefix, target string) bool {
	dirOnly := strings.HasSuffix(pat, "/")
	pat = strings.TrimSuffix(pat, "/")
	if pat == "" {
		return false
	}
	anchored := strings.HasPrefix(pat, "/") || strings.Contains(strings.TrimPrefix(pat, "**/"), "/")
	pat = strings.TrimPrefix(pat, "/")
	if strings.HasPrefix(pat, "**/") {
		pat = strings.TrimPrefix(pat, "**/")
		anchored = strings.Contains(pat, "/")
		if anchored {
			// "**/a/b": match a/b at any depth.
			parts := strings.Split(target, "/")
			for i := range parts {
				if matchPattern("/"+pat+suffixSlash(dirOnly), "", strings.Join(parts[i:], "/")) {
					return true
				}
			}
			return false
		}
	}
	if prefix != "" {
		if !strings.HasPrefix(target, prefix+"/") {
			return false
		}
		target = strings.TrimPrefix(target, prefix+"/")
	}
	parts := strings.Split(target, "/")
	if anchored {
		for i := len(parts); i >= 1; i-- {
			cand := strings.Join(parts[:i], "/")
			if ok, _ := path.Match(pat, cand); ok && (!dirOnly || i < len(parts)) {
				return true
			}
		}
		return false
	}
	for i, p := range parts {
		if ok, _ := path.Match(pat, p); ok && (!dirOnly || i < len(parts)-1) {
			return true
		}
	}
	return false
}

func suffixSlash(dirOnly bool) string {
	if dirOnly {
		return "/"
	}
	return ""
}

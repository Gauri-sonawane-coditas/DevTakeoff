package resolve

import (
	"path"
	"sort"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/analyzer/configfiles"
)

// AutoLink returns the dotenv files (project-relative) that are linked to an
// environment by default, in resolution order:
//
//	.env  →  .env.<env> / <env>.env / config/<env>.env  →  .env.local  →  .env.<env>.local
//
// Example/sample/template files are never linked.
func AutoLink(files []string, envKey string) []string {
	var base, specific, local, specificLocal []string
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	for _, f := range sorted {
		if configfiles.Format(f) != "dotenv" {
			continue
		}
		dir := path.Dir(f)
		if dir != "." && dir != "config" {
			continue
		}
		b := strings.ToLower(path.Base(f))
		toks := tokens(b)
		if hasAny(toks, "example", "sample", "template", "dist") {
			continue
		}
		switch {
		case dir == "." && b == ".env":
			base = append(base, f)
		case dir == "." && b == ".env.local":
			local = append(local, f)
		case strings.HasSuffix(b, ".local"):
			if matches(strings.TrimSuffix(b, ".local"), envKey) {
				specificLocal = append(specificLocal, f)
			}
		case matches(b, envKey):
			specific = append(specific, f)
		}
	}
	out := append(append(append(base, specific...), local...), specificLocal...)
	if out == nil {
		out = []string{}
	}
	return out
}

func tokens(b string) []string {
	return strings.FieldsFunc(b, func(r rune) bool { return r == '.' || r == '-' || r == '_' })
}

func hasAny(toks []string, words ...string) bool {
	for _, t := range toks {
		for _, w := range words {
			if t == w {
				return true
			}
		}
	}
	return false
}

// matches reports whether a file base name belongs to envKey, via the alias
// table (dev/uat/qa) or an exact token match for custom environment keys.
func matches(base, envKey string) bool {
	if base == ".env" || base == "" {
		return false
	}
	if configfiles.EnvKeyFor(base) == envKey {
		return true
	}
	for _, t := range tokens(base) {
		if t == envKey && t != "env" {
			return true
		}
	}
	return false
}

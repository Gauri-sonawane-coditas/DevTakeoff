// Package resolve computes an environment's effective variable values from
// ordered layers: shell < linked files (in order) < local values. It also
// provides a cached, read-only reader for linked dotenv files.
package resolve

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// Entry is one definition inside a layer.
type Entry struct {
	Value string
	Line  int
}

// Layer is a source of values. Layers are given lowest precedence first.
type Layer struct {
	Source string // domain.SourceShell | SourceFile | SourceLocal
	File   string // for file layers
	Values map[string]Entry
}

// Value is a resolved variable (plaintext; never persist or log it).
type Value struct {
	Name     string
	Value    string
	Source   string
	File     string
	Line     int
	Shadowed []domain.Shadow // lower layers that also define it, lowest first
	HasLocal bool
}

// Resolve merges layers; the highest layer defining a name wins.
func Resolve(layers []Layer) map[string]Value {
	out := map[string]Value{}
	for _, l := range layers {
		for name, e := range l.Values {
			prev, seen := out[name]
			v := Value{Name: name, Value: e.Value, Source: l.Source, File: l.File, Line: e.Line}
			if seen {
				v.Shadowed = append(append([]domain.Shadow{}, prev.Shadowed...), domain.Shadow{Source: prev.Source, File: prev.File})
				v.HasLocal = prev.HasLocal
			}
			if l.Source == domain.SourceLocal {
				v.HasLocal = true
			}
			out[name] = v
		}
	}
	return out
}

// Hash returns a stable hash of KEY=VALUE pairs (used to detect that the
// values a process was started with have changed).
func Hash(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{0})
		h.Write([]byte(env[k]))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

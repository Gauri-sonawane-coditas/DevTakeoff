// Package envdiscovery merges raw analyzer findings into the variable
// inventory shown to developers (sources, usages, status vs an environment).
package envdiscovery

import (
	"path"
	"sort"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/analyzer/configfiles"
	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// ProfileValue is a value of a variable in an environment.
type ProfileValue struct {
	Value  string
	Secret bool
}

// Input for Build.
type Input struct {
	Refs    []domain.VarRef
	Meta    map[string]domain.VariableMeta // user-confirmed flags by name
	Profile map[string]ProfileValue        // active environment values (nil = no environment)
}

// IsSecret decides whether a variable is secret. A secret-looking name is
// always secret; user flags (meta, profile) can only upgrade, never downgrade.
func IsSecret(name string, meta *domain.VariableMeta, profileSecret bool) bool {
	if domain.IsSecretName(name) || profileSecret {
		return true
	}
	return meta != nil && meta.Secret != nil && *meta.Secret
}

// Build returns the inventory sorted by name.
func Build(in Input) []domain.DiscoveredVariable {
	byName := map[string][]domain.VarRef{}
	for _, r := range in.Refs {
		byName[r.Name] = append(byName[r.Name], r)
	}
	for name := range in.Profile {
		if _, ok := byName[name]; !ok {
			byName[name] = nil
		}
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)

	out := make([]domain.DiscoveredVariable, 0, len(names))
	for _, name := range names {
		refs := byName[name]
		var meta *domain.VariableMeta
		if m, ok := in.Meta[name]; ok {
			meta = &m
		}
		pv, inProfile := in.Profile[name]
		v := domain.DiscoveredVariable{
			Name:     name,
			Usages:   []domain.Usage{},
			Sources:  []string{},
			Methods:  []string{},
			Required: domain.RequiredUnknown,
			Secret:   IsSecret(name, meta, inProfile && pv.Secret),
		}
		if meta != nil {
			v.ID = meta.ID
			if meta.Required != "" {
				v.Required = meta.Required
			}
		}
		sources, methods := map[string]bool{}, map[string]bool{}
		referenced := false
		bestRank := 99
		for _, r := range refs {
			u := domain.Usage{File: r.File, Line: r.Line, Column: r.Column, Method: r.Method, Snippet: r.Snippet, Service: r.Service}
			if r.Kind == domain.RefDefinition && v.Secret {
				u.Snippet = name + "=" + domain.MaskedValue
			}
			v.Usages = append(v.Usages, u)
			sources[r.File] = true
			methods[r.Method] = true
			if r.Kind == domain.RefReference {
				referenced = true
				if r.HasDefault {
					v.HasDefault = true
				}
				continue
			}
			shared := configfiles.EnvKeyFor(r.File) == ""
			if r.HasValue && shared {
				v.HasDefault = true
			}
			if r.Value != nil && *r.Value != "" && !v.Secret {
				if rk := valueRank(r.File); rk < bestRank {
					bestRank = rk
					val := domain.MaskURLPasswords(*r.Value)
					v.ExampleValue = &val
				}
			}
		}
		if len(refs) == 0 {
			methods[domain.MethodManual] = true
		}
		v.Sources = sortedKeys(sources)
		v.Methods = sortedKeys(methods)
		switch {
		case !referenced:
			v.Status = domain.StatusUnused
		case inProfile && strings.TrimSpace(pv.Value) != "":
			v.Status = domain.StatusOK
		default:
			v.Status = domain.StatusMissing
		}
		out = append(out, v)
	}
	return out
}

// valueRank orders definition files for picking an example value: shared
// .env first, then examples, then the dev file, then other environments.
func valueRank(file string) int {
	env := configfiles.EnvKeyFor(file)
	b := strings.ToLower(path.Base(file))
	example := strings.Contains(b, "example") || strings.Contains(b, "sample") || strings.Contains(b, "template")
	switch {
	case env == "" && !example:
		return 0
	case env == "":
		return 1
	case env == configfiles.EnvDev:
		return 2
	}
	return 3
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// RelevantTo reports whether variable v matters for the given services:
// it is used by one of them, or not attributed to any service (shared code
// or config files).
func RelevantTo(v domain.DiscoveredVariable, services map[string]bool) bool {
	if len(v.Usages) == 0 {
		return true
	}
	for _, u := range v.Usages {
		if u.Service == "" || services[u.Service] {
			return true
		}
	}
	return false
}

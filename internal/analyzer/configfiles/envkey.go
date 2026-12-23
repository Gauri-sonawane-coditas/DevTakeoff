package configfiles

import (
	"path"
	"strings"
)

// Built-in environment keys.
const (
	EnvDev = "dev"
	EnvUAT = "uat"
	EnvQA  = "qa"
)

// envAliases maps file-name tokens to environment keys.
var envAliases = map[string]string{
	"dev": EnvDev, "development": EnvDev, "local": EnvDev,
	"uat": EnvUAT, "staging": EnvUAT, "stage": EnvUAT, "preprod": EnvUAT,
	"qa": EnvQA, "test": EnvQA, "testing": EnvQA,
}

// EnvKeyFor returns the environment a config file belongs to based on its
// name, or "" for shared files. Recognised shapes include .env.<env>,
// <env>.env, config/<env>.yaml, config.<env>.yaml, application-<env>.yml and
// settings.<env>.json|toml. Matching is case-insensitive. Example/sample/
// template files are treated as shared.
func EnvKeyFor(p string) string {
	if Format(p) == "" {
		return ""
	}
	base := strings.ToLower(path.Base(p))
	tokens := strings.FieldsFunc(base, func(r rune) bool { return r == '.' || r == '-' || r == '_' })
	for _, t := range tokens {
		switch t {
		case "example", "sample", "template", "dist":
			return ""
		}
	}
	for _, t := range tokens {
		if k, ok := envAliases[t]; ok {
			return k
		}
	}
	return ""
}

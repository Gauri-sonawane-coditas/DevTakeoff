package domain

import (
	"regexp"
	"strings"
)

// Environment colors.
const (
	ColorBlue   = "blue"
	ColorAmber  = "amber"
	ColorViolet = "violet"
	ColorGray   = "gray"
)

// BuiltinEnv describes one of the environments created on import.
type BuiltinEnv struct {
	EnvKey string
	Name   string
	Color  string
}

// BuiltinEnvs are created for every imported project; the first is active.
var BuiltinEnvs = []BuiltinEnv{
	{EnvKey: "dev", Name: "Dev", Color: ColorBlue},
	{EnvKey: "uat", Name: "UAT", Color: ColorAmber},
	{EnvKey: "qa", Name: "QA", Color: ColorViolet},
}

var envKeyRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,15}$`)

// ValidEnvKey reports whether k is a valid environment key slug.
func ValidEnvKey(k string) bool { return envKeyRe.MatchString(k) }

// ValidColor reports whether c is a supported environment color.
func ValidColor(c string) bool {
	switch c {
	case ColorBlue, ColorAmber, ColorViolet, ColorGray:
		return true
	}
	return false
}

// ServiceOverride is an environment-specific override of a service's config.
// Nil fields inherit the base service value.
type ServiceOverride struct {
	ProfileID int64             `json:"profileId"`
	ServiceID int64             `json:"serviceId"`
	Enabled   bool              `json:"enabled"`
	WorkDir   *string           `json:"workDir"`
	Command   *string           `json:"command"`
	Args      []string          `json:"args"` // nil = inherit
	Port      *int              `json:"port"`
	HealthURL *string           `json:"healthUrl"`
	Env       map[string]string `json:"env"` // merged key-by-key over base env
	// EnvMasked lists env keys whose values were masked in this response.
	EnvMasked []string `json:"envMasked,omitempty"`
}

// DependencyOverride is an environment-specific override of a dependency.
type DependencyOverride struct {
	ProfileID    int64   `json:"profileId"`
	DependencyID int64   `json:"dependencyId"`
	Enabled      bool    `json:"enabled"`
	Host         *string `json:"host"`
	Port         *int    `json:"port"`
	StartCommand *string `json:"startCommand"`
}

// EffectiveService is a service with environment overrides applied.
type EffectiveService struct {
	Service
	Overridden []string `json:"overridden"`
	Enabled    bool     `json:"enabled"`
}

// EffectiveDependency is a dependency with environment overrides applied.
type EffectiveDependency struct {
	Dependency
	Overridden []string `json:"overridden"`
	Enabled    bool     `json:"enabled"`
}

// EffectiveConfig is the resolved configuration for one environment.
type EffectiveConfig struct {
	ProfileID    int64                 `json:"profileId"`
	EnvKey       string                `json:"envKey"`
	Services     []EffectiveService    `json:"services"`
	Dependencies []EffectiveDependency `json:"dependencies"`
}

// MatrixEnv is a column of the variable matrix.
type MatrixEnv struct {
	ProfileID int64  `json:"profileId"`
	EnvKey    string `json:"envKey"`
	Name      string `json:"name"`
}

// Matrix cell statuses.
const (
	CellSet     = "set"
	CellEmpty   = "empty"
	CellMissing = "missing"
)

// MatrixRow is one variable across environments. Values are ALWAYS nil for secrets.
type MatrixRow struct {
	Name     string             `json:"name"`
	Secret   bool               `json:"secret"`
	Required string             `json:"required"`
	Status   map[string]string  `json:"status"`
	Values   map[string]*string `json:"values"`
	Sources  map[string]string  `json:"sources"`
}

// VariableMatrix compares variables across environments.
type VariableMatrix struct {
	Environments []MatrixEnv `json:"environments"`
	Rows         []MatrixRow `json:"rows"`
}

// ProfileSuggestion is an env-specific file that can be imported.
type ProfileSuggestion struct {
	EnvKey        string `json:"envKey"`
	File          string `json:"file"`
	Format        string `json:"format"`
	VariableCount int    `json:"variableCount"`
	ProfileID     *int64 `json:"profileId"`
}

// Value sources, lowest to highest precedence.
const (
	SourceNone  = "none"
	SourceShell = "shell"
	SourceFile  = "file"
	SourceLocal = "local"
)

// Shadow is a lower layer that also defines a variable.
type Shadow struct {
	Source string `json:"source"`
	File   string `json:"file,omitempty"`
}

// ResolvedVariable is a variable's effective value in an environment.
type ResolvedVariable struct {
	Name             string   `json:"name"`
	Value            *string  `json:"value"`
	Masked           *string  `json:"masked"`
	Secret           bool     `json:"secret"`
	Source           string   `json:"source"`
	File             string   `json:"file,omitempty"`
	Line             int      `json:"line,omitempty"`
	Shadowed         []Shadow `json:"shadowed"`
	HasLocalOverride bool     `json:"hasLocalOverride"`
}

// LinkCandidate is a dotenv file that can be linked to an environment.
type LinkCandidate struct {
	File          string  `json:"file"`
	EnvKey        *string `json:"envKey"`
	Linked        bool    `json:"linked"`
	Exists        bool    `json:"exists"`
	VariableCount int     `json:"variableCount"`
}

var execAffecting = map[string]bool{
	"NODE_OPTIONS": true, "NODE_PATH": true, "GOFLAGS": true, "GOTOOLCHAIN": true, "GOPROXY": true,
	"GONOSUMDB": true, "GONOSUMCHECK": true, "GOINSECURE": true, "GOENV": true, "PATH": true,
	"PYTHONPATH": true, "PYTHONSTARTUP": true, "PYTHONHOME": true, "BASH_ENV": true, "ENV": true,
	"PERL5OPT": true, "PERL5LIB": true, "RUBYOPT": true, "RUBYLIB": true, "JAVA_TOOL_OPTIONS": true,
	"_JAVA_OPTIONS": true, "JDK_JAVA_OPTIONS": true, "MAVEN_OPTS": true, "SHELL": true, "IFS": true,
	"CC": true, "CXX": true, "GOROOT": true, "GOPATH": true, "GOBIN": true, "JAVA_HOME": true,
	"GRADLE_OPTS": true, "HOME": true, "XDG_CONFIG_HOME": true, "GCONV_PATH": true, "DOCKER_HOST": true,
	"DOCKER_CONFIG": true, "VIRTUAL_ENV": true, "TMPDIR": true,
}

// execAffectingPrefixes are matched case-insensitively against the upper-cased name.
var execAffectingPrefixes = []string{
	"LD_", "DYLD_", "CGO_", "NPM_CONFIG_", "YARN_", "PNPM_", "GIT_", "COMPOSE_", "PIP_", "UV_", "CARGO_", "RUSTC",
}

// IsExecAffecting reports whether a variable can change what code a command
// executes (loader preloads, toolchains, interpreter options, PATH, HOME...).
// Such variables coming from project files or local values are part of the
// command approval and are flagged before launch.
func IsExecAffecting(name string) bool {
	if execAffecting[name] {
		return true
	}
	up := strings.ToUpper(name)
	for _, p := range execAffectingPrefixes {
		if strings.HasPrefix(up, p) && len(up) > len(p) || p == "RUSTC" && up == "RUSTC" {
			return true
		}
	}
	return false
}

// LaunchEnvEntry describes one variable injected into a process. Value is
// nil for secrets.
type LaunchEnvEntry struct {
	Name     string  `json:"name"`
	Source   string  `json:"source"` // shell | file | local | service | override
	File     string  `json:"file,omitempty"`
	Value    *string `json:"value"`
	ExecRisk bool    `json:"execRisk"`
}

// Package domain contains the plain data types shared by every layer of
// DevTakeoff. It has no dependencies on other internal packages.
package domain

import (
	"regexp"
	"strings"
	"time"
)

// Mode values.
const (
	ModeLocal  = "local"
	ModeHosted = "hosted"
	// ModeTeam is a shared, login-protected deployment: one private workspace per person.
	ModeTeam = "team"
)

// StackItem kinds.
const (
	StackLanguage      = "language"
	StackFramework     = "framework"
	StackConfigLibrary = "config-library"
	StackTool          = "tool"
	StackInfra         = "infra"
)

// Variable discovery methods.
const (
	MethodGetenv        = "os.Getenv"
	MethodLookupEnv     = "os.LookupEnv"
	MethodEnviron       = "os.Environ"
	MethodSyscallGetenv = "syscall.Getenv"
	MethodDotenv        = "dotenv"
	MethodYAML          = "yaml"
	MethodJSON          = "json"
	MethodTOML          = "toml"
	MethodManual        = "manual"
)

// Required values for a discovered variable.
const (
	RequiredUnknown  = "unknown"
	RequiredRequired = "required"
	RequiredOptional = "optional"
)

// Variable status values.
const (
	StatusOK      = "ok"
	StatusMissing = "missing"
	StatusUnused  = "unused"
)

// Runtime status values for services.
const (
	RunStopped  = "stopped"
	RunStarting = "starting"
	RunRunning  = "running"
	RunStopping = "stopping"
	RunFailed   = "failed"
)

// Dependency kinds and statuses.
const (
	DepPostgres = "postgres"
	DepRedis    = "redis"
	DepKafka    = "kafka"
	DepMySQL    = "mysql"
	DepMongoDB  = "mongodb"
	DepCustom   = "custom"

	DepUnknown     = "unknown"
	DepReachable   = "reachable"
	DepUnreachable = "unreachable"
)

// Start order values.
const (
	StartOrderDependency = "dependency"
	StartOrderParallel   = "parallel"
)

// Issue severities.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// Issue codes.
const (
	CodeMissingRequired     = "MISSING_REQUIRED"
	CodeEmptyValue          = "EMPTY_VALUE"
	CodeDuplicateDefinition = "DUPLICATE_DEFINITION"
	CodeInvalidURL          = "INVALID_URL"
	CodeInvalidDBURL        = "INVALID_DB_URL"
	CodeInvalidPort         = "INVALID_PORT"
	CodePortConflict        = "PORT_CONFLICT"
	CodePortInUse           = "PORT_IN_USE"
	CodeInvalidBool         = "INVALID_BOOL"
	CodeInvalidNumber       = "INVALID_NUMBER"
	CodeUnusedVariable      = "UNUSED_VARIABLE"
	CodeMissingUnknown      = "MISSING_UNKNOWN"
	CodeDepUnreachable      = "DEP_UNREACHABLE"
	CodeDepCycle            = "DEP_CYCLE"
	CodeUnknownDependency   = "UNKNOWN_DEPENDENCY"
	CodeDynamicEnv          = "DYNAMIC_ENV"
	CodeDisabledInEnv       = "DISABLED_IN_ENV"
	CodeLinkedFileMissing   = "LINKED_FILE_MISSING"
	CodeExecEnvFromFile     = "EXEC_ENV_FROM_FILE"
	CodeSecretInFile        = "SECRET_IN_FILE"
)

// MaskedValue is what the API shows instead of a secret value.
const MaskedValue = "••••••"

var secretNameRe = regexp.MustCompile(`(?i)(secret|password|passwd|pwd|token|api[_-]?key|private|credential|auth)`)

// URLPasswordMask replaces the password of URLs shown in the UI.
const URLPasswordMask = "••••"

var urlPasswordRe = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://[^:/@\s]*:)[^@\s/]+@`)

// StripURLPasswords removes the password of URLs (scheme://user:password@host
// becomes scheme://user:@host), for text that is stored without secrets.
func StripURLPasswords(s string) string {
	if !strings.Contains(s, "://") || !strings.Contains(s, "@") {
		return s
	}
	return urlPasswordRe.ReplaceAllString(s, "${1}@")
}

// MaskURLPasswords replaces the password part of every URL in s
// (scheme://user:password@host) with URLPasswordMask, e.g.
// postgres://shop:••••@host/db. Reveal endpoints return the full value.
func MaskURLPasswords(s string) string {
	if !strings.Contains(s, "://") || !strings.Contains(s, "@") {
		return s
	}
	return urlPasswordRe.ReplaceAllString(s, "${1}"+URLPasswordMask+"@")
}

// IsSecretName reports whether a variable name looks like it holds a secret.
func IsSecretName(name string) bool { return secretNameRe.MatchString(name) }

// Project is an imported local project.
type Project struct {
	ID              int64       `json:"id"`
	Name            string      `json:"name"`
	Path            string      `json:"path"`
	CreatedAt       time.Time   `json:"createdAt"`
	AnalyzedAt      *time.Time  `json:"analyzedAt"`
	Stale           bool        `json:"stale"`
	Stack           []StackItem `json:"stack"`
	ActiveProfileID *int64      `json:"activeProfileId"`
	// Repo is set for projects cloned from git (team mode).
	Repo *RepoInfo `json:"repo"`
	// Upload is set for projects scanned from the person's own computer (team mode).
	Upload *UploadInfo `json:"upload"`
}

// UploadInfo records that a project is a snapshot of a folder on the person's
// own computer. Folder is only the folder's name, never a path.
type UploadInfo struct {
	Folder    string    `json:"folder"`
	ScannedAt time.Time `json:"scannedAt"`
}

// RepoInfo records where a cloned project came from. It never holds credentials.
type RepoInfo struct {
	URL      string    `json:"url"`
	Ref      string    `json:"ref"`
	SyncedAt time.Time `json:"syncedAt"`
}

// UserInfo is the signed-in person (team mode).
type UserInfo struct {
	Email   string `json:"email"`
	Name    string `json:"name"`
	Picture string `json:"picture"`
}

// ProjectSummary aggregates counts for the overview page.
type ProjectSummary struct {
	Services  int `json:"services"`
	Running   int `json:"running"`
	Variables int `json:"variables"`
	Missing   int `json:"missing"`
	Errors    int `json:"errors"`
	Warnings  int `json:"warnings"`
}

// ProjectDetail is a Project with config files and summary counts.
type ProjectDetail struct {
	Project
	ConfigFiles []ConfigFile   `json:"configFiles"`
	Summary     ProjectSummary `json:"summary"`
}

// StackItem is one detected technology.
type StackItem struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Version  string `json:"version,omitempty"`
	Evidence string `json:"evidence"`
}

// ConfigFile is a detected configuration file.
type ConfigFile struct {
	Path          string  `json:"path"`
	Format        string  `json:"format"`
	VariableCount int     `json:"variableCount"`
	EnvKey        *string `json:"envKey"`
}

// Usage is a place where a variable is referenced or defined.
type Usage struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Method  string `json:"method"`
	Snippet string `json:"snippet"`
	Service string `json:"service,omitempty"`
}

// DiscoveredVariable is an entry of the variable inventory.
type DiscoveredVariable struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Usages       []Usage  `json:"usages"`
	Sources      []string `json:"sources"`
	Methods      []string `json:"methods"`
	HasDefault   bool     `json:"hasDefault"`
	ExampleValue *string  `json:"exampleValue"`
	Secret       bool     `json:"secret"`
	Required     string   `json:"required"`
	Status       string   `json:"status"`
}

// VariableMeta holds the user-confirmed flags for a variable name.
type VariableMeta struct {
	ID        int64
	ProjectID int64
	Name      string
	Required  string
	Secret    *bool // nil = inferred from name
}

// Profile is a named environment (dev/uat/qa/custom) holding variable values.
type Profile struct {
	ID            int64     `json:"id"`
	ProjectID     int64     `json:"projectId"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	CreatedAt     time.Time `json:"createdAt"`
	VariableCount int       `json:"variableCount"` // = LocalCount (kept for compatibility)
	// LocalCount is the number of local values (stored, sealed) in this environment.
	LocalCount int `json:"localCount"`
	// LinkedCount is the number of linked env files.
	LinkedCount int      `json:"linkedCount"`
	EnvKey      string   `json:"envKey"`
	Builtin     bool     `json:"builtin"`
	Color       string   `json:"color"`
	LinkedFiles []string `json:"linkedFiles"`
	// LinksCustomized is set once the user edits LinkedFiles; auto-linking then stops.
	LinksCustomized bool `json:"-"`
}

// ProfileVariable is a value in a profile as returned by the API.
type ProfileVariable struct {
	ID        int64     `json:"id"`
	ProfileID int64     `json:"profileId"`
	Name      string    `json:"name"`
	Value     *string   `json:"value"`
	Masked    *string   `json:"masked"`
	Secret    bool      `json:"secret"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// StoredProfileVariable is a profile value as persisted (value is sealed).
type StoredProfileVariable struct {
	ID          int64
	ProfileID   int64
	Name        string
	SealedValue string
	Secret      bool
	UpdatedAt   time.Time
}

// ProfileDiffEntry is one row of a profile comparison.
type ProfileDiffEntry struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Secret bool   `json:"secret"`
}

// ConfigDiffEntry is a difference in effective config between environments.
type ConfigDiffEntry struct {
	Item  string  `json:"item"`
	Field string  `json:"field"`
	Left  *string `json:"left"`
	Right *string `json:"right"`
}

// ProfileDiff compares two profiles without exposing secret values.
type ProfileDiff struct {
	Left    string             `json:"left"`
	Right   string             `json:"right"`
	Entries []ProfileDiffEntry `json:"entries"`
	Config  []ConfigDiffEntry  `json:"config"`
}

// Issue is a validation finding.
type Issue struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Variable string `json:"variable,omitempty"`
	Service  string `json:"service,omitempty"`
	File     string `json:"file,omitempty"` // project-relative path; never a value
	Message  string `json:"message"`
	Hint     string `json:"hint"`
}

// ValidationReport is the result of validating a profile.
type ValidationReport struct {
	ProfileID int64   `json:"profileId"`
	Errors    int     `json:"errors"`
	Warnings  int     `json:"warnings"`
	Issues    []Issue `json:"issues"`
	CanLaunch bool    `json:"canLaunch"`
	// ExecRisk lists execution-affecting variables (names only) read from project files.
	ExecRisk []string `json:"execRisk"`
}

// Service is a runnable unit of a project.
type Service struct {
	ID              int64             `json:"id"`
	ProjectID       int64             `json:"projectId"`
	Name            string            `json:"name"`
	WorkDir         string            `json:"workDir"`
	Command         string            `json:"command"`
	Args            []string          `json:"args"`
	Port            *int              `json:"port"`
	PortEnv         *string           `json:"portEnv"` // env var that sets the port (e.g. ORDERS_PORT)
	HealthURL       *string           `json:"healthUrl"`
	DependsOn       []string          `json:"dependsOn"`
	AutoDetected    bool              `json:"autoDetected"`
	EntryPoint      *string           `json:"entryPoint"`
	CommandApproved bool              `json:"commandApproved"`
	CommandHash     string            `json:"commandHash"` // send back as expectedHash when approving
	Env             map[string]string `json:"env"`
	// EnvMasked lists env keys whose values are secret-looking and were
	// replaced by MaskedValue in this response; send MaskedValue back to keep them.
	EnvMasked []string       `json:"envMasked,omitempty"`
	Runtime   ServiceRuntime `json:"runtime"`
}

// ServiceRuntime is the live state of a managed process.
type ServiceRuntime struct {
	Status    string     `json:"status"`
	PID       *int       `json:"pid"`
	StartedAt *time.Time `json:"startedAt"`
	ExitCode  *int       `json:"exitCode"`
	Error     *string    `json:"error"`
	Restarts  int        `json:"restarts"`
	// EnvHash is a hash of the variables the process was started with.
	EnvHash *string `json:"envHash"`
	// EnvStale is true when the resolved values changed since the start.
	EnvStale bool `json:"envStale"`
	// ProfileID is the environment the process was started in.
	ProfileID int64 `json:"-"`
}

// Dependency is an external dependency such as a database.
type Dependency struct {
	ID              int64      `json:"id"`
	ProjectID       int64      `json:"projectId"`
	Name            string     `json:"name"`
	Kind            string     `json:"kind"`
	Host            string     `json:"host"`
	Port            int        `json:"port"`
	StartCommand    *string    `json:"startCommand"`
	WorkDir         string     `json:"workDir"` // start commands run in the project root
	CommandApproved bool       `json:"commandApproved"`
	CommandHash     string     `json:"commandHash"`
	Status          string     `json:"status"`
	CheckedAt       *time.Time `json:"checkedAt"`
	Error           *string    `json:"error"`
}

// LogLine is a captured line of process output.
type LogLine struct {
	Seq     int64     `json:"seq"`
	Service string    `json:"service"`
	Stream  string    `json:"stream"`
	Time    time.Time `json:"time"`
	Text    string    `json:"text"`
}

// Log streams.
const (
	StreamStdout = "stdout"
	StreamStderr = "stderr"
	StreamSystem = "system"
)

// Settings are per-project runtime settings.
type Settings struct {
	ProjectID          int64  `json:"projectId"`
	ShutdownTimeoutSec int    `json:"shutdownTimeoutSec"`
	StartOrder         string `json:"startOrder"`
	HealthTimeoutSec   int    `json:"healthTimeoutSec"`
	AutoRestart        bool   `json:"autoRestart"`
	WatchFiles         bool   `json:"watchFiles"`
}

// AppInfo describes the running server.
type AppInfo struct {
	Mode             string      `json:"mode"`
	Version          string      `json:"version"`
	ExecutionEnabled bool        `json:"executionEnabled"`
	AllowedRoots     []string    `json:"allowedRoots"`
	Install          InstallInfo `json:"install"`
	// Team mode: projects are cloned from git instead of picked from disk.
	CanClone        bool     `json:"canClone"`
	CanUpload       bool     `json:"canUpload"`
	CloneHosts      []string `json:"cloneHosts"`
	SecretsDisabled bool     `json:"secretsDisabled"`
	MaxProjects     int      `json:"maxProjects"`
}

// InstallInfo tells users how to install DevTakeoff on their own machine.
// Available is false when no release directory is configured.
type InstallInfo struct {
	Available      bool       `json:"available"`
	BaseURL        *string    `json:"baseUrl"`
	UnixCommand    *string    `json:"unixCommand"`
	WindowsCommand *string    `json:"windowsCommand"`
	Downloads      []Download `json:"downloads"`
	RepoURL        *string    `json:"repoUrl"`
	Version        string     `json:"version"`
}

// Download is one release binary.
type Download struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	URL    string `json:"url"`
}

// FSEntry is a directory entry returned by the browse endpoint.
type FSEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsDir     bool   `json:"isDir"`
	IsProject bool   `json:"isProject"`
}

// FSListing is the result of browsing a directory.
type FSListing struct {
	Path    string    `json:"path"`
	Parent  string    `json:"parent"`
	Entries []FSEntry `json:"entries"`
}

// StatusEvent is published whenever a service runtime changes.
type StatusEvent struct {
	ProjectID int64          `json:"-"`
	Service   string         `json:"service"`
	Runtime   ServiceRuntime `json:"runtime"`
}

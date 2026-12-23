// Package validation checks an environment before services are launched.
// Everything here is a pure function of its input. Messages never contain
// variable values.
package validation

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/deps"
	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// Value is a variable value in the environment being validated.
type Value struct {
	Value  string
	Secret bool
}

// Input is everything the rules look at.
type Input struct {
	ProfileID    int64
	Variables    []domain.DiscoveredVariable // inventory (already scoped to relevant services)
	Definitions  []domain.VarRef             // config-file definitions (for duplicate detection)
	Values       map[string]Value            // environment values
	Services     []domain.EffectiveService   // effective services (disabled ones included)
	Dependencies []domain.EffectiveDependency
	Dynamic      []domain.Usage
	// PortInUse reports whether a port is taken on this machine (nil = skip).
	PortInUse func(port int) bool
	// Running lists services DevTakeoff is already running (their ports are expected to be in use).
	Running map[string]bool
	// Launch makes PORT_IN_USE blocking (used right before starting).
	Launch bool
	// MissingLinkedFiles are linked env files that do not exist (or cannot be read).
	MissingLinkedFiles []string
	// SecretsInFiles are secret variables whose value comes from a file that git does not ignore.
	SecretsInFiles []FileSecret
	// ChecksSkipped adds an info issue that port/network checks only run locally.
	ChecksSkipped bool
	// ExecEnvFromFiles are execution-affecting variables (LD_PRELOAD, NODE_OPTIONS...) read from project files.
	ExecEnvFromFiles []FileSecret
}

// FileSecret is a secret variable read from a project file.
type FileSecret struct {
	Name string
	File string
}

// MaxDynamicIssues caps DYNAMIC_ENV info issues.
const MaxDynamicIssues = 10

// Validate runs every rule and returns a report sorted by severity.
func Validate(in Input) domain.ValidationReport {
	var issues []domain.Issue
	issues = append(issues, variableIssues(in)...)
	issues = append(issues, duplicateIssues(in.Definitions)...)
	issues = append(issues, serviceIssues(in)...)
	for _, f := range in.MissingLinkedFiles {
		issues = append(issues, domain.Issue{Severity: domain.SeverityWarning, Code: domain.CodeLinkedFileMissing, File: f,
			Message: fmt.Sprintf("Linked env file %s does not exist or cannot be read", f),
			Hint:    "Create the file, or unlink it from this environment."})
	}
	for _, fs := range in.SecretsInFiles {
		issues = append(issues, domain.Issue{Severity: domain.SeverityWarning, Code: domain.CodeSecretInFile, Variable: fs.Name, File: fs.File,
			Message: fmt.Sprintf("Secret %s is read from %s, which git does not ignore", fs.Name, fs.File),
			Hint:    "Move it to a local value (stored encrypted by DevTakeoff) or add the file to .gitignore."})
	}
	if in.ChecksSkipped {
		issues = append(issues, domain.Issue{Severity: domain.SeverityInfo, Code: "CHECKS_LOCAL_ONLY",
			Message: "Port-in-use and dependency reachability checks only run when DevTakeoff runs on your machine",
			Hint:    "Install DevTakeoff locally to check ports and dependencies."})
	}
	var execRisk []string
	for _, x := range in.ExecEnvFromFiles {
		execRisk = append(execRisk, x.Name)
		issues = append(issues, domain.Issue{Severity: domain.SeverityWarning, Code: domain.CodeExecEnvFromFile, Variable: x.Name, File: x.File,
			Message: fmt.Sprintf("%s is set by %s and changes what code runs when services start", x.Name, x.File),
			Hint:    "Make sure you trust this file. Changing it requires approving the commands again."})
	}
	n := 0
	for _, u := range in.Dynamic {
		if n >= MaxDynamicIssues {
			break
		}
		n++
		what := u.Method + "()"
		if u.Method != domain.MethodEnviron {
			what = u.Method + " with a non-constant name"
		}
		issues = append(issues, domain.Issue{
			Severity: domain.SeverityInfo, Code: domain.CodeDynamicEnv, Service: u.Service,
			Message: fmt.Sprintf("%s at %s:%d reads environment variables whose names cannot be determined statically", what, u.File, u.Line),
			Hint:    "Review this code and add any variables it needs to the environment manually.",
		})
	}
	r := Report(in.ProfileID, issues)
	if execRisk != nil {
		r.ExecRisk = execRisk
	}
	return r
}

// Report sorts issues and computes counters.
func Report(profileID int64, issues []domain.Issue) domain.ValidationReport {
	rank := map[string]int{domain.SeverityError: 0, domain.SeverityWarning: 1, domain.SeverityInfo: 2}
	sort.SliceStable(issues, func(i, j int) bool {
		if rank[issues[i].Severity] != rank[issues[j].Severity] {
			return rank[issues[i].Severity] < rank[issues[j].Severity]
		}
		if issues[i].Code != issues[j].Code {
			return issues[i].Code < issues[j].Code
		}
		return issues[i].Variable+issues[i].Service < issues[j].Variable+issues[j].Service
	})
	r := domain.ValidationReport{ProfileID: profileID, Issues: issues, ExecRisk: []string{}}
	if r.Issues == nil {
		r.Issues = []domain.Issue{}
	}
	for _, is := range issues {
		switch is.Severity {
		case domain.SeverityError:
			r.Errors++
		case domain.SeverityWarning:
			r.Warnings++
		}
	}
	r.CanLaunch = r.Errors == 0
	return r
}

func variableIssues(in Input) []domain.Issue {
	var out []domain.Issue
	known := map[string]bool{}
	for _, v := range in.Variables {
		known[v.Name] = true
		val, present := in.Values[v.Name]
		empty := present && strings.TrimSpace(val.Value) == ""
		referenced := v.Status != domain.StatusUnused
		switch v.Required {
		case domain.RequiredRequired:
			if !present {
				out = append(out, issue(domain.SeverityError, domain.CodeMissingRequired, v.Name,
					fmt.Sprintf("%s is required but has no value in this environment", v.Name),
					"Add a value in the Environment tab or import it from an env file."))
			} else if empty {
				out = append(out, issue(domain.SeverityError, domain.CodeEmptyValue, v.Name,
					fmt.Sprintf("%s is required but its value is empty", v.Name),
					"Set a non-empty value, or mark the variable optional if empty is fine."))
			}
		case domain.RequiredOptional:
			if empty {
				out = append(out, issue(domain.SeverityInfo, domain.CodeEmptyValue, v.Name,
					fmt.Sprintf("%s is set to an empty value", v.Name), "Remove it to use the application default."))
			}
		default:
			if referenced && !present && !v.HasDefault {
				out = append(out, issue(domain.SeverityWarning, domain.CodeMissingUnknown, v.Name,
					fmt.Sprintf("%s is read by the code but has no value in this environment", v.Name),
					"Set a value, or confirm it as optional if the application copes without it."))
			} else if referenced && empty {
				out = append(out, issue(domain.SeverityWarning, domain.CodeEmptyValue, v.Name,
					fmt.Sprintf("%s is set to an empty value", v.Name),
					"Fill in the value or confirm the variable as optional."))
			}
		}
		if present && !empty {
			if is := CheckValue(v.Name, val.Value); is != nil {
				out = append(out, *is)
			}
		}
		if !referenced && present {
			out = append(out, issue(domain.SeverityInfo, domain.CodeUnusedVariable, v.Name,
				fmt.Sprintf("%s is set in this environment but not referenced by the code", v.Name),
				"It may be used by tooling (docker compose, scripts); otherwise remove it."))
		}
	}
	names := make([]string, 0, len(in.Values))
	for n := range in.Values {
		if !known[n] {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		if val := in.Values[n]; strings.TrimSpace(val.Value) != "" {
			if is := CheckValue(n, val.Value); is != nil {
				out = append(out, *is)
			}
		}
	}
	return out
}

func issue(sev, code, variable, msg, hint string) domain.Issue {
	return domain.Issue{Severity: sev, Code: code, Variable: variable, Message: msg, Hint: hint}
}

var dbSchemes = map[string]bool{
	"postgres": true, "postgresql": true, "mysql": true, "mariadb": true, "mongodb": true, "mongodb+srv": true,
	"redis": true, "rediss": true, "sqlserver": true, "mssql": true, "clickhouse": true, "cockroachdb": true,
	"sqlite": true, "sqlite3": true, "file": true, "amqp": true, "amqps": true,
}

// CheckValue validates the format of a value based on its variable name.
// It returns nil when the value looks fine or no rule applies.
func CheckValue(name, value string) *domain.Issue {
	if strings.Contains(value, "${") {
		return nil // interpolated at runtime
	}
	up := strings.ToUpper(name)
	v := strings.TrimSpace(value)
	switch {
	case isDBName(up):
		if !validDBURL(up, v) {
			is := issue(domain.SeverityError, domain.CodeInvalidDBURL, name,
				fmt.Sprintf("%s is not a valid database connection URL", name),
				"Use a URL such as postgres://user@localhost:5432/db (scheme and host are required).")
			return &is
		}
	case strings.HasSuffix(up, "_URL") || strings.HasSuffix(up, "_URI") || up == "URL" || strings.HasSuffix(up, "_ENDPOINT"):
		u, err := url.Parse(v)
		if err != nil || u.Scheme == "" || u.Host == "" {
			is := issue(domain.SeverityError, domain.CodeInvalidURL, name,
				fmt.Sprintf("%s is not a valid absolute URL", name),
				"Include the scheme and host, e.g. http://localhost:8080.")
			return &is
		}
	case up == "PORT" || strings.HasSuffix(up, "_PORT"):
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 65535 {
			is := issue(domain.SeverityError, domain.CodeInvalidPort, name,
				fmt.Sprintf("%s must be a port number between 1 and 65535", name),
				"Use a free port such as 8080.")
			return &is
		}
	case isBoolName(up):
		if _, err := strconv.ParseBool(v); err != nil {
			is := issue(domain.SeverityWarning, domain.CodeInvalidBool, name,
				fmt.Sprintf("%s should be a boolean", name),
				"Use true or false (also accepted: 1, 0, t, f).")
			return &is
		}
	case isNumberName(up):
		if _, err := strconv.ParseFloat(v, 64); err != nil {
			if _, derr := time.ParseDuration(v); derr != nil {
				is := issue(domain.SeverityWarning, domain.CodeInvalidNumber, name,
					fmt.Sprintf("%s should be a number or a duration", name),
					"Use a number (e.g. 30) or a Go duration (e.g. 30s, 5m).")
				return &is
			}
		}
	}
	return nil
}

func isDBName(up string) bool {
	if up == "DATABASE_URL" || up == "DB_URL" || strings.HasSuffix(up, "_DSN") || up == "DSN" || strings.HasSuffix(up, "DATABASE_URL") {
		return true
	}
	if strings.HasSuffix(up, "_URL") || strings.HasSuffix(up, "_URI") {
		for _, k := range []string{"DB_", "DATABASE", "POSTGRES", "MYSQL", "MONGO", "REDIS"} {
			if strings.Contains(up, k) {
				return true
			}
		}
	}
	return false
}

func validDBURL(up, v string) bool {
	if strings.HasSuffix(up, "DSN") && (strings.Contains(v, "host=") || strings.Contains(v, "@tcp(") || strings.Contains(v, "@unix(")) {
		return true
	}
	u, err := url.Parse(v)
	if err != nil || !dbSchemes[strings.ToLower(u.Scheme)] {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "sqlite", "sqlite3", "file":
		return u.Path != "" || u.Opaque != ""
	}
	return u.Host != ""
}

func isBoolName(up string) bool {
	return up == "DEBUG" || up == "VERBOSE" || strings.HasPrefix(up, "ENABLE_") || strings.HasPrefix(up, "DISABLE_") ||
		strings.HasSuffix(up, "_ENABLED") || strings.HasSuffix(up, "_DISABLED") || strings.HasSuffix(up, "_DEBUG") ||
		strings.HasPrefix(up, "FEATURE_") && strings.HasSuffix(up, "_ON")
}

func isNumberName(up string) bool {
	for _, s := range []string{"_TIMEOUT", "_SECONDS", "_COUNT", "_SIZE", "_MS", "_RETRIES", "_INTERVAL", "_TTL", "_WORKERS"} {
		if strings.HasSuffix(up, s) {
			return true
		}
	}
	return up == "TIMEOUT"
}

func duplicateIssues(defs []domain.VarRef) []domain.Issue {
	type k struct{ file, name string }
	lines := map[k][]int{}
	var order []k
	for _, d := range defs {
		if d.Kind != domain.RefDefinition {
			continue
		}
		key := k{d.File, d.Name}
		if _, ok := lines[key]; !ok {
			order = append(order, key)
		}
		lines[key] = append(lines[key], d.Line)
	}
	var out []domain.Issue
	for _, key := range order {
		ls := lines[key]
		if len(ls) < 2 {
			continue
		}
		strs := make([]string, len(ls))
		for i, l := range ls {
			strs[i] = strconv.Itoa(l)
		}
		out = append(out, issue(domain.SeverityWarning, domain.CodeDuplicateDefinition, key.name,
			fmt.Sprintf("%s is defined %d times in %s (lines %s); the last one usually wins", key.name, len(ls), key.file, strings.Join(strs, ", ")),
			"Remove the duplicate lines so the intended value is unambiguous."))
	}
	return out
}

func serviceIssues(in Input) []domain.Issue {
	var out []domain.Issue
	var claims []deps.PortClaim
	names := map[string]bool{}
	enabledNames := []string{}
	edges := map[string][]string{}
	for _, s := range in.Services {
		names[s.Name] = true
		if !s.Enabled {
			out = append(out, domain.Issue{Severity: domain.SeverityInfo, Code: domain.CodeDisabledInEnv, Service: s.Name,
				Message: fmt.Sprintf("Service %s is disabled in this environment and will be skipped", s.Name),
				Hint:    "Enable it in the environment's service override if it should run here."})
			continue
		}
		enabledNames = append(enabledNames, s.Name)
		edges[s.Name] = s.DependsOn
		if s.Port != nil {
			claims = append(claims, deps.PortClaim{Owner: "service " + s.Name, Port: *s.Port})
			if in.PortInUse != nil && !in.Running[s.Name] && in.PortInUse(*s.Port) {
				sev := domain.SeverityWarning
				if in.Launch {
					sev = domain.SeverityError
				}
				out = append(out, domain.Issue{Severity: sev, Code: domain.CodePortInUse, Service: s.Name,
					Message: fmt.Sprintf("Port %d needed by %s is already in use on this machine", *s.Port, s.Name),
					Hint:    "Stop the process using it (e.g. `lsof -i :" + strconv.Itoa(*s.Port) + "`) or change the service port."})
			}
		}
	}
	for _, d := range in.Dependencies {
		names[d.Name] = true
		if !d.Enabled {
			out = append(out, domain.Issue{Severity: domain.SeverityInfo, Code: domain.CodeDisabledInEnv, Service: d.Name,
				Message: fmt.Sprintf("Dependency %s is disabled in this environment and will be skipped", d.Name),
				Hint:    "Enable it in the environment's dependency override if it is needed here."})
			continue
		}
		claims = append(claims, deps.PortClaim{Owner: "dependency " + d.Name, Port: d.Port})
		if d.Status == domain.DepUnreachable {
			out = append(out, domain.Issue{Severity: domain.SeverityWarning, Code: domain.CodeDepUnreachable, Service: d.Name,
				Message: fmt.Sprintf("Dependency %s (%s:%d) was unreachable at the last check", d.Name, d.Host, d.Port),
				Hint:    "Start it (e.g. with its start command or docker compose) and run the check again."})
		}
	}
	for _, c := range deps.FindPortConflicts(claims) {
		owner := ""
		for _, o := range c.Owners {
			if strings.HasPrefix(o, "service ") && owner == "" {
				owner = strings.TrimPrefix(o, "service ")
			}
		}
		if owner == "" {
			continue // two dependencies sharing a port (e.g. remote hosts) is not our concern
		}
		out = append(out, domain.Issue{Severity: domain.SeverityError, Code: domain.CodePortConflict,
			Service: owner,
			Message: fmt.Sprintf("Port %d is used by more than one component: %s", c.Port, strings.Join(c.Owners, ", ")),
			Hint:    "Give each service a unique port (edit the service or the environment override)."})
	}
	for _, s := range in.Services {
		if !s.Enabled {
			continue
		}
		for _, d := range s.DependsOn {
			if !names[d] {
				out = append(out, domain.Issue{Severity: domain.SeverityWarning, Code: domain.CodeUnknownDependency, Service: s.Name,
					Message: fmt.Sprintf("%s depends on %q, which is not a known service or dependency", s.Name, d),
					Hint:    "Fix the name in dependsOn or add the missing service/dependency."})
			}
		}
	}
	if _, err := deps.TopoSort(enabledNames, edges); err != nil {
		out = append(out, domain.Issue{Severity: domain.SeverityError, Code: domain.CodeDepCycle,
			Message: err.Error(), Hint: "Remove one of the dependsOn links so services can start in order."})
	}
	return out
}

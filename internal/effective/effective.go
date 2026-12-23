// Package effective resolves the configuration a service or dependency
// actually runs with in a given environment: base config + environment
// override + environment variables. Everything here is pure.
package effective

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// Overridable field names reported in Effective*.Overridden.
const (
	FieldEnabled      = "enabled"
	FieldWorkDir      = "workDir"
	FieldCommand      = "command"
	FieldArgs         = "args"
	FieldPort         = "port"
	FieldHealthURL    = "healthUrl"
	FieldEnv          = "env"
	FieldHost         = "host"
	FieldStartCommand = "startCommand"
)

// ResolveService applies ov (may be nil) and environment values to base.
// Port precedence: override port > environment value of the service's
// portEnv variable > base port. A loopback health URL that pointed at the
// base port follows the effective port.
func ResolveService(base domain.Service, ov *domain.ServiceOverride, envVals map[string]string) domain.EffectiveService {
	s := copyService(base)
	es := domain.EffectiveService{Enabled: true, Overridden: []string{}}
	basePort := 0
	if base.Port != nil {
		basePort = *base.Port
	}
	if ov != nil {
		es.Enabled = ov.Enabled
		if !ov.Enabled {
			es.Overridden = append(es.Overridden, FieldEnabled)
		}
		if ov.WorkDir != nil {
			s.WorkDir = *ov.WorkDir
			es.Overridden = append(es.Overridden, FieldWorkDir)
		}
		if ov.Command != nil {
			s.Command = *ov.Command
			es.Overridden = append(es.Overridden, FieldCommand)
		}
		if ov.Args != nil {
			s.Args = append([]string{}, ov.Args...)
			es.Overridden = append(es.Overridden, FieldArgs)
		}
		if ov.Port != nil {
			p := *ov.Port
			s.Port = &p
			es.Overridden = append(es.Overridden, FieldPort)
		}
		if ov.HealthURL != nil {
			h := *ov.HealthURL
			s.HealthURL = &h
			es.Overridden = append(es.Overridden, FieldHealthURL)
		}
		if len(ov.Env) > 0 {
			for k, v := range ov.Env {
				s.Env[k] = v
			}
			es.Overridden = append(es.Overridden, FieldEnv)
		}
	}
	if (ov == nil || ov.Port == nil) && s.PortEnv != nil {
		if v, ok := envVals[*s.PortEnv]; ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 && n < 65536 {
				s.Port = &n
			}
		}
	}
	if (ov == nil || ov.HealthURL == nil) && s.HealthURL != nil && s.Port != nil && *s.Port != basePort && basePort > 0 {
		if u := retargetPort(*s.HealthURL, basePort, *s.Port); u != "" {
			s.HealthURL = &u
		}
	}
	es.Service = s
	return es
}

// retargetPort rewrites a loopback URL using oldPort to newPort.
func retargetPort(raw string, oldPort, newPort int) string {
	u, err := url.Parse(raw)
	if err != nil || u.Port() != strconv.Itoa(oldPort) {
		return ""
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1", "0.0.0.0":
	default:
		return ""
	}
	u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(newPort))
	return u.String()
}

// ResolveDependency applies ov (may be nil) to base.
func ResolveDependency(base domain.Dependency, ov *domain.DependencyOverride) domain.EffectiveDependency {
	d := base
	if base.StartCommand != nil {
		c := *base.StartCommand
		d.StartCommand = &c
	}
	ed := domain.EffectiveDependency{Enabled: true, Overridden: []string{}}
	if ov != nil {
		ed.Enabled = ov.Enabled
		if !ov.Enabled {
			ed.Overridden = append(ed.Overridden, FieldEnabled)
		}
		if ov.Host != nil {
			d.Host = *ov.Host
			ed.Overridden = append(ed.Overridden, FieldHost)
		}
		if ov.Port != nil {
			d.Port = *ov.Port
			ed.Overridden = append(ed.Overridden, FieldPort)
		}
		if ov.StartCommand != nil {
			c := *ov.StartCommand
			d.StartCommand = &c
			ed.Overridden = append(ed.Overridden, FieldStartCommand)
		}
	}
	ed.Dependency = d
	return ed
}

// Resolve builds the effective config of one environment.
func Resolve(p domain.Profile, services []domain.Service, deps []domain.Dependency,
	svcOv map[int64]domain.ServiceOverride, depOv map[int64]domain.DependencyOverride, envVals map[string]string,
) domain.EffectiveConfig {
	ec := domain.EffectiveConfig{ProfileID: p.ID, EnvKey: p.EnvKey, Services: []domain.EffectiveService{}, Dependencies: []domain.EffectiveDependency{}}
	for _, s := range services {
		var ov *domain.ServiceOverride
		if o, ok := svcOv[s.ID]; ok {
			ov = &o
		}
		ec.Services = append(ec.Services, ResolveService(s, ov, envVals))
	}
	for _, d := range deps {
		var ov *domain.DependencyOverride
		if o, ok := depOv[d.ID]; ok {
			ov = &o
		}
		ec.Dependencies = append(ec.Dependencies, ResolveDependency(d, ov))
	}
	return ec
}

// LaunchEnv returns the variables injected into a service process, on top of
// the OS environment (which process.BuildEnv applies underneath). Precedence:
// base service env < override env (both already merged in es.Env) <
// environment (profile) variables. When the port comes from an explicit
// override and the service has a portEnv, that variable is set to the
// overridden port so the process listens where health checks look.
func LaunchEnv(es domain.EffectiveService, envVals map[string]string) map[string]string {
	out := make(map[string]string, len(es.Env)+len(envVals)+1)
	for k, v := range es.Env {
		out[k] = v
	}
	for k, v := range envVals {
		out[k] = v
	}
	if es.PortEnv != nil && es.Port != nil && contains(es.Overridden, FieldPort) {
		out[*es.PortEnv] = strconv.Itoa(*es.Port)
	}
	return out
}

// MergeEnv layers KEY=VALUE os environment entries with maps in increasing
// precedence and returns sorted KEY=VALUE pairs. Used to document and test
// the full precedence chain: OS < base < override < profile.
func MergeEnv(osEnv []string, layers ...map[string]string) []string {
	m := map[string]string{}
	for _, kv := range osEnv {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	for _, l := range layers {
		for k, v := range l {
			m[k] = v
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+m[k])
	}
	return out
}

// CommandHash identifies an effective command for approval purposes:
// sha256(workDir NUL command NUL args joined by NUL NUL sorted KEY=VALUE env),
// hex encoded. env holds what can change the behaviour of the command: the
// service's own env and execution-affecting variables from files/local values.
func CommandHash(workDir, command string, args []string, env map[string]string) string {
	wd := filepath.ToSlash(filepath.Clean(workDir))
	if workDir == "" {
		wd = "."
	}
	h := sha256.New()
	h.Write([]byte(wd))
	h.Write([]byte{0})
	h.Write([]byte(strings.TrimSpace(command)))
	h.Write([]byte{0})
	h.Write([]byte(strings.Join(args, "\x00")))
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h.Write([]byte{0})
		h.Write([]byte(k + "=" + env[k]))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ServiceHash is the approval hash of an effective service; execEnv are the
// execution-affecting variables that come from files or local values.
func ServiceHash(s domain.Service, execEnv map[string]string) string {
	env := make(map[string]string, len(s.Env)+len(execEnv))
	for k, v := range s.Env {
		env["service:"+k] = v
	}
	for k, v := range execEnv {
		env["exec:"+k] = v
	}
	return CommandHash(s.WorkDir, s.Command, s.Args, env)
}

// DependencyHash is the approval hash of a dependency start command, which
// runs in the project root.
func DependencyHash(d domain.Dependency, execEnv map[string]string) string {
	if d.StartCommand == nil {
		return ""
	}
	env := make(map[string]string, len(execEnv))
	for k, v := range execEnv {
		env["exec:"+k] = v
	}
	return CommandHash(".", *d.StartCommand, nil, env)
}

func copyService(s domain.Service) domain.Service {
	c := s
	c.Args = append([]string{}, s.Args...)
	c.DependsOn = append([]string{}, s.DependsOn...)
	c.Env = make(map[string]string, len(s.Env))
	for k, v := range s.Env {
		c.Env[k] = v
	}
	if s.Port != nil {
		p := *s.Port
		c.Port = &p
	}
	if s.HealthURL != nil {
		h := *s.HealthURL
		c.HealthURL = &h
	}
	return c
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

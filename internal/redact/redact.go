// Package redact removes secret values from configuration files that people
// send from their own computer, so the team server never stores them.
//
// It works line by line and keeps the structure of the file: the key stays,
// only the value of a secret-looking key is blanked. References such as
// ${DB_PASSWORD} are kept (they are not secrets, and the analyzer needs them),
// and URL passwords (postgres://user:pw@host) are removed from every value.
package redact

import (
	"regexp"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// Formats are the values of configfiles.Format that Config understands.
const (
	Dotenv = "dotenv"
	YAML   = "yaml"
	JSON   = "json"
	TOML   = "toml"
)

var (
	dotenvLine = regexp.MustCompile(`^(\s*(?:export\s+)?)([A-Za-z_][A-Za-z0-9_.\-]*)(\s*=\s*)(.*)$`)
	yamlLine   = regexp.MustCompile(`^(\s*(?:-\s+)?)("?'?[A-Za-z_][A-Za-z0-9_.\-]*"?'?)(\s*:\s*)(.+)$`)
	tomlLine   = regexp.MustCompile(`^(\s*)("?[A-Za-z_][A-Za-z0-9_.\-]*"?)(\s*=\s*)(.+)$`)
	jsonLine   = regexp.MustCompile(`^(\s*"([^"]+)"\s*:\s*)(.+?)(,?)\s*$`)
	// ${VAR}, $VAR or ${VAR:-default}: a reference to another variable.
	reference = regexp.MustCompile(`^["']?\$(\{[A-Za-z_][A-Za-z0-9_]*(:?[-=?+][^}]*)?\}|[A-Za-z_][A-Za-z0-9_]*)["']?$`)
)

// Config blanks the values of secret-looking keys in content, which has the
// given format ("dotenv", "yaml", "json" or "toml"), and strips URL passwords
// from the remaining values. Any other format is returned unchanged.
func Config(format, content string) string {
	switch format {
	case Dotenv, YAML, JSON, TOML:
	default:
		return content
	}
	lines := strings.Split(content, "\n")
	skipBelow := -1 // YAML block scalar of a secret key: drop lines indented deeper than this
	for i, line := range lines {
		raw := strings.TrimRight(line, "\r")
		cr := line[len(raw):]
		if skipBelow >= 0 {
			if strings.TrimSpace(raw) == "" || indentOf(raw) > skipBelow {
				lines[i] = ""
				continue
			}
			skipBelow = -1
		}
		out, block := redactLine(format, raw)
		if block >= 0 {
			skipBelow = block
		}
		lines[i] = out + cr
	}
	// Block scalars removed lines: keep the line count so error positions still match.
	return strings.Join(lines, "\n")
}

func indentOf(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }

// redactLine returns the cleaned line, and the key's indentation when the line
// starts a YAML block scalar (|, >) of a secret key (so its body is dropped), else -1.
func redactLine(format, line string) (string, int) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return line, -1
	}
	var m []string
	switch format {
	case Dotenv:
		m = dotenvLine.FindStringSubmatch(line)
	case YAML:
		m = yamlLine.FindStringSubmatch(line)
	case TOML:
		m = tomlLine.FindStringSubmatch(line)
	case JSON:
		return redactJSONLine(line), -1
	}
	if m == nil {
		return domain.StripURLPasswords(line), -1
	}
	prefix, key, sep, value := m[1], m[2], m[3], m[4]
	name := strings.Trim(key, `"'`)
	if domain.IsSecretName(name) && hasLiteral(value) {
		if format == YAML && isBlockScalar(value) {
			return prefix + key + sep + strings.TrimSpace(value[:1]), indentOf(line)
		}
		return prefix + key + sep + blank(format), -1
	}
	return prefix + key + sep + domain.StripURLPasswords(value), -1
}

func redactJSONLine(line string) string {
	m := jsonLine.FindStringSubmatch(line)
	if m == nil {
		return domain.StripURLPasswords(line)
	}
	head, name, value, comma := m[1], m[2], m[3], m[4]
	if domain.IsSecretName(name) && hasLiteral(value) && !strings.HasPrefix(value, "{") && !strings.HasPrefix(value, "[") {
		return head + `""` + comma
	}
	return head + domain.StripURLPasswords(value) + comma
}

// hasLiteral reports whether value (the text after the separator, possibly
// followed by a comment) holds an actual value that is not a variable reference.
func hasLiteral(value string) bool {
	v := strings.TrimSpace(value)
	if v == "" || v == `""` || v == `''` || v == "null" || v == "~" {
		return false
	}
	if strings.HasPrefix(v, "#") {
		return false
	}
	return !reference.MatchString(stripComment(v))
}

// stripComment drops a trailing " # comment" that is not inside quotes.
func stripComment(v string) string {
	var quote byte
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#' && i > 0 && (v[i-1] == ' ' || v[i-1] == '\t'):
			return strings.TrimSpace(v[:i])
		}
	}
	return v
}

func isBlockScalar(value string) bool {
	v := strings.TrimSpace(value)
	return v != "" && (v[0] == '|' || v[0] == '>')
}

// blank is the empty value in the syntax of the format.
func blank(format string) string {
	switch format {
	case YAML:
		return `""`
	case TOML:
		return `""`
	}
	return ""
}

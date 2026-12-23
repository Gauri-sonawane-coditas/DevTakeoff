package configfiles

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// Entry is a KEY=VALUE definition found in a config file.
type Entry struct {
	Key   string
	Value string
	Line  int
}

// Ref is a ${VAR} / $VAR reference found in a config file.
type Ref struct {
	Name       string
	Line       int
	Column     int
	HasDefault bool
	Snippet    string
}

var dotenvKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.\-]*$`)

// ParseDotenv parses dotenv content: KEY=VALUE lines, optional `export `
// prefix, single/double quotes (double quotes support escapes and span
// lines), and # comments (full-line, or inline after whitespace for
// unquoted values). Invalid lines are returned as warnings.
func ParseDotenv(data []byte) ([]Entry, []string) {
	var entries []Entry
	var warnings []string
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		lineNo := i + 1
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		key, rest, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !dotenvKeyRe.MatchString(key) {
			warnings = append(warnings, fmt.Sprintf("line %d: not a KEY=VALUE definition", lineNo))
			continue
		}
		rest = strings.TrimLeft(rest, " \t")
		var value string
		switch {
		case strings.HasPrefix(rest, `"`):
			body := rest[1:]
			for {
				if end := closingQuote(body); end >= 0 {
					value = unescapeDouble(body[:end])
					break
				}
				if i+1 >= len(lines) {
					warnings = append(warnings, fmt.Sprintf("line %d: unterminated double quote", lineNo))
					value = unescapeDouble(body)
					break
				}
				i++
				body += "\n" + lines[i]
			}
		case strings.HasPrefix(rest, "'"):
			if end := strings.IndexByte(rest[1:], '\''); end >= 0 {
				value = rest[1 : 1+end]
			} else {
				warnings = append(warnings, fmt.Sprintf("line %d: unterminated single quote", lineNo))
				value = rest[1:]
			}
		default:
			value = rest
			if idx := inlineComment(value); idx >= 0 {
				value = value[:idx]
			}
			value = strings.TrimSpace(value)
		}
		entries = append(entries, Entry{Key: key, Value: value, Line: lineNo})
	}
	return entries, warnings
}

func closingQuote(s string) int {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

func unescapeDouble(s string) string {
	r := strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\"`, `"`, `\\`, `\`)
	return r.Replace(s)
}

func inlineComment(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return i
		}
	}
	return -1
}

var (
	braceRefRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)((?::?[-=?+])([^}]*))?\}`)
	bareRefRe  = regexp.MustCompile(`\$([A-Z_][A-Z0-9_]*)`)
)

var (
	keyValueRe   = regexp.MustCompile(`^(\s*(?:-\s*)?["']?[A-Za-z0-9_.\-]+["']?\s*[:=]\s*)(.*)$`)
	snippetTokRe = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*(?::?[-=?+][^}]*)?\}|\$[A-Z_][A-Z0-9_]*`)
)

// RedactSnippet hides literal values in a config line shown as a reference
// snippet: URL passwords are masked and, for key: value / KEY=value lines,
// only the ${VAR}/$VAR tokens of the value are kept (literal parts become
// "…", defaults become ${VAR:-…}).
func RedactSnippet(line string) string {
	line = domain.MaskURLPasswords(line)
	m := keyValueRe.FindStringSubmatch(line)
	if m == nil || strings.HasPrefix(m[2], "//") { // "scheme://" is not a key
		return line
	}
	key, value := m[1], m[2]
	var b strings.Builder
	last := 0
	for _, loc := range snippetTokRe.FindAllStringIndex(value, -1) {
		if loc[0] > last {
			b.WriteString("…")
		}
		tok := value[loc[0]:loc[1]]
		if i := strings.IndexAny(tok, ":-=?+"); strings.HasPrefix(tok, "${") && i > 0 {
			op := tok[i:]
			j := 0
			for j < len(op) && strings.ContainsRune(":-=?+", rune(op[j])) {
				j++
			}
			tok = tok[:i] + op[:j] + "…}"
		}
		b.WriteString(tok)
		last = loc[1]
	}
	if last < len(value) {
		b.WriteString("…")
	}
	return key + b.String()
}

// FindRefs returns ${VAR}, ${VAR:-default} and $VAR references in text,
// skipping lines that start with commentPrefix (if non-empty) and $$ escapes.
func FindRefs(data []byte, commentPrefix string) []Ref {
	var refs []Ref
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 2<<20)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if commentPrefix != "" && strings.HasPrefix(trimmed, commentPrefix) {
			continue
		}
		snip := RedactSnippet(trimmed)
		if len(snip) > 200 {
			snip = snip[:200] + "…"
		}
		taken := map[int]bool{}
		for _, m := range braceRefRe.FindAllStringSubmatchIndex(line, -1) {
			if m[0] > 0 && line[m[0]-1] == '$' {
				continue
			}
			taken[m[0]] = true
			ref := Ref{Name: line[m[2]:m[3]], Line: lineNo, Column: m[0] + 1, Snippet: snip}
			if m[4] >= 0 && m[6] >= 0 && m[7] > m[6] {
				op := line[m[4]:m[6]]
				ref.HasDefault = strings.HasSuffix(op, "-") || strings.HasSuffix(op, "=")
			}
			refs = append(refs, ref)
		}
		for _, m := range bareRefRe.FindAllStringSubmatchIndex(line, -1) {
			if taken[m[0]] || (m[0] > 0 && line[m[0]-1] == '$') {
				continue
			}
			refs = append(refs, Ref{Name: line[m[2]:m[3]], Line: lineNo, Column: m[0] + 1, Snippet: snip})
		}
	}
	return refs
}

// YAMLLine is one meaningful line of a YAML document with its key path.
type YAMLLine struct {
	Line   int
	Indent int
	Path   []string // keys of enclosing mappings (not including Key)
	Key    string   // "" for plain list items / scalars
	Value  string   // inline value (unquoted), "" when the value is a nested block
	IsItem bool     // line starts with "- "
}

var yamlKeyRe = regexp.MustCompile(`^("[^"]*"|'[^']*'|[^\s#'"][^:#]*?)\s*:(?:\s+(.*))?$`)

// ParseYAMLLines is a deliberately small, line-based YAML reader. It
// understands block mappings and sequences (the shape of docker-compose,
// Kubernetes and typical app config files). It does not support flow
// collections spanning lines, anchors or multi-document merging.
func ParseYAMLLines(data []byte) []YAMLLine {
	type frame struct {
		indent int
		key    string
	}
	var stack []frame
	var out []YAMLLine
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	blockScalarIndent := -1
	for i, raw := range lines {
		content := stripYAMLComment(raw)
		if strings.TrimSpace(content) == "" {
			continue
		}
		indent := len(content) - len(strings.TrimLeft(content, " "))
		if blockScalarIndent >= 0 {
			if indent > blockScalarIndent {
				continue // inside a | or > block scalar
			}
			blockScalarIndent = -1
		}
		text := strings.TrimSpace(content)
		if text == "---" || text == "..." {
			stack = stack[:0]
			continue
		}
		isItem := false
		if text == "-" || strings.HasPrefix(text, "- ") {
			isItem = true
			text = strings.TrimSpace(strings.TrimPrefix(text, "-"))
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		path := make([]string, len(stack))
		for j, f := range stack {
			path[j] = f.key
		}
		yl := YAMLLine{Line: i + 1, Indent: indent, Path: path, IsItem: isItem}
		if m := yamlKeyRe.FindStringSubmatch(text); m != nil && !looksLikeScalarWithColon(text) {
			yl.Key = unquoteYAML(strings.TrimSpace(m[1]))
			yl.Value = unquoteYAML(strings.TrimSpace(m[2]))
			if yl.Value == "|" || yl.Value == ">" || strings.HasPrefix(yl.Value, "|") || strings.HasPrefix(yl.Value, ">") {
				blockScalarIndent = indent
				if isItem {
					blockScalarIndent = indent + 2
				}
			}
			keyIndent := indent
			if isItem {
				keyIndent = indent + 2 // "- key:" children are indented past the dash
			}
			if yl.Value == "" || blockScalarIndent >= 0 {
				stack = append(stack, frame{indent: keyIndent, key: yl.Key})
			}
		} else {
			yl.Value = unquoteYAML(text)
		}
		out = append(out, yl)
	}
	return out
}

// looksLikeScalarWithColon catches list values such as "5432:5432" or URLs,
// where the colon is not followed by whitespace.
func looksLikeScalarWithColon(text string) bool {
	i := strings.Index(text, ":")
	if i < 0 {
		return true
	}
	return i+1 < len(text) && text[i+1] != ' ' && text[i+1] != '\t'
}

func stripYAMLComment(s string) string {
	inS, inD := false, false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			if !inD {
				inS = !inS
			}
		case '"':
			if !inS {
				inD = !inD
			}
		case '#':
			if !inS && !inD && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
				return s[:i]
			}
		}
	}
	return s
}

func unquoteYAML(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

// TOMLEntry is a key/value assignment in a TOML file.
type TOMLEntry struct {
	Section string
	Key     string
	Value   string
	Line    int
}

// ParseTOMLLines reads [section] headers and key = value pairs line by line.
func ParseTOMLLines(data []byte) []TOMLEntry {
	var out []TOMLEntry
	section := ""
	for i, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(stripYAMLComment(raw))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(strings.Trim(line, "[]"), " ")
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out = append(out, TOMLEntry{
			Section: section,
			Key:     strings.Trim(strings.TrimSpace(k), `"'`),
			Value:   strings.Trim(strings.TrimSpace(v), `"'`),
			Line:    i + 1,
		})
	}
	return out
}

// JSONEnvEntries returns key/value pairs from objects named "env" or
// "environment" anywhere in a JSON document, with approximate line numbers.
func JSONEnvEntries(data []byte) ([]Entry, error) {
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var out []Entry
	var walk func(v any, key string)
	walk = func(v any, key string) {
		switch x := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if isEnvKey(key) {
				for _, k := range keys {
					if !dotenvKeyRe.MatchString(k) {
						continue
					}
					val := ""
					switch vv := x[k].(type) {
					case string:
						val = vv
					case float64, bool:
						val = fmt.Sprint(vv)
					}
					out = append(out, Entry{Key: k, Value: val, Line: lineOf(data, `"`+k+`"`)})
				}
				return
			}
			for _, k := range keys {
				walk(x[k], k)
			}
		case []any:
			for _, e := range x {
				walk(e, key)
			}
		}
	}
	walk(doc, "")
	return out, nil
}

func isEnvKey(k string) bool {
	switch strings.ToLower(k) {
	case "env", "environment", "envvars", "env_vars", "environmentvariables":
		return true
	}
	return false
}

func lineOf(data []byte, needle string) int {
	idx := bytes.Index(data, []byte(needle))
	if idx < 0 {
		return 1
	}
	return bytes.Count(data[:idx], []byte("\n")) + 1
}

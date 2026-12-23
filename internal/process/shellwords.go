package process

import (
	"errors"
	"strings"
)

// ErrUnterminatedQuote is returned by SplitWords for unbalanced quotes.
var ErrUnterminatedQuote = errors.New("unterminated quote in command")

// shellMeta are characters that require a real shell to interpret.
const shellMeta = "|&;<>()$`*?[]{}~!#\n"

// NeedsShell reports whether command uses shell features (pipes, redirects,
// variable expansion, globbing, env-assignment prefixes, ...). Quotes alone do
// not require a shell because SplitWords handles them.
func NeedsShell(command string) bool {
	if strings.ContainsAny(command, shellMeta) {
		return true
	}
	words, err := SplitWords(command)
	if err != nil {
		return true
	}
	if len(words) == 0 {
		return false
	}
	// "FOO=bar cmd" style environment prefixes and shell builtins.
	return strings.Contains(words[0], "=") || shellBuiltins[words[0]]
}

var shellBuiltins = map[string]bool{
	"exit": true, "cd": true, "export": true, "source": true, ".": true, "set": true,
	"unset": true, "eval": true, "exec": true, "alias": true, "ulimit": true,
	"umask": true, "trap": true, "wait": true, "read": true, "shift": true,
}

// SplitWords splits a command line into words using POSIX-shell-like
// quoting rules: whitespace separates words, single quotes are literal,
// double quotes allow \" \\ \$ \` escapes, and a backslash outside quotes
// escapes the next character.
func SplitWords(s string) ([]string, error) {
	var (
		words              []string
		cur                strings.Builder
		inWord             bool
		inSingle, inDouble bool
	)
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			} else {
				cur.WriteRune(c)
			}
		case inDouble:
			switch c {
			case '"':
				inDouble = false
			case '\\':
				if i+1 < len(runes) && strings.ContainsRune("\"\\$`", runes[i+1]) {
					i++
					cur.WriteRune(runes[i])
				} else {
					cur.WriteRune(c)
				}
			default:
				cur.WriteRune(c)
			}
		default:
			switch c {
			case ' ', '\t', '\n', '\r':
				if inWord {
					words = append(words, cur.String())
					cur.Reset()
					inWord = false
				}
			case '\'':
				inSingle, inWord = true, true
			case '"':
				inDouble, inWord = true, true
			case '\\':
				inWord = true
				if i+1 < len(runes) {
					i++
					cur.WriteRune(runes[i])
				}
			default:
				inWord = true
				cur.WriteRune(c)
			}
		}
	}
	if inSingle || inDouble {
		return nil, ErrUnterminatedQuote
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, nil
}

// QuoteArg quotes s for safe use as a single POSIX shell word.
func QuoteArg(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, shellMeta+" \t'\"\\") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// BuildArgv turns a command string plus extra args into an executable name
// and argument list. Commands that need a shell are run via `sh -c`; extra
// args are appended shell-quoted. Otherwise the command is split into words.
func BuildArgv(command string, args []string) (string, []string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", nil, ErrEmptyCommand
	}
	if NeedsShell(command) {
		full := command
		for _, a := range args {
			full += " " + QuoteArg(a)
		}
		return "sh", []string{"-c", full}, nil
	}
	words, err := SplitWords(command)
	if err != nil {
		return "", nil, err
	}
	if len(words) == 0 {
		return "", nil, ErrEmptyCommand
	}
	return words[0], append(words[1:], args...), nil
}

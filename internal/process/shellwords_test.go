package process

import (
	"errors"
	"reflect"
	"testing"
)

func TestSplitWords(t *testing.T) {
	tests := []struct {
		in   string
		want []string
		err  error
	}{
		{"go run .", []string{"go", "run", "."}, nil},
		{"  spaced   out  ", []string{"spaced", "out"}, nil},
		{`echo "hello world"`, []string{"echo", "hello world"}, nil},
		{`echo 'it''s'`, []string{"echo", "its"}, nil},
		{`echo 'a "b" c'`, []string{"echo", `a "b" c`}, nil},
		{`echo "say \"hi\" \\ \x"`, []string{"echo", `say "hi" \ \x`}, nil},
		{`a\ b c`, []string{"a b", "c"}, nil},
		{`""`, []string{""}, nil},
		{`x="y z"`, []string{"x=y z"}, nil},
		{"", nil, nil},
		{`echo "unterminated`, nil, ErrUnterminatedQuote},
		{`echo 'unterminated`, nil, ErrUnterminatedQuote},
	}
	for _, tt := range tests {
		got, err := SplitWords(tt.in)
		if !errors.Is(err, tt.err) {
			t.Errorf("SplitWords(%q) err = %v want %v", tt.in, err, tt.err)
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("SplitWords(%q) = %#v want %#v", tt.in, got, tt.want)
		}
	}
}

func TestNeedsShell(t *testing.T) {
	tests := map[string]bool{
		"go run .":                   false,
		`node "server.js"`:           false,
		"npm run dev | tee log":      true,
		"make build && ./bin/app":    true,
		"echo $HOME":                 true,
		"FOO=bar go run .":           true,
		"ls *.go":                    true,
		"sleep 1; echo done":         true,
		"python -m http.server 80":   false,
		`echo "unterminated`:         true,
		"docker compose up -d db":    false,
		"./bin/server --port=8080":   false,
		"cat < in.txt > out.txt":     true,
		"echo `date`":                true,
		"go run ./cmd/api # comment": true,
		"exit 2":                     true,
		"cd sub":                     true,
	}
	for in, want := range tests {
		if got := NeedsShell(in); got != want {
			t.Errorf("NeedsShell(%q) = %v want %v", in, got, want)
		}
	}
}

func TestBuildArgv(t *testing.T) {
	name, argv, err := BuildArgv("go run .", []string{"--port", "8080"})
	if err != nil || name != "go" || !reflect.DeepEqual(argv, []string{"run", ".", "--port", "8080"}) {
		t.Fatalf("got %q %v %v", name, argv, err)
	}
	name, argv, err = BuildArgv("echo hi | cat", []string{"it's"})
	if err != nil || name != "sh" || !reflect.DeepEqual(argv, []string{"-c", `echo hi | cat 'it'\''s'`}) {
		t.Fatalf("got %q %#v %v", name, argv, err)
	}
	if _, _, err := BuildArgv("   ", nil); !errors.Is(err, ErrEmptyCommand) {
		t.Fatalf("err = %v", err)
	}
}

func TestQuoteArg(t *testing.T) {
	tests := map[string]string{"": "''", "plain": "plain", "a b": "'a b'", "it's": `'it'\''s'`, "$X": "'$X'"}
	for in, want := range tests {
		if got := QuoteArg(in); got != want {
			t.Errorf("QuoteArg(%q) = %q want %q", in, got, want)
		}
	}
}

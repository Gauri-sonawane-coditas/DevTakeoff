package resolve

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func layer(src, file string, kv ...string) Layer {
	l := Layer{Source: src, File: file, Values: map[string]Entry{}}
	for i := 0; i+1 < len(kv); i += 2 {
		l.Values[kv[i]] = Entry{Value: kv[i+1], Line: i/2 + 1}
	}
	return l
}

func TestResolvePrecedence(t *testing.T) {
	layers := []Layer{
		layer(domain.SourceShell, "", "PORT", "1000", "SHELL_ONLY", "s", "HOME_DB", "shell-db"),
		layer(domain.SourceFile, ".env", "PORT", "2000", "SHARED", "base", "HOME_DB", "file-db"),
		layer(domain.SourceFile, ".env.uat", "PORT", "9081", "UAT_ONLY", "u"),
		layer(domain.SourceLocal, "", "HOME_DB", "local-db", "LOCAL_ONLY", "l"),
	}
	got := Resolve(layers)
	tests := []struct {
		name, value, source, file string
		shadowed                  []domain.Shadow
		hasLocal                  bool
	}{
		{"PORT", "9081", domain.SourceFile, ".env.uat", []domain.Shadow{{Source: "shell"}, {Source: "file", File: ".env"}}, false},
		{"SHELL_ONLY", "s", domain.SourceShell, "", nil, false},
		{"SHARED", "base", domain.SourceFile, ".env", nil, false},
		{"UAT_ONLY", "u", domain.SourceFile, ".env.uat", nil, false},
		{"HOME_DB", "local-db", domain.SourceLocal, "", []domain.Shadow{{Source: "shell"}, {Source: "file", File: ".env"}}, true},
		{"LOCAL_ONLY", "l", domain.SourceLocal, "", nil, true},
	}
	for _, tt := range tests {
		v, ok := got[tt.name]
		if !ok {
			t.Fatalf("%s missing", tt.name)
		}
		if v.Value != tt.value || v.Source != tt.source || v.File != tt.file || v.HasLocal != tt.hasLocal {
			t.Errorf("%s = %+v", tt.name, v)
		}
		if !reflect.DeepEqual(v.Shadowed, tt.shadowed) {
			t.Errorf("%s shadowed = %+v want %+v", tt.name, v.Shadowed, tt.shadowed)
		}
	}
	// Removing the local layer falls back to the file.
	got = Resolve(layers[:3])
	if v := got["HOME_DB"]; v.Value != "file-db" || v.Source != domain.SourceFile || v.HasLocal {
		t.Fatalf("fallback = %+v", v)
	}
	if len(Resolve(nil)) != 0 {
		t.Fatal("empty layers")
	}
}

func TestHash(t *testing.T) {
	a := Hash(map[string]string{"A": "1", "B": "2"})
	if a != Hash(map[string]string{"B": "2", "A": "1"}) {
		t.Fatal("hash not order independent")
	}
	if a == Hash(map[string]string{"A": "1", "B": "3"}) || a == Hash(map[string]string{"A": "1B", "": "2"}) {
		t.Fatal("hash collision")
	}
}

func TestFileCache(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write := func(p, c string) {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, ".env.uat"), "PORT=9081\nPORT=9082\n")
	write(filepath.Join(outside, ".env"), "SECRET=x\n")
	if err := os.Symlink(filepath.Join(outside, ".env"), filepath.Join(root, ".env.qa")); err != nil {
		t.Fatal(err)
	}
	c := NewFileCache()
	vals, exists, err := c.Read(root, ".env.uat")
	if err != nil || !exists || vals["PORT"].Value != "9082" || vals["PORT"].Line != 2 {
		t.Fatalf("%+v %v %v", vals, exists, err)
	}
	// Changes on disk are picked up (mtime/size) even without invalidation.
	time.Sleep(10 * time.Millisecond)
	write(filepath.Join(root, ".env.uat"), "PORT=19081\n")
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(filepath.Join(root, ".env.uat"), future, future)
	if vals, _, _ := c.Read(root, ".env.uat"); vals["PORT"].Value != "19081" {
		t.Fatalf("stale cache: %+v", vals)
	}
	c.Invalidate(filepath.Join(root, ".env.uat"))
	if _, exists, err := c.Read(root, ".env.dev"); exists || err != nil {
		t.Fatalf("missing file: %v %v", exists, err)
	}
	for _, bad := range []string{"../x/.env", "/etc/.env", "config.yaml", ".env.qa"} {
		if _, _, err := c.Read(root, bad); err == nil {
			t.Errorf("Read(%q) should fail", bad)
		}
	}
	if _, _, err := c.Read(root, ".env.qa"); !errors.Is(err, ErrOutsideProject) {
		t.Fatalf("symlink escape err = %v", err)
	}
	big := make([]byte, MaxFileSize+1)
	write(filepath.Join(root, ".env.big"), string(big))
	if _, _, err := c.Read(root, ".env.big"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("size cap err = %v", err)
	}
}

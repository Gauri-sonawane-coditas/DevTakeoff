package httpapi

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/service"
	"github.com/devtakeoff/devtakeoff/internal/workspace"
)

// A person's folder: Go code, a compose file and env files that were never pushed to git.
func shopFiles() []service.UploadFile {
	return []service.UploadFile{
		{Path: "go.mod", Content: "module example.com/shop\n\ngo 1.23\n"},
		{Path: "services/api/main.go", Content: "package main\n\nimport \"os\"\n\nfunc main() {\n\t_ = os.Getenv(\"API_PORT\")\n\t_ = os.Getenv(\"DB_PASSWORD\")\n}\n"},
		{Path: ".env", Content: "API_PORT=8081\nDB_PASSWORD=hunter2-very-secret\nDATABASE_URL=postgres://shop:urlpw-secret@localhost:5432/shop\n"},
		{Path: ".env.uat", Content: "API_PORT=9091\nAPI_TOKEN=uat-token-secret\n"},
		{Path: ".gitignore", Content: ".env\n.env.*\n"},
		{Path: "node_modules/left-pad/package.json", Content: "{}"},
		{Path: "docs/logo.png", Content: "not text"},
		{Path: "docs/swagger.json", Content: "{\"swagger\": \"2.0\"}"},
		{Path: "docs/api_test.go", Content: "package docs\n"},
	}
}

func (p *person) upload(folder string, files []service.UploadFile) domain.Project {
	p.e.t.Helper()
	var pr domain.Project
	if st := p.do("POST", "/api/projects/upload", service.UploadInput{Folder: folder, Files: files}, &pr); st != 201 {
		p.e.t.Fatalf("upload %s: status %d", folder, st)
	}
	return pr
}

func workspaceFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			out[p] = string(b)
		}
		return nil
	})
	return out
}

func TestTeamUploadScansLocalFolderIncludingUnpushedEnvFiles(t *testing.T) {
	e := newTeamEnv(t, teamOpts{})
	ada := e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)

	var info domain.AppInfo
	ada.do("GET", "/api/info", nil, &info)
	if !info.CanUpload {
		t.Fatal("team mode must offer local folder scans")
	}
	p := ada.upload("my-shop", shopFiles())
	if p.Name != "my-shop" || p.Upload == nil || p.Upload.Folder != "my-shop" || p.Upload.ScannedAt.IsZero() || p.Repo != nil {
		t.Fatalf("project = %+v upload=%+v", p, p.Upload)
	}
	base := "/api/projects/" + itoa(p.ID)

	// The analysis saw the code AND the env files.
	var detail struct {
		ConfigFiles []domain.ConfigFile `json:"configFiles"`
	}
	ada.do("GET", base, nil, &detail)
	var found []string
	for _, c := range detail.ConfigFiles {
		found = append(found, c.Path)
	}
	if !strings.Contains(strings.Join(found, ","), ".env") || !strings.Contains(strings.Join(found, ","), ".env.uat") {
		t.Fatalf("config files = %v, want .env and .env.uat", found)
	}
	var profiles []domain.Profile
	ada.do("GET", base+"/profiles", nil, &profiles)
	byKey := map[string]domain.Profile{}
	for _, pr := range profiles {
		byKey[pr.EnvKey] = pr
	}
	var resolved []domain.ResolvedVariable
	ada.do("GET", base+"/profiles/"+itoa(byKey["uat"].ID)+"/resolved", nil, &resolved)
	got := map[string]domain.ResolvedVariable{}
	for _, v := range resolved {
		got[v.Name] = v
	}
	if v := got["API_PORT"]; v.Source != "file" || v.Value == nil || *v.Value != "9091" {
		t.Errorf("UAT API_PORT = %+v, want 9091 from .env.uat", v)
	}
	if _, ok := got["API_TOKEN"]; !ok {
		t.Error("the key of a redacted secret must still be listed")
	}

	// Secrets never reached the server's disk; non-secret values did.
	for path, content := range workspaceFiles(t, e.mgr.Dir(workspace.Key("sub-ada"))) {
		if strings.HasSuffix(path, ".db") || strings.HasSuffix(path, ".key") || strings.Contains(path, "devtakeoff.db") {
			continue
		}
		for _, secret := range []string{"hunter2-very-secret", "urlpw-secret", "uat-token-secret"} {
			if strings.Contains(content, secret) {
				t.Errorf("%s keeps the secret %q", path, secret)
			}
		}
	}
	if b, _ := os.ReadFile(filepath.Join(p.Path, ".env")); !strings.Contains(string(b), "API_PORT=8081") || !strings.Contains(string(b), "DB_PASSWORD=\n") {
		t.Errorf(".env on disk = %q", b)
	}
	// Only what the analyzer reads was kept.
	for _, rel := range []string{"node_modules", "docs"} {
		if _, err := os.Stat(filepath.Join(p.Path, rel)); err == nil {
			t.Errorf("%s was written but is never analyzed", rel)
		}
	}
	// The folder is the person's own: nobody else sees it.
	grace := e.browser()
	grace.signIn("sub-grace", "grace@coditas.com", nil)
	var gl []domain.Project
	grace.do("GET", "/api/projects", nil, &gl)
	if len(gl) != 0 {
		t.Fatalf("grace sees %d projects", len(gl))
	}
}

func TestTeamUploadSecretsOptInKeepsValues(t *testing.T) {
	e := newTeamEnv(t, teamOpts{secrets: true})
	ada := e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)
	p := ada.upload("my-shop", shopFiles())
	if b, _ := os.ReadFile(filepath.Join(p.Path, ".env")); !strings.Contains(string(b), "hunter2-very-secret") {
		t.Errorf("with team secrets on, the file is stored as sent: %q", b)
	}
}

func TestTeamUploadRefusesUnsafeInput(t *testing.T) {
	e := newTeamEnv(t, teamOpts{maxProjects: 2})
	ada := e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)
	ok := service.UploadFile{Path: "go.mod", Content: "module x\n"}

	for _, bad := range []string{"../evil.env", "a/../../evil.env", "/etc/passwd.env", "a\\b.env", ".git/config.yml", "x/.GIT/hooks.yml", "a//b.env", "./a.env", "", "a/\x00.env"} {
		files := []service.UploadFile{ok, {Path: bad, Content: "A=1"}}
		if st, code := ada.errCode("POST", "/api/projects/upload", service.UploadInput{Folder: "x", Files: files}); st != 400 || code != "INVALID_UPLOAD" {
			t.Errorf("path %q = %d %s, want 400 INVALID_UPLOAD", bad, st, code)
		}
	}
	if st, code := ada.errCode("POST", "/api/projects/upload", service.UploadInput{Folder: "x", Files: []service.UploadFile{ok, ok}}); st != 400 || code != "INVALID_UPLOAD" {
		t.Errorf("duplicate path = %d %s", st, code)
	}
	if st, code := ada.errCode("POST", "/api/projects/upload", service.UploadInput{Folder: "", Files: []service.UploadFile{ok}}); st != 400 || code != "INVALID_UPLOAD" {
		t.Errorf("no folder name = %d %s", st, code)
	}
	if st, code := ada.errCode("POST", "/api/projects/upload", service.UploadInput{Folder: "x", Files: []service.UploadFile{{Path: "logo.png", Content: "x"}}}); st != 422 || code != "NOTHING_TO_SCAN" {
		t.Errorf("nothing to scan = %d %s", st, code)
	}
	oneMB := strings.Repeat("A=1\n", service.UploadMaxFileBytes/4)
	var many []service.UploadFile
	for i := 0; i <= service.UploadMaxBytes>>20; i++ { // 1 MB more than allowed
		many = append(many, service.UploadFile{Path: "c" + itoa(int64(i)) + ".env", Content: oneMB})
	}
	if st, code := ada.errCode("POST", "/api/projects/upload", service.UploadInput{Folder: "x", Files: many}); st != 400 || code != "UPLOAD_TOO_LARGE" {
		t.Errorf("oversized scan = %d %s", st, code)
	}
	var list []domain.Project
	ada.do("GET", "/api/projects", nil, &list)
	if len(list) != 0 {
		t.Fatalf("rejected uploads left %d projects behind", len(list))
	}
	if entries, _ := os.ReadDir(filepath.Join(e.mgr.Dir(workspace.Key("sub-ada")), "repos")); len(entries) != 0 {
		t.Errorf("rejected uploads left %d folders behind", len(entries))
	}
	// Nothing was written outside the workspace.
	if _, err := os.Stat(filepath.Join(e.root, "evil.env")); err == nil {
		t.Error("path traversal wrote a file")
	}

	// Duplicates and limits.
	ada.upload("my-shop", shopFiles())
	if st, code := ada.errCode("POST", "/api/projects/upload", service.UploadInput{Folder: "my-shop", Files: shopFiles()}); st != 409 || code != "ALREADY_EXISTS" {
		t.Errorf("same folder twice = %d %s", st, code)
	}
	ada.upload("other", shopFiles())
	if st, code := ada.errCode("POST", "/api/projects/upload", service.UploadInput{Folder: "third", Files: shopFiles()}); st != 403 || code != "PROJECT_LIMIT" {
		t.Errorf("limit = %d %s", st, code)
	}
}

func TestTeamRescanReplacesFilesAndKeepsEnvironments(t *testing.T) {
	e := newTeamEnv(t, teamOpts{})
	ada := e.browser()
	ada.signIn("sub-ada", "ada@coditas.com", nil)
	p := ada.upload("my-shop", shopFiles())
	base := "/api/projects/" + itoa(p.ID)

	var profiles []domain.Profile
	ada.do("GET", base+"/profiles", nil, &profiles)
	if st := ada.do("PUT", base+"/profiles/"+itoa(profiles[0].ID)+"/variables/API_PORT", map[string]any{"value": "7000"}, nil); st != 200 {
		t.Fatalf("local value = %d", st)
	}

	files := shopFiles()
	files[2].Content = "API_PORT=8082\nNEW_FLAG=on\n"                                      // .env changed; the secret is gone
	files = append(files, service.UploadFile{Path: ".env.qa", Content: "API_PORT=7001\n"}) // a new file
	var again domain.Project
	if st := ada.do("POST", base+"/rescan", service.UploadInput{Folder: "my-shop", Files: files}, &again); st != 200 {
		t.Fatalf("rescan = %d", st)
	}
	if again.ID != p.ID || again.Upload == nil || !again.Upload.ScannedAt.After(p.Upload.ScannedAt) {
		t.Fatalf("rescan project = %+v upload=%+v", again, again.Upload)
	}
	var vars []domain.DiscoveredVariable
	ada.do("GET", base+"/variables", nil, &vars)
	has := map[string]bool{}
	for _, v := range vars {
		has[v.Name] = true
	}
	if !has["NEW_FLAG"] {
		t.Error("rescan did not pick up the new variable")
	}
	var stored []domain.ProfileVariable
	ada.do("GET", base+"/profiles/"+itoa(profiles[0].ID)+"/variables", nil, &stored)
	kept := false
	for _, v := range stored {
		kept = kept || (v.Name == "API_PORT" && v.Value != nil && *v.Value == "7000")
	}
	if !kept {
		t.Error("rescan must keep the values stored in DevTakeoff")
	}
	if entries, _ := os.ReadDir(filepath.Dir(p.Path)); len(entries) != 1 {
		t.Errorf("rescan left temp folders behind: %d entries", len(entries))
	}
	if st, code := ada.errCode("POST", base+"/rescan", service.UploadInput{Folder: "my-shop", Files: []service.UploadFile{{Path: "logo.png", Content: "x"}}}); st != 422 || code != "NOTHING_TO_SCAN" {
		t.Errorf("empty rescan = %d %s", st, code)
	}
	if b, _ := os.ReadFile(filepath.Join(p.Path, ".env")); !strings.Contains(string(b), "NEW_FLAG=on") {
		t.Error("a failed rescan must leave the previous files untouched")
	}

	// Only scanned projects can be rescanned; ids are the person's own.
	cloned := ada.clone("https://github.com/acme/ada-shop", "")
	if st, code := ada.errCode("POST", "/api/projects/"+itoa(cloned.ID)+"/rescan", service.UploadInput{Folder: "x", Files: shopFiles()}); st != 422 || code != "NOT_A_LOCAL_SCAN" {
		t.Errorf("rescan of a clone = %d %s", st, code)
	}
	if st, _ := ada.errCode("POST", "/api/projects/999/rescan", service.UploadInput{Folder: "x", Files: shopFiles()}); st != 404 {
		t.Errorf("rescan of a missing project = %d", st)
	}
	if st := ada.do("DELETE", base, nil, nil); st != 204 {
		t.Fatalf("delete = %d", st)
	}
	if _, err := os.Stat(p.Path); !os.IsNotExist(err) {
		t.Error("deleting a scanned project must delete its copy on the server")
	}
}

func TestUploadIsOnlyForTheTeamServer(t *testing.T) {
	e := newEnv(t, domain.ModeLocal, nil)
	var out apiErr
	if st := e.do("POST", "/api/projects/upload", service.UploadInput{Folder: "x", Files: shopFiles()}, &out); st != 403 || out.Error.Code != "UPLOAD_UNAVAILABLE" {
		t.Errorf("local mode upload = %d %s", st, out.Error.Code)
	}
}

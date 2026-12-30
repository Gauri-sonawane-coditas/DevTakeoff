package service

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/devtakeoff/devtakeoff/internal/analyzer"
	"github.com/devtakeoff/devtakeoff/internal/analyzer/configfiles"
	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/redact"
)

// Limits for a scan sent from a person's computer.
const (
	UploadMaxFiles     = 10000
	UploadMaxFileBytes = configfiles.MaxFileSize // the analyzer ignores bigger config files anyway
	UploadMaxBytes     = 32 << 20
	uploadMaxPathLen   = 400
	uploadMaxNameLen   = 100
)

// UploadFile is one file of a local scan. Path is relative to the scanned
// folder and slash separated.
type UploadFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// UploadInput is the body of POST /api/projects/upload and
// POST /api/projects/{id}/rescan: the project files a person's browser found in
// a folder on their own computer.
type UploadInput struct {
	Name   string       `json:"name"`
	Folder string       `json:"folder"` // the folder's name, never a path
	Files  []UploadFile `json:"files"`
}

func errUploadInvalid(msg, hint string) error {
	return domain.NewError(domain.ErrInvalid, "INVALID_UPLOAD", msg, hint)
}

// wantedUpload reports whether the analyzer reads a file: go.mod and Go
// source (not tests), config files (.env*, YAML, JSON, TOML, docker-compose)
// and .gitignore (so "this value is committed to git" warnings stay accurate).
func wantedUpload(p string) bool {
	base := path.Base(p)
	return base == "go.mod" || base == ".gitignore" || (strings.HasSuffix(base, ".go") && !strings.HasSuffix(base, "_test.go")) || configfiles.Format(p) != ""
}

// cleanUpload validates the files and keeps those the analyzer reads. Anything
// unsafe is an error (never silently fixed); unused files are just counted.
func (s *Service) cleanUpload(in []UploadFile) (kept []UploadFile, skipped int, err error) {
	if len(in) > UploadMaxFiles*4 {
		return nil, 0, domain.NewError(domain.ErrInvalid, "UPLOAD_TOO_LARGE", "that folder has too many files", "Choose the project folder itself, not a folder that holds many projects.")
	}
	seen := map[string]bool{}
	total, count := 0, 0
	for _, f := range in {
		if err := checkUploadPath(f.Path); err != nil {
			return nil, 0, err
		}
		if !wantedUpload(f.Path) || skippedDir(f.Path) {
			skipped++
			continue
		}
		if seen[f.Path] {
			return nil, 0, errUploadInvalid("the same file was sent twice: "+f.Path, "")
		}
		seen[f.Path] = true
		if len(f.Content) > UploadMaxFileBytes || !utf8.ValidString(f.Content) || strings.IndexByte(f.Content, 0) >= 0 {
			skipped++ // too big to read, or not text
			continue
		}
		total += len(f.Content)
		count++
		if total <= UploadMaxBytes && count <= UploadMaxFiles {
			kept = append(kept, f)
		}
	}
	if total > UploadMaxBytes || count > UploadMaxFiles {
		return nil, 0, domain.NewError(domain.ErrInvalid, "UPLOAD_TOO_LARGE",
			fmt.Sprintf("that folder has too much to scan: %d files, %.1f MB", count, float64(total)/(1<<20)),
			fmt.Sprintf("DevTakeoff reads up to %d files and %d MB. Choose a smaller folder inside it.", UploadMaxFiles, UploadMaxBytes>>20))
	}
	if len(kept) == 0 {
		return nil, 0, domain.NewError(domain.ErrUnprocessable, "NOTHING_TO_SCAN", "no project files were found in that folder",
			"Choose the folder that holds go.mod, .env files or docker-compose.yml.")
	}
	return kept, skipped, nil
}

// skippedDir reports whether p lies inside a directory the analyzer never enters.
func skippedDir(p string) bool {
	parts := strings.Split(p, "/")
	for _, d := range parts[:len(parts)-1] {
		if analyzer.SkipDir(d) {
			return true
		}
	}
	return false
}

// checkUploadPath refuses anything that could escape the project folder.
func checkUploadPath(p string) error {
	bad := p == "" || len(p) > uploadMaxPathLen || strings.ContainsAny(p, "\\\x00") || strings.HasPrefix(p, "/") ||
		path.Clean(p) != p || p == "." || !utf8.ValidString(p)
	if !bad {
		for _, seg := range strings.Split(p, "/") {
			if seg == ".." || seg == "" || len(seg) > 255 || strings.EqualFold(seg, ".git") {
				bad = true
				break
			}
		}
	}
	if bad {
		return errUploadInvalid("a file path in the upload is not allowed", "Choose the folder again; if it keeps failing, tell the DevTakeoff admins.")
	}
	return nil
}

// folderName returns a short, safe display name for the scanned folder.
func folderName(raw string) string {
	name := strings.TrimSpace(raw)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if len(name) > uploadMaxNameLen {
		name = strings.ToValidUTF8(name[:uploadMaxNameLen], "")
	}
	return strings.TrimSpace(name)
}

// dirSlug turns a folder name into something safe to use in a directory name.
func dirSlug(name string) string {
	b := strings.Builder{}
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "project"
	}
	return slug
}

func (s *Service) beginUpload() (func(), error) {
	if !s.Team() {
		return nil, domain.NewError(domain.ErrForbidden, "UPLOAD_UNAVAILABLE",
			"Scanning a folder from the browser is only used on the team server", "Run DevTakeoff locally and pick the folder instead.")
	}
	if !s.cloneMu.TryLock() {
		return nil, domain.NewError(domain.ErrRateLimited, "UPLOAD_BUSY", "You already have a scan running", "Wait for it to finish, then try again.")
	}
	return s.cloneMu.Unlock, nil
}

// writeUpload writes the cleaned files into a new folder dir (0700/0600),
// removing secret values first unless the team allows storing secrets, and
// leaves the same empty .git marker a clone has.
func (s *Service) writeUpload(dir string, files []UploadFile) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o700); err != nil {
		return err
	}
	for _, f := range files {
		content := f.Content
		if format := configfiles.Format(f.Path); format != "" && !s.opts.TeamSecrets {
			content = redact.Config(format, content)
		}
		dest := filepath.Join(dir, filepath.FromSlash(f.Path))
		if !within(dir, dest) {
			return errUploadInvalid("a file path in the upload is not allowed", "")
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(dest, []byte(content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// UploadProject adds a project from files the browser read on the person's own
// computer, including env files that were never pushed to git. Nothing in it
// is ever run.
func (s *Service) UploadProject(ctx context.Context, in UploadInput) (domain.Project, error) {
	done, err := s.beginUpload()
	if err != nil {
		return domain.Project{}, err
	}
	defer done()

	folder := folderName(in.Folder)
	if folder == "" {
		return domain.Project{}, errUploadInvalid("the folder has no name", "Choose the folder again.")
	}
	files, skipped, err := s.cleanUpload(in.Files)
	if err != nil {
		return domain.Project{}, err
	}
	existing, err := s.store.ListProjects(ctx)
	if err != nil {
		return domain.Project{}, wrapInternal("list projects", err)
	}
	if max := s.opts.MaxProjects; max > 0 && len(existing) >= max {
		return domain.Project{}, domain.NewError(domain.ErrForbidden, "PROJECT_LIMIT",
			fmt.Sprintf("You can have up to %d projects", max), "Remove a project you no longer need, then add this one.")
	}
	for _, p := range existing {
		if p.Upload != nil && p.Upload.Folder == folder {
			return domain.Project{}, domain.NewError(domain.ErrConflict, "ALREADY_EXISTS", "a folder with this name is already added",
				"Open it from the project list and use \"Scan folder again\" to update it.")
		}
	}
	root, err := s.reposRoot()
	if err != nil {
		return domain.Project{}, err
	}
	dest := filepath.Join(root, dirSlug(folder)+"-"+randHex(4))
	s.log.Info("scanning local project", "files", len(files), "skipped", skipped)
	if err := s.writeUpload(dest, files); err != nil {
		_ = os.RemoveAll(dest)
		return domain.Project{}, wrapInternal("save scanned files", err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = folder
	}
	p, err := s.importProject(ctx, ImportInput{Path: dest, Name: name})
	if err != nil {
		_ = os.RemoveAll(dest)
		return domain.Project{}, err
	}
	p.Upload = &domain.UploadInfo{Folder: folder, ScannedAt: time.Now().UTC()}
	if err := s.store.UpdateProject(ctx, p); err != nil {
		_ = s.store.DeleteProject(ctx, p.ID)
		_ = os.RemoveAll(dest)
		return domain.Project{}, wrapInternal("save scan", err)
	}
	return s.store.GetProject(ctx, p.ID)
}

// RescanProject replaces a scanned project's files with a fresh scan of the
// folder and re-analyzes it. Environments, values and settings are kept. The
// old copy is replaced only after the new one is complete.
func (s *Service) RescanProject(ctx context.Context, id int64, in UploadInput) (domain.Project, error) {
	done, err := s.beginUpload()
	if err != nil {
		return domain.Project{}, err
	}
	defer done()

	p, err := s.store.GetProject(ctx, id)
	if err != nil {
		return p, err
	}
	if p.Upload == nil {
		return p, domain.NewError(domain.ErrUnprocessable, "NOT_A_LOCAL_SCAN", "this project wasn't scanned from your computer",
			"Only projects added with \"Scan a folder on my computer\" can be scanned again.")
	}
	files, skipped, err := s.cleanUpload(in.Files)
	if err != nil {
		return p, err
	}
	root, err := s.reposRoot()
	if err != nil {
		return p, err
	}
	if !within(root, p.Path) || p.Path == root {
		return p, domain.NewError(domain.ErrForbidden, "PATH_NOT_ALLOWED", "this project is outside your workspace", "")
	}
	tmp := p.Path + ".scan-" + randHex(4)
	s.log.Info("rescanning local project", "project", p.ID, "files", len(files), "skipped", skipped)
	if err := s.writeUpload(tmp, files); err != nil {
		_ = os.RemoveAll(tmp)
		return p, wrapInternal("save scanned files", err)
	}
	old := p.Path + ".old-" + randHex(4)
	if err := os.Rename(p.Path, old); err != nil {
		_ = os.RemoveAll(tmp)
		return p, wrapInternal("replace project files", err)
	}
	if err := os.Rename(tmp, p.Path); err != nil {
		_ = os.Rename(old, p.Path) // put the previous copy back
		_ = os.RemoveAll(tmp)
		return p, wrapInternal("replace project files", err)
	}
	_ = os.RemoveAll(old)
	if folder := folderName(in.Folder); folder != "" {
		p.Upload.Folder = folder
	}
	p.Upload.ScannedAt = time.Now().UTC()
	if err := s.store.UpdateProject(ctx, p); err != nil {
		return p, wrapInternal("save scan", err)
	}
	if _, err := s.analyze(ctx, id); err != nil {
		return p, err
	}
	return s.store.GetProject(ctx, id)
}

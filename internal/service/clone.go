package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/gitclone"
)

// CloneInput is the body of POST /api/projects/clone.
type CloneInput struct {
	URL   string `json:"url"`
	Ref   string `json:"ref"`
	Name  string `json:"name"`
	Token string `json:"token"` // used for this request only, never stored or logged
}

// SyncInput is the body of POST /api/projects/{id}/sync.
type SyncInput struct {
	Token string `json:"token"`
}

// reposRoot is the person's own folder for cloned projects (the only allowed root).
func (s *Service) reposRoot() (string, error) {
	if len(s.opts.AllowedRoots) == 0 {
		return "", errors.New("team mode has no clone folder configured")
	}
	return s.opts.AllowedRoots[0], nil
}

func errTeamOnly() error {
	return domain.NewError(domain.ErrForbidden, "CLONE_UNAVAILABLE",
		"Adding projects from git is only available on the team server", "Run DevTakeoff locally and pick a folder instead.")
}

// beginClone checks the preconditions shared by clone and sync and takes the
// per-person clone lock. The caller must call the returned func when done.
func (s *Service) beginClone() (func(), error) {
	if !s.Team() {
		return nil, errTeamOnly()
	}
	if s.opts.Cloner == nil {
		return nil, domain.NewError(domain.ErrUnavailable, "GIT_UNAVAILABLE", "git is not set up on this server", "Ask the DevTakeoff admins.")
	}
	if err := s.opts.Cloner.Available(); err != nil {
		return nil, mapCloneErr(err)
	}
	if !s.cloneMu.TryLock() {
		return nil, domain.NewError(domain.ErrRateLimited, "CLONE_BUSY", "You already have a download running", "Wait for it to finish, then try again.")
	}
	return s.cloneMu.Unlock, nil
}

// CloneProject downloads a git repository into the person's own folder,
// imports it and runs the first analysis.
func (s *Service) CloneProject(ctx context.Context, in CloneInput) (domain.Project, error) {
	done, err := s.beginClone()
	if err != nil {
		return domain.Project{}, err
	}
	defer done()

	repo, err := s.opts.Cloner.Parse(in.URL)
	if err != nil {
		return domain.Project{}, mapCloneErr(err)
	}
	ref := strings.TrimSpace(in.Ref)
	if err := gitclone.ValidateRef(ref); err != nil {
		return domain.Project{}, mapCloneErr(err)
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
		if p.Repo != nil && p.Repo.URL == repo.URL && p.Repo.Ref == ref {
			return domain.Project{}, domain.NewError(domain.ErrConflict, "ALREADY_EXISTS", "this repository is already added", "Open it from the project list, or use Sync to update it.")
		}
	}
	root, err := s.reposRoot()
	if err != nil {
		return domain.Project{}, err
	}
	dest := filepath.Join(root, repo.Name+"-"+randHex(4))
	s.log.Info("cloning project", "repo", repo.URL, "ref", ref)
	if err := s.opts.Cloner.Clone(ctx, repo, ref, in.Token, dest); err != nil {
		return domain.Project{}, mapCloneErr(err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = repo.Name
	}
	p, err := s.importProject(ctx, ImportInput{Path: dest, Name: name})
	if err != nil {
		_ = os.RemoveAll(dest)
		return domain.Project{}, err
	}
	p.Repo = &domain.RepoInfo{URL: repo.URL, Ref: ref, SyncedAt: time.Now().UTC()}
	if err := s.store.UpdateProject(ctx, p); err != nil {
		_ = s.store.DeleteProject(ctx, p.ID)
		_ = os.RemoveAll(dest)
		return domain.Project{}, wrapInternal("save repository", err)
	}
	return s.store.GetProject(ctx, p.ID)
}

// SyncProject downloads the repository again and re-analyzes the project.
// The old copy is replaced only after the new one is complete.
func (s *Service) SyncProject(ctx context.Context, id int64, in SyncInput) (domain.Project, error) {
	done, err := s.beginClone()
	if err != nil {
		return domain.Project{}, err
	}
	defer done()

	p, err := s.store.GetProject(ctx, id)
	if err != nil {
		return p, err
	}
	if p.Repo == nil {
		return p, domain.NewError(domain.ErrUnprocessable, "NOT_A_CLONE", "this project wasn't added from git", "Only projects cloned from a repository can be synced.")
	}
	repo, err := s.opts.Cloner.Parse(p.Repo.URL)
	if err != nil {
		return p, mapCloneErr(err)
	}
	root, err := s.reposRoot()
	if err != nil {
		return p, err
	}
	if !within(root, p.Path) || p.Path == root {
		return p, domain.NewError(domain.ErrForbidden, "PATH_NOT_ALLOWED", "this project is outside your workspace", "")
	}
	tmp := p.Path + ".sync-" + randHex(4)
	s.log.Info("syncing project", "project", p.ID, "repo", repo.URL, "ref", p.Repo.Ref)
	if err := s.opts.Cloner.Clone(ctx, repo, p.Repo.Ref, in.Token, tmp); err != nil {
		return p, mapCloneErr(err)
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
	p.Repo.SyncedAt = time.Now().UTC()
	if err := s.store.UpdateProject(ctx, p); err != nil {
		return p, wrapInternal("save repository", err)
	}
	if _, err := s.analyze(ctx, id); err != nil {
		return p, err
	}
	return s.store.GetProject(ctx, id)
}

// removeClone deletes a cloned project's folder, only ever inside the person's
// own clone root.
func (s *Service) removeClone(path string) {
	root, err := s.reposRoot()
	if err != nil || path == "" || path == root || !within(root, path) {
		return
	}
	if err := os.RemoveAll(path); err != nil {
		s.log.Warn("remove cloned project files", "err", err)
	}
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// mapCloneErr translates clone failures into API errors.
func mapCloneErr(err error) error {
	var ce *gitclone.Error
	if !errors.As(err, &ce) {
		return err // context cancellation and internal failures keep their own handling
	}
	switch ce.Kind {
	case gitclone.KindInvalid:
		return domain.NewError(domain.ErrInvalid, "INVALID_URL", ce.Msg, "Example: https://github.com/your-org/your-repo")
	case gitclone.KindHost:
		return domain.NewError(domain.ErrInvalid, "GIT_HOST_NOT_ALLOWED", ce.Msg, "")
	case gitclone.KindBusy:
		return domain.NewError(domain.ErrRateLimited, "CLONE_BUSY", ce.Msg, "Try again in a minute.")
	case gitclone.KindUnavailable:
		return domain.NewError(domain.ErrUnavailable, "GIT_UNAVAILABLE", ce.Msg, "Ask the DevTakeoff admins.")
	case gitclone.KindAuth:
		return domain.NewError(domain.ErrUnprocessable, "CLONE_FAILED", ce.Msg, "Create a read-only personal access token for this repository and paste it in the token field.")
	case gitclone.KindNotFound:
		return domain.NewError(domain.ErrUnprocessable, "CLONE_FAILED", ce.Msg, "")
	case gitclone.KindTooLarge:
		return domain.NewError(domain.ErrUnprocessable, "CLONE_FAILED", ce.Msg, "Add a smaller repository or one service of a monorepo.")
	case gitclone.KindTimeout:
		return domain.NewError(domain.ErrUnprocessable, "CLONE_FAILED", ce.Msg, "Try again later.")
	}
	return domain.NewError(domain.ErrUnprocessable, "CLONE_FAILED", ce.Msg, "")
}

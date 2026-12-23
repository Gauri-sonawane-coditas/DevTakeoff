package service

import (
	"errors"
	"os"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/release"
)

// Install script kinds.
const (
	ScriptShell      = "sh"
	ScriptPowerShell = "ps1"
)

func (s *Service) releases() *release.Dir { return release.New(s.opts.ReleaseDir) }

func errDownloadNotFound() error {
	return domain.NewError(domain.ErrNotFound, "NOT_FOUND", "no such download", "")
}

// publicBaseURL is PublicURL when set, otherwise the request's own base URL.
func (s *Service) publicBaseURL(requestBaseURL string) (string, error) {
	if s.opts.PublicURL != "" {
		return release.NormalizeBaseURL(s.opts.PublicURL)
	}
	return release.NormalizeBaseURL(requestBaseURL)
}

// installInfo describes how to install DevTakeoff. Never fails: when the
// release directory is missing or unreadable, Available is false.
func (s *Service) installInfo(requestBaseURL string) domain.InstallInfo {
	info := domain.InstallInfo{Version: s.opts.Version, Downloads: []domain.Download{}}
	if s.opts.RepoURL != "" {
		repo := s.opts.RepoURL
		info.RepoURL = &repo
	}
	rel := s.releases()
	if !rel.Enabled() {
		return info
	}
	entries, err := rel.Entries()
	if err != nil || len(entries) == 0 {
		if err != nil && !errors.Is(err, release.ErrNotFound) {
			s.log.Warn("release directory unreadable", "err", err)
		}
		return info
	}
	base, err := s.publicBaseURL(requestBaseURL)
	if err != nil {
		return info
	}
	unix, windows := false, false
	for _, e := range entries {
		if e.OS == "" {
			continue
		}
		info.Downloads = append(info.Downloads, domain.Download{
			OS: e.OS, Arch: e.Arch, File: e.Name, Size: e.Size, SHA256: e.SHA256, URL: base + "/download/" + e.Name,
		})
		switch {
		case e.OS == "windows" && e.Arch == "amd64":
			windows = true
		case e.OS == "linux" || e.OS == "darwin":
			unix = true
		}
	}
	if len(info.Downloads) == 0 {
		return info
	}
	info.Available = true
	info.BaseURL = &base
	if unix {
		cmd := release.UnixCommand(base)
		info.UnixCommand = &cmd
	}
	if windows {
		cmd := release.WindowsCommand(base)
		info.WindowsCommand = &cmd
	}
	return info
}

// OpenDownload opens a release file listed in SHA256SUMS (or SHA256SUMS
// itself). The caller closes the file. Anything else is NOT_FOUND.
func (s *Service) OpenDownload(name string) (*os.File, os.FileInfo, error) {
	f, st, err := s.releases().Open(name)
	if err != nil {
		if !errors.Is(err, release.ErrNotFound) {
			s.log.Warn("release download failed", "err", err)
		}
		return nil, nil, errDownloadNotFound()
	}
	return f, st, nil
}

// InstallScript renders the shell ("sh") or PowerShell ("ps1") installer.
// NOT_FOUND when no release directory is configured.
func (s *Service) InstallScript(kind, requestBaseURL string) ([]byte, error) {
	if !s.releases().Enabled() {
		return nil, errDownloadNotFound()
	}
	base, err := s.publicBaseURL(requestBaseURL)
	if err != nil {
		return nil, domain.Invalid("cannot build the install script for this address",
			"Set LAB_URL to the public https:// address of this server.")
	}
	switch kind {
	case ScriptShell:
		return release.ShellScript(base)
	case ScriptPowerShell:
		return release.PowerShellScript(base)
	}
	return nil, errDownloadNotFound()
}

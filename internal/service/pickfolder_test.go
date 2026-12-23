package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func pickerService(t *testing.T, mode string, pick func(context.Context, string) (string, error)) *Service {
	t.Helper()
	return &Service{opts: Options{Mode: mode, PickFolder: pick}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestPickFolderReturnsResolvedPath(t *testing.T) {
	dir := t.TempDir()
	var gotStart string
	s := pickerService(t, domain.ModeLocal, func(_ context.Context, start string) (string, error) {
		gotStart = start
		return dir, nil
	})
	res, err := s.PickFolder(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(dir)
	if res.Path != real || res.Cancelled {
		t.Fatalf("got %+v, want path %s", res, real)
	}
	if gotStart != dir {
		t.Fatalf("dialog should open at the typed path, got %q", gotStart)
	}
}

func TestPickFolderCancelled(t *testing.T) {
	s := pickerService(t, domain.ModeLocal, func(context.Context, string) (string, error) { return "", errPickCancelled })
	res, err := s.PickFolder(context.Background(), "")
	if err != nil || !res.Cancelled || res.Path != "" {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestPickFolderUnavailableAndHosted(t *testing.T) {
	s := pickerService(t, domain.ModeLocal, func(context.Context, string) (string, error) { return "", errors.New("no display") })
	_, err := s.PickFolder(context.Background(), "")
	var de *domain.Error
	if !errors.As(err, &de) || de.Code != "PICKER_UNAVAILABLE" {
		t.Fatalf("want PICKER_UNAVAILABLE, got %v", err)
	}
	h := pickerService(t, domain.ModeHosted, func(context.Context, string) (string, error) { return os.TempDir(), nil })
	if _, err := h.PickFolder(context.Background(), ""); err == nil {
		t.Fatal("hosted mode must refuse the picker")
	}
}

func TestPickFolderRejectsOutsideAllowedRoots(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	s := pickerService(t, domain.ModeLocal, func(context.Context, string) (string, error) { return other, nil })
	s.opts.AllowedRoots = []string{root}
	_, err := s.PickFolder(context.Background(), "")
	var de *domain.Error
	if !errors.As(err, &de) || de.Code != "PATH_NOT_ALLOWED" {
		t.Fatalf("want PATH_NOT_ALLOWED, got %v", err)
	}
}

func TestCollectPickerExitCodes(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	if _, err := collectPicker(exec.Command("sh", "-c", "exit 1")); !errors.Is(err, errPickCancelled) {
		t.Fatalf("exit 1 should be a cancel, got %v", err)
	}
	if _, err := collectPicker(exec.Command("sh", "-c", "echo boom >&2; exit 2")); err == nil || errors.Is(err, errPickCancelled) {
		t.Fatalf("exit 2 should be a failure, got %v", err)
	}
	got, err := collectPicker(exec.Command("sh", "-c", "echo /tmp/x/"))
	if err != nil || got != "/tmp/x" {
		t.Fatalf("got %q, %v", got, err)
	}
}

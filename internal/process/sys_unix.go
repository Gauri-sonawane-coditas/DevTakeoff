//go:build !windows

package process

import (
	"errors"
	"os/exec"
	"syscall"
)

// setSysProcAttr puts the child in its own process group so the whole tree
// can be signalled without touching anything DevTakeoff did not start.
func setSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// terminateGroup sends SIGTERM to the process group pgid.
func terminateGroup(cmd *exec.Cmd, pgid int) error {
	return signalGroup(pgid, syscall.SIGTERM)
}

// killGroup sends SIGKILL to the process group pgid.
func killGroup(cmd *exec.Cmd, pgid int) error {
	return signalGroup(pgid, syscall.SIGKILL)
}

func signalGroup(pgid int, sig syscall.Signal) error {
	if pgid <= 1 {
		return errors.New("refusing to signal invalid process group")
	}
	err := syscall.Kill(-pgid, sig)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

// groupAlive reports whether any process of group pgid still exists.
func groupAlive(pgid int) bool {
	if pgid <= 1 {
		return false
	}
	return syscall.Kill(-pgid, 0) == nil
}

// signalOf returns the signal number that terminated the process, if any.
func signalOf(ee *exec.ExitError) (int, bool) {
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return int(ws.Signal()), true
	}
	return 0, false
}

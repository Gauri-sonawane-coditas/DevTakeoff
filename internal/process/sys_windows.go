//go:build windows

package process

import (
	"os/exec"
	"syscall"
)

// setSysProcAttr creates a new process group on Windows.
func setSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// terminateGroup has no graceful equivalent for arbitrary console processes
// on Windows; fall back to killing the started process.
func terminateGroup(cmd *exec.Cmd, pgid int) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}

// killGroup kills the started process (child processes may survive on Windows).
func killGroup(cmd *exec.Cmd, pgid int) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}

// groupAlive is not tracked on Windows.
func groupAlive(pgid int) bool { return false }

// signalOf is not applicable on Windows.
func signalOf(ee *exec.ExitError) (int, bool) { return 0, false }

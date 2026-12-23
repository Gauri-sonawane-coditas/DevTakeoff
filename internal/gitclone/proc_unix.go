//go:build unix

package gitclone

import (
	"os/exec"
	"syscall"
)

// setProcessGroup puts git and its helpers (git-remote-https) in one process
// group so a timeout kills the whole tree.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

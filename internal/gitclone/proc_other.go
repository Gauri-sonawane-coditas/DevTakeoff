//go:build !unix

package gitclone

import "os/exec"

func setProcessGroup(*exec.Cmd) {}

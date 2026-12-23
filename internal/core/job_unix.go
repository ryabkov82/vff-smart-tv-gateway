//go:build !windows

package core

import (
	"os/exec"
	"syscall"
)

type jobHandle struct{}

func configureCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

func attachJob(cmd *exec.Cmd) (jobHandle, error) { return jobHandle{}, nil }

func closeJob(jobHandle) {}

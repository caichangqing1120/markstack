//go:build !windows

package childprocess

import (
	"os/exec"
	"syscall"
)

func Start(command *exec.Cmd) (func(), error) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		return nil, err
	}
	return func() { syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }, nil
}

//go:build darwin || linux

package mcpserver

import (
	"errors"
	"os"
	"syscall"
)

func processAlive(pid int) bool {
	if !validPID(pid) {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func lockGuard(file *os.File) error {
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func unlockGuard(file *os.File) { syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }

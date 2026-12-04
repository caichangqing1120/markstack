package mcpserver

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	lockFileEx          = kernel32.NewProc("LockFileEx")
	unlockFileEx        = kernel32.NewProc("UnlockFileEx")
	getProcessExit      = kernel32.NewProc("GetExitCodeProcess")
	waitForSingleObject = kernel32.NewProc("WaitForSingleObject")
)

func processAlive(pid int) bool {
	if !validPID(pid) {
		return false
	}
	const (
		synchronize                    = 0x00100000
		processQueryLimitedInformation = 0x1000
		waitTimeout                    = 0x00000102
		stillActive                    = 259
	)
	if handle, err := syscall.OpenProcess(synchronize, false, uint32(pid)); err == nil {
		defer syscall.CloseHandle(handle)
		state, _, _ := waitForSingleObject.Call(uintptr(handle), 0)
		return state == waitTimeout
	} else if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return false
	}
	handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return errors.Is(err, syscall.ERROR_ACCESS_DENIED)
	}
	defer syscall.CloseHandle(handle)
	var code uint32
	success, _, _ := getProcessExit.Call(uintptr(handle), uintptr(unsafe.Pointer(&code)))
	return success != 0 && code == stillActive
}

func lockGuard(file *os.File) error {
	var offset syscall.Overlapped
	const lockfileExclusiveLock = 2
	success, _, err := lockFileEx.Call(file.Fd(), lockfileExclusiveLock, 0, 1, 0, uintptr(unsafe.Pointer(&offset)))
	if success == 0 {
		return err
	}
	return nil
}

func unlockGuard(file *os.File) {
	var offset syscall.Overlapped
	unlockFileEx.Call(file.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&offset)))
}

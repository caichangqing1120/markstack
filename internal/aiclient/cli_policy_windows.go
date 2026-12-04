package aiclient

import (
	"errors"
	"syscall"
)

func claudeRegistryPolicyPresent() bool {
	key, err := syscall.UTF16PtrFromString(`SOFTWARE\Policies\ClaudeCode`)
	if err != nil {
		return true
	}
	for _, scope := range []syscall.Handle{syscall.HKEY_LOCAL_MACHINE, syscall.HKEY_CURRENT_USER} {
		for _, view := range []uint32{syscall.KEY_WOW64_64KEY, syscall.KEY_WOW64_32KEY} {
			var handle syscall.Handle
			err := syscall.RegOpenKeyEx(scope, key, 0, syscall.KEY_QUERY_VALUE|view, &handle)
			if err == nil {
				syscall.RegCloseKey(handle)
				return true
			}
			if !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
				return true
			}
		}
	}
	return false
}

package main

import "syscall"

var getCurrentThreadID = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId")

func currentUIThreadID() uint64 {
	id, _, _ := getCurrentThreadID.Call()
	return uint64(id)
}

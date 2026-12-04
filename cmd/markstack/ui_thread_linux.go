package main

import "syscall"

func currentUIThreadID() uint64 {
	return uint64(syscall.Gettid())
}

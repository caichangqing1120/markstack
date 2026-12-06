//go:build windows

package main

import (
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32DLL               = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL             = windows.NewLazySystemDLL("kernel32.dll")
	procRegClipFmt          = user32DLL.NewProc("RegisterClipboardFormatW")
	procOpenClipboard       = user32DLL.NewProc("OpenClipboard")
	procCloseClipboard      = user32DLL.NewProc("CloseClipboard")
	procGetClipboardData    = user32DLL.NewProc("GetClipboardData")
	procIsClipboardFmtAvail = user32DLL.NewProc("IsClipboardFormatAvailable")
	procGlobalLock          = kernel32DLL.NewProc("GlobalLock")
	procGlobalUnlock        = kernel32DLL.NewProc("GlobalUnlock")
	procGlobalSize          = kernel32DLL.NewProc("GlobalSize")
	procRtlMoveMemory       = kernel32DLL.NewProc("RtlMoveMemory")
)

func osReadClipboardHTML() string {
	if os.Getenv("VIVA_HEADLESS") != "" || testing.Testing() {
		return ""
	}
	fmtName, err := windows.UTF16PtrFromString("HTML Format")
	if err != nil {
		return ""
	}
	fmtID, _, _ := procRegClipFmt.Call(uintptr(unsafe.Pointer(fmtName)))
	if fmtID == 0 {
		return ""
	}
	avail, _, _ := procIsClipboardFmtAvail.Call(fmtID)
	if avail == 0 {
		return ""
	}
	opened, _, _ := procOpenClipboard.Call(0)
	if opened == 0 {
		return ""
	}
	defer procCloseClipboard.Call()
	handle, _, _ := procGetClipboardData.Call(fmtID)
	if handle == 0 {
		return ""
	}
	size, _, _ := procGlobalSize.Call(handle)
	if size == 0 || size > 4<<20 {
		return ""
	}
	ptr, _, _ := procGlobalLock.Call(handle)
	if ptr == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(handle)
	buf := make([]byte, size)
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, size)
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

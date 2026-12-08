//go:build windows

package fswatch

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (w *Watcher) startBackend(ctx context.Context, raw chan Event) string {
	pathPtr, err := windows.UTF16PtrFromString(w.root)
	if err != nil {
		w.wg.Add(1)
		go w.runPollLoop(ctx, raw, nil, w.opts.PollInterval)
		return "poll"
	}
	handle, err := windows.CreateFile(
		pathPtr,
		windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		w.wg.Add(1)
		go w.runPollLoop(ctx, raw, nil, w.opts.PollInterval)
		return "poll"
	}
	eventHandle, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(handle)
		w.wg.Add(1)
		go w.runPollLoop(ctx, raw, nil, w.opts.PollInterval)
		return "poll"
	}
	w.wg.Add(1)
	go w.runRDCW(ctx, handle, eventHandle, raw)
	return "rdcw"
}

func (w *Watcher) runRDCW(ctx context.Context, handle, eventHandle windows.Handle, raw chan Event) {
	defer w.wg.Done()
	// Register Unpin before CloseHandle so LIFO order closes the handles before unpinning
	// the heap buffers passed to asynchronous ReadDirectoryChanges.
	var pinner runtime.Pinner
	defer pinner.Unpin()
	defer windows.CloseHandle(eventHandle)
	defer windows.CloseHandle(handle)

	const filter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE
	buf := make([]byte, 64<<10)
	ov := new(windows.Overlapped)
	returned := new(uint32)
	pinner.Pin(&buf[0])
	pinner.Pin(ov)
	pinner.Pin(returned)

	for {
		if ctx.Err() != nil {
			return
		}
		_ = windows.ResetEvent(eventHandle)
		*ov = windows.Overlapped{HEvent: eventHandle}
		*returned = 0
		err := windows.ReadDirectoryChanges(handle, &buf[0], uint32(len(buf)), true, filter, returned, ov, 0)
		if err != nil && err != windows.ERROR_IO_PENDING {
			emitRaw(ctx, raw, Event{Overflow: true})
			w.wg.Add(1)
			go w.runPollLoop(ctx, raw, nil, w.opts.PollInterval)
			return
		}
		w.markReady()
		for {
			waitRes, _ := windows.WaitForSingleObject(eventHandle, 150)
			if waitRes == windows.WAIT_OBJECT_0 {
				break
			}
			if ctx.Err() != nil {
				cancelErr := windows.CancelIoEx(handle, ov)
				if cancelErr == nil || !errors.Is(cancelErr, windows.ERROR_NOT_FOUND) {
					// Wait for the kernel to finish canceling the IRP before unpinning ov/buf.
					_ = windows.GetOverlappedResult(handle, ov, returned, true)
				}
				return
			}
		}
		if err := windows.GetOverlappedResult(handle, ov, returned, true); err != nil {
			if ctx.Err() != nil {
				return
			}
			emitRaw(ctx, raw, Event{Overflow: true})
			continue
		}
		nBytes := *returned
		if nBytes == 0 {
			emitRaw(ctx, raw, Event{Overflow: true})
			continue
		}
		offset := uint32(0)
		for offset < nBytes {
			info := (*windows.FileNotifyInformation)(unsafe.Pointer(&buf[offset]))
			nameSlice := unsafe.Slice(&info.FileName, info.FileNameLength/2)
			relSlash := filepath.ToSlash(windows.UTF16ToString(nameSlice))
			if relSlash != "" && !skipRelativePath(relSlash) {
				emitRaw(ctx, raw, Event{RelSlash: relSlash})
			}
			if info.NextEntryOffset == 0 {
				break
			}
			offset += info.NextEntryOffset
		}
	}
}

func skipRelativePath(relSlash string) bool {
	parts := strings.Split(relSlash, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ".") {
			return true
		}
		if i < len(parts)-1 && ShouldSkipDir(part) {
			return true
		}
	}
	return false
}

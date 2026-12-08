//go:build linux

package fswatch

import (
	"bytes"
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// maxInotifyDirWatches caps per-watcher Linux inotify descriptors so opening a huge tree
// falls back gracefully to polling instead of exhausting global fs.inotify.max_user_watches.
const maxInotifyDirWatches = 4096

func (w *Watcher) startBackend(ctx context.Context, raw chan Event) string {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		w.wg.Add(1)
		go w.runPollLoop(ctx, raw, nil, w.opts.PollInterval)
		return "poll"
	}
	w.wg.Add(1)
	go w.runInotify(ctx, fd, raw)
	return "inotify"
}

func (w *Watcher) runInotify(ctx context.Context, fd int, raw chan Event) {
	defer w.wg.Done()
	defer unix.Close(fd)

	const mask = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MODIFY | unix.IN_CLOSE_WRITE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF
	wdToDir := make(map[int]string, 64)
	dirToWD := make(map[string]int, 64)
	limitHit := false

	addDir := func(dir string) {
		if _, ok := dirToWD[dir]; ok {
			return
		}
		if len(dirToWD) >= maxInotifyDirWatches {
			limitHit = true
			return
		}
		wd, err := unix.InotifyAddWatch(fd, dir, mask)
		if err != nil {
			if err == unix.ENOSPC || err == unix.EMFILE {
				limitHit = true
			}
			return
		}
		if prevDir, existed := wdToDir[wd]; existed && prevDir != dir {
			if dirToWD[prevDir] == wd {
				delete(dirToWD, prevDir)
			}
		}
		wdToDir[wd] = dir
		dirToWD[dir] = wd
	}

	addTree := func(start string) {
		_ = filepath.WalkDir(start, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil || limitHit {
				return fs.SkipAll
			}
			if err != nil || !d.IsDir() {
				return nil
			}
			if p != w.root && (ShouldSkipDir(d.Name()) || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			addDir(p)
			return nil
		})
	}
	addTree(w.root)

	if limitHit {
		w.wg.Add(1)
		go w.runPollLoop(ctx, raw, nil, w.opts.PollInterval)
		return
	}
	w.markReady()

	buf := make([]byte, 64<<10)
	pollFds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := unix.Poll(pollFds, 200)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}
		if n <= 0 {
			continue
		}
		readN, err := unix.Read(fd, buf)
		if err != nil || readN <= 0 {
			continue
		}
		offset := 0
		for offset+unix.SizeofInotifyEvent <= readN {
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[offset]))
			offset += unix.SizeofInotifyEvent
			nameBytes := buf[offset:min(readN, offset+int(ev.Len))]
			offset += int(ev.Len)
			if ev.Mask&unix.IN_Q_OVERFLOW != 0 {
				emitRaw(ctx, raw, Event{Overflow: true})
				continue
			}
			if ev.Mask&unix.IN_IGNORED != 0 {
				dropWatchMapping(wdToDir, dirToWD, int(ev.Wd))
				continue
			}
			if idx := bytes.IndexByte(nameBytes, 0); idx >= 0 {
				nameBytes = nameBytes[:idx]
			}
			name := string(nameBytes)
			if strings.HasPrefix(name, ".") {
				continue
			}
			dir, ok := wdToDir[int(ev.Wd)]
			if !ok {
				continue
			}
			full := dir
			if name != "" {
				full = filepath.Join(dir, name)
			}
			if ev.Mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 && ev.Mask&unix.IN_ISDIR != 0 {
				if !ShouldSkipDir(name) {
					addTree(full)
					if limitHit {
						emitRaw(ctx, raw, Event{Overflow: true})
						w.wg.Add(1)
						go w.runPollLoop(ctx, raw, nil, w.opts.PollInterval)
						return
					}
				}
			}
			if rel, relErr := filepath.Rel(w.root, full); relErr == nil && rel != "." {
				emitRaw(ctx, raw, Event{RelSlash: filepath.ToSlash(rel)})
			}
		}
	}
}

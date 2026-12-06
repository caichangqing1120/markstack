//go:build darwin

package fswatch

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const maxKqueueDirWatches = 2048

func (w *Watcher) startBackend(ctx context.Context, raw chan Event) string {
	wake := make(chan struct{}, 1)
	interval := w.opts.PollInterval
	if interval > 500*time.Millisecond {
		interval = 500 * time.Millisecond
	}
	kq, err := syscall.Kqueue()
	if err != nil {
		w.wg.Add(1)
		go w.runPollLoop(ctx, raw, nil, interval)
		return "poll"
	}

	w.wg.Add(2)
	go w.runKqueueDirs(ctx, kq, wake)
	go w.runPollLoop(ctx, raw, wake, interval)
	return "kqueue+scan"
}

func (w *Watcher) runKqueueDirs(ctx context.Context, kq int, wake chan<- struct{}) {
	defer w.wg.Done()
	watched := make(map[string]int, 64)
	defer func() {
		for _, fd := range watched {
			_ = syscall.Close(fd)
		}
		_ = syscall.Close(kq)
	}()

	addDir := func(dir string) {
		if _, ok := watched[dir]; ok || len(watched) >= maxKqueueDirWatches {
			return
		}
		fd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
		if err != nil {
			return
		}
		ev := syscall.Kevent_t{
			Ident:  uint64(fd),
			Filter: syscall.EVFILT_VNODE,
			Flags:  syscall.EV_ADD | syscall.EV_CLEAR,
			Fflags: syscall.NOTE_WRITE | syscall.NOTE_DELETE | syscall.NOTE_RENAME | syscall.NOTE_EXTEND | syscall.NOTE_ATTRIB,
		}
		if _, err := syscall.Kevent(kq, []syscall.Kevent_t{ev}, nil, nil); err != nil {
			_ = syscall.Close(fd)
			return
		}
		watched[dir] = fd
	}

	syncDirs := func() {
		_ = filepath.WalkDir(w.root, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil || len(watched) >= maxKqueueDirWatches {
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
	syncDirs()

	events := make([]syscall.Kevent_t, 64)
	timeout := syscall.NsecToTimespec(int64(150 * time.Millisecond))
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := syscall.Kevent(kq, nil, events, &timeout)
		if err != nil {
			if err == syscall.EINTR {
				continue
			}
			return
		}
		if n > 0 {
			syncDirs()
			select {
			case wake <- struct{}{}:
			default:
			}
		}
	}
}

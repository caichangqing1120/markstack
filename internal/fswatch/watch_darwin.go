//go:build darwin

package fswatch

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	maxKqueueDirWatches = 2048
	minKqueueSyncGap    = 500 * time.Millisecond
	maxKqueueSyncGap    = 10 * time.Second
)

func (w *Watcher) startBackend(ctx context.Context, raw chan Event) string {
	wake := make(chan struct{}, 1)
	interval := w.opts.PollInterval
	kq, err := unix.Kqueue()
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
	fdToDir := make(map[int]string, 64)
	defer func() {
		for fd := range fdToDir {
			_ = unix.Close(fd)
		}
		_ = unix.Close(kq)
	}()

	dropFD := func(fd int) {
		if _, removed := dropWatchMapping(fdToDir, watched, fd); removed {
			_ = unix.Close(fd)
		}
	}

	addDir := func(dir string) bool {
		if _, ok := watched[dir]; ok || len(watched) >= maxKqueueDirWatches {
			return false
		}
		fd, err := unix.Open(dir, unix.O_EVTONLY|unix.O_CLOEXEC, 0)
		if err != nil {
			return false
		}
		ev := unix.Kevent_t{
			Ident:  uint64(fd),
			Filter: unix.EVFILT_VNODE,
			Flags:  unix.EV_ADD | unix.EV_CLEAR,
			Fflags: unix.NOTE_WRITE | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_EXTEND | unix.NOTE_ATTRIB | unix.NOTE_REVOKE,
		}
		if _, err := unix.Kevent(kq, []unix.Kevent_t{ev}, nil, nil); err != nil {
			_ = unix.Close(fd)
			return false
		}
		watched[dir] = fd
		fdToDir[fd] = dir
		return true
	}

	var lastSyncDur time.Duration
	var lastSyncEnd time.Time
	syncDirs := func() int {
		t0 := time.Now()
		added := 0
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
			if addDir(p) {
				added++
			}
			return nil
		})
		lastSyncDur = time.Since(t0)
		lastSyncEnd = time.Now()
		return added
	}
	_ = syncDirs()

	events := make([]unix.Kevent_t, 64)
	timeout := unix.NsecToTimespec(int64(150 * time.Millisecond))
	pendingSync := false
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := unix.Kevent(kq, nil, events, &timeout)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}
		if n > 0 {
			for i := range n {
				ev := events[i]
				if ev.Fflags&(unix.NOTE_DELETE|unix.NOTE_RENAME|unix.NOTE_REVOKE) != 0 {
					dropFD(int(ev.Ident))
					pendingSync = true
				} else if ev.Fflags&(unix.NOTE_WRITE|unix.NOTE_EXTEND) != 0 {
					pendingSync = true
				}
			}
			select {
			case wake <- struct{}{}:
			default:
			}
		}
		if pendingSync {
			syncGap := min(max(minKqueueSyncGap, 20*lastSyncDur), maxKqueueSyncGap)
			if time.Since(lastSyncEnd) >= syncGap {
				added := syncDirs()
				pendingSync = false
				if added > 0 {
					select {
					case wake <- struct{}{}:
					default:
					}
				}
			}
		}
	}
}

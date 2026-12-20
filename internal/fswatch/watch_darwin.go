//go:build darwin

package fswatch

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

const (
	maxKqueueDirWatches     = 2048
	dirtyDirChannelCap      = 256
	defaultKqueueReconcile  = 30 * time.Second
	overflowKqueueReconcile = 5 * time.Second
)

func darwinReconcileInterval(baseInterval time.Duration, atLimit bool) time.Duration {
	if baseInterval <= 0 {
		baseInterval = defaultPollInterval
	}
	if baseInterval < defaultPollInterval {
		return baseInterval
	}
	if atLimit {
		return min(baseInterval, overflowKqueueReconcile)
	}
	return max(baseInterval, defaultKqueueReconcile)
}

type darwinKqueue struct {
	kq       int
	mu       sync.Mutex
	closed   bool
	watched  map[string]int
	fdToDir  map[int]string
	limitHit atomic.Bool
}

func (dk *darwinKqueue) addDir(dir string) bool {
	dk.mu.Lock()
	defer dk.mu.Unlock()
	if dk.closed {
		return false
	}
	if _, ok := dk.watched[dir]; ok {
		return false
	}
	if len(dk.watched) >= maxKqueueDirWatches {
		dk.limitHit.Store(true)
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
		Fflags: unix.NOTE_WRITE | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_EXTEND | unix.NOTE_ATTRIB | unix.NOTE_LINK | unix.NOTE_REVOKE,
	}
	if _, err := unix.Kevent(dk.kq, []unix.Kevent_t{ev}, nil, nil); err != nil {
		_ = unix.Close(fd)
		return false
	}
	dk.watched[dir] = fd
	dk.fdToDir[fd] = dir
	return true
}

func (dk *darwinKqueue) lookupFD(fd int) (string, bool) {
	dk.mu.Lock()
	dir, ok := dk.fdToDir[fd]
	dk.mu.Unlock()
	return dir, ok
}

func (dk *darwinKqueue) dropFD(fd int) (string, bool) {
	dk.mu.Lock()
	dir, removed := dropWatchMapping(dk.fdToDir, dk.watched, fd)
	if removed {
		_ = unix.Close(fd)
	}
	dk.mu.Unlock()
	return dir, removed
}

func (dk *darwinKqueue) dropSubtree(dirPrefix string) {
	sepPrefix := dirPrefix + string(filepath.Separator)
	dk.mu.Lock()
	var toDrop []int
	for dir, fd := range dk.watched {
		if dir == dirPrefix || strings.HasPrefix(dir, sepPrefix) {
			toDrop = append(toDrop, fd)
		}
	}
	for _, fd := range toDrop {
		if _, removed := dropWatchMapping(dk.fdToDir, dk.watched, fd); removed {
			_ = unix.Close(fd)
		}
	}
	dk.mu.Unlock()
}

func (dk *darwinKqueue) atLimit() bool {
	return dk.limitHit.Load()
}

func (dk *darwinKqueue) closeAll() {
	dk.mu.Lock()
	if dk.closed {
		dk.mu.Unlock()
		return
	}
	dk.closed = true
	for fd := range dk.fdToDir {
		_ = unix.Close(fd)
	}
	clear(dk.fdToDir)
	clear(dk.watched)
	_ = unix.Close(dk.kq)
	dk.mu.Unlock()
}

func (w *Watcher) startBackend(ctx context.Context, raw chan Event) string {
	kq, err := unix.Kqueue()
	if err != nil {
		w.wg.Add(1)
		go w.runPollLoop(ctx, raw, nil, w.opts.PollInterval)
		return "poll"
	}

	dk := &darwinKqueue{
		kq:      kq,
		watched: make(map[string]int, 64),
		fdToDir: make(map[int]string, 64),
	}
	dirtyDirs := make(chan string, dirtyDirChannelCap)
	fullRescan := make(chan struct{}, 1)
	scanDone := make(chan struct{})

	w.wg.Add(2)
	go w.runDarwinKqueueEvents(ctx, dk, dirtyDirs, fullRescan, scanDone)
	go w.runDarwinScanLoop(ctx, dk, raw, dirtyDirs, fullRescan, scanDone)
	return "kqueue+scan"
}

func (w *Watcher) runDarwinKqueueEvents(ctx context.Context, dk *darwinKqueue, dirtyDirs chan<- string, fullRescan chan<- struct{}, scanDone <-chan struct{}) {
	defer w.wg.Done()
	defer func() {
		<-scanDone
		dk.closeAll()
	}()

	enqueueDirty := func(dir string) {
		if dir == "" {
			return
		}
		select {
		case dirtyDirs <- dir:
		default:
			select {
			case fullRescan <- struct{}{}:
			default:
			}
		}
	}

	events := make([]unix.Kevent_t, 64)
	timeout := unix.NsecToTimespec(int64(150 * time.Millisecond))
	rootPrefix := w.root + string(filepath.Separator)
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := unix.Kevent(dk.kq, nil, events, &timeout)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}
		for i := range n {
			ev := events[i]
			fd := int(ev.Ident)
			if ev.Fflags&(unix.NOTE_DELETE|unix.NOTE_RENAME|unix.NOTE_REVOKE) != 0 {
				dir, ok := dk.dropFD(fd)
				if !ok {
					continue
				}
				if dir == w.root {
					enqueueDirty(w.root)
				} else {
					parent := filepath.Dir(dir)
					if parent == w.root || strings.HasPrefix(parent, rootPrefix) {
						enqueueDirty(parent)
					}
				}
				continue
			}
			if dir, ok := dk.lookupFD(fd); ok {
				enqueueDirty(dir)
			}
		}
	}
}

func parentRelDir(relSlash string) string {
	dir := path.Dir(relSlash)
	if dir == "." {
		return ""
	}
	return dir
}

func addDirChild(dirChildren map[string]map[string]struct{}, parentRel, childRel string) {
	children := dirChildren[parentRel]
	if children == nil {
		children = make(map[string]struct{}, 8)
		dirChildren[parentRel] = children
	}
	children[childRel] = struct{}{}
}

func removeDirDescendants(dirRel string, sigs map[string]fileSig, dirChildren map[string]map[string]struct{}, recordChange func(string)) {
	queue := []string{dirRel}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		children := dirChildren[cur]
		delete(dirChildren, cur)
		for childRel := range children {
			oldSig, existed := sigs[childRel]
			delete(sigs, childRel)
			if existed {
				recordChange(childRel)
				if oldSig.isDir {
					queue = append(queue, childRel)
				}
			}
		}
	}
}

func (w *Watcher) scanDarwinFullTree(ctx context.Context, dk *darwinKqueue) (map[string]fileSig, map[string]map[string]struct{}, error) {
	sigs := make(map[string]fileSig, 256)
	dirChildren := make(map[string]map[string]struct{}, 64)
	count := 0
	hitLimit := false

	_ = dk.addDir(w.root)
	if dk.atLimit() {
		hitLimit = true
	}

	err := filepath.WalkDir(w.root, func(p string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil || p == w.root {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if ShouldSkipDir(name) {
				return filepath.SkipDir
			}
		} else if strings.HasPrefix(name, ".") {
			return nil
		}
		count++
		if count > w.opts.MaxEntries {
			return fs.SkipAll
		}
		if count%512 == 0 {
			runtime.Gosched()
		}
		rel, relErr := filepath.Rel(w.root, p)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		parentRel := parentRelDir(relSlash)
		if d.IsDir() {
			dk.addDir(p)
			if dk.atLimit() {
				hitLimit = true
			}
			sigs[relSlash] = fileSig{isDir: true}
			addDirChild(dirChildren, parentRel, relSlash)
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		sigs[relSlash] = fileSig{size: info.Size(), mtime: info.ModTime().UnixNano()}
		addDirChild(dirChildren, parentRel, relSlash)
		return nil
	})
	if err == nil && !hitLimit {
		dk.mu.Lock()
		underLimit := len(dk.watched) < maxKqueueDirWatches
		dk.mu.Unlock()
		if underLimit {
			dk.limitHit.Store(false)
		}
	}
	return sigs, dirChildren, err
}

func (w *Watcher) scanDarwinNewSubtree(
	ctx context.Context,
	dk *darwinKqueue,
	subAbs string,
	sigs map[string]fileSig,
	dirChildren map[string]map[string]struct{},
	recordChange func(string),
) {
	count := 0
	_ = filepath.WalkDir(subAbs, func(p string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil || p == subAbs {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if ShouldSkipDir(name) {
				return filepath.SkipDir
			}
		} else if strings.HasPrefix(name, ".") {
			return nil
		}
		count++
		if count > w.opts.MaxEntries {
			return fs.SkipAll
		}
		if count%512 == 0 {
			runtime.Gosched()
		}
		rel, relErr := filepath.Rel(w.root, p)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		parentRel := parentRelDir(relSlash)
		if d.IsDir() {
			dk.addDir(p)
			nextSig := fileSig{isDir: true}
			oldSig, existed := sigs[relSlash]
			sigs[relSlash] = nextSig
			addDirChild(dirChildren, parentRel, relSlash)
			if !existed || oldSig != nextSig {
				recordChange(relSlash)
			}
			return nil
		}
		info, infoErr := os.Lstat(p)
		if infoErr != nil {
			return nil
		}
		nextSig := fileSig{size: info.Size(), mtime: info.ModTime().UnixNano()}
		oldSig, existed := sigs[relSlash]
		if !existed || oldSig != nextSig {
			sigs[relSlash] = nextSig
			addDirChild(dirChildren, parentRel, relSlash)
			recordChange(relSlash)
		}
		return nil
	})
}

func (w *Watcher) scanDarwinDirtyDir(
	ctx context.Context,
	dk *darwinKqueue,
	dirAbs string,
	sigs map[string]fileSig,
	dirChildren map[string]map[string]struct{},
	raw chan Event,
) {
	relDir := ""
	if dirAbs != w.root {
		rel, err := filepath.Rel(w.root, dirAbs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return
		}
		if rel != "." {
			relDir = filepath.ToSlash(rel)
		}
	}

	w.dirtyDirScanCount.Add(1)

	changed := 0
	overflow := false
	recordChange := func(relSlash string) {
		if overflow {
			return
		}
		changed++
		if changed > w.opts.MaxBatch {
			overflow = true
			emitRaw(ctx, raw, Event{Overflow: true})
			return
		}
		emitRaw(ctx, raw, Event{RelSlash: relSlash})
	}

	entries, err := os.ReadDir(dirAbs)
	if err != nil {
		if os.IsNotExist(err) && relDir != "" {
			dk.dropSubtree(dirAbs)
			parentRel := parentRelDir(relDir)
			if children := dirChildren[parentRel]; children != nil {
				delete(children, relDir)
			}
			if _, existed := sigs[relDir]; existed {
				delete(sigs, relDir)
				recordChange(relDir)
			}
			removeDirDescendants(relDir, sigs, dirChildren, recordChange)
		}
		return
	}

	seen := make(map[string]struct{}, len(entries))
	var newSubdirs []string
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		name := entry.Name()
		if entry.IsDir() {
			if ShouldSkipDir(name) {
				continue
			}
		} else if strings.HasPrefix(name, ".") {
			continue
		}
		childAbs := filepath.Join(dirAbs, name)
		info, statErr := os.Lstat(childAbs)
		if statErr != nil {
			continue
		}
		if info.IsDir() {
			if ShouldSkipDir(name) {
				continue
			}
		} else if strings.HasPrefix(name, ".") {
			continue
		}
		childRel := name
		if relDir != "" {
			childRel = relDir + "/" + name
		}
		seen[childRel] = struct{}{}
		if info.IsDir() {
			nextSig := fileSig{isDir: true}
			oldSig, existed := sigs[childRel]
			sigs[childRel] = nextSig
			addDirChild(dirChildren, relDir, childRel)
			addedWatch := dk.addDir(childAbs)
			if !existed || !oldSig.isDir {
				recordChange(childRel)
				newSubdirs = append(newSubdirs, childAbs)
			} else if addedWatch {
				newSubdirs = append(newSubdirs, childAbs)
			}
			continue
		}
		nextSig := fileSig{size: info.Size(), mtime: info.ModTime().UnixNano()}
		oldSig, existed := sigs[childRel]
		if !existed || oldSig != nextSig {
			sigs[childRel] = nextSig
			addDirChild(dirChildren, relDir, childRel)
			recordChange(childRel)
		}
	}

	if children := dirChildren[relDir]; len(children) > 0 {
		var removed []string
		for childRel := range children {
			if _, ok := seen[childRel]; !ok {
				removed = append(removed, childRel)
			}
		}
		for _, childRel := range removed {
			delete(children, childRel)
			oldSig := sigs[childRel]
			delete(sigs, childRel)
			recordChange(childRel)
			if oldSig.isDir {
				dk.dropSubtree(filepath.Join(w.root, filepath.FromSlash(childRel)))
				removeDirDescendants(childRel, sigs, dirChildren, recordChange)
			}
		}
	}

	for _, subAbs := range newSubdirs {
		if ctx.Err() != nil {
			return
		}
		w.scanDarwinNewSubtree(ctx, dk, subAbs, sigs, dirChildren, recordChange)
	}
}

func (w *Watcher) runDarwinScanLoop(
	ctx context.Context,
	dk *darwinKqueue,
	raw chan Event,
	dirtyDirs <-chan string,
	fullRescan <-chan struct{},
	scanDone chan<- struct{},
) {
	defer w.wg.Done()
	defer close(scanDone)

	t0 := time.Now()
	sigs, dirChildren, _ := w.scanDarwinFullTree(ctx, dk)
	lastScanDur := time.Since(t0)
	lastScanEnd := time.Now()
	w.lastScanNs.Store(int64(lastScanDur))
	w.scanCount.Add(1)
	w.markReady()

	reconcileInterval := darwinReconcileInterval(w.opts.PollInterval, dk.atLimit())
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()

	updateTicker := func() {
		nextInterval := darwinReconcileInterval(w.opts.PollInterval, dk.atLimit())
		if nextInterval != reconcileInterval {
			reconcileInterval = nextInterval
			ticker.Reset(reconcileInterval)
		}
	}

	drainDirtyQueue := func() {
		for {
			select {
			case <-dirtyDirs:
			default:
				return
			}
		}
	}

	doFullReconcile := func() {
		drainDirtyQueue()
		t0 = time.Now()
		nextSigs, nextChildren, err := w.scanDarwinFullTree(ctx, dk)
		lastScanDur = time.Since(t0)
		lastScanEnd = time.Now()
		w.lastScanNs.Store(int64(lastScanDur))
		w.scanCount.Add(1)
		if err == nil {
			diffSignatures(ctx, sigs, nextSigs, raw, w.opts.MaxBatch)
			sigs = nextSigs
			dirChildren = nextChildren
		}
		updateTicker()
	}

	for {
		select {
		case <-ctx.Done():
			return
		case firstDir := <-dirtyDirs:
			batch := make(map[string]struct{}, 8)
			batch[firstDir] = struct{}{}
			overflowed := false
		drainBatch:
			for len(batch) < dirtyDirChannelCap {
				select {
				case d := <-dirtyDirs:
					batch[d] = struct{}{}
				case <-fullRescan:
					overflowed = true
					break drainBatch
				default:
					break drainBatch
				}
			}
			if overflowed {
				emitRaw(ctx, raw, Event{Overflow: true})
				doFullReconcile()
				continue
			}
			for dir := range batch {
				if ctx.Err() != nil {
					return
				}
				w.scanDarwinDirtyDir(ctx, dk, dir, sigs, dirChildren, raw)
			}
			updateTicker()
		case <-fullRescan:
			emitRaw(ctx, raw, Event{Overflow: true})
			doFullReconcile()
		case <-ticker.C:
			if reconcileInterval >= time.Second {
				minGap := max(reconcileInterval, 20*lastScanDur)
				if time.Since(lastScanEnd) < minGap {
					continue
				}
			}
			doFullReconcile()
		}
	}
}

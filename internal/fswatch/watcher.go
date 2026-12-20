package fswatch

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Event describes a workspace filesystem change relative to the watched root.
// When Overflow is true, the watcher coalesced more paths than MaxBatch (or the
// OS kernel queue overflowed) and consumers should perform an incremental rescan.
type Event struct {
	RelSlash string
	Overflow bool
}

// Options configures a Watcher.
type Options struct {
	Debounce     time.Duration
	PollInterval time.Duration
	MaxBatch     int
	MaxEntries   int
}

const defaultPollInterval = 5 * time.Second

func (o Options) normalized() Options {
	if o.Debounce <= 0 {
		o.Debounce = 120 * time.Millisecond
	}
	if o.PollInterval <= 0 {
		o.PollInterval = defaultPollInterval
	}
	if o.MaxBatch <= 0 {
		o.MaxBatch = 512
	}
	if o.MaxEntries <= 0 {
		o.MaxEntries = 100_000
	}
	return o
}

// Watcher monitors a directory tree recursively without arbitrary small entry limits.
type Watcher struct {
	root              string
	opts              Options
	events            chan []Event
	ready             chan struct{}
	readyOnce         sync.Once
	cancel            context.CancelFunc
	wg                sync.WaitGroup
	mu                sync.Mutex
	closed            bool
	backend           string
	scanCount         atomic.Int64
	dirtyDirScanCount atomic.Int64
	lastScanNs        atomic.Int64
}

// New starts watching root recursively. Call Close to stop background goroutines.
func New(root string, opts Options) (*Watcher, error) {
	if strings.TrimSpace(root) == "" {
		return nil, os.ErrNotExist
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if eval, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
		abs = eval
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, os.ErrInvalid
	}
	opts = opts.normalized()
	ctx, cancel := context.WithCancel(context.Background())
	w := &Watcher{
		root:   abs,
		opts:   opts,
		events: make(chan []Event, 16),
		ready:  make(chan struct{}),
		cancel: cancel,
	}
	raw := make(chan Event, opts.MaxBatch*2)
	w.wg.Add(1)
	go w.coalesceLoop(ctx, raw)
	w.backend = w.startBackend(ctx, raw)
	return w, nil
}

func (w *Watcher) markReady() {
	w.readyOnce.Do(func() { close(w.ready) })
}

// WaitReady blocks until the initial baseline scan or kernel watch registration
// has completed, or ctx is canceled. New itself never blocks on initial scanning.
func (w *Watcher) WaitReady(ctx context.Context) error {
	select {
	case <-w.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// IsReady reports non-blockingly whether the initial baseline scan has completed.
func (w *Watcher) IsReady() bool {
	if w == nil {
		return false
	}
	select {
	case <-w.ready:
		return true
	default:
		return false
	}
}

// Backend reports the active watching implementation name (e.g. "kqueue+scan", "inotify", "rdcw", "poll").
func (w *Watcher) Backend() string { return w.backend }

// ScanCount reports the number of full-tree signature scans performed (1 after initial baseline).
func (w *Watcher) ScanCount() int64 { return w.scanCount.Load() }

// DirtyDirScanCount reports the number of single-directory partial scans triggered by kernel events.
func (w *Watcher) DirtyDirScanCount() int64 { return w.dirtyDirScanCount.Load() }

// LastScanDuration reports the duration of the most recent tree scan.
func (w *Watcher) LastScanDuration() time.Duration { return time.Duration(w.lastScanNs.Load()) }

// Events returns the coalesced batch event channel. Closed after Close completes.
func (w *Watcher) Events() <-chan []Event { return w.events }

// Close terminates the watcher and waits for all background goroutines to exit.
func (w *Watcher) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	cancel := w.cancel
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	w.wg.Wait()
	w.markReady()
	return nil
}

func (w *Watcher) coalesceLoop(ctx context.Context, raw <-chan Event) {
	defer w.wg.Done()
	defer close(w.events)

	pending := make(map[string]struct{}, 64)
	overflow := false
	var timer *time.Timer
	var timerCh <-chan time.Time

	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerCh = nil
		}
	}

	flush := func() {
		stopTimer()
		if !overflow && len(pending) == 0 {
			return
		}
		var batch []Event
		if overflow {
			batch = []Event{{Overflow: true}}
		} else {
			rels := make([]string, 0, len(pending))
			for rel := range pending {
				rels = append(rels, rel)
			}
			slices.Sort(rels)
			batch = make([]Event, len(rels))
			for i, rel := range rels {
				batch[i] = Event{RelSlash: rel}
			}
		}
		clear(pending)
		overflow = false

		select {
		case w.events <- batch:
		default:
			// Drop oldest queued batch and replace with an overflow marker so updates are never lost.
			select {
			case <-w.events:
			default:
			}
			select {
			case w.events <- []Event{{Overflow: true}}:
			default:
			}
		}
	}

	defer stopTimer()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-raw:
			if ev.Overflow {
				overflow = true
				clear(pending)
			} else if !overflow && ev.RelSlash != "" {
				if len(pending) >= w.opts.MaxBatch {
					overflow = true
					clear(pending)
				} else {
					pending[ev.RelSlash] = struct{}{}
				}
			}
			if timer == nil {
				timer = time.NewTimer(w.opts.Debounce)
				timerCh = timer.C
			}
		case <-timerCh:
			flush()
		}
	}
}

func emitRaw(ctx context.Context, raw chan Event, ev Event) {
	select {
	case raw <- ev:
	case <-ctx.Done():
	default:
		// Channel saturated during a storm: signal overflow without blocking the kernel reader.
		select {
		case <-raw:
		default:
		}
		select {
		case raw <- Event{Overflow: true}:
		default:
		}
	}
}

// ShouldSkipDir reports whether a directory basename should be ignored during recursive walks.
// The non-hidden exclusion list mirrors workspace.ShouldSkipDir (case-insensitive).
func ShouldSkipDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "node_modules", "vendor", "dist", "build", "target", "coverage", "out",
		"__pycache__", "venv", "pods", "deriveddata", "_build", "bower_components":
		return true
	}
	return false
}

// dropWatchMapping removes a watch descriptor/fd entry from both lookup tables without
// clobbering a newer descriptor that has already replaced the same directory path.
func dropWatchMapping(idToDir map[int]string, dirToID map[string]int, id int) (string, bool) {
	dir, ok := idToDir[id]
	if !ok {
		return "", false
	}
	delete(idToDir, id)
	if cur, exists := dirToID[dir]; exists && cur == id {
		delete(dirToID, dir)
	}
	return dir, true
}

func kernelWakeMinGap(debounce, interval, lastScanDur time.Duration) time.Duration {
	gap := max(debounce, 20*lastScanDur)
	maxCap := 10 * time.Second
	if interval >= time.Second {
		maxCap = max(interval, 10*time.Second)
	} else if interval > 0 {
		maxCap = max(debounce, max(interval*3, 600*time.Millisecond))
	}
	return min(gap, maxCap)
}

type fileSig struct {
	size  int64
	mtime int64
	isDir bool
}

func scanTreeSignatures(ctx context.Context, root string, maxEntries int) (map[string]fileSig, error) {
	sigs := make(map[string]fileSig, 256)
	count := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil || p == root {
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
		if count > maxEntries {
			return fs.SkipAll
		}
		if count%512 == 0 {
			runtime.Gosched()
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			sigs[relSlash] = fileSig{isDir: true}
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		sigs[relSlash] = fileSig{size: info.Size(), mtime: info.ModTime().UnixNano()}
		return nil
	})
	return sigs, err
}

func diffSignatures(ctx context.Context, prev, next map[string]fileSig, raw chan Event, maxBatch int) {
	changed := 0
	for rel, sig := range next {
		old, ok := prev[rel]
		if !ok || old != sig {
			changed++
			if changed > maxBatch {
				emitRaw(ctx, raw, Event{Overflow: true})
				return
			}
			emitRaw(ctx, raw, Event{RelSlash: rel})
		}
	}
	for rel := range prev {
		if _, ok := next[rel]; !ok {
			changed++
			if changed > maxBatch {
				emitRaw(ctx, raw, Event{Overflow: true})
				return
			}
			emitRaw(ctx, raw, Event{RelSlash: rel})
		}
	}
}

func (w *Watcher) runPollLoop(ctx context.Context, raw chan Event, wake <-chan struct{}, interval time.Duration) {
	defer w.wg.Done()
	t0 := time.Now()
	prev, _ := scanTreeSignatures(ctx, w.root, w.opts.MaxEntries)
	lastScanDur := time.Since(t0)
	lastScanEnd := time.Now()
	w.lastScanNs.Store(int64(lastScanDur))
	w.scanCount.Add(1)
	w.markReady()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var wakeTimer *time.Timer
	var wakeTimerCh <-chan time.Time
	stopWakeTimer := func() {
		if wakeTimer != nil {
			if !wakeTimer.Stop() {
				select {
				case <-wakeTimer.C:
				default:
				}
			}
			wakeTimer = nil
			wakeTimerCh = nil
		}
	}
	defer stopWakeTimer()

	for {
		wokenByKernel := false
		select {
		case <-ctx.Done():
			return
		case <-wake:
			wokenByKernel = true
		case <-wakeTimerCh:
			stopWakeTimer()
			wokenByKernel = true
		case <-ticker.C:
		}
		// Apply bounded 20*lastScanDur backpressure to both periodic idle ticks and kernel
		// wakeups so continuous filesystem churn cannot pin a CPU core rescanning huge trees.
		elapsed := time.Since(lastScanEnd)
		if wokenByKernel {
			minGap := kernelWakeMinGap(w.opts.Debounce, interval, lastScanDur)
			if elapsed < minGap {
				if wakeTimer == nil {
					wakeTimer = time.NewTimer(minGap - elapsed)
					wakeTimerCh = wakeTimer.C
				}
				continue
			}
		} else if interval >= time.Second {
			minGap := max(interval, 20*lastScanDur)
			if elapsed < minGap {
				continue
			}
		}
		stopWakeTimer()
		t0 = time.Now()
		next, err := scanTreeSignatures(ctx, w.root, w.opts.MaxEntries)
		lastScanDur = time.Since(t0)
		lastScanEnd = time.Now()
		w.lastScanNs.Store(int64(lastScanDur))
		w.scanCount.Add(1)
		if err != nil {
			continue
		}
		diffSignatures(ctx, prev, next, raw, w.opts.MaxBatch)
		prev = next
	}
}

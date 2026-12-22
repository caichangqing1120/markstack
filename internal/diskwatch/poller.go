// Package diskwatch provides a background file-revision poller for open
// documents and an optional fallback workspace tree digest scanner.
//
// It performs all filesystem metadata reads off the UI thread and invokes its
// callbacks only when an observed revision or workspace digest actually
// changes, avoiding periodic idle UI wakeups.
package diskwatch

import (
	"context"
	"encoding/binary"
	"hash/fnv"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"markstack/internal/workspace"
)

const (
	// DefaultInterval is the background polling cadence when no OS watcher is active.
	DefaultInterval = 2 * time.Second
	// DefaultWatcherInterval is the safety-net polling cadence when an OS watcher is active.
	DefaultWatcherInterval = 15 * time.Second
)

// Target describes a saved open document tracked by a Poller.
type Target struct {
	DocID    int
	Path     string
	Baseline workspace.DiskRevision
}

// Observation reports a disk revision that differs from the previously observed
// revision for a tracked Target.
type Observation struct {
	DocID    int
	Path     string
	Baseline workspace.DiskRevision
	Observed workspace.DiskRevision
	version  uint64
}

// Stats exposes atomic counters for diagnostics and testing.
type Stats struct {
	PollCycles      uint64
	ChangeCallbacks uint64
	TreeCallbacks   uint64
	ActiveTargets   int
}

// Config configures a Poller instance.
type Config struct {
	// Interval is the polling cadence when no OS watcher is active. Defaults to DefaultInterval.
	Interval time.Duration
	// WatcherInterval is the fallback polling cadence when an OS watcher is active. Defaults to DefaultWatcherInterval.
	WatcherInterval time.Duration
	// ReadRevision reads the current disk revision of path. Defaults to workspace.ReadDiskRevision.
	ReadRevision func(path string) workspace.DiskRevision
	// OnChange is invoked on the background goroutine when one or more targets
	// observe a revision different from their previously observed revision.
	OnChange func(ctx context.Context, changed []Observation)
	// ComputeTreeDigest computes a fallback workspace tree digest when no OS watcher is active.
	ComputeTreeDigest func(ctx context.Context, root string) (uint64, error)
	// OnTreeChange is invoked on the background goroutine when the fallback tree
	// digest changes after its initial seed.
	OnTreeChange func(ctx context.Context, root string, digest uint64)
}

type trackedTarget struct {
	target       Target
	lastObserved workspace.DiskRevision
	version      uint64
}

// Poller periodically checks tracked files on a single background goroutine and
// emits callbacks only on real state transitions.
type Poller struct {
	cfg Config

	pollMu sync.Mutex

	mu               sync.Mutex
	targets          []trackedTarget
	version          uint64 // assigned under mu, including when the same target is reopened
	byDocID          map[int]int
	hasOSWatcher     bool
	treeRoot         string
	treeFallback     bool
	treeSeeded       bool
	treeDigest       uint64
	started          bool
	stopped          bool
	ctx              context.Context
	cancel           context.CancelFunc
	wakeCh           chan struct{}
	wg               sync.WaitGroup
	pollCycles       atomic.Uint64
	changeCallbacks  atomic.Uint64
	treeCallbacks    atomic.Uint64
	activeTargetSnap atomic.Int64
}

// NewPoller creates a new lazy Poller. No background goroutine is spawned until
// Sync or SyncTreeFallback configures active work.
func NewPoller(cfg Config) *Poller {
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultInterval
	}
	if cfg.WatcherInterval <= 0 {
		cfg.WatcherInterval = DefaultWatcherInterval
	}
	if cfg.ReadRevision == nil {
		cfg.ReadRevision = workspace.ReadDiskRevision
	}
	return &Poller{
		cfg:    cfg,
		wakeCh: make(chan struct{}, 1),
	}
}

// Sync updates the set of tracked document targets and whether an OS watcher is
// currently active. Existing targets with matching DocID, Path, and Baseline
// preserve their lastObserved revision so ignored external changes do not
// re-trigger callbacks. Calling Sync with unchanged inputs is a no-op.
func (p *Poller) Sync(targets []Target, hasOSWatcher bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	if p.hasOSWatcher == hasOSWatcher && p.sameTargetsLocked(targets) {
		p.mu.Unlock()
		return
	}

	next := make([]trackedTarget, 0, len(targets))
	nextByID := make(map[int]int, len(targets))
	for _, t := range targets {
		if t.Path == "" {
			continue
		}
		if _, dup := nextByID[t.DocID]; dup {
			continue
		}
		item := trackedTarget{target: t}
		if oldIdx, ok := p.byDocID[t.DocID]; ok {
			prev := p.targets[oldIdx]
			if prev.target.Path == t.Path && prev.target.Baseline.Same(t.Baseline) {
				item.lastObserved, item.version = prev.lastObserved, prev.version
			}
		}
		if item.version == 0 {
			p.observeLocked(&item, t.Baseline)
		}
		nextByID[t.DocID] = len(next)
		next = append(next, item)
	}
	p.targets = next
	p.byDocID = nextByID
	p.hasOSWatcher = hasOSWatcher
	p.activeTargetSnap.Store(int64(len(next)))
	p.ensureStartedOrWakeLocked()
	p.mu.Unlock()
}

// SyncTreeFallback configures optional background tree-digest polling for root
// when enabled is true (typically when no OS filesystem watcher is active).
func (p *Poller) SyncTreeFallback(root string, enabled bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	if root == "" {
		enabled = false
	}
	if p.treeRoot == root && p.treeFallback == enabled {
		p.mu.Unlock()
		return
	}
	if p.treeRoot != root || !enabled {
		p.treeSeeded = false
		p.treeDigest = 0
	}
	p.treeRoot = root
	p.treeFallback = enabled
	p.ensureStartedOrWakeLocked()
	p.mu.Unlock()
}

// Even when the revision is unchanged, an explicit observation supersedes
// any read already in flight for this target.
func (p *Poller) observeLocked(item *trackedTarget, observed workspace.DiskRevision) {
	p.version++
	item.version = p.version
	item.lastObserved = observed
}

// IsCurrent reports whether a queued observation still represents this
// file. A later poll, a synchronous check or a reopen can supersede it
// before the UI consumes the callback.
func (p *Poller) IsCurrent(obs Observation) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	idx, ok := p.byDocID[obs.DocID]
	if p.stopped || !ok {
		return false
	}
	item := &p.targets[idx]
	return item.version == obs.version && item.target.Path == obs.Path &&
		item.target.Baseline.Same(obs.Baseline) && item.lastObserved.Same(obs.Observed)
}

// RecordObserved updates the poller's cached lastObserved revision for a
// matching target (for example after a synchronous UI-thread revision check),
// preventing redundant callbacks on the next background poll.
func (p *Poller) RecordObserved(docID int, path string, baseline, observed workspace.DiskRevision) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if !p.stopped {
		if idx, ok := p.byDocID[docID]; ok {
			cur := &p.targets[idx]
			if cur.target.Path == path && cur.target.Baseline.Same(baseline) {
				p.observeLocked(cur, observed)
			}
		}
	}
	p.mu.Unlock()
}

// PollNow performs one synchronous poll of all tracked targets, updates
// lastObserved for any changed entries, and returns the changed observations
// without invoking Config.OnChange.
func (p *Poller) PollNow() []Observation {
	if p == nil {
		return nil
	}
	p.pollMu.Lock()
	defer p.pollMu.Unlock()

	p.mu.Lock()
	if p.stopped || len(p.targets) == 0 {
		p.mu.Unlock()
		return nil
	}
	ctx := p.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	snap := make([]trackedTarget, len(p.targets))
	copy(snap, p.targets)
	p.mu.Unlock()

	p.pollCycles.Add(1)
	return p.pollTargets(ctx, snap)
}

// Stats returns a snapshot of diagnostic counters.
func (p *Poller) Stats() Stats {
	if p == nil {
		return Stats{}
	}
	return Stats{
		PollCycles:      p.pollCycles.Load(),
		ChangeCallbacks: p.changeCallbacks.Load(),
		TreeCallbacks:   p.treeCallbacks.Load(),
		ActiveTargets:   int(p.activeTargetSnap.Load()),
	}
}

// Stop cancels the background poller and waits until its goroutine exits.
// Stop is idempotent and safe to call even if the poller was never started.
func (p *Poller) Stop() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		p.wg.Wait()
		return
	}
	p.stopped = true
	cancel := p.cancel
	p.targets = nil
	p.byDocID = nil
	p.activeTargetSnap.Store(0)
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	p.wg.Wait()
}

// Compare the ordered, already-deduplicated snapshot. Counting map hits
// would consider [A,A] unchanged from [A,B] and keep polling B.
func (p *Poller) sameTargetsLocked(targets []Target) bool {
	i := 0
	for _, t := range targets {
		if t.Path == "" {
			continue
		}
		if i >= len(p.targets) {
			return false
		}
		cur := p.targets[i].target
		if cur.DocID != t.DocID || cur.Path != t.Path || !cur.Baseline.Same(t.Baseline) {
			return false
		}
		i++
	}
	return i == len(p.targets)
}

func (p *Poller) hasWorkLocked() bool {
	return len(p.targets) > 0 || (p.treeFallback && p.treeRoot != "" && p.cfg.ComputeTreeDigest != nil)
}

func (p *Poller) ensureStartedOrWakeLocked() {
	if !p.started {
		if !p.hasWorkLocked() {
			return
		}
		p.ctx, p.cancel = context.WithCancel(context.Background())
		p.started = true
		p.wg.Add(1)
		go p.run(p.ctx)
		return
	}
	select {
	case p.wakeCh <- struct{}{}:
	default:
	}
}

func (p *Poller) workState() (hasWork bool, interval time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped || !p.hasWorkLocked() {
		return false, 0
	}
	if p.hasOSWatcher {
		return true, p.cfg.WatcherInterval
	}
	return true, p.cfg.Interval
}

func (p *Poller) run(ctx context.Context) {
	defer p.wg.Done()

	var nextTick time.Time
	for {
		hasWork, interval := p.workState()
		if !hasWork {
			nextTick = time.Time{}
			select {
			case <-ctx.Done():
				return
			case <-p.wakeCh:
				continue
			}
		}

		now := time.Now()
		if nextTick.IsZero() {
			nextTick = now.Add(interval)
		} else if capTick := now.Add(interval); nextTick.After(capTick) {
			nextTick = capTick
		}
		wait := time.Until(nextTick)
		if wait < 0 {
			wait = 0
		}

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-p.wakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			continue
		case <-timer.C:
			p.pollOnce(ctx)
			_, nextInterval := p.workState()
			if nextInterval > 0 {
				nextTick = time.Now().Add(nextInterval)
			} else {
				nextTick = time.Time{}
			}
		}
	}
}

func (p *Poller) pollOnce(ctx context.Context) {
	p.pollMu.Lock()
	defer p.pollMu.Unlock()

	if ctx.Err() != nil {
		return
	}

	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	var snap []trackedTarget
	if len(p.targets) > 0 {
		snap = make([]trackedTarget, len(p.targets))
		copy(snap, p.targets)
	}
	treeFallback := p.treeFallback && !p.hasOSWatcher && p.treeRoot != "" && p.cfg.ComputeTreeDigest != nil
	treeRoot := p.treeRoot
	p.mu.Unlock()

	p.pollCycles.Add(1)

	if len(snap) > 0 {
		changed := p.pollTargets(ctx, snap)
		if len(changed) > 0 && ctx.Err() == nil && p.cfg.OnChange != nil {
			p.changeCallbacks.Add(1)
			p.cfg.OnChange(ctx, changed)
		}
	}

	if treeFallback && ctx.Err() == nil {
		digest, err := p.cfg.ComputeTreeDigest(ctx, treeRoot)
		if err != nil || ctx.Err() != nil {
			return
		}
		notify := false
		p.mu.Lock()
		if !p.stopped && p.treeFallback && !p.hasOSWatcher && p.treeRoot == treeRoot {
			if !p.treeSeeded {
				p.treeDigest = digest
				p.treeSeeded = true
			} else if digest != p.treeDigest {
				p.treeDigest = digest
				notify = true
			}
		}
		p.mu.Unlock()
		if notify && ctx.Err() == nil && p.cfg.OnTreeChange != nil {
			p.treeCallbacks.Add(1)
			p.cfg.OnTreeChange(ctx, treeRoot, digest)
		}
	}
}

func (p *Poller) pollTargets(ctx context.Context, snap []trackedTarget) []Observation {
	// Read outside mu. The snapshot is private to this poll. Keep the version
	// from before the read so a concurrent RecordObserved always wins.
	for i := range snap {
		if ctx.Err() != nil {
			return nil
		}
		snap[i].lastObserved = p.cfg.ReadRevision(snap[i].target.Path)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped || ctx.Err() != nil {
		return nil
	}
	var changed []Observation
	for _, item := range snap {
		idx, ok := p.byDocID[item.target.DocID]
		if !ok {
			continue
		}
		cur := &p.targets[idx]
		if cur.version != item.version || cur.lastObserved.Same(item.lastObserved) {
			continue
		}
		p.observeLocked(cur, item.lastObserved)
		changed = append(changed, Observation{
			DocID:    cur.target.DocID,
			Path:     cur.target.Path,
			Baseline: cur.target.Baseline,
			Observed: cur.lastObserved,
			version:  cur.version,
		})
	}
	return changed
}

// ComputeTreeDigest computes a deterministic FNV-1a digest of visible files and
// directories under root, skipping hidden entries and heavy dependency folders.
func ComputeTreeDigest(ctx context.Context, root string) (uint64, error) {
	h := fnv.New64a()
	var buf [16]byte
	count := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil || p == root {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() && (name == "node_modules" || name == "vendor" || name == "target" || name == "dist") {
			return filepath.SkipDir
		}
		count++
		if count > 100_000 {
			return fs.SkipAll
		}
		if count%512 == 0 {
			runtime.Gosched()
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		_, _ = h.Write([]byte(filepath.ToSlash(rel)))
		if d.IsDir() {
			_, _ = h.Write([]byte{'D'})
		} else if info, infoErr := d.Info(); infoErr == nil {
			binary.LittleEndian.PutUint64(buf[0:8], uint64(info.Size()))
			binary.LittleEndian.PutUint64(buf[8:16], uint64(info.ModTime().UnixNano()))
			_, _ = h.Write(buf[:])
		}
		return nil
	})
	return h.Sum64(), err
}

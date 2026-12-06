package workspace

import (
	"bytes"
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"markstack/internal/fswatch"
)

const (
	maxVaultDaemonNotes  = 50000
	vaultIndexBatchSize  = 256
	vaultDirtyQueueLimit = 1024
)

// VaultSnapshot is an immutable point-in-time index snapshot safe for lock-free UI reads.
type VaultSnapshot struct {
	Notes       map[string]*VaultNoteEntry
	SortedRels  []string
	DocFreq     map[string]int
	TotalChunks int
	AvgChunkLen float64
}

// VaultIndexOptions configures a background VaultIndex / VaultDaemon.
type VaultIndexOptions struct {
	DisableWatcher bool
	BatchSize      int
	PollInterval   time.Duration
	OnUpdate       func()
}

// VaultIndex aliases VaultDaemon to match the M26-A public API.
type VaultIndex = VaultDaemon

// VaultSectionChunk represents a single heading section inside a note for block-level BM25 retrieval.
type VaultSectionChunk struct {
	Heading string
	Excerpt string
	Tokens  map[string]int
	Length  int
}

// VaultNoteEntry holds cached metadata and inverted-index tokens for one Markdown note.
type VaultNoteEntry struct {
	RelSlash       string
	AbsPath        string
	Title          string
	TitleLower     string
	RelLower       string
	Pinyin         string
	Size           int64
	ModTimeNano    int64
	Headings       []string
	HeadingLowers  []string
	HeadingPinyins []string
	Tags           []string
	WikiOut        []WikiLinkSpan
	RelLinkOut     []string
	Sections       []VaultSectionChunk
}

// VaultDaemon maintains a per-workspace incremental background index of all Markdown notes
// without blocking the UI thread or hitting the legacy 400-file truncation cliff.
type VaultDaemon struct {
	mu          sync.RWMutex
	root        string
	notes       map[string]*VaultNoteEntry // keyed by RelSlash (mutated only under mu)
	sortedRels  []string
	docFreq     map[string]int
	totalChunks int
	avgChunkLen float64

	snap atomic.Pointer[VaultSnapshot]

	indexedCount atomic.Int64
	totalCount   atomic.Int64
	indexing     atomic.Bool
	fsWalks      atomic.Int64
	fsStats      atomic.Int64
	fsReads      atomic.Int64
	fsEventSeq   atomic.Uint64
	notifyFn     atomic.Pointer[func()]

	dirtyMu     sync.Mutex
	dirtySet    map[string]struct{}
	fullResync  bool
	dirtySignal chan struct{}

	readyOnce sync.Once
	readyCh   chan struct{}

	opts      VaultIndexOptions
	watcher   *fswatch.Watcher
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	closeOnce sync.Once
	inReg     bool
}

var (
	vaultDaemonRegistryMu sync.Mutex
	vaultDaemonRegistry   = make(map[string]*VaultDaemon)
)

// OpenVaultIndex starts a dedicated background VaultIndex for root. Call Close to stop it.
func OpenVaultIndex(ctx context.Context, root string, opts VaultIndexOptions) *VaultIndex {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = vaultIndexBatchSize
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = 5 * time.Second
	}
	if ctx == nil {
		ctx = context.Background()
	}
	wctx, cancel := context.WithCancel(ctx)
	d := &VaultDaemon{
		root:        absRoot,
		notes:       make(map[string]*VaultNoteEntry),
		docFreq:     make(map[string]int),
		dirtySet:    make(map[string]struct{}, 32),
		dirtySignal: make(chan struct{}, 1),
		readyCh:     make(chan struct{}),
		opts:        opts,
		cancel:      cancel,
	}
	d.snap.Store(&VaultSnapshot{Notes: map[string]*VaultNoteEntry{}, DocFreq: map[string]int{}, AvgChunkLen: 1})
	if !opts.DisableWatcher {
		if w, wErr := fswatch.New(absRoot, fswatch.Options{PollInterval: opts.PollInterval}); wErr == nil {
			d.watcher = w
		}
	}
	d.wg.Add(1)
	go d.backgroundLoop(wctx)
	return d
}

// GetVaultDaemon returns the singleton background VaultDaemon for root WITHOUT performing
// any blocking filesystem Sync on the caller's thread.
func GetVaultDaemon(root string) (*VaultDaemon, error) {
	if strings.TrimSpace(root) == "" {
		return nil, os.ErrNotExist
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	vaultDaemonRegistryMu.Lock()
	daemon, exists := vaultDaemonRegistry[absRoot]
	if !exists {
		if info, statErr := os.Stat(absRoot); statErr != nil || !info.IsDir() {
			vaultDaemonRegistryMu.Unlock()
			if statErr != nil {
				return nil, statErr
			}
			return nil, os.ErrInvalid
		}
		daemon = OpenVaultIndex(context.Background(), absRoot, VaultIndexOptions{})
		daemon.inReg = true
		vaultDaemonRegistry[absRoot] = daemon
	}
	vaultDaemonRegistryMu.Unlock()
	return daemon, nil
}

// PeekVaultDaemon returns an already-registered VaultDaemon for root without starting one or touching the filesystem.
func PeekVaultDaemon(root string) *VaultDaemon {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	vaultDaemonRegistryMu.Lock()
	d := vaultDaemonRegistry[absRoot]
	vaultDaemonRegistryMu.Unlock()
	return d
}

// CloseVaultDaemon closes and unregisters the singleton daemon for root if present.
func CloseVaultDaemon(root string) {
	if strings.TrimSpace(root) == "" {
		return
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	vaultDaemonRegistryMu.Lock()
	d := vaultDaemonRegistry[absRoot]
	delete(vaultDaemonRegistry, absRoot)
	vaultDaemonRegistryMu.Unlock()
	if d != nil {
		_ = d.Close()
	}
}

// Close stops background indexing and filesystem watching and waits for all goroutines to exit.
func (d *VaultDaemon) Close() error {
	if d == nil {
		return nil
	}
	d.closeOnce.Do(func() {
		if d.inReg {
			vaultDaemonRegistryMu.Lock()
			if vaultDaemonRegistry[d.root] == d {
				delete(vaultDaemonRegistry, d.root)
			}
			vaultDaemonRegistryMu.Unlock()
		}
		if d.cancel != nil {
			d.cancel()
		}
		if d.watcher != nil {
			_ = d.watcher.Close()
		}
		d.wg.Wait()
		d.markReady()
	})
	return nil
}

func (d *VaultDaemon) markReady() {
	if d.readyCh != nil {
		d.readyOnce.Do(func() { close(d.readyCh) })
	}
}

// WaitReady blocks until the initial background scan completes or ctx is canceled.
func (d *VaultDaemon) WaitReady(ctx context.Context) error {
	if d == nil || d.readyCh == nil {
		return nil
	}
	select {
	case <-d.readyCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Snapshot returns the latest immutable index snapshot with zero locks and zero filesystem I/O.
func (d *VaultDaemon) Snapshot() *VaultSnapshot {
	if d == nil {
		return &VaultSnapshot{AvgChunkLen: 1}
	}
	if s := d.snap.Load(); s != nil {
		return s
	}
	// Fallback for tests that construct &VaultDaemon{notes: ...} directly.
	d.mu.RLock()
	defer d.mu.RUnlock()
	return &VaultSnapshot{
		Notes:       d.notes,
		SortedRels:  d.sortedRels,
		DocFreq:     d.docFreq,
		TotalChunks: d.totalChunks,
		AvgChunkLen: max(1.0, d.avgChunkLen),
	}
}

// Progress returns (indexed, total) note counts for status bar progress reporting.
func (d *VaultDaemon) Progress() (indexed, total int) {
	if d == nil {
		return 0, 0
	}
	return int(d.indexedCount.Load()), int(d.totalCount.Load())
}

// Indexing reports whether an initial or full incremental scan is currently in progress.
func (d *VaultDaemon) Indexing() bool {
	return d != nil && d.indexing.Load()
}

// FSCallCounts returns cumulative (walks, stats, reads) issued by this daemon.
func (d *VaultDaemon) FSCallCounts() (walks, stats, reads int64) {
	if d == nil {
		return 0, 0, 0
	}
	return d.fsWalks.Load(), d.fsStats.Load(), d.fsReads.Load()
}

// FSEventSeq returns a monotonic counter bumped whenever the underlying filesystem watcher
// delivers a non-empty workspace change batch.
func (d *VaultDaemon) FSEventSeq() uint64 {
	if d == nil {
		return 0
	}
	return d.fsEventSeq.Load()
}

// HasWatcher reports whether an OS/polling fswatch.Watcher is attached to this daemon.
func (d *VaultDaemon) HasWatcher() bool {
	return d != nil && d.watcher != nil
}

// WatcherReady reports non-blockingly whether the attached fswatch.Watcher has seeded its baseline.
func (d *VaultDaemon) WatcherReady() bool {
	return d != nil && d.watcher != nil && d.watcher.IsReady()
}

// SetNotify registers an optional non-blocking callback invoked whenever fswatch delivers
// a workspace change batch (e.g., to wake a GUI invalidator without polling).
func (d *VaultDaemon) SetNotify(fn func()) {
	if d == nil {
		return
	}
	if fn == nil {
		d.notifyFn.Store(nil)
		return
	}
	d.notifyFn.Store(&fn)
}

// MarkDirty queues a relative path for deduplicated incremental re-indexing in the background.
// Empty rel requests a full incremental rescan. Safe to call from the UI thread.
func (d *VaultDaemon) MarkDirty(rel string) {
	if d == nil || d.dirtySignal == nil {
		return
	}
	clean := filepath.ToSlash(strings.TrimSpace(rel))
	if filepath.IsAbs(rel) {
		if r, err := filepath.Rel(d.root, rel); err == nil && filepath.IsLocal(r) {
			clean = filepath.ToSlash(r)
		}
	}
	d.dirtyMu.Lock()
	if clean == "" || len(d.dirtySet) >= vaultDirtyQueueLimit {
		d.fullResync = true
		clear(d.dirtySet)
	} else if !d.fullResync {
		d.dirtySet[clean] = struct{}{}
	}
	d.dirtyMu.Unlock()
	select {
	case d.dirtySignal <- struct{}{}:
	default:
	}
}

func (d *VaultDaemon) backgroundLoop(ctx context.Context) {
	defer d.wg.Done()
	_ = d.syncBatched(ctx, d.opts.BatchSize)
	if d.watcher != nil {
		_ = d.watcher.WaitReady(ctx)
	}
	d.markReady()
	if fnPtr := d.notifyFn.Load(); fnPtr != nil && *fnPtr != nil {
		(*fnPtr)()
	}

	var watchCh <-chan []fswatch.Event
	if d.watcher != nil {
		watchCh = d.watcher.Events()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case batch, ok := <-watchCh:
			if !ok {
				watchCh = nil
				continue
			}
			if len(batch) > 0 {
				d.fsEventSeq.Add(1)
				if fnPtr := d.notifyFn.Load(); fnPtr != nil && *fnPtr != nil {
					(*fnPtr)()
				}
			}
			for _, ev := range batch {
				if ev.Overflow {
					d.MarkDirty("")
					break
				}
				if ev.RelSlash != "" && (IsMarkdown(ev.RelSlash) || !strings.Contains(filepath.Base(ev.RelSlash), ".")) {
					d.MarkDirty(ev.RelSlash)
				}
			}
		case <-d.dirtySignal:
			d.drainDirty(ctx)
		}
	}
}

func (d *VaultDaemon) drainDirty(ctx context.Context) {
	d.dirtyMu.Lock()
	full := d.fullResync
	d.fullResync = false
	var paths []string
	if !full && len(d.dirtySet) > 0 {
		paths = make([]string, 0, len(d.dirtySet))
		for rel := range d.dirtySet {
			paths = append(paths, rel)
		}
	}
	clear(d.dirtySet)
	d.dirtyMu.Unlock()

	if full {
		_ = d.syncBatched(ctx, d.opts.BatchSize)
		return
	}
	if len(paths) == 0 {
		return
	}
	rootHandle, err := os.OpenRoot(d.root)
	if err != nil {
		return
	}
	defer rootHandle.Close()

	d.mu.Lock()
	changed := false
	for _, relSlash := range paths {
		if ctx.Err() != nil {
			break
		}
		relOS := filepath.FromSlash(relSlash)
		d.fsStats.Add(1)
		info, statErr := rootHandle.Lstat(relOS)
		if statErr != nil {
			if _, existed := d.notes[relSlash]; existed {
				delete(d.notes, relSlash)
				changed = true
			}
			prefix := relSlash + "/"
			for k := range d.notes {
				if strings.HasPrefix(k, prefix) {
					delete(d.notes, k)
					changed = true
				}
			}
			continue
		}
		if info.IsDir() {
			d.mu.Unlock()
			_ = d.syncBatched(ctx, d.opts.BatchSize)
			return
		}
		name := filepath.Base(relSlash)
		if !info.Mode().IsRegular() || strings.HasPrefix(name, ".") || !IsMarkdown(name) || info.Size() > 2<<20 {
			if _, existed := d.notes[relSlash]; existed {
				delete(d.notes, relSlash)
				changed = true
			}
			continue
		}
		mtime := info.ModTime().UnixNano()
		if existing, ok := d.notes[relSlash]; ok && existing.Size == info.Size() && existing.ModTimeNano == mtime {
			continue
		}
		d.fsReads.Add(1)
		rawBytes, readErr := rootHandle.ReadFile(relOS)
		if readErr != nil || bytes.IndexByte(rawBytes, 0) >= 0 {
			continue
		}
		clean := bytes.TrimPrefix(rawBytes, utf8BOM)
		d.notes[relSlash] = buildVaultNoteEntry(d.root, relSlash, name, info.Size(), mtime, clean)
		changed = true
	}
	if changed {
		d.rebuildCorpusStatsLocked()
		d.indexedCount.Store(int64(len(d.notes)))
		d.totalCount.Store(int64(len(d.notes)))
	}
	d.mu.Unlock()
	if changed && d.opts.OnUpdate != nil {
		d.opts.OnUpdate()
	}
}

// Sync synchronously performs an incremental scan of the workspace (never called from keystroke paths).
func (d *VaultDaemon) Sync() error {
	return d.syncBatched(context.Background(), 0)
}

func (d *VaultDaemon) syncBatched(ctx context.Context, batchSize int) error {
	rootHandle, err := os.OpenRoot(d.root)
	if err != nil {
		return err
	}
	defer rootHandle.Close()

	d.indexing.Store(true)
	defer d.indexing.Store(false)
	d.fsWalks.Add(1)

	type candidate struct {
		rel      string
		relSlash string
		name     string
	}
	var candidates []candidate
	_ = fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(candidates) >= maxVaultDaemonNotes {
			return fs.SkipAll
		}
		if walkErr != nil || rel == "." {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(name, ".") || excludedSearchDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() || !IsMarkdown(name) {
			return nil
		}
		candidates = append(candidates, candidate{rel: rel, relSlash: filepath.ToSlash(rel), name: name})
		if batchSize > 0 && len(candidates)%512 == 0 {
			runtime.Gosched()
		}
		return nil
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}

	d.totalCount.Store(int64(len(candidates)))
	seen := make(map[string]bool, len(candidates))
	d.mu.Lock()
	changed := false
	processed := 0
	for _, cand := range candidates {
		if ctx.Err() != nil {
			d.mu.Unlock()
			return ctx.Err()
		}
		d.fsStats.Add(1)
		info, statErr := rootHandle.Lstat(cand.rel)
		processed++
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
			continue
		}
		seen[cand.relSlash] = true
		mtime := info.ModTime().UnixNano()
		if existing, ok := d.notes[cand.relSlash]; ok && existing.Size == info.Size() && existing.ModTimeNano == mtime {
			d.indexedCount.Store(int64(processed))
			continue
		}
		d.fsReads.Add(1)
		rawBytes, readErr := rootHandle.ReadFile(cand.rel)
		if readErr != nil || bytes.IndexByte(rawBytes, 0) >= 0 {
			d.indexedCount.Store(int64(processed))
			continue
		}
		clean := bytes.TrimPrefix(rawBytes, utf8BOM)
		d.notes[cand.relSlash] = buildVaultNoteEntry(d.root, cand.relSlash, cand.name, info.Size(), mtime, clean)
		changed = true
		d.indexedCount.Store(int64(processed))

		if batchSize > 0 && processed%batchSize == 0 {
			if changed {
				d.rebuildCorpusStatsLocked()
				changed = false
				if d.opts.OnUpdate != nil {
					d.opts.OnUpdate()
				}
			}
			d.mu.Unlock()
			runtime.Gosched()
			d.mu.Lock()
		}
	}

	for relSlash := range d.notes {
		if !seen[relSlash] {
			delete(d.notes, relSlash)
			changed = true
		}
	}

	if changed || len(d.sortedRels) != len(d.notes) || d.snap.Load() == nil {
		d.rebuildCorpusStatsLocked()
	}
	d.indexedCount.Store(int64(len(d.notes)))
	d.totalCount.Store(int64(len(d.notes)))
	d.mu.Unlock()
	if d.opts.OnUpdate != nil {
		d.opts.OnUpdate()
	}
	return nil
}

func (d *VaultDaemon) rebuildCorpusStatsLocked() {
	rels := make([]string, 0, len(d.notes))
	df := make(map[string]int, len(d.notes)*8)
	totalChunks := 0
	totalLen := 0
	for rel, entry := range d.notes {
		rels = append(rels, rel)
		for _, sec := range entry.Sections {
			totalChunks++
			totalLen += sec.Length
			for tok := range sec.Tokens {
				df[tok]++
			}
		}
	}
	slices.Sort(rels)
	d.sortedRels = rels
	d.docFreq = df
	d.totalChunks = totalChunks
	if totalChunks > 0 {
		d.avgChunkLen = float64(totalLen) / float64(totalChunks)
	} else {
		d.avgChunkLen = 1
	}
	d.snap.Store(&VaultSnapshot{
		Notes:       maps.Clone(d.notes),
		SortedRels:  slices.Clone(rels),
		DocFreq:     maps.Clone(df),
		TotalChunks: totalChunks,
		AvgChunkLen: d.avgChunkLen,
	})
}

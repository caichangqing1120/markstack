package workspace

import (
	"context"
	"errors"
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
	maxVaultDaemonNotes          = MaxScanNodes
	maxVaultDaemonTextBytes      = int64(256 << 20)
	maxVaultSectionTokenBytes    = int64(64 << 20)
	maxVaultSectionTokenEntries  = int64(2_000_000)
	vaultIndexBatchSize          = 256
	vaultDirtyQueueLimit         = 1024
	vaultDirtyDebounce           = 120 * time.Millisecond
	vaultSnapshotPublishInterval = 250 * time.Millisecond
	maxVaultPeekMissCache        = 64
)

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
	RelSlash        string
	AbsPath         string
	Title           string
	TitleLower      string
	RelLower        string
	Pinyin          string
	Size            int64
	ModTimeNano     int64
	Headings        []string
	HeadingLowers   []string
	HeadingPinyins  []string
	Tags            []string
	WikiOut         []WikiLinkSpan
	RelLinkOut      []string
	RawSHA256       [32]byte
	OrderedTags     []string
	MarkdownLinks   []VaultMarkdownLink
	WikiLinkDetails []Backlink
	WikiTargets     []string
	CleanText       string
	Sections        []VaultSectionChunk
}

// VaultDaemon maintains a per-workspace incremental background index of all Markdown notes
// without blocking the UI thread or hitting the legacy 400-file truncation cliff.
type VaultDaemon struct {
	syncMu             sync.Mutex // serializes syncBatched and drainDirty; never acquired while holding mu
	mu                 sync.RWMutex
	root               string
	notes              map[string]*VaultNoteEntry // keyed by RelSlash (mutated only under mu via ensureMutableLocked)
	notesShared        bool
	sortedRels         []string
	relsDirty          bool
	docFreq            map[string]int
	docFreqShared      bool
	totalChunks        int
	totalChunkLen      int
	avgChunkLen        float64
	totalTextBytes     int64
	totalCleanText     int64
	totalSectionTokens int64
	scanReady          bool
	oversizeRels       map[string]vaultFileVersion
	scanIncomplete     bool
	// scanIncompleteGlobal records whole-corpus gaps from a full scan (walk cap),
	// while scanIncompletePaths tracks per-file failures that incremental scans
	// add and clear as files are repaired.
	scanIncompleteGlobal bool
	scanIncompletePaths  map[string]struct{}

	// Optional budget/interval overrides used by tests (zero uses package defaults).
	maxTextBytesOverride           int64
	maxSectionTokenBytesOverride   int64
	maxSectionTokenEntriesOverride int64
	publishIntervalOverride        time.Duration
	dirtyDebounceOverride          time.Duration

	snap atomic.Pointer[VaultSnapshot]

	indexedCount      atomic.Int64
	totalCount        atomic.Int64
	indexing          atomic.Bool
	fsWalks           atomic.Int64
	fsStats           atomic.Int64
	fsReads           atomic.Int64
	fsEventSeq        atomic.Uint64
	snapshotPublishes atomic.Int64
	snapshotSeq       atomic.Uint64
	docFreqClones     atomic.Int64
	notesClones       atomic.Int64
	notifyFn          atomic.Pointer[func()]
	notifyMu          sync.RWMutex
	notifyNextID      uint64
	notifySubs        map[uint64]func()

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

type vaultDaemonEntry struct {
	daemon    *VaultDaemon
	refs      int
	canonical string
	aliases   []string
}

var (
	vaultDaemonRegistryMu sync.Mutex
	vaultDaemonRegistry   = make(map[string]*vaultDaemonEntry) // keyed by canonical abs path
	vaultDaemonRawIndex   = make(map[string]*vaultDaemonEntry) // keyed by cleaned raw, abs, and canonical paths
	vaultDaemonMissCache  = make(map[string]struct{})
	vaultDaemonRegGen     uint64
	vaultEvalSymlinks     = filepath.EvalSymlinks
)

func resolveVaultRootKeys(root string) (rawKey, absKey, canonical string, err error) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return "", "", "", os.ErrNotExist
	}
	rawKey = filepath.Clean(trimmed)
	abs, err := filepath.Abs(rawKey)
	if err != nil {
		return "", "", "", err
	}
	absKey = filepath.Clean(abs)
	canonical = absKey
	if eval, evalErr := vaultEvalSymlinks(absKey); evalErr == nil {
		canonical = filepath.Clean(eval)
	}
	return rawKey, absKey, canonical, nil
}

func registerDaemonAliasesLocked(entry *vaultDaemonEntry, keys ...string) {
	for _, key := range keys {
		if key == "" {
			continue
		}
		delete(vaultDaemonMissCache, key)
		if existing := vaultDaemonRawIndex[key]; existing == entry {
			continue
		}
		vaultDaemonRawIndex[key] = entry
		entry.aliases = append(entry.aliases, key)
	}
}

func unregisterDaemonEntryLocked(entry *vaultDaemonEntry) {
	if entry == nil {
		return
	}
	if vaultDaemonRegistry[entry.canonical] == entry {
		delete(vaultDaemonRegistry, entry.canonical)
	}
	for _, alias := range entry.aliases {
		if vaultDaemonRawIndex[alias] == entry {
			delete(vaultDaemonRawIndex, alias)
		}
	}
	entry.aliases = nil
}

func (d *VaultDaemon) maxTextBytes() int64 {
	if d.maxTextBytesOverride > 0 {
		return d.maxTextBytesOverride
	}
	return maxVaultDaemonTextBytes
}

func (d *VaultDaemon) maxSectionTokenBytes() int64 {
	if d.maxSectionTokenBytesOverride > 0 {
		return d.maxSectionTokenBytesOverride
	}
	return maxVaultSectionTokenBytes
}

func (d *VaultDaemon) maxSectionTokenEntries() int64 {
	if d.maxSectionTokenEntriesOverride > 0 {
		return d.maxSectionTokenEntriesOverride
	}
	return maxVaultSectionTokenEntries
}

func (d *VaultDaemon) publishInterval() time.Duration {
	if d.publishIntervalOverride > 0 {
		return d.publishIntervalOverride
	}
	return vaultSnapshotPublishInterval
}

func (d *VaultDaemon) dirtyDebounce() time.Duration {
	if d.dirtyDebounceOverride > 0 {
		return d.dirtyDebounceOverride
	}
	if d.dirtyDebounceOverride < 0 {
		return 0
	}
	return vaultDirtyDebounce
}

// OpenVaultIndex starts a dedicated background VaultIndex for root. Call Close to stop it.
func OpenVaultIndex(ctx context.Context, root string, opts VaultIndexOptions) *VaultIndex {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if eval, evalErr := vaultEvalSymlinks(absRoot); evalErr == nil {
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

func getOrCreateVaultDaemon(root string, acquire bool) (*VaultDaemon, error) {
	rawKey, absKey, canonical, err := resolveVaultRootKeys(root)
	if err != nil {
		return nil, err
	}
	vaultDaemonRegistryMu.Lock()
	entry, exists := vaultDaemonRegistry[canonical]
	if !exists {
		vaultDaemonRegistryMu.Unlock()
		if info, statErr := os.Stat(canonical); statErr != nil || !info.IsDir() {
			if statErr != nil {
				return nil, statErr
			}
			return nil, os.ErrInvalid
		}
		vaultDaemonRegistryMu.Lock()
		entry, exists = vaultDaemonRegistry[canonical]
		if !exists {
			daemon := OpenVaultIndex(context.Background(), canonical, VaultIndexOptions{})
			if daemon == nil {
				vaultDaemonRegistryMu.Unlock()
				return nil, os.ErrInvalid
			}
			daemon.inReg = true
			entry = &vaultDaemonEntry{
				daemon:    daemon,
				canonical: canonical,
			}
			vaultDaemonRegistry[canonical] = entry
			vaultDaemonRegGen++
			clear(vaultDaemonMissCache)
		}
	}
	registerDaemonAliasesLocked(entry, rawKey, absKey, canonical)
	if acquire {
		entry.refs++
	}
	daemon := entry.daemon
	vaultDaemonRegistryMu.Unlock()
	return daemon, nil
}

// GetVaultDaemon returns the singleton background VaultDaemon for root WITHOUT performing
// any blocking filesystem Sync on the caller's thread. It does not increment the reference
// count, keeping existing read-only callers compatible with AcquireVaultDaemon/ReleaseVaultDaemon.
func GetVaultDaemon(root string) (*VaultDaemon, error) {
	return getOrCreateVaultDaemon(root, false)
}

// AcquireVaultDaemon returns the singleton background VaultDaemon for root and increments
// its owner reference count. Call ReleaseVaultDaemon with the same root when done.
func AcquireVaultDaemon(root string) (*VaultDaemon, error) {
	return getOrCreateVaultDaemon(root, true)
}

func releaseVaultDaemonEntry(root string, onlyIfUnreferenced bool) *VaultDaemon {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return nil
	}
	rawKey := filepath.Clean(trimmed)
	vaultDaemonRegistryMu.Lock()
	entry := vaultDaemonRawIndex[rawKey]
	if entry == nil {
		if len(vaultDaemonRegistry) == 0 {
			vaultDaemonRegistryMu.Unlock()
			return nil
		}
		vaultDaemonRegistryMu.Unlock()
		_, _, canonical, err := resolveVaultRootKeys(root)
		if err != nil {
			return nil
		}
		vaultDaemonRegistryMu.Lock()
		entry = vaultDaemonRegistry[canonical]
	}
	if entry == nil {
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	if onlyIfUnreferenced {
		if entry.refs > 0 {
			vaultDaemonRegistryMu.Unlock()
			return nil
		}
	} else if entry.refs > 0 {
		entry.refs--
	}
	if entry.refs > 0 {
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	unregisterDaemonEntryLocked(entry)
	d := entry.daemon
	vaultDaemonRegistryMu.Unlock()
	return d
}

// ReleaseVaultDaemon decrements the reference count for root's registered daemon, closing
// and unregistering it once the reference count reaches zero.
func ReleaseVaultDaemon(root string) {
	if d := releaseVaultDaemonEntry(root, false); d != nil {
		_ = d.Close()
	}
}

// ReleaseVaultDaemonAsync decrements the reference count synchronously (and unregisters
// immediately when it hits zero so PeekVaultDaemon returns nil right away), then closes
// the daemon on a background goroutine so UI callers do not block on watcher shutdown.
// It returns a channel closed once Close finishes, or nil if no daemon was closed.
func ReleaseVaultDaemonAsync(root string) <-chan struct{} {
	return closeDaemonAsync(releaseVaultDaemonEntry(root, false))
}

// ReleaseVaultDaemonIfUnreferencedAsync unregisters and asynchronously closes root's
// daemon only if it currently has zero AcquireVaultDaemon owners (e.g. started via
// GetVaultDaemon). Active refcounted owners are never disturbed.
func ReleaseVaultDaemonIfUnreferencedAsync(root string) <-chan struct{} {
	return closeDaemonAsync(releaseVaultDaemonEntry(root, true))
}

func closeDaemonAsync(d *VaultDaemon) <-chan struct{} {
	if d == nil {
		return nil
	}
	EvictVaultIndex(d.root)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = d.Close()
	}()
	return done
}

// PeekVaultDaemon returns an already-registered VaultDaemon for root without starting one.
// Cleaned raw and canonical keys (and misses for the current registry generation) are cached
// so per-frame calls do not execute filepath.EvalSymlinks.
func PeekVaultDaemon(root string) *VaultDaemon {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return nil
	}
	rawKey := filepath.Clean(trimmed)
	vaultDaemonRegistryMu.Lock()
	if entry := vaultDaemonRawIndex[rawKey]; entry != nil {
		d := entry.daemon
		vaultDaemonRegistryMu.Unlock()
		return d
	}
	if len(vaultDaemonRegistry) == 0 {
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	if _, missed := vaultDaemonMissCache[rawKey]; missed {
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	vaultDaemonRegistryMu.Unlock()

	abs, err := filepath.Abs(rawKey)
	if err != nil {
		return nil
	}
	absKey := filepath.Clean(abs)
	vaultDaemonRegistryMu.Lock()
	if entry := vaultDaemonRawIndex[absKey]; entry != nil {
		registerDaemonAliasesLocked(entry, rawKey)
		d := entry.daemon
		vaultDaemonRegistryMu.Unlock()
		return d
	}
	if _, missed := vaultDaemonMissCache[absKey]; missed {
		if len(vaultDaemonMissCache) >= maxVaultPeekMissCache {
			clear(vaultDaemonMissCache)
		}
		vaultDaemonMissCache[rawKey] = struct{}{}
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	genBefore := vaultDaemonRegGen
	vaultDaemonRegistryMu.Unlock()

	canonical := absKey
	if eval, evalErr := vaultEvalSymlinks(absKey); evalErr == nil {
		canonical = filepath.Clean(eval)
	}
	vaultDaemonRegistryMu.Lock()
	if entry := vaultDaemonRegistry[canonical]; entry != nil {
		registerDaemonAliasesLocked(entry, rawKey, absKey)
		d := entry.daemon
		vaultDaemonRegistryMu.Unlock()
		return d
	}
	if vaultDaemonRegGen == genBefore {
		if len(vaultDaemonMissCache) >= maxVaultPeekMissCache {
			clear(vaultDaemonMissCache)
		}
		vaultDaemonMissCache[rawKey] = struct{}{}
	}
	vaultDaemonRegistryMu.Unlock()
	return nil
}

// RegisterUnreadyVaultDaemonForTest registers a stationary VaultDaemon whose snapshot
// remains empty and unready (Ready: false) with no background indexing goroutine.
// Callers must invoke the returned release function when done.
func RegisterUnreadyVaultDaemonForTest(root string) (func(), error) {
	rawKey, absKey, canonical, err := resolveVaultRootKeys(root)
	if err != nil {
		return nil, err
	}
	d := &VaultDaemon{
		root:    canonical,
		notes:   make(map[string]*VaultNoteEntry),
		docFreq: make(map[string]int),
		readyCh: make(chan struct{}),
		inReg:   true,
	}
	d.snap.Store(&VaultSnapshot{Notes: map[string]*VaultNoteEntry{}, DocFreq: map[string]int{}, AvgChunkLen: 1})
	entry := &vaultDaemonEntry{
		daemon:    d,
		refs:      1,
		canonical: canonical,
	}
	vaultDaemonRegistryMu.Lock()
	if _, exists := vaultDaemonRegistry[canonical]; exists {
		vaultDaemonRegistryMu.Unlock()
		return nil, os.ErrExist
	}
	vaultDaemonRegistry[canonical] = entry
	vaultDaemonRegGen++
	clear(vaultDaemonMissCache)
	registerDaemonAliasesLocked(entry, rawKey, absKey, canonical)
	vaultDaemonRegistryMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() { ReleaseVaultDaemon(canonical) })
	}, nil
}

// CloseVaultDaemon closes and unregisters the singleton daemon for root if present.
func CloseVaultDaemon(root string) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return
	}
	rawKey := filepath.Clean(trimmed)
	vaultDaemonRegistryMu.Lock()
	entry := vaultDaemonRawIndex[rawKey]
	if entry == nil && len(vaultDaemonRegistry) > 0 {
		vaultDaemonRegistryMu.Unlock()
		_, _, canonical, err := resolveVaultRootKeys(root)
		if err != nil {
			return
		}
		vaultDaemonRegistryMu.Lock()
		entry = vaultDaemonRegistry[canonical]
	}
	var d *VaultDaemon
	if entry != nil {
		unregisterDaemonEntryLocked(entry)
		d = entry.daemon
	}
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
			if entry := vaultDaemonRegistry[d.root]; entry != nil && entry.daemon == d {
				unregisterDaemonEntryLocked(entry)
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
		d.notifyFn.Store(nil)
		d.notifyMu.Lock()
		clear(d.notifySubs)
		d.notifyMu.Unlock()
		d.markReady()
		if active := PeekVaultDaemon(d.root); active == nil || active == d {
			EvictVaultIndex(d.root)
		}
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
		Notes:       maps.Clone(d.notes),
		SortedRels:  slices.Clone(d.sortedRels),
		DocFreq:     maps.Clone(d.docFreq),
		TotalChunks: d.totalChunks,
		AvgChunkLen: max(1.0, d.avgChunkLen),
		Ready:       true,
		root:        d.root,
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

// SetNotify registers an optional non-blocking callback invoked whenever initial indexing
// completes or fswatch delivers a workspace change batch. For multi-window subscribers,
// prefer SubscribeNotify so windows do not overwrite each other's callbacks.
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

// SubscribeNotify registers an additional non-blocking callback invoked whenever initial
// indexing completes or fswatch delivers a workspace change batch. Call the returned
// function to unsubscribe cleanly.
func (d *VaultDaemon) SubscribeNotify(fn func()) (unsubscribe func()) {
	if d == nil || fn == nil {
		return func() {}
	}
	d.notifyMu.Lock()
	d.notifyNextID++
	id := d.notifyNextID
	if d.notifySubs == nil {
		d.notifySubs = make(map[uint64]func(), 2)
	}
	d.notifySubs[id] = fn
	d.notifyMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			d.notifyMu.Lock()
			delete(d.notifySubs, id)
			d.notifyMu.Unlock()
		})
	}
}

func (d *VaultDaemon) emitNotify() {
	if d == nil {
		return
	}
	if fnPtr := d.notifyFn.Load(); fnPtr != nil && *fnPtr != nil {
		(*fnPtr)()
	}
	d.notifyMu.RLock()
	var subs []func()
	if len(d.notifySubs) > 0 {
		subs = make([]func(), 0, len(d.notifySubs))
		for _, fn := range d.notifySubs {
			if fn != nil {
				subs = append(subs, fn)
			}
		}
	}
	d.notifyMu.RUnlock()
	for _, fn := range subs {
		fn()
	}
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
	d.emitNotify()
	d.markReady()

	var watchCh <-chan []fswatch.Event
	if d.watcher != nil {
		watchCh = d.watcher.Events()
	}
	var dirtyTimer *time.Timer
	var dirtyTimerCh <-chan time.Time
	stopDirtyTimer := func() {
		if dirtyTimer != nil {
			if !dirtyTimer.Stop() {
				select {
				case <-dirtyTimer.C:
				default:
				}
			}
			dirtyTimer = nil
			dirtyTimerCh = nil
		}
	}
	defer stopDirtyTimer()
	scheduleDirtyDrain := func() {
		debounce := d.dirtyDebounce()
		if debounce <= 0 {
			stopDirtyTimer()
			d.drainDirty(ctx)
			return
		}
		if dirtyTimer == nil {
			dirtyTimer = time.NewTimer(debounce)
			dirtyTimerCh = dirtyTimer.C
		}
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
				d.emitNotify()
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
			scheduleDirtyDrain()
		case <-dirtyTimerCh:
			stopDirtyTimer()
			d.drainDirty(ctx)
		}
	}
}

func (d *VaultDaemon) drainDirty(ctx context.Context) {
	d.syncMu.Lock()
	defer d.syncMu.Unlock()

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
		_ = d.syncBatchedLocked(ctx, d.opts.BatchSize)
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

	type existingMeta struct {
		size   int64
		mtime  int64
		tokens int64
		clean  int64
	}
	d.mu.RLock()
	prevMeta := make(map[string]existingMeta, len(paths))
	wasIncomplete := make(map[string]struct{})
	for _, relSlash := range paths {
		if existing, ok := d.notes[relSlash]; ok && existing != nil {
			prevMeta[relSlash] = existingMeta{
				size:   existing.Size,
				mtime:  existing.ModTimeNano,
				tokens: entryTokenCount(existing),
				clean:  int64(len(existing.CleanText)),
			}
		}
		if _, ok := d.scanIncompletePaths[relSlash]; ok {
			wasIncomplete[relSlash] = struct{}{}
		}
	}
	curBytes := d.totalTextBytes
	curTokens := d.totalSectionTokens
	curClean := d.totalCleanText
	curNotes := len(d.notes)
	d.mu.RUnlock()

	maxBytes := d.maxTextBytes()
	maxTokBytes := d.maxSectionTokenBytes()
	maxTokEntries := d.maxSectionTokenEntries()

	var removedPrefixes []string
	var removedExact []string
	type oversizeAdd struct {
		rel     string
		version vaultFileVersion
	}
	var oversizeAdds []oversizeAdd
	var oversizeRemoves []string
	var incompleteAdds []string
	var incompleteClears []string
	var updates []*VaultNoteEntry
	markComplete := func(relSlash string) {
		if _, ok := wasIncomplete[relSlash]; ok {
			incompleteClears = append(incompleteClears, relSlash)
		}
	}

	reclaim := func(relSlash string, prev existingMeta) {
		curBytes = max(0, curBytes-prev.size)
		curTokens = max(0, curTokens-prev.tokens)
		curClean = max(0, curClean-prev.clean)
		curNotes = max(0, curNotes-1)
		delete(prevMeta, relSlash)
	}

	// Perform all Lstat, ReadFile, and entry construction outside d.mu.Lock().
	for _, relSlash := range paths {
		if ctx.Err() != nil {
			break
		}
		relOS := filepath.FromSlash(relSlash)
		d.fsStats.Add(1)
		info, statErr := rootHandle.Lstat(relOS)
		if statErr != nil {
			if prev, ok := prevMeta[relSlash]; ok {
				reclaim(relSlash, prev)
			}
			removedPrefixes = append(removedPrefixes, relSlash)
			markComplete(relSlash)
			continue
		}
		name := filepath.Base(relSlash)
		if info.IsDir() {
			if strings.HasPrefix(name, ".") || ShouldSkipDir(name) {
				continue
			}
			_ = d.syncBatchedLocked(ctx, d.opts.BatchSize)
			return
		}
		if !info.Mode().IsRegular() || strings.HasPrefix(name, ".") || !IsMarkdown(name) || info.Size() > 16<<20 {
			if !info.Mode().IsRegular() || info.Size() > 16<<20 {
				incompleteAdds = append(incompleteAdds, relSlash)
			} else {
				markComplete(relSlash)
			}
			if prev, ok := prevMeta[relSlash]; ok {
				reclaim(relSlash, prev)
				removedExact = append(removedExact, relSlash)
			}
			oversizeRemoves = append(oversizeRemoves, relSlash)
			continue
		}
		if info.Size() > 2<<20 {
			if prev, ok := prevMeta[relSlash]; ok {
				reclaim(relSlash, prev)
				removedExact = append(removedExact, relSlash)
			}
			oversizeAdds = append(oversizeAdds, oversizeAdd{rel: relSlash, version: vaultFileVersion{Size: info.Size(), ModTimeNano: info.ModTime().UnixNano()}})
			markComplete(relSlash)
			continue
		}
		oversizeRemoves = append(oversizeRemoves, relSlash)
		mtime := info.ModTime().UnixNano()
		prev, existed := prevMeta[relSlash]
		if existed && prev.size == info.Size() && prev.mtime == mtime {
			markComplete(relSlash)
			continue
		}
		if !existed && curNotes >= maxVaultDaemonNotes {
			incompleteAdds = append(incompleteAdds, relSlash)
			continue
		}
		if curBytes-prev.size+info.Size() > maxBytes {
			incompleteAdds = append(incompleteAdds, relSlash)
			if existed {
				reclaim(relSlash, prev)
				removedExact = append(removedExact, relSlash)
			}
			continue
		}
		d.fsReads.Add(1)
		rawBytes, readErr := rootHandle.ReadFile(relOS)
		var decoded DecodedText
		decodeErr := readErr
		if readErr == nil {
			decoded, decodeErr = DecodeText(rawBytes)
		}
		if decodeErr != nil {
			incompleteAdds = append(incompleteAdds, relSlash)
			if existed && (readErr == nil || errors.Is(readErr, os.ErrNotExist)) {
				reclaim(relSlash, prev)
				removedExact = append(removedExact, relSlash)
			}
			continue
		}
		clean := []byte(decoded.Text)
		includeTokens := max(0, curBytes-prev.size) < maxTokBytes && max(0, curTokens-prev.tokens) < maxTokEntries
		keepClean := max(0, curClean-prev.clean)+int64(len(clean)) <= vaultCleanTextBudgetBytes
		entry := buildVaultNoteEntryWithRaw(d.root, relSlash, name, info.Size(), mtime, rawBytes, clean, includeTokens, keepClean)
		entryToks := entryTokenCount(entry)
		curBytes = max(0, curBytes-prev.size) + entry.Size
		curTokens = max(0, curTokens-prev.tokens) + entryToks
		curClean = max(0, curClean-prev.clean) + int64(len(entry.CleanText))
		if !existed {
			curNotes++
		}
		prevMeta[relSlash] = existingMeta{size: entry.Size, mtime: entry.ModTimeNano, tokens: entryToks, clean: int64(len(entry.CleanText))}
		updates = append(updates, entry)
		markComplete(relSlash)
	}

	if len(removedPrefixes) == 0 && len(removedExact) == 0 && len(updates) == 0 && len(oversizeAdds) == 0 && len(oversizeRemoves) == 0 && len(incompleteAdds) == 0 && len(incompleteClears) == 0 {
		return
	}

	d.mu.Lock()
	changed := false
	for _, relSlash := range removedPrefixes {
		if d.removeNoteLocked(relSlash) {
			changed = true
		}
		prefix := relSlash + "/"
		var prefixMatches []string
		for k := range d.notes {
			if strings.HasPrefix(k, prefix) {
				prefixMatches = append(prefixMatches, k)
			}
		}
		for _, k := range prefixMatches {
			if d.removeNoteLocked(k) {
				changed = true
			}
		}
		for k := range d.oversizeRels {
			if k == relSlash || strings.HasPrefix(k, prefix) {
				delete(d.oversizeRels, k)
				changed = true
			}
		}
	}
	for _, relSlash := range removedExact {
		if d.removeNoteLocked(relSlash) {
			changed = true
		}
	}
	for _, relSlash := range oversizeRemoves {
		if _, ok := d.oversizeRels[relSlash]; ok {
			delete(d.oversizeRels, relSlash)
			changed = true
		}
	}
	for _, add := range oversizeAdds {
		if d.oversizeRels == nil {
			d.oversizeRels = make(map[string]vaultFileVersion)
		}
		if prev, ok := d.oversizeRels[add.rel]; !ok || prev != add.version {
			d.oversizeRels[add.rel] = add.version
			changed = true
		}
	}
	if len(incompleteAdds) > 0 && d.scanIncompletePaths == nil {
		d.scanIncompletePaths = make(map[string]struct{}, len(incompleteAdds))
	}
	for _, relSlash := range incompleteAdds {
		d.scanIncompletePaths[relSlash] = struct{}{}
	}
	for _, relSlash := range incompleteClears {
		delete(d.scanIncompletePaths, relSlash)
	}
	incomplete := d.scanIncompleteGlobal || len(d.scanIncompletePaths) > 0
	incompleteChanged := d.scanIncomplete != incomplete
	d.scanIncomplete = incomplete
	for _, entry := range updates {
		if _, exists := d.notes[entry.RelSlash]; !exists && len(d.notes) >= maxVaultDaemonNotes {
			continue
		}
		d.putNoteLocked(entry.RelSlash, entry)
		changed = true
	}
	if changed || incompleteChanged {
		d.publishSnapshotLocked()
		d.indexedCount.Store(int64(len(d.notes)))
		d.totalCount.Store(int64(len(d.notes)))
	}
	d.mu.Unlock()
	if changed || incompleteChanged {
		d.emitNotify()
	}
	if (changed || incompleteChanged) && d.opts.OnUpdate != nil {
		d.opts.OnUpdate()
	}
}

// Sync synchronously performs an incremental scan of the workspace (never called from keystroke paths).
func (d *VaultDaemon) Sync() error {
	return d.syncBatched(context.Background(), 0)
}

func (d *VaultDaemon) syncBatched(ctx context.Context, batchSize int) error {
	d.syncMu.Lock()
	defer d.syncMu.Unlock()
	return d.syncBatchedLocked(ctx, batchSize)
}

func (d *VaultDaemon) syncBatchedLocked(ctx context.Context, batchSize int) error {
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
	candSet := make(map[string]struct{})
	walkCapped := false
	_ = fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(candidates) >= maxVaultDaemonNotes {
			walkCapped = true
			return fs.SkipAll
		}
		if walkErr != nil || rel == "." {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(name, ".") || ShouldSkipDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() || !IsMarkdown(name) {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		candidates = append(candidates, candidate{rel: rel, relSlash: relSlash, name: name})
		candSet[relSlash] = struct{}{}
		if batchSize > 0 && len(candidates)%512 == 0 {
			runtime.Gosched()
		}
		return nil
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}

	d.totalCount.Store(int64(len(candidates)))

	type existingMeta struct {
		size   int64
		mtime  int64
		tokens int64
		clean  int64
	}
	d.mu.RLock()
	prevMeta := make(map[string]existingMeta, len(d.notes))
	curBytes := d.totalTextBytes
	curTokens := d.totalSectionTokens
	curClean := d.totalCleanText
	for relSlash, existing := range d.notes {
		if existing == nil {
			continue
		}
		toks := entryTokenCount(existing)
		cleanLen := int64(len(existing.CleanText))
		if _, stillPresent := candSet[relSlash]; !stillPresent {
			// Reclaim budget for files no longer present on disk.
			curBytes = max(0, curBytes-existing.Size)
			curTokens = max(0, curTokens-toks)
			curClean = max(0, curClean-cleanLen)
			continue
		}
		prevMeta[relSlash] = existingMeta{
			size:   existing.Size,
			mtime:  existing.ModTimeNano,
			tokens: toks,
			clean:  cleanLen,
		}
	}
	d.mu.RUnlock()

	maxBytes := d.maxTextBytes()
	maxTokBytes := d.maxSectionTokenBytes()
	maxTokEntries := d.maxSectionTokenEntries()
	pubInterval := d.publishInterval()

	stepSize := batchSize
	if stepSize <= 0 {
		stepSize = vaultIndexBatchSize
	}
	seen := make(map[string]bool, len(candidates))
	oversize := make(map[string]vaultFileVersion)
	incompletePaths := make(map[string]struct{})
	incompleteGlobal := walkCapped
	batchUpdates := make([]*VaultNoteEntry, 0, stepSize)
	lastPublish := time.Now()
	dirty := false
	processed := 0

	flushBatch := func() {
		if len(batchUpdates) == 0 {
			return
		}
		published := false
		d.mu.Lock()
		for _, entry := range batchUpdates {
			d.putNoteLocked(entry.RelSlash, entry)
		}
		dirty = true
		if batchSize > 0 && time.Since(lastPublish) >= pubInterval {
			d.publishSnapshotLocked()
			dirty = false
			lastPublish = time.Now()
			published = true
		}
		d.mu.Unlock()
		batchUpdates = batchUpdates[:0]
		if published && d.opts.OnUpdate != nil {
			d.opts.OnUpdate()
		}
	}

	// Run Lstat, ReadFile, and buildVaultNoteEntryWithOptions strictly outside d.mu.Lock().
	for _, cand := range candidates {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d.fsStats.Add(1)
		info, statErr := rootHandle.Lstat(cand.rel)
		processed++
		prev, existed := prevMeta[cand.relSlash]
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
			incompletePaths[cand.relSlash] = struct{}{}
			if existed {
				curBytes = max(0, curBytes-prev.size)
				curTokens = max(0, curTokens-prev.tokens)
				curClean = max(0, curClean-prev.clean)
			}
			d.indexedCount.Store(int64(processed))
			continue
		}
		if info.Size() > 2<<20 {
			oversize[cand.relSlash] = vaultFileVersion{Size: info.Size(), ModTimeNano: info.ModTime().UnixNano()}
			if existed {
				curBytes = max(0, curBytes-prev.size)
				curTokens = max(0, curTokens-prev.tokens)
				curClean = max(0, curClean-prev.clean)
			}
			d.indexedCount.Store(int64(processed))
			continue
		}
		mtime := info.ModTime().UnixNano()
		if existed && prev.size == info.Size() && prev.mtime == mtime {
			seen[cand.relSlash] = true
			d.indexedCount.Store(int64(processed))
			continue
		}
		if curBytes-prev.size+info.Size() > maxBytes {
			incompletePaths[cand.relSlash] = struct{}{}
			if existed {
				curBytes = max(0, curBytes-prev.size)
				curTokens = max(0, curTokens-prev.tokens)
				curClean = max(0, curClean-prev.clean)
			}
			d.indexedCount.Store(int64(processed))
			continue
		}
		d.fsReads.Add(1)
		rawBytes, readErr := rootHandle.ReadFile(cand.rel)
		var decoded DecodedText
		decodeErr := readErr
		if readErr == nil {
			decoded, decodeErr = DecodeText(rawBytes)
		}
		if decodeErr != nil {
			incompletePaths[cand.relSlash] = struct{}{}
			if existed {
				curBytes = max(0, curBytes-prev.size)
				curTokens = max(0, curTokens-prev.tokens)
				curClean = max(0, curClean-prev.clean)
			}
			d.indexedCount.Store(int64(processed))
			continue
		}
		seen[cand.relSlash] = true
		clean := []byte(decoded.Text)
		includeTokens := max(0, curBytes-prev.size) < maxTokBytes && max(0, curTokens-prev.tokens) < maxTokEntries
		keepClean := max(0, curClean-prev.clean)+int64(len(clean)) <= vaultCleanTextBudgetBytes
		entry := buildVaultNoteEntryWithRaw(d.root, cand.relSlash, cand.name, info.Size(), mtime, rawBytes, clean, includeTokens, keepClean)
		entryToks := entryTokenCount(entry)
		curBytes = max(0, curBytes-prev.size) + entry.Size
		curTokens = max(0, curTokens-prev.tokens) + entryToks
		curClean = max(0, curClean-prev.clean) + int64(len(entry.CleanText))
		batchUpdates = append(batchUpdates, entry)
		d.indexedCount.Store(int64(processed))

		if len(batchUpdates) >= stepSize || (batchSize > 0 && processed%stepSize == 0) {
			flushBatch()
			if batchSize > 0 {
				runtime.Gosched()
			}
		}
	}
	flushBatch()

	d.mu.Lock()
	var toRemove []string
	for relSlash := range d.notes {
		if !seen[relSlash] {
			toRemove = append(toRemove, relSlash)
		}
	}
	for _, relSlash := range toRemove {
		if d.removeNoteLocked(relSlash) {
			dirty = true
		}
	}
	oversizeChanged := !maps.Equal(d.oversizeRels, oversize)
	incomplete := incompleteGlobal || len(incompletePaths) > 0
	incompleteChanged := d.scanIncomplete != incomplete
	d.oversizeRels = oversize
	d.scanIncompleteGlobal = incompleteGlobal
	if len(incompletePaths) > 0 {
		d.scanIncompletePaths = incompletePaths
	} else {
		d.scanIncompletePaths = nil
	}
	d.scanIncomplete = incomplete

	wasReady := d.scanReady
	d.scanReady = true
	if !wasReady || dirty || oversizeChanged || incompleteChanged || len(d.sortedRels) != len(d.notes) || d.snap.Load() == nil {
		d.publishSnapshotLocked()
	}
	d.indexedCount.Store(int64(len(d.notes)))
	d.totalCount.Store(int64(len(d.notes)))
	d.mu.Unlock()
	d.emitNotify()
	if d.opts.OnUpdate != nil {
		d.opts.OnUpdate()
	}
	return nil
}

func (d *VaultDaemon) ensureNotesMutableLocked() {
	if d.notes == nil {
		d.notes = make(map[string]*VaultNoteEntry)
		d.notesShared = false
	} else if d.notesShared {
		d.notes = maps.Clone(d.notes)
		d.notesShared = false
		d.notesClones.Add(1)
	}
}

func (d *VaultDaemon) ensureDocFreqMutableLocked() {
	if d.docFreq == nil {
		d.docFreq = make(map[string]int)
		d.docFreqShared = false
	} else if d.docFreqShared {
		d.docFreq = maps.Clone(d.docFreq)
		d.docFreqShared = false
		d.docFreqClones.Add(1)
	}
}

func (d *VaultDaemon) removeNoteLocked(rel string) bool {
	old, existed := d.notes[rel]
	if !existed {
		return false
	}
	d.ensureNotesMutableLocked()
	delete(d.notes, rel)
	d.relsDirty = true
	if old == nil {
		return true
	}
	d.totalTextBytes = max(0, d.totalTextBytes-old.Size)
	d.totalCleanText = max(0, d.totalCleanText-int64(len(old.CleanText)))
	hasTokens := false
	for _, sec := range old.Sections {
		if !isIndexedSection(sec) {
			continue
		}
		d.totalChunks = max(0, d.totalChunks-1)
		d.totalChunkLen = max(0, d.totalChunkLen-sec.Length)
		d.totalSectionTokens = max(0, d.totalSectionTokens-int64(len(sec.Tokens)))
		if len(sec.Tokens) > 0 {
			hasTokens = true
		}
	}
	if hasTokens {
		d.ensureDocFreqMutableLocked()
		for _, sec := range old.Sections {
			if !isIndexedSection(sec) {
				continue
			}
			for tok := range sec.Tokens {
				if c := d.docFreq[tok] - 1; c <= 0 {
					delete(d.docFreq, tok)
				} else {
					d.docFreq[tok] = c
				}
			}
		}
	}
	return true
}

func (d *VaultDaemon) putNoteLocked(rel string, entry *VaultNoteEntry) {
	old, existed := d.notes[rel]
	d.ensureNotesMutableLocked()
	d.notes[rel] = entry
	if !existed {
		d.relsDirty = true
	}
	if existed && old != nil {
		d.totalTextBytes = max(0, d.totalTextBytes-old.Size)
		d.totalCleanText = max(0, d.totalCleanText-int64(len(old.CleanText)))
		for _, sec := range old.Sections {
			if !isIndexedSection(sec) {
				continue
			}
			d.totalChunks = max(0, d.totalChunks-1)
			d.totalChunkLen = max(0, d.totalChunkLen-sec.Length)
			d.totalSectionTokens = max(0, d.totalSectionTokens-int64(len(sec.Tokens)))
		}
	}
	if entry != nil {
		d.totalTextBytes += entry.Size
		d.totalCleanText += int64(len(entry.CleanText))
		for _, sec := range entry.Sections {
			if !isIndexedSection(sec) {
				continue
			}
			d.totalChunks++
			d.totalChunkLen += sec.Length
			d.totalSectionTokens += int64(len(sec.Tokens))
		}
	}
	if existed {
		delta := computeDocFreqDelta(old, entry)
		if len(delta) > 0 {
			d.ensureDocFreqMutableLocked()
			for tok, diff := range delta {
				if c := d.docFreq[tok] + diff; c <= 0 {
					delete(d.docFreq, tok)
				} else {
					d.docFreq[tok] = c
				}
			}
		}
		return
	}
	if noteHasDocFreqTokens(entry) {
		d.ensureDocFreqMutableLocked()
		for _, sec := range entry.Sections {
			if !isIndexedSection(sec) {
				continue
			}
			for tok := range sec.Tokens {
				d.docFreq[tok]++
			}
		}
	}
}

// publishSnapshotLocked publishes the incrementally maintained corpus state as an
// immutable snapshot without double-cloning rels or docFreq (using copy-on-write on
// the next mutation via ensureNotesMutableLocked / ensureDocFreqMutableLocked).
// During the initial scan (!scanReady), transitional snapshots expose Notes only
// (DocFreq: nil, Ready: false) so docFreq is never cloned O(N^2) times mid-scan.
func (d *VaultDaemon) publishSnapshotLocked() {
	if d.notes == nil {
		d.notes = make(map[string]*VaultNoteEntry)
	}
	if d.docFreq == nil {
		d.docFreq = make(map[string]int)
	}
	if !d.scanReady {
		d.notesShared = true
		seq := d.snapshotSeq.Add(1)
		d.snap.Store(&VaultSnapshot{
			Notes:       d.notes,
			SortedRels:  nil,
			DocFreq:     nil,
			TotalChunks: 0,
			AvgChunkLen: 1,
			Ready:       false,
			Seq:         seq,
		})
		d.snapshotPublishes.Add(1)
		return
	}
	if d.relsDirty || len(d.sortedRels) != len(d.notes) || (len(d.notes) > 0 && d.sortedRels == nil) {
		rels := make([]string, 0, len(d.notes))
		for rel := range d.notes {
			rels = append(rels, rel)
		}
		slices.Sort(rels)
		d.sortedRels = rels
		d.relsDirty = false
	}
	if d.totalChunks > 0 {
		d.avgChunkLen = float64(d.totalChunkLen) / float64(d.totalChunks)
	} else {
		d.avgChunkLen = 1
	}
	d.notesShared = true
	d.docFreqShared = true
	seq := d.snapshotSeq.Add(1)
	d.snap.Store(&VaultSnapshot{
		Notes:            d.notes,
		SortedRels:       d.sortedRels,
		DocFreq:          d.docFreq,
		TotalChunks:      d.totalChunks,
		AvgChunkLen:      d.avgChunkLen,
		Ready:            true,
		Seq:              seq,
		FullTextComplete: vaultSnapshotFullTextComplete(d.notes),
		OversizeRels:     d.snapshotOversizeRelsLocked(),
		ScanIncomplete:   d.scanIncomplete,
		oversizeMeta:     d.snapshotOversizeMetaLocked(),
		root:             d.root,
	})
	d.snapshotPublishes.Add(1)
}

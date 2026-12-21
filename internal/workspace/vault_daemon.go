package workspace

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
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

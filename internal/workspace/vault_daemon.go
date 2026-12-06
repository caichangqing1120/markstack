package workspace

import (
	"bytes"
	"context"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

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

func buildVaultNoteEntry(absRoot, relSlash, fileName string, size, mtime int64, clean []byte) *VaultNoteEntry {
	src := string(clean)
	title, tagSet := extractNoteMetadata(fileName, clean)
	if strings.TrimSpace(title) == "" {
		title = strings.TrimSuffix(fileName, filepath.Ext(fileName))
	}
	var tags []string
	for tg := range tagSet {
		tags = append(tags, tg)
	}
	slices.Sort(tags)

	headings := ExtractHeadings(src)
	headingLowers := make([]string, len(headings))
	headingPinyins := make([]string, len(headings))
	for i, h := range headings {
		headingLowers[i] = strings.ToLower(h)
		headingPinyins[i] = PinyinInitials(h)
	}

	var relLinks []string
	for _, rl := range scanRelativeMarkdownLinks(src) {
		relLinks = append(relLinks, rl.target)
	}

	sections := splitMarkdownIntoBM25Chunks(title, tags, src)
	return &VaultNoteEntry{
		RelSlash:       relSlash,
		AbsPath:        filepath.Join(absRoot, filepath.FromSlash(relSlash)),
		Title:          title,
		TitleLower:     strings.ToLower(title),
		RelLower:       strings.ToLower(relSlash),
		Pinyin:         PinyinInitials(title + " " + strings.TrimSuffix(fileName, filepath.Ext(fileName))),
		Size:           size,
		ModTimeNano:    mtime,
		Headings:       headings,
		HeadingLowers:  headingLowers,
		HeadingPinyins: headingPinyins,
		Tags:           tags,
		WikiOut:        ParseWikiLinks(clean),
		RelLinkOut:     relLinks,
		Sections:       sections,
	}
}

func splitMarkdownIntoBM25Chunks(noteTitle string, tags []string, src string) []VaultSectionChunk {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	type rawSec struct {
		heading string
		lines   []string
	}
	var secs []rawSec
	cur := rawSec{heading: noteTitle}
	inFence := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(trimmed, "#") {
			lvl := 0
			for lvl < len(trimmed) && trimmed[lvl] == '#' {
				lvl++
			}
			if lvl >= 1 && lvl <= 6 && lvl < len(trimmed) && (trimmed[lvl] == ' ' || trimmed[lvl] == '\t') {
				if len(cur.lines) > 0 {
					secs = append(secs, cur)
				}
				cur = rawSec{heading: strings.TrimSpace(trimmed[lvl:])}
				continue
			}
		}
		if trimmed != "" && trimmed != "---" {
			cur.lines = append(cur.lines, trimmed)
		}
	}
	if len(cur.lines) > 0 || len(secs) == 0 {
		secs = append(secs, cur)
	}

	tagBoostText := strings.Join(tags, " ")
	out := make([]VaultSectionChunk, 0, len(secs))
	for _, s := range secs {
		body := strings.Join(s.lines, "\n")
		excerpt := body
		if len(excerpt) > 360 {
			excerpt = excerpt[:360] + "…"
		}
		tokens, totalLen := tokenizeBM25F(noteTitle, s.heading, tagBoostText, body)
		out = append(out, VaultSectionChunk{
			Heading: s.heading,
			Excerpt: excerpt,
			Tokens:  tokens,
			Length:  max(1, totalLen),
		})
	}
	return out
}

func tokenizeBM25F(title, heading, tags, body string) (map[string]int, int) {
	tf := make(map[string]int, 32)
	totalLen := 0
	addSegment := func(text string, weight int) {
		lower := strings.ToLower(text)
		var word strings.Builder
		var cjk []rune
		flushWord := func() {
			if word.Len() == 0 {
				return
			}
			w := word.String()
			word.Reset()
			if len(w) < 2 {
				return
			}
			tf[w] += weight
			totalLen += weight
			if len(w) >= 5 {
				tf["p:"+w[:4]] += max(1, weight/2)
			}
		}
		flushCJK := func() {
			if len(cjk) == 0 {
				return
			}
			for i, r := range cjk {
				tf[string(r)] += weight
				totalLen += weight
				if i+1 < len(cjk) {
					tf[string(cjk[i:i+2])] += weight * 2
				}
			}
			cjk = cjk[:0]
		}
		for _, r := range lower {
			if r >= 0x4e00 && r <= 0x9fff {
				flushWord()
				cjk = append(cjk, r)
			} else if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
				flushCJK()
				word.WriteRune(r)
			} else {
				flushWord()
				flushCJK()
			}
		}
		flushWord()
		flushCJK()
	}
	addSegment(title, 3)
	addSegment(heading, 2)
	addSegment(tags, 2)
	addSegment(body, 1)
	return tf, totalLen
}

// NoteRelatives returns all Markdown relative paths in the snapshot without locks or I/O.
func (s *VaultSnapshot) NoteRelatives() []string {
	if s == nil {
		return nil
	}
	return slices.Clone(s.SortedRels)
}

// NoteRelatives returns all Markdown relative paths in the workspace without any 400-note cap.
func (d *VaultDaemon) NoteRelatives() []string {
	return d.Snapshot().NoteRelatives()
}

// MatchWikilinks delegates lock-free to the latest immutable snapshot.
func (d *VaultDaemon) MatchWikilinks(query string, limit int) []WikilinkCandidate {
	return d.Snapshot().MatchWikilinks(query, limit)
}

// MatchWikilinks performs zero-IO, lock-free in-memory candidate matching across all workspace notes and headings,
// supporting substring, fuzzy subsequence, and Chinese Pinyin initials (e.g. "jgsj" -> "架构设计").
func (s *VaultSnapshot) MatchWikilinks(query string, limit int) []WikilinkCandidate {
	if s == nil {
		return nil
	}
	if limit <= 0 {
		limit = 12
	}

	noteQuery := strings.TrimSpace(query)
	headingQuery := ""
	hasHash := false
	if idx := strings.IndexByte(query, '#'); idx >= 0 {
		noteQuery = strings.TrimSpace(query[:idx])
		headingQuery = strings.ToLower(strings.TrimSpace(query[idx+1:]))
		hasHash = true
	}
	nqLower := strings.ToLower(noteQuery)

	type scoredCand struct {
		cand  WikilinkCandidate
		score int
	}
	var scored []scoredCand
	exactFound := false

	for _, rel := range s.SortedRels {
		entry := s.Notes[rel]
		if entry == nil {
			continue
		}
		baseNoExt := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
		baseLower := strings.ToLower(baseNoExt)
		if baseLower == nqLower || entry.TitleLower == nqLower || entry.RelLower == nqLower+".md" {
			exactFound = true
		}

		noteScore := 0
		switch {
		case nqLower == "":
			noteScore = 10
		case baseLower == nqLower || entry.TitleLower == nqLower:
			noteScore = 120
		case strings.HasPrefix(baseLower, nqLower) || strings.HasPrefix(entry.TitleLower, nqLower):
			noteScore = 90
		case strings.Contains(baseLower, nqLower) || strings.Contains(entry.TitleLower, nqLower) || strings.Contains(entry.RelLower, nqLower):
			noteScore = 70
		case strings.Contains(entry.Pinyin, nqLower):
			noteScore = 60
		case isSubsequenceASCII(nqLower, entry.Pinyin) || isSubsequenceASCII(nqLower, baseLower):
			noteScore = 40
		default:
			continue
		}

		if !hasHash {
			display := baseNoExt
			if dir := filepath.ToSlash(filepath.Dir(rel)); dir != "." && dir != "" {
				display = baseNoExt + "  (" + dir + ")"
			}
			scored = append(scored, scoredCand{
				cand:  WikilinkCandidate{RelPath: rel, Display: display},
				score: noteScore,
			})
			continue
		}

		for hi, h := range entry.Headings {
			hLow := entry.HeadingLowers[hi]
			hPin := entry.HeadingPinyins[hi]
			hScore := 0
			switch {
			case headingQuery == "":
				hScore = 20
			case strings.HasPrefix(hLow, headingQuery):
				hScore = 80
			case strings.Contains(hLow, headingQuery):
				hScore = 60
			case strings.Contains(hPin, headingQuery):
				hScore = 45
			default:
				continue
			}
			scored = append(scored, scoredCand{
				cand: WikilinkCandidate{
					RelPath: rel,
					Heading: h,
					Display: baseNoExt + " › " + h,
				},
				score: noteScore + hScore,
			})
		}
	}

	slices.SortFunc(scored, func(a, b scoredCand) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.cand.RelPath, b.cand.RelPath)
	})

	out := make([]WikilinkCandidate, 0, min(limit, len(scored)+1))
	for i := 0; i < len(scored) && len(out) < limit; i++ {
		out = append(out, scored[i].cand)
	}
	if !hasHash && noteQuery != "" && !exactFound && len(out) < limit {
		cleanNew := strings.TrimSuffix(noteQuery, ".md") + ".md"
		out = append(out, WikilinkCandidate{
			RelPath:   cleanNew,
			Display:   strings.TrimSuffix(noteQuery, ".md"),
			CreateNew: true,
		})
	}
	return out
}

// SearchSectionsBM25 delegates lock-free to the latest immutable snapshot.
func (d *VaultDaemon) SearchSectionsBM25(query, excludeAbsPath string, topK int) []NoteSnippet {
	return d.Snapshot().SearchSectionsBM25(query, excludeAbsPath, topK)
}

// SearchSectionsBM25 ranks section-level chunks across the entire vault using BM25F.
func (s *VaultSnapshot) SearchSectionsBM25(query, excludeAbsPath string, topK int) []NoteSnippet {
	if s == nil || topK <= 0 || strings.TrimSpace(query) == "" {
		return nil
	}
	qTokens, _ := tokenizeBM25F("", "", "", query)
	if len(qTokens) == 0 {
		return nil
	}

	exclClean := ""
	if strings.TrimSpace(excludeAbsPath) != "" {
		if abs, err := filepath.Abs(excludeAbsPath); err == nil {
			if eval, eErr := filepath.EvalSymlinks(abs); eErr == nil {
				exclClean = eval
			} else {
				exclClean = filepath.Clean(abs)
			}
		}
	}

	if s.TotalChunks == 0 {
		return nil
	}
	const k1 = 1.5
	const b = 0.75
	N := float64(s.TotalChunks)

	var best []NoteSnippet
	for _, rel := range s.SortedRels {
		entry := s.Notes[rel]
		if entry == nil || (exclClean != "" && entry.AbsPath == exclClean) {
			continue
		}
		bestNoteScore := 0.0
		bestExcerpt := ""
		bestHeading := ""
		for _, sec := range entry.Sections {
			score := 0.0
			normLen := 1 - b + b*(float64(sec.Length)/max(1.0, s.AvgChunkLen))
			for qTok, qWeight := range qTokens {
				tf := sec.Tokens[qTok]
				if tf == 0 {
					continue
				}
				df := float64(s.DocFreq[qTok])
				idf := math.Log(1 + (N-df+0.5)/(df+0.5))
				tfNorm := (float64(tf) * (k1 + 1)) / (float64(tf) + k1*normLen)
				score += idf * tfNorm * float64(qWeight)
			}
			if score > bestNoteScore {
				bestNoteScore = score
				bestExcerpt = sec.Excerpt
				bestHeading = sec.Heading
			}
		}
		if bestNoteScore > 0 {
			best = append(best, NoteSnippet{
				Path:     entry.AbsPath,
				Relative: entry.RelSlash,
				Title:    entry.Title,
				Heading:  bestHeading,
				Snippet:  bestExcerpt,
				Score:    bestNoteScore,
			})
		}
	}

	slices.SortFunc(best, func(a, b NoteSnippet) int {
		if a.Score > b.Score {
			return -1
		}
		if a.Score < b.Score {
			return 1
		}
		return strings.Compare(a.Relative, b.Relative)
	})
	if len(best) > topK {
		best = best[:topK]
	}
	return best
}

func isSubsequenceASCII(needle, haystack string) bool {
	if needle == "" || len(needle) > len(haystack) {
		return false
	}
	ni := 0
	for i := 0; i < len(haystack) && ni < len(needle); i++ {
		if haystack[i] == needle[ni] {
			ni++
		}
	}
	return ni == len(needle)
}

// Compact GB2312 / high-frequency CJK initial map + Unicode Han Pinyin boundary table for fast local initials
var commonHanInitials = map[rune]byte{
	'架': 'j', '构': 'g', '设': 's', '计': 'j', '系': 'x', '统': 't', '方': 'f', '案': 'a',
	'算': 's', '法': 'f', '数': 's', '据': 'j', '库': 'k', '缓': 'h', '存': 'c', '网': 'w',
	'络': 'l', '协': 'x', '安': 'a', '全': 'q', '加': 'j', '密': 'm', '日': 'r',
	'记': 'j', '周': 'z', '报': 'b', '会': 'h', '议': 'y', '笔': 'b', '项': 'x', '目': 'm',
	'规': 'g', '划': 'h', '测': 'c', '试': 's', '发': 'f', '布': 'b', '部': 'b', '署': 's',
	'性': 'x', '能': 'n', '优': 'y', '化': 'h', '崩': 'b', '溃': 'k', '恢': 'h', '复': 'f',
	'前': 'q', '端': 'd', '后': 'h', '服': 'f', '务': 'w', '接': 'j', '口': 'k', '文': 'w',
	'模': 'm', '型': 'x', '向': 'x', '量': 'l', '检': 'j', '索': 's', '图': 't',
	'谱': 'p', '双': 's', '链': 'l', '标': 'b', '签': 'q', '归': 'g', '档': 'd', '总': 'z',
	'结': 'j', '读': 'd', '书': 's', '研': 'y', '究': 'j', '论': 'l', '导': 'd', '出': 'c',
}

// PinyinInitials extracts ASCII lowercase initials for mixed Chinese/English titles.
func PinyinInitials(s string) string {
	var b strings.Builder
	prevASCII := false
	for _, r := range strings.ToLower(s) {
		if initByte, ok := commonHanInitials[r]; ok {
			b.WriteByte(initByte)
			prevASCII = false
			continue
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if !prevASCII {
				b.WriteRune(r)
				prevASCII = true
			}
		} else {
			prevASCII = false
		}
	}
	return b.String()
}

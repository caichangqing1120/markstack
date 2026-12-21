package workspace

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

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

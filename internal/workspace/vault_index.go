package workspace

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	vaultIndexDir  = ".markstack/cache"
	vaultIndexFile = ".markstack/cache/index-v1.json"
)

type vaultIndexDoc struct {
	Size        int64              `json:"size"`
	ModTimeNano int64              `json:"mtime"`
	Title       string             `json:"title"`
	DocLen      int                `json:"docLen"`
	Weights     map[string]float64 `json:"weights"`
}

type vaultIndexDisk struct {
	Version int                      `json:"version"`
	Entries map[string]vaultIndexDoc `json:"entries"`
}

// VaultIndexStats summarizes incremental vault index cache state and last-query hit ratio.
type VaultIndexStats struct {
	CachedNotes int  `json:"cachedNotes"`
	DiskBacked  bool `json:"diskBacked"`
	LastHits    int  `json:"lastHits"`
	LastMisses  int  `json:"lastMisses"`
}

var (
	vaultIdxMu     sync.Mutex
	vaultIdxMem    = make(map[string]*vaultIndexDisk)
	vaultIdxStats  = make(map[string]VaultIndexStats)
	vaultIdxTmpSeq atomic.Uint64
)

// EvictVaultIndex removes the cached in-memory persistent index and stats for root.
// The on-disk cache file (.markstack/cache/index-v1.json) is preserved.
func EvictVaultIndex(root string) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return
	}
	rawClean := filepath.Clean(trimmed)
	absKey := rawClean
	if abs, err := filepath.Abs(rawClean); err == nil {
		absKey = filepath.Clean(abs)
	}
	canonical := absKey
	if eval, err := filepath.EvalSymlinks(absKey); err == nil {
		canonical = filepath.Clean(eval)
	}
	vaultIdxMu.Lock()
	for _, key := range []string{rawClean, absKey, canonical} {
		delete(vaultIdxMem, key)
		delete(vaultIdxStats, key)
	}
	vaultIdxMu.Unlock()
}

// InspectVaultIndex returns current persistent index statistics for root.
func InspectVaultIndex(root string) VaultIndexStats {
	if strings.TrimSpace(root) == "" {
		return VaultIndexStats{}
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return VaultIndexStats{}
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	rootHandle, openErr := os.OpenRoot(absRoot)
	if openErr != nil {
		return VaultIndexStats{}
	}
	defer rootHandle.Close()

	diskExists := false
	if info, statErr := rootHandle.Stat(vaultIndexFile); statErr == nil && info.Mode().IsRegular() {
		diskExists = true
	}
	vaultIdxMu.Lock()
	mem, ok := vaultIdxMem[absRoot]
	st := vaultIdxStats[absRoot]
	diskCount := 0
	if ok && mem != nil {
		diskCount = len(mem.Entries)
	}
	vaultIdxMu.Unlock()

	if !ok && diskExists {
		loaded := loadVaultIndexFromDisk(rootHandle)
		vaultIdxMu.Lock()
		if existing, exists := vaultIdxMem[absRoot]; exists && existing != nil {
			diskCount = len(existing.Entries)
		} else {
			vaultIdxMem[absRoot] = loaded
			diskCount = len(loaded.Entries)
		}
		st = vaultIdxStats[absRoot]
		vaultIdxMu.Unlock()
	}

	st.CachedNotes = diskCount
	st.DiskBacked = diskExists
	return st
}

func loadVaultIndexFromDisk(rootHandle *os.Root) *vaultIndexDisk {
	idx := &vaultIndexDisk{Version: 1, Entries: make(map[string]vaultIndexDoc)}
	raw, err := rootHandle.ReadFile(vaultIndexFile)
	if err != nil || len(raw) == 0 || len(raw) > 16<<20 {
		return idx
	}
	var parsed vaultIndexDisk
	if json.Unmarshal(raw, &parsed) == nil && parsed.Version == 1 && parsed.Entries != nil {
		return &parsed
	}
	return idx
}

func saveVaultIndexToDisk(rootHandle *os.Root, idx *vaultIndexDisk) bool {
	if err := rootHandle.MkdirAll(vaultIndexDir, 0o755); err != nil {
		return false
	}
	encoded, err := json.Marshal(idx)
	if err != nil || len(encoded) > 16<<20 {
		return false
	}
	tmpPath := fmt.Sprintf("%s.%d.%d.tmp", vaultIndexFile, os.Getpid(), vaultIdxTmpSeq.Add(1))
	f, err := rootHandle.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return false
	}
	_, writeErr := f.Write(encoded)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = rootHandle.Remove(tmpPath)
		return false
	}
	if err := rootHandle.Rename(tmpPath, vaultIndexFile); err != nil {
		// Windows fallback if destination exists
		_ = rootHandle.Remove(vaultIndexFile)
		if err2 := rootHandle.Rename(tmpPath, vaultIndexFile); err2 != nil {
			_ = rootHandle.Remove(tmpPath)
			return false
		}
	}
	return true
}

func buildVaultIndexDoc(fileName string, cleanBytes []byte, size, mtimeNano int64) vaultIndexDoc {
	title, tags := extractNoteMetadata(fileName, cleanBytes)
	bodyToks := tokenizeBM25(string(cleanBytes))
	titleToks := tokenizeBM25(title + " " + strings.TrimSuffix(fileName, filepath.Ext(fileName)))
	weights := make(map[string]float64, min(256, len(bodyToks)+len(titleToks)+8))
	for _, t := range bodyToks {
		weights[t] += 1.0
	}
	for _, t := range titleToks {
		weights[t] += 3.0
	}
	for tag := range tags {
		for _, t := range tokenizeBM25(tag) {
			weights[t] += 2.5
		}
	}
	return vaultIndexDoc{
		Size:        size,
		ModTimeNano: mtimeNano,
		Title:       title,
		DocLen:      max(1, len(bodyToks)),
		Weights:     weights,
	}
}

type cachedWalkCandidate struct {
	absPath  string
	relOS    string
	relSlash string
	title    string
	raw      string // populated on cache miss; lazily loaded for top-K hits
	tf       map[string]float64
	docLen   float64
}

func walkVaultWithIndex(absRoot string, rootHandle *os.Root, excludeAbsPath string, seenQ map[string]bool, checkCancel func() bool) ([]cachedWalkCandidate, map[string]int, float64) {
	vaultIdxMu.Lock()
	memIdx, ok := vaultIdxMem[absRoot]
	var snapshotEntries map[string]vaultIndexDoc
	if ok && memIdx != nil {
		snapshotEntries = maps.Clone(memIdx.Entries)
	}
	vaultIdxMu.Unlock()

	if !ok || memIdx == nil {
		loaded := loadVaultIndexFromDisk(rootHandle)
		vaultIdxMu.Lock()
		if existing, exists := vaultIdxMem[absRoot]; exists && existing != nil {
			snapshotEntries = maps.Clone(existing.Entries)
		} else {
			vaultIdxMem[absRoot] = loaded
			snapshotEntries = maps.Clone(loaded.Entries)
		}
		vaultIdxMu.Unlock()
	}

	visited := make(map[string]bool, len(snapshotEntries))
	updates := make(map[string]vaultIndexDoc)
	dirty := false
	hits, misses := 0, 0
	scanned := 0
	aborted := false

	var docs []cachedWalkCandidate
	df := make(map[string]int, len(seenQ))
	var totalLen float64

	_ = fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if checkCancel() || scanned >= 1000 {
			aborted = true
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
		info, statErr := rootHandle.Lstat(rel)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 512<<10 {
			return nil
		}
		scanned++
		relSlash := filepath.ToSlash(rel)
		visited[relSlash] = true

		size := info.Size()
		mtime := info.ModTime().UnixNano()
		docEntry, isHit := snapshotEntries[relSlash]
		var rawLoaded string
		if isHit && docEntry.Size == size && docEntry.ModTimeNano == mtime && docEntry.Weights != nil {
			hits++
		} else {
			rawBytes, readErr := rootHandle.ReadFile(rel)
			if readErr != nil {
				return nil
			}
			decoded, decodeErr := DecodeText(rawBytes)
			if decodeErr != nil {
				return nil
			}
			cleanBytes := []byte(decoded.Text)
			rawLoaded = string(cleanBytes)
			docEntry = buildVaultIndexDoc(name, cleanBytes, size, mtime)
			updates[relSlash] = docEntry
			dirty = true
			misses++
		}

		fullPath := filepath.Join(absRoot, filepath.FromSlash(rel))
		if excludeAbsPath != "" && fullPath == excludeAbsPath {
			return nil
		}

		tf := make(map[string]float64, len(seenQ))
		for qTerm := range seenQ {
			if w := docEntry.Weights[qTerm]; w > 0 {
				tf[qTerm] = w
			}
		}
		if len(tf) == 0 {
			return nil
		}
		for term := range tf {
			df[term]++
		}
		dLen := float64(max(1, docEntry.DocLen))
		totalLen += dLen
		docs = append(docs, cachedWalkCandidate{
			absPath:  fullPath,
			relOS:    rel,
			relSlash: relSlash,
			title:    docEntry.Title,
			raw:      rawLoaded,
			tf:       tf,
			docLen:   dLen,
		})
		return nil
	})

	vaultIdxMu.Lock()
	cur := vaultIdxMem[absRoot]
	if cur == nil {
		cur = &vaultIndexDisk{Version: 1, Entries: make(map[string]vaultIndexDoc)}
		vaultIdxMem[absRoot] = cur
	}
	for k, v := range updates {
		cur.Entries[k] = v
	}
	if !aborted {
		for k := range cur.Entries {
			if !visited[k] {
				delete(cur.Entries, k)
				dirty = true
			}
		}
	}
	cachedCount := len(cur.Entries)
	var toSave *vaultIndexDisk
	if dirty {
		toSave = &vaultIndexDisk{Version: 1, Entries: maps.Clone(cur.Entries)}
	}
	vaultIdxMu.Unlock()

	// Perform JSON marshaling and disk I/O strictly outside vaultIdxMu.
	diskSaved := false
	if toSave != nil {
		diskSaved = saveVaultIndexToDisk(rootHandle, toSave)
	} else {
		if info, err := rootHandle.Stat(vaultIndexFile); err == nil && info.Mode().IsRegular() {
			diskSaved = true
		}
	}

	vaultIdxMu.Lock()
	if vaultIdxMem[absRoot] != nil {
		vaultIdxStats[absRoot] = VaultIndexStats{
			CachedNotes: cachedCount,
			DiskBacked:  diskSaved,
			LastHits:    hits,
			LastMisses:  misses,
		}
	}
	vaultIdxMu.Unlock()

	return docs, df, totalLen
}

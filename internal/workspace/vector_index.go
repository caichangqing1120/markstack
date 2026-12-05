package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"hash/fnv"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
)

const (
	vectorDim       = 128
	vectorIndexFile = ".markstack/cache/vectors-v1.json"
)

type vectorIndexDoc struct {
	Size        int64              `json:"size"`
	ModTimeNano int64              `json:"mtime"`
	Title       string             `json:"title"`
	Vec         [vectorDim]float32 `json:"vec"`
}

type vectorIndexDisk struct {
	Version int                       `json:"version"`
	Entries map[string]vectorIndexDoc `json:"entries"`
}

var (
	vecIdxMu  sync.Mutex
	vecIdxMem = make(map[string]*vectorIndexDisk)
)

// SemanticSynonymClusters maps cross-lingual and conceptual synonyms to shared semantic concept IDs
// so offline local vector search recalls semantically related notes even when phrasing differs.
var semanticConceptGroups = [][]string{
	{"consensus", "raft", "paxos", "quorum", "election", "leader", "共识", "选主", "一致性", "分布式"},
	{"crash", "recovery", "wal", "journal", "snapshot", "backup", "崩溃", "恢复", "断电", "快照", "容灾"},
	{"encrypt", "aes", "gcm", "argon2", "cipher", "zero-knowledge", "加密", "端到端", "密钥", "安全"},
	{"performance", "latency", "throughput", "benchmark", "memory", "fps", "性能", "延迟", "吞吐", "内存", "帧率", "基准"},
	{"diagram", "mermaid", "flowchart", "sequence", "gantt", "mindmap", "图表", "流程图", "时序图", "甘特图", "脑图", "思维导图"},
	{"citation", "bibtex", "reference", "bibliography", "paper", "manuscript", "文献", "引用", "尾注", "论文", "书稿"},
	{"graph", "backlink", "wikilink", "network", "node", "双链", "反链", "图谱", "知识网络"},
}

var tokenToConcept = func() map[string]int {
	m := make(map[string]int)
	for gid, group := range semanticConceptGroups {
		for _, word := range group {
			m[strings.ToLower(word)] = gid + 1
		}
	}
	return m
}()

// EmbedSemanticText128 computes a normalized 128-dimensional local semantic embedding
// combining word/character n-grams and bilingual concept projections.
func EmbedSemanticText128(text string) [vectorDim]float32 {
	var vec [vectorDim]float32
	lower := strings.ToLower(text)
	addFeature := func(feat string, weight float32) {
		h := fnv.New64a()
		_, _ = h.Write([]byte(feat))
		sum := h.Sum64()
		idx := int(sum % vectorDim)
		sign := float32(1.0)
		if (sum>>16)&1 == 1 {
			sign = -1.0
		}
		vec[idx] += sign * weight
	}

	// Token & concept projection
	var word strings.Builder
	var cjkRunes []rune
	flushWord := func() {
		if word.Len() == 0 {
			return
		}
		w := word.String()
		word.Reset()
		if len(w) < 2 {
			return
		}
		addFeature("w:"+w, 1.4)
		if len(w) >= 4 {
			addFeature("p:"+w[:4], 0.7)
		}
		if cid, ok := tokenToConcept[w]; ok {
			addFeature("c:"+string(rune('0'+cid)), 2.8)
		}
	}

	for _, r := range lower {
		if r >= 0x4e00 && r <= 0x9fff {
			flushWord()
			cjkRunes = append(cjkRunes, r)
			addFeature("u:"+string(r), 0.8)
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' {
			word.WriteRune(r)
		} else {
			flushWord()
			if len(cjkRunes) >= 2 {
				for i := 0; i+1 < len(cjkRunes); i++ {
					bg := string(cjkRunes[i : i+2])
					addFeature("b:"+bg, 1.5)
					if cid, ok := tokenToConcept[bg]; ok {
						addFeature("c:"+string(rune('0'+cid)), 2.8)
					}
				}
				for _, group := range semanticConceptGroups {
					chunk := string(cjkRunes)
					for _, kw := range group {
						if len(kw) >= 6 && strings.Contains(chunk, kw) {
							if cid, ok := tokenToConcept[kw]; ok {
								addFeature("c:"+string(rune('0'+cid)), 2.8)
							}
						}
					}
				}
			}
			cjkRunes = cjkRunes[:0]
		}
	}
	flushWord()
	if len(cjkRunes) >= 2 {
		chunk := string(cjkRunes)
		for i := 0; i+1 < len(cjkRunes); i++ {
			bg := string(cjkRunes[i : i+2])
			addFeature("b:"+bg, 1.5)
			if cid, ok := tokenToConcept[bg]; ok {
				addFeature("c:"+string(rune('0'+cid)), 2.8)
			}
		}
		for _, group := range semanticConceptGroups {
			for _, kw := range group {
				if len(kw) >= 6 && strings.Contains(chunk, kw) {
					if cid, ok := tokenToConcept[kw]; ok {
						addFeature("c:"+string(rune('0'+cid)), 2.8)
					}
				}
			}
		}
	}

	var norm float64
	for _, v := range vec {
		norm += float64(v * v)
	}
	if norm > 0 {
		inv := float32(1.0 / math.Sqrt(norm))
		for i := range vec {
			vec[i] *= inv
		}
	}
	return vec
}

func cosineSim128(a, b [vectorDim]float32) float64 {
	var dot float32
	for i := 0; i < vectorDim; i++ {
		dot += a[i] * b[i]
	}
	return float64(dot)
}

func loadVectorIndexLocked(rootHandle *os.Root) *vectorIndexDisk {
	idx := &vectorIndexDisk{Version: 1, Entries: make(map[string]vectorIndexDoc)}
	raw, err := rootHandle.ReadFile(vectorIndexFile)
	if err != nil || len(raw) == 0 || len(raw) > 24<<20 {
		return idx
	}
	var parsed vectorIndexDisk
	if json.Unmarshal(raw, &parsed) == nil && parsed.Version == 1 && parsed.Entries != nil {
		return &parsed
	}
	return idx
}

func saveVectorIndexLocked(rootHandle *os.Root, idx *vectorIndexDisk) {
	if err := rootHandle.MkdirAll(vaultIndexDir, 0o755); err != nil {
		return
	}
	encoded, err := json.Marshal(idx)
	if err != nil || len(encoded) > 24<<20 {
		return
	}
	tmp := vectorIndexFile + ".tmp"
	f, err := rootHandle.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	_, wErr := f.Write(encoded)
	cErr := f.Close()
	if wErr != nil || cErr != nil {
		_ = rootHandle.Remove(tmp)
		return
	}
	_ = rootHandle.Rename(tmp, vectorIndexFile)
}

// HybridRetrieveRelevantNotes fuses BM25 lexical retrieval with persistent 128-d semantic vector
// similarity via Reciprocal Rank Fusion (RRF), recalling both exact keyword hits and cross-phrasing matches.
func HybridRetrieveRelevantNotes(ctx context.Context, root, query, excludeAbsPath string, topK int) ([]NoteSnippet, error) {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(query) == "" || topK <= 0 {
		return nil, nil
	}
	bm25Hits, err := RetrieveRelevantNotes(ctx, root, query, excludeAbsPath, max(topK*2, 8))
	if err != nil {
		return nil, err
	}
	semHits, _ := SemanticSearchNotes(ctx, root, query, excludeAbsPath, max(topK*2, 8))
	if len(semHits) == 0 {
		if len(bm25Hits) > topK {
			bm25Hits = bm25Hits[:topK]
		}
		return bm25Hits, nil
	}

	type fusedItem struct {
		snippet NoteSnippet
		rrf     float64
	}
	byRel := make(map[string]*fusedItem)
	for rank, hit := range bm25Hits {
		score := 1.0 / float64(60+rank+1)
		cp := hit
		byRel[hit.Relative] = &fusedItem{snippet: cp, rrf: score}
	}
	for rank, hit := range semHits {
		score := 0.88 / float64(60+rank+1)
		if existing, ok := byRel[hit.Relative]; ok {
			existing.rrf += score
		} else {
			cp := hit
			byRel[hit.Relative] = &fusedItem{snippet: cp, rrf: score}
		}
	}

	merged := make([]fusedItem, 0, len(byRel))
	for _, v := range byRel {
		v.snippet.Score = v.rrf
		merged = append(merged, *v)
	}
	slices.SortFunc(merged, func(a, b fusedItem) int {
		if a.rrf > b.rrf {
			return -1
		}
		if a.rrf < b.rrf {
			return 1
		}
		return strings.Compare(a.snippet.Relative, b.snippet.Relative)
	})
	if len(merged) > topK {
		merged = merged[:topK]
	}
	out := make([]NoteSnippet, len(merged))
	for i, m := range merged {
		out[i] = m.snippet
	}
	return out, nil
}

// SemanticSearchNotes ranks workspace Markdown notes using the incremental vector cache (.markstack/cache/vectors-v1.json).
func SemanticSearchNotes(ctx context.Context, root, query, excludeAbsPath string, topK int) ([]NoteSnippet, error) {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(query) == "" || topK <= 0 {
		return nil, nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	excludeClean := ""
	if excludeAbsPath != "" {
		if ex, exErr := filepath.Abs(excludeAbsPath); exErr == nil {
			if ev, evErr := filepath.EvalSymlinks(ex); evErr == nil {
				excludeClean = ev
			} else {
				excludeClean = filepath.Clean(ex)
			}
		}
	}

	rootHandle, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, err
	}
	defer rootHandle.Close()

	vecIdxMu.Lock()
	disk, ok := vecIdxMem[absRoot]
	if !ok {
		disk = loadVectorIndexLocked(rootHandle)
		vecIdxMem[absRoot] = disk
	}
	seenRel := make(map[string]bool, len(disk.Entries))
	dirty := false

	type semCandidate struct {
		relOS    string
		relSlash string
		absPath  string
		title    string
		sim      float64
	}
	qVec := EmbedSemanticText128(query)
	var scored []semCandidate

	_ = fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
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
		fullPath := filepath.Join(absRoot, rel)
		if excludeClean != "" && fullPath == excludeClean {
			return nil
		}
		info, statErr := rootHandle.Lstat(rel)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		seenRel[relSlash] = true
		mtime := info.ModTime().UnixNano()
		sz := info.Size()

		cached, exists := disk.Entries[relSlash]
		if !exists || cached.Size != sz || cached.ModTimeNano != mtime {
			raw, readErr := rootHandle.ReadFile(rel)
			if readErr != nil || bytes.IndexByte(raw, 0) >= 0 {
				return nil
			}
			clean := bytes.TrimPrefix(raw, utf8BOM)
			title, _ := extractNoteMetadata(name, clean)
			if strings.TrimSpace(title) == "" {
				title = strings.TrimSuffix(name, filepath.Ext(name))
			}
			sample := string(clean)
			if len(sample) > 8192 {
				sample = sample[:8192]
			}
			cached = vectorIndexDoc{
				Size:        sz,
				ModTimeNano: mtime,
				Title:       title,
				Vec:         EmbedSemanticText128(title + "\n" + sample),
			}
			disk.Entries[relSlash] = cached
			dirty = true
		}

		sim := cosineSim128(qVec, cached.Vec)
		if sim >= 0.16 {
			scored = append(scored, semCandidate{
				relOS:    rel,
				relSlash: relSlash,
				absPath:  fullPath,
				title:    cached.Title,
				sim:      sim,
			})
		}
		return nil
	})

	for rel := range disk.Entries {
		if !seenRel[rel] {
			delete(disk.Entries, rel)
			dirty = true
		}
	}
	if dirty {
		saveVectorIndexLocked(rootHandle, disk)
	}
	vecIdxMu.Unlock()

	slices.SortFunc(scored, func(a, b semCandidate) int {
		if a.sim > b.sim {
			return -1
		}
		if a.sim < b.sim {
			return 1
		}
		return strings.Compare(a.relSlash, b.relSlash)
	})
	if len(scored) > topK {
		scored = scored[:topK]
	}

	qTokens := tokenizeBM25(query)
	seenQ := make(map[string]bool, len(qTokens))
	for _, t := range qTokens {
		seenQ[t] = true
	}
	var out []NoteSnippet
	for _, s := range scored {
		rawBytes, readErr := rootHandle.ReadFile(s.relOS)
		if readErr != nil {
			continue
		}
		rawText := string(bytes.TrimPrefix(rawBytes, utf8BOM))
		heading, snippet := bestSectionExcerpt(rawText, seenQ, 900)
		out = append(out, NoteSnippet{
			Path:     s.absPath,
			Relative: s.relSlash,
			Title:    s.title,
			Heading:  heading,
			Snippet:  snippet,
			Score:    s.sim,
		})
	}
	return out, nil
}

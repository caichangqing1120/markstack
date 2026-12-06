package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const neuralVectorIndexFile = ".markstack/cache/embeddings-v2.json"

// EmbeddingFunc computes real neural vector embeddings (e.g. via Ollama bge-m3, OpenAI, or Gemini).
type EmbeddingFunc func(ctx context.Context, texts []string) (modelID string, vectors [][]float32, err error)

type neuralVectorEntry struct {
	Digest  string    `json:"digest"`
	Model   string    `json:"model"`
	Title   string    `json:"title"`
	Excerpt string    `json:"excerpt"`
	Vec     []float32 `json:"vec"`
}

type neuralVectorIndexDisk struct {
	Version int                          `json:"version"`
	Entries map[string]neuralVectorEntry `json:"entries"`
}

var (
	embedProviderMu sync.RWMutex
	embedProvider   EmbeddingFunc

	neuralCacheMu  sync.Mutex
	neuralCacheMem = make(map[string]*neuralVectorIndexDisk)
)

// SetEmbeddingProvider configures the active neural embedding provider for hybrid vault retrieval.
// Passing nil keeps retrieval purely on fast local section-level BM25F without any fake feature hashing.
func SetEmbeddingProvider(fn EmbeddingFunc) {
	embedProviderMu.Lock()
	embedProvider = fn
	embedProviderMu.Unlock()
}

func activeEmbeddingProvider() EmbeddingFunc {
	embedProviderMu.RLock()
	defer embedProviderMu.RUnlock()
	return embedProvider
}

func cosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += float64(a[i] * b[i])
		normA += float64(a[i] * a[i])
		normB += float64(b[i] * b[i])
	}
	if normA <= 0 || normB <= 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func loadNeuralIndexLocked(rootHandle *os.Root) *neuralVectorIndexDisk {
	idx := &neuralVectorIndexDisk{Version: 2, Entries: make(map[string]neuralVectorEntry)}
	raw, err := rootHandle.ReadFile(neuralVectorIndexFile)
	if err != nil || len(raw) == 0 || len(raw) > 48<<20 {
		return idx
	}
	var parsed neuralVectorIndexDisk
	if json.Unmarshal(raw, &parsed) == nil && parsed.Version == 2 && parsed.Entries != nil {
		return &parsed
	}
	return idx
}

func saveNeuralIndexLocked(rootHandle *os.Root, idx *neuralVectorIndexDisk) {
	if err := rootHandle.MkdirAll(vaultIndexDir, 0o755); err != nil {
		return
	}
	encoded, err := json.Marshal(idx)
	if err != nil || len(encoded) > 48<<20 {
		return
	}
	tmp := neuralVectorIndexFile + ".tmp"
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
	_ = rootHandle.Rename(tmp, neuralVectorIndexFile)
}

// SemanticSearchNotes queries the configured real neural embedding provider and caches document
// embeddings incrementally on disk in .markstack/cache/embeddings-v2.json.
func SemanticSearchNotes(ctx context.Context, root, query, excludeAbsPath string, topK int) ([]NoteSnippet, error) {
	provider := activeEmbeddingProvider()
	if provider == nil || strings.TrimSpace(root) == "" || strings.TrimSpace(query) == "" || topK <= 0 {
		return nil, nil
	}
	daemon, err := GetVaultDaemon(root)
	if err != nil {
		return nil, err
	}
	if err := daemon.WaitReady(ctx); err != nil {
		return nil, err
	}
	_ = daemon.Sync()
	modelID, qVecs, err := provider(ctx, []string{query})
	if err != nil || len(qVecs) == 0 || len(qVecs[0]) == 0 {
		return nil, err
	}
	qVec := qVecs[0]

	rootHandle, err := os.OpenRoot(daemon.root)
	if err != nil {
		return nil, err
	}
	defer rootHandle.Close()

	neuralCacheMu.Lock()
	diskIdx, ok := neuralCacheMem[daemon.root]
	if !ok {
		diskIdx = loadNeuralIndexLocked(rootHandle)
		neuralCacheMem[daemon.root] = diskIdx
	}

	type pendingEmbed struct {
		rel     string
		digest  string
		title   string
		excerpt string
		input   string
	}
	var toEmbed []pendingEmbed
	daemon.mu.RLock()
	for _, rel := range daemon.sortedRels {
		entry := daemon.notes[rel]
		if entry == nil {
			continue
		}
		var textBuilder strings.Builder
		textBuilder.WriteString(entry.Title)
		excerpt := ""
		for i, sec := range entry.Sections {
			if i == 0 {
				excerpt = sec.Excerpt
			}
			if textBuilder.Len() < 2400 {
				textBuilder.WriteByte('\n')
				textBuilder.WriteString(sec.Heading)
				textBuilder.WriteByte('\n')
				textBuilder.WriteString(sec.Excerpt)
			}
		}
		payload := textBuilder.String()
		sum := sha256.Sum256([]byte(modelID + "\x00" + payload))
		digest := hex.EncodeToString(sum[:16])
		if cached, exists := diskIdx.Entries[rel]; exists && cached.Digest == digest && cached.Model == modelID && len(cached.Vec) == len(qVec) {
			continue
		}
		toEmbed = append(toEmbed, pendingEmbed{
			rel:     rel,
			digest:  digest,
			title:   entry.Title,
			excerpt: excerpt,
			input:   payload,
		})
	}
	daemon.mu.RUnlock()

	dirty := false
	const batchSize = 16
	for start := 0; start < len(toEmbed); start += batchSize {
		end := min(len(toEmbed), start+batchSize)
		batch := toEmbed[start:end]
		inputs := make([]string, len(batch))
		for i, item := range batch {
			inputs[i] = item.input
		}
		_, vecs, bErr := provider(ctx, inputs)
		if bErr != nil || len(vecs) != len(batch) {
			break
		}
		for i, item := range batch {
			if len(vecs[i]) == len(qVec) {
				diskIdx.Entries[item.rel] = neuralVectorEntry{
					Digest:  item.digest,
					Model:   modelID,
					Title:   item.title,
					Excerpt: item.excerpt,
					Vec:     vecs[i],
				}
				dirty = true
			}
		}
	}
	if dirty {
		saveNeuralIndexLocked(rootHandle, diskIdx)
	}

	exclClean := ""
	if strings.TrimSpace(excludeAbsPath) != "" {
		if abs, aErr := filepath.Abs(excludeAbsPath); aErr == nil {
			if eval, eErr := filepath.EvalSymlinks(abs); eErr == nil {
				exclClean = eval
			} else {
				exclClean = filepath.Clean(abs)
			}
		}
	}

	var hits []NoteSnippet
	for rel, item := range diskIdx.Entries {
		if item.Model != modelID || len(item.Vec) != len(qVec) {
			continue
		}
		absPath := filepath.Join(daemon.root, filepath.FromSlash(rel))
		if exclClean != "" && absPath == exclClean {
			continue
		}
		sim := cosineSimilarity(qVec, item.Vec)
		if sim > 0.15 {
			hits = append(hits, NoteSnippet{
				Path:     absPath,
				Relative: rel,
				Title:    item.Title,
				Snippet:  item.Excerpt,
				Score:    sim,
			})
		}
	}
	neuralCacheMu.Unlock()

	slices.SortFunc(hits, func(a, b NoteSnippet) int {
		if a.Score > b.Score {
			return -1
		}
		if a.Score < b.Score {
			return 1
		}
		return strings.Compare(a.Relative, b.Relative)
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits, nil
}

// HybridRetrieveRelevantNotes fuses fast section-level BM25F lexical retrieval from VaultDaemon
// with real neural semantic embeddings (when an EmbeddingProvider is configured) via Reciprocal Rank Fusion.
func HybridRetrieveRelevantNotes(ctx context.Context, root, query, excludeAbsPath string, topK int) ([]NoteSnippet, error) {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(query) == "" || topK <= 0 {
		return nil, nil
	}
	var sectionHits []NoteSnippet
	if daemon, err := GetVaultDaemon(root); err == nil {
		_ = daemon.WaitReady(ctx)
		_ = daemon.Sync()
		sectionHits = daemon.SearchSectionsBM25(query, excludeAbsPath, max(topK*2, 8))
	}
	docBM25Hits, _ := RetrieveRelevantNotes(ctx, root, query, excludeAbsPath, max(topK*2, 8))
	semHits, _ := SemanticSearchNotes(ctx, root, query, excludeAbsPath, max(topK*2, 8))

	type fusedItem struct {
		snippet NoteSnippet
		rrf     float64
	}
	byRel := make(map[string]*fusedItem)
	addRanked := func(list []NoteSnippet, weight float64) {
		for rank, hit := range list {
			score := weight / float64(60+rank+1)
			if existing, ok := byRel[hit.Relative]; ok {
				existing.rrf += score
			} else {
				cp := hit
				byRel[hit.Relative] = &fusedItem{snippet: cp, rrf: score}
			}
		}
	}
	addRanked(sectionHits, 1.0)
	addRanked(docBM25Hits, 0.85)
	addRanked(semHits, 1.15)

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
	for i, item := range merged {
		out[i] = item.snippet
	}
	return out, nil
}

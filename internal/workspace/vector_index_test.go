package workspace

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"markstack/internal/aiclient"
)

func TestVaultDaemonZeroTruncationAndPinyinMatching(t *testing.T) {
	root := t.TempDir()
	// Create 650 notes (well past the legacy 400-note truncation cliff!) including z-archive/
	for i := range 650 {
		dir := filepath.Join(root, fmt.Sprintf("folder-%02d", i/50))
		_ = os.MkdirAll(dir, 0o755)
		path := filepath.Join(dir, fmt.Sprintf("note-%04d.md", i))
		_ = os.WriteFile(path, []byte(fmt.Sprintf("# Note %d\n\nBody content %d.\n", i, i)), 0o644)
	}
	zDir := filepath.Join(root, "z-tail-archive")
	_ = os.MkdirAll(zDir, 0o755)
	_ = os.WriteFile(filepath.Join(zDir, "架构设计方案.md"), []byte("# 系统架构设计方案\n\n## 核心共识模块\n\nRaft 选主与日志复制。\n"), 0o644)

	daemon, err := GetVaultDaemon(root)
	if err != nil {
		t.Fatalf("GetVaultDaemon: %v", err)
	}
	t.Cleanup(func() { CloseVaultDaemon(root) })
	if err := daemon.WaitReady(context.Background()); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
	if got := len(daemon.NoteRelatives()); got != 651 {
		t.Fatalf("expected all 651 notes indexed with zero 400-note cliff, got %d", got)
	}

	// Verify Chinese Pinyin initials ("jgsjfa" -> "架构设计方案") find the note even in z-tail-archive!
	cands := daemon.MatchWikilinks("jgsj", 8)
	foundTail := false
	for _, c := range cands {
		if c.RelPath == "z-tail-archive/架构设计方案.md" {
			foundTail = true
		}
	}
	if !foundTail {
		t.Fatalf("expected Pinyin initials 'jgsj' to match z-tail-archive/架构设计方案.md beyond 400-note boundary, got %+v", cands)
	}

	// Verify BuildVaultGraph also includes >400 notes without truncation
	graph, err := BuildVaultGraph(root, "", 0, false)
	if err != nil || len(graph.Nodes) != 651 {
		t.Fatalf("expected BuildVaultGraph to include all 651 notes, got %d (err=%v)", len(graph.Nodes), err)
	}
}

func TestHybridRetrievalWithRealEmbeddingEndpointAndCache(t *testing.T) {
	// Spin up a real local HTTP server speaking Ollama /api/embed JSON protocol
	embedCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		embedCalls++
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		vecs := make([][]float32, len(req.Input))
		for i, txt := range req.Input {
			lower := strings.ToLower(txt)
			switch {
			case strings.Contains(lower, "oomkilled") || strings.Contains(lower, "内存溢出") || strings.Contains(lower, "容器频繁重启"):
				vecs[i] = []float32{0.92, 0.25, 0.10, 0.05}
			case strings.Contains(lower, "raft") || strings.Contains(lower, "leader"):
				vecs[i] = []float32{0.05, 0.95, 0.12, 0.08}
			default:
				vecs[i] = []float32{0.02, 0.04, 0.98, 0.10}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": vecs})
	}))
	defer srv.Close()

	cfg := aiclient.EmbeddingConfig{
		Provider: "ollama",
		Endpoint: srv.URL + "/api/embed",
		Model:    "bge-m3",
	}
	SetEmbeddingProvider(func(ctx context.Context, texts []string) (string, [][]float32, error) {
		vecs, err := aiclient.EmbedTexts(ctx, cfg, texts)
		return cfg.Model, vecs, err
	})
	defer SetEmbeddingProvider(nil)

	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "k8s-oom.md"), []byte("# Pod OOMKilled Diagnosis\n\nContainer memory limit exceeded causing cgroup kill.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "raft.md"), []byte("# Raft Consensus\n\nLeader election and log replication.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "cooking.md"), []byte("# Pasta Recipe\n\nBoil water for 10 minutes.\n"), 0o644)

	// Query "容器频繁重启与内存溢出" has ZERO lexical overlap with English "Pod OOMKilled Diagnosis",
	// recalled genuinely through the neural embedding HTTP endpoint!
	hits, err := HybridRetrieveRelevantNotes(context.Background(), root, "容器频繁重启与内存溢出", "", 2)
	if err != nil || len(hits) == 0 {
		t.Fatalf("HybridRetrieveRelevantNotes failed: hits=%+v err=%v", hits, err)
	}
	if hits[0].Relative != "k8s-oom.md" {
		t.Fatalf("expected k8s-oom.md ranked #1 via neural embedding provider, got %+v", hits)
	}
	if _, statErr := os.Stat(filepath.Join(root, ".markstack/cache/embeddings-v2.json")); statErr != nil {
		t.Fatalf("expected persistent embeddings-v2.json cache on disk: %v", statErr)
	}
	callsAfterFirst := embedCalls
	// Second query should only embed the query (1 call), reusing cached note embeddings!
	_, err = HybridRetrieveRelevantNotes(context.Background(), root, "容器频繁重启", "", 2)
	if err != nil || embedCalls != callsAfterFirst+1 {
		t.Fatalf("expected cached note vectors to avoid re-embedding corpus: calls before=%d after=%d err=%v", callsAfterFirst, embedCalls, err)
	}
}

func TestTenThousandSectionBM25ThroughputGate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 10k-section BM25 gate in -short mode")
	}
	daemon := &VaultDaemon{
		root:    "/synthetic",
		notes:   make(map[string]*VaultNoteEntry, 10000),
		docFreq: make(map[string]int, 4096),
	}
	for i := range 10000 {
		rel := fmt.Sprintf("notes/note-%05d.md", i)
		title := fmt.Sprintf("Daily Note %d", i)
		body := fmt.Sprintf("Routine project status update item %d.", i%113)
		if i == 7777 {
			title = "Zero-Copy Incremental Snapshot Engine"
			body = "Lock-free arena allocator with deterministic sub-millisecond tail latency."
		}
		daemon.notes[rel] = buildVaultNoteEntry("/synthetic", rel, filepath.Base(rel), int64(len(body)), 1, []byte("# "+title+"\n\n"+body))
	}
	daemon.rebuildCorpusStatsLocked()

	start := time.Now()
	hits := daemon.SearchSectionsBM25("arena allocator deterministic latency", "", 5)
	elapsed := time.Since(start)
	if len(hits) == 0 || hits[0].Relative != "notes/note-07777.md" {
		t.Fatalf("expected note-07777.md ranked #1 among 10,000 notes, got %+v", hits)
	}
	if elapsed > 150*time.Millisecond {
		t.Fatalf("10,000-note section BM25 exceeded 150ms budget: %v", elapsed)
	}
}

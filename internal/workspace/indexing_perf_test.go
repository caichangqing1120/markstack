package workspace

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestShouldSkipDirUnifiedCaseInsensitive(t *testing.T) {
	expected := []string{
		"node_modules", "vendor", "dist", "build", "target", "coverage", "out",
		"__pycache__", "venv", "pods", "deriveddata", "_build", "bower_components",
	}
	for _, name := range expected {
		for _, variant := range []string{name, strings.ToUpper(name), strings.ToUpper(name[:1]) + name[1:]} {
			if !ShouldSkipDir(variant) {
				t.Errorf("ShouldSkipDir(%q) = false, want true", variant)
			}
			if !excludedSearchDir(variant) {
				t.Errorf("excludedSearchDir(%q) = false, want true", variant)
			}
		}
	}
	for _, keep := range []string{"notes", "docs", "assets", "my_build", "vendor_docs", "output"} {
		if ShouldSkipDir(keep) {
			t.Errorf("ShouldSkipDir(%q) = true, want false", keep)
		}
	}

	root := t.TempDir()
	for _, rel := range []string{
		"Pods/lib/ignored.md",
		"VENV/pkg/ignored.md",
		"DerivedData/app/ignored.md",
		"_build/out/ignored.md",
		"Bower_Components/ui/ignored.md",
		"__PYCACHE__/mod/ignored.md",
		"Pods/refs.bib",
		"notes/kept.md",
		"notes/refs.bib",
	} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		body := "# Note\n\nneedle #oldtag\n"
		if strings.HasSuffix(rel, ".bib") {
			key := "kept2026"
			if strings.HasPrefix(rel, "Pods/") {
				key = "ignored2026"
			}
			body = fmt.Sprintf("@article{%s, title={T}, author={A}, year={2026}}\n", key)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	nodes, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		if strings.Contains(n.Name, "ignored") {
			t.Fatalf("Scan included skipped file: %+v", n)
		}
	}

	var hits []SearchHit
	if _, err := Search(context.Background(), root, SearchOptions{Query: "needle"}, func(h SearchHit) bool {
		hits = append(hits, h)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || filepath.ToSlash(hits[0].Relative) != "notes/kept.md" {
		t.Fatalf("Search returned unexpected hits: %+v", hits)
	}

	graph, err := BuildVaultGraph(root, "", 0, false)
	if err != nil || len(graph.Nodes) != 1 || graph.Nodes[0].RelSlash != "notes/kept.md" {
		t.Fatalf("BuildVaultGraph unexpected nodes: %+v err=%v", graph.Nodes, err)
	}

	health, err := AuditVaultHealth(context.Background(), root)
	if err != nil || health.MarkdownFiles != 1 {
		t.Fatalf("AuditVaultHealth unexpected report: %+v err=%v", health, err)
	}

	chapters, err := DiscoverBinderChapters(root)
	if err != nil || len(chapters) != 1 || chapters[0].RelSlash != "notes/kept.md" {
		t.Fatalf("DiscoverBinderChapters unexpected chapters: %+v err=%v", chapters, err)
	}

	bib, err := LoadWorkspaceBibTeX(root)
	if err != nil || len(bib) != 1 || bib[0].Key != "kept2026" {
		t.Fatalf("LoadWorkspaceBibTeX unexpected entries: %+v err=%v", bib, err)
	}

	tagPlan, err := PlanTagRename(root, "oldtag", "newtag")
	if err != nil || len(tagPlan) != 1 || tagPlan[0].RelSlash != "notes/kept.md" {
		t.Fatalf("PlanTagRename unexpected plan: %+v err=%v", tagPlan, err)
	}
}

func TestVaultDaemonIncrementalDocFreqAndThrottledSnapshots(t *testing.T) {
	if maxVaultDaemonNotes != MaxScanNodes {
		t.Fatalf("maxVaultDaemonNotes = %d, want MaxScanNodes (%d)", maxVaultDaemonNotes, MaxScanNodes)
	}
	root := t.TempDir()
	for i := range 24 {
		p := filepath.Join(root, fmt.Sprintf("note-%02d.md", i))
		body := fmt.Sprintf("# Title %d\n\ncommon alpha_%02d shared_token\n", i, i)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	d := OpenVaultIndex(context.Background(), root, VaultIndexOptions{
		DisableWatcher: true,
		BatchSize:      2, // 12 batches total; with 250ms throttle should publish << 12 times
	})
	defer d.Close()
	if err := d.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pubs := d.snapshotPublishes.Load(); pubs >= 12 {
		t.Fatalf("expected throttled snapshot publication (<12), got %d", pubs)
	}

	assertMatchesFullRebuild := func(stage string) {
		t.Helper()
		snap := d.Snapshot()
		for tok, count := range snap.DocFreq {
			if count <= 0 {
				t.Fatalf("[%s] stale non-positive docFreq entry %q=%d", stage, tok, count)
			}
		}
		ref := &VaultDaemon{notes: maps.Clone(snap.Notes)}
		ref.rebuildCorpusStatsLocked()
		refSnap := ref.Snapshot()
		if snap.TotalChunks != refSnap.TotalChunks {
			t.Fatalf("[%s] TotalChunks = %d, want %d", stage, snap.TotalChunks, refSnap.TotalChunks)
		}
		if math.Abs(snap.AvgChunkLen-refSnap.AvgChunkLen) > 1e-9 {
			t.Fatalf("[%s] AvgChunkLen = %v, want %v", stage, snap.AvgChunkLen, refSnap.AvgChunkLen)
		}
		if !maps.Equal(snap.DocFreq, refSnap.DocFreq) {
			t.Fatalf("[%s] incremental DocFreq mismatch: got len=%d want len=%d", stage, len(snap.DocFreq), len(refSnap.DocFreq))
		}
	}

	waitCond := func(desc string, pred func(*VaultSnapshot) bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if pred(d.Snapshot()) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	assertMatchesFullRebuild("initial")

	// Capture an older snapshot and confirm subsequent mutations do NOT mutate it (copy-on-write).
	oldSnap := d.Snapshot()
	oldNotesLen := len(oldSnap.Notes)
	oldSharedDF := oldSnap.DocFreq["shared_token"]

	// Add
	added := filepath.Join(root, "added.md")
	if err := os.WriteFile(added, []byte("# Added\n\nquasar_unique shared_token\n\n## Second\n\nnebula_unique\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.MarkDirty("added.md")
	waitCond("add", func(s *VaultSnapshot) bool { return s.Notes["added.md"] != nil })
	assertMatchesFullRebuild("after-add")
	if len(oldSnap.Notes) != oldNotesLen || oldSnap.DocFreq["shared_token"] != oldSharedDF {
		t.Fatalf("previously published snapshot was mutated in place")
	}

	// Modify (drop quasar_unique & nebula_unique, add pulsar_unique)
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(added, []byte("# Added v2\n\npulsar_unique\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(added, future, future)
	d.MarkDirty("added.md")
	waitCond("modify", func(s *VaultSnapshot) bool {
		e := s.Notes["added.md"]
		return e != nil && e.Title == "Added v2"
	})
	assertMatchesFullRebuild("after-modify")
	if d.Snapshot().DocFreq["quasar_unique"] != 0 || d.Snapshot().DocFreq["pulsar_unique"] != 1 {
		t.Fatalf("unexpected docFreq after modify: quasar=%d pulsar=%d", d.Snapshot().DocFreq["quasar_unique"], d.Snapshot().DocFreq["pulsar_unique"])
	}

	// Delete
	if err := os.Remove(added); err != nil {
		t.Fatal(err)
	}
	d.MarkDirty("added.md")
	waitCond("delete", func(s *VaultSnapshot) bool { return s.Notes["added.md"] == nil })
	assertMatchesFullRebuild("after-delete")
	if _, exists := d.Snapshot().DocFreq["pulsar_unique"]; exists {
		t.Fatalf("expected pulsar_unique evicted from DocFreq after delete")
	}
}

func TestVaultDaemonTextAndSectionTokenBudgets(t *testing.T) {
	root := t.TempDir()
	chunk := strings.Repeat("word ", 60) // ~300 bytes each
	for i := range 10 {
		p := filepath.Join(root, fmt.Sprintf("b%02d.md", i))
		if err := os.WriteFile(p, []byte(fmt.Sprintf("# Doc %d\n\n%s\n", i, chunk)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	d := &VaultDaemon{
		root:                         root,
		notes:                        make(map[string]*VaultNoteEntry),
		docFreq:                      make(map[string]int),
		maxTextBytesOverride:         1600, // fits ~5 notes of ~310 bytes
		maxSectionTokenBytesOverride: 650,  // only first ~2-3 notes build per-section token maps
	}
	if err := d.Sync(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if len(snap.Notes) == 0 || len(snap.Notes) >= 10 {
		t.Fatalf("expected byte budget to cap indexed notes (<10), got %d", len(snap.Notes))
	}
	if d.totalTextBytes > d.maxTextBytesOverride {
		t.Fatalf("totalTextBytes=%d exceeded budget=%d", d.totalTextBytes, d.maxTextBytesOverride)
	}
	tokenized, untokenized := 0, 0
	for _, entry := range snap.Notes {
		hasTok := false
		for _, sec := range entry.Sections {
			if len(sec.Tokens) > 0 {
				hasTok = true
				break
			}
		}
		if hasTok {
			tokenized++
		} else {
			untokenized++
			if entry.Title == "" || len(entry.Sections) == 0 || entry.Sections[0].Excerpt == "" {
				t.Fatalf("untokenized note lost metadata/excerpt: %+v", entry)
			}
		}
	}
	if tokenized == 0 || untokenized == 0 {
		t.Fatalf("expected mix of tokenized (%d) and untokenized (%d) notes under section token budget", tokenized, untokenized)
	}
}

func TestVaultDaemonRefcountAndMultiSubscriberNotify(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte("# A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { CloseVaultDaemon(root) })

	d1, err := AcquireVaultDaemon(root)
	if err != nil {
		t.Fatal(err)
	}
	d2, err := AcquireVaultDaemon(root)
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d2 {
		t.Fatalf("expected shared daemon instance for same root")
	}
	// Legacy GetVaultDaemon should NOT bump refcount.
	d3, err := GetVaultDaemon(root)
	if err != nil || d3 != d1 {
		t.Fatalf("GetVaultDaemon mismatch: %v", err)
	}

	readyCtx, readyCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer readyCancel()
	if err := d1.WaitReady(readyCtx); err != nil {
		t.Fatal(err)
	}

	var legacyHits, sub1Hits, sub2Hits atomic.Int32
	d1.SetNotify(func() { legacyHits.Add(1) })
	unsub1 := d1.SubscribeNotify(func() { sub1Hits.Add(1) })
	unsub2 := d1.SubscribeNotify(func() { sub2Hits.Add(1) })

	d1.emitNotify()
	if legacyHits.Load() != 1 || sub1Hits.Load() != 1 || sub2Hits.Load() != 1 {
		t.Fatalf("unexpected notify counts: legacy=%d sub1=%d sub2=%d", legacyHits.Load(), sub1Hits.Load(), sub2Hits.Load())
	}

	unsub1()
	unsub1() // idempotent
	d1.SetNotify(nil)
	d1.emitNotify()
	if legacyHits.Load() != 1 || sub1Hits.Load() != 1 || sub2Hits.Load() != 2 {
		t.Fatalf("unexpected notify counts after unsub: legacy=%d sub1=%d sub2=%d", legacyHits.Load(), sub1Hits.Load(), sub2Hits.Load())
	}
	unsub2()

	ReleaseVaultDaemon(root)
	if PeekVaultDaemon(root) != d1 {
		t.Fatalf("expected daemon to remain registered while refcount == 1")
	}

	ReleaseVaultDaemon(root)
	if PeekVaultDaemon(root) != nil {
		t.Fatalf("expected daemon unregistered after final ReleaseVaultDaemon")
	}
}

func TestPeekVaultDaemonRawCacheAndEvictVaultIndex(t *testing.T) {
	realRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(realRoot, "doc.md"), []byte("# Raft\n\nconsensus replication\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Populate vaultIdxMem as well so we can verify CloseVaultDaemon calls EvictVaultIndex.
	if _, err := RetrieveRelevantNotes(context.Background(), realRoot, "Raft consensus", "", 3); err != nil {
		t.Fatal(err)
	}
	canonRoot, err := filepath.EvalSymlinks(realRoot)
	if err != nil {
		canonRoot = realRoot
	}
	vaultIdxMu.Lock()
	_, inMemBefore := vaultIdxMem[canonRoot]
	vaultIdxMu.Unlock()
	if !inMemBefore {
		t.Fatalf("expected vaultIdxMem populated for %s", canonRoot)
	}

	linkParent := t.TempDir()
	link1 := filepath.Join(linkParent, "alias-one")
	link2 := filepath.Join(linkParent, "alias-two")
	hasSymlink := false
	if runtime.GOOS != "windows" {
		if err := os.Symlink(realRoot, link1); err == nil {
			if err := os.Symlink(realRoot, link2); err == nil {
				hasSymlink = true
			}
		}
	}

	var evalCalls atomic.Int64
	origEval := vaultEvalSymlinks
	vaultEvalSymlinks = func(p string) (string, error) {
		evalCalls.Add(1)
		return origEval(p)
	}
	t.Cleanup(func() {
		vaultEvalSymlinks = origEval
		CloseVaultDaemon(realRoot)
	})

	openPath := realRoot
	if hasSymlink {
		openPath = link1
	}
	daemon, err := AcquireVaultDaemon(openPath)
	if err != nil {
		t.Fatal(err)
	}

	evalCalls.Store(0)
	for range 100 {
		if PeekVaultDaemon(openPath) != daemon {
			t.Fatal("PeekVaultDaemon(openPath) missed")
		}
		if PeekVaultDaemon(openPath+string(filepath.Separator)) != daemon {
			t.Fatal("PeekVaultDaemon(openPath+sep) missed")
		}
		if PeekVaultDaemon(canonRoot) != daemon {
			t.Fatal("PeekVaultDaemon(canonRoot) missed")
		}
	}
	if got := evalCalls.Load(); got != 0 {
		t.Fatalf("cached PeekVaultDaemon called EvalSymlinks %d times, want 0", got)
	}

	if hasSymlink {
		if PeekVaultDaemon(link2) != daemon {
			t.Fatal("PeekVaultDaemon(link2) failed to resolve new symlink alias")
		}
		afterFirst := evalCalls.Load()
		for range 50 {
			if PeekVaultDaemon(link2) != daemon {
				t.Fatal("PeekVaultDaemon(link2) missed after caching")
			}
		}
		if evalCalls.Load() != afterFirst {
			t.Fatalf("repeated PeekVaultDaemon(link2) called EvalSymlinks again: before=%d after=%d", afterFirst, evalCalls.Load())
		}
	}

	missingRoot := filepath.Join(linkParent, "does-not-exist")
	_ = PeekVaultDaemon(missingRoot)
	afterMiss := evalCalls.Load()
	for range 50 {
		if PeekVaultDaemon(missingRoot) != nil {
			t.Fatal("expected nil for unregistered path")
		}
	}
	if evalCalls.Load() != afterMiss {
		t.Fatalf("repeated PeekVaultDaemon(missing) called EvalSymlinks again: before=%d after=%d", afterMiss, evalCalls.Load())
	}

	ReleaseVaultDaemon(openPath)
	vaultIdxMu.Lock()
	_, inMemAfter := vaultIdxMem[canonRoot]
	vaultIdxMu.Unlock()
	if inMemAfter {
		t.Fatalf("expected vaultIdxMem evicted on daemon close")
	}
	if _, statErr := os.Stat(filepath.Join(realRoot, ".markstack", "cache", "index-v1.json")); statErr != nil {
		t.Fatalf("expected on-disk index cache preserved after eviction: %v", statErr)
	}
}

func TestSearchComputesSHA256LazilyOnMatch(t *testing.T) {
	root := t.TempDir()
	for i := range 18 {
		p := filepath.Join(root, fmt.Sprintf("miss-%02d.md", i))
		if err := os.WriteFile(p, []byte("ordinary text without keyword\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	multiBody := []byte("first magic_needle line\nsecond magic_needle line\nthird magic_needle line\n")
	singleBody := []byte("only one magic_needle here\n")
	if err := os.WriteFile(filepath.Join(root, "hit-multi.md"), multiBody, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "hit-single.md"), singleBody, 0o644); err != nil {
		t.Fatal(err)
	}

	var hashCalls atomic.Int64
	origHash := searchSHA256
	searchSHA256 = func(data []byte) [sha256.Size]byte {
		hashCalls.Add(1)
		return sha256.Sum256(data)
	}
	t.Cleanup(func() { searchSHA256 = origHash })

	var hits []SearchHit
	if _, err := Search(context.Background(), root, SearchOptions{Query: "magic_needle"}, func(h SearchHit) bool {
		hits = append(hits, h)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(hits) != 4 {
		t.Fatalf("expected 4 hits across 2 matching files, got %d", len(hits))
	}
	if got := hashCalls.Load(); got != 2 {
		t.Fatalf("expected exactly 2 lazy SHA-256 calls (0 for 18 misses, 1 per hit file), got %d", got)
	}
	wantMulti := sha256.Sum256(multiBody)
	wantSingle := sha256.Sum256(singleBody)
	for _, h := range hits {
		switch filepath.Base(h.Relative) {
		case "hit-multi.md":
			if h.Fingerprint != wantMulti {
				t.Fatalf("hit-multi fingerprint mismatch")
			}
		case "hit-single.md":
			if h.Fingerprint != wantSingle {
				t.Fatalf("hit-single fingerprint mismatch")
			}
		}
	}
}

func TestWikiLinkIndexBacklinksHealthAndLargeGraphLayout(t *testing.T) {
	idx := NewWikiLinkIndex([]string{
		"a/index.md",
		"b/index.md",
		"deep/nested/arch.md",
		"short/arch.md",
		"rootnote.md",
	})
	if got, ok := idx.Resolve("a/doc.md", "index"); !ok || got != "a/index.md" {
		t.Fatalf("same-dir precedence failed: got (%q, %v)", got, ok)
	}
	if got, ok := idx.Resolve("b/doc.md", "index"); !ok || got != "b/index.md" {
		t.Fatalf("same-dir b/ precedence failed: got (%q, %v)", got, ok)
	}
	if got, ok := idx.Resolve("a/doc.md", "rootnote"); !ok || got != "rootnote.md" {
		t.Fatalf("root fallback failed: got (%q, %v)", got, ok)
	}
	if got, ok := idx.Resolve("a/doc.md", "arch"); !ok || got != "short/arch.md" {
		t.Fatalf("shortest basename failed: got (%q, %v)", got, ok)
	}
	if matches := idx.ByBasename("INDEX.MD"); len(matches) != 2 {
		t.Fatalf("ByBasename expected 2 matches, got %v", matches)
	}
	if _, ok := idx.Resolve("a/doc.md", "https://example.com"); ok {
		t.Fatal("external URL must not resolve")
	}

	// Backlinks must not confuse b/doc.md -> [[index]] (resolving to b/index.md) with a/index.md.
	root := t.TempDir()
	for rel, body := range map[string]string{
		"a/index.md":             "# A Index\n",
		"a/ref.md":               "Points to [[index]].\n",
		"b/index.md":             "# B Index\n",
		"b/ref.md":               "Points to [[index]] in b.\n",
		"rich.mh":                `<img src="assets/my photo.png?v=1"><img src="assets/encoded%20pic.jpg"><div style="background:url(banner.webp)"></div>`,
		"assets/my photo.png":    "png",
		"assets/encoded pic.jpg": "jpg",
		"assets/banner.webp":     "webp",
		"assets/unused.svg":      "svg",
	} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bl, inc, err := Backlinks(context.Background(), root, filepath.Join(root, "a", "index.md"))
	if err != nil || inc || len(bl) != 1 || bl[0].Relative != "a/ref.md" {
		t.Fatalf("Backlinks disambiguation failed: got %+v inc=%v err=%v", bl, inc, err)
	}

	health, err := AuditVaultHealth(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if health.ImageFiles != 4 || health.OrphanImages != 1 {
		t.Fatalf("expected 4 images with 1 orphan (unused.svg), got %+v", health)
	}

	// Large graph layout (N > 1000) must be fast, deterministic, finite, and pin active node at (0,0).
	const n = 1500
	makeGraph := func() ([]GraphNode, []GraphEdge) {
		nodes := make([]GraphNode, n)
		edges := make([]GraphEdge, 0, n)
		for i := range n {
			nodes[i] = GraphNode{
				ID:     fmt.Sprintf("note:n-%04d.md", i),
				Kind:   "note",
				Active: i == 42,
			}
			if i > 0 {
				edges = append(edges, GraphEdge{Source: i, Target: i / 2, Kind: "link"})
				nodes[i].Degree++
				nodes[i/2].Degree++
			}
		}
		return nodes, edges
	}
	n1, e1 := makeGraph()
	t0 := time.Now()
	layoutGraphDeterministic(n1, e1)
	if elapsed := time.Since(t0); elapsed > 500*time.Millisecond {
		t.Fatalf("large graph layout (N=%d) took %v, expected <500ms", n, elapsed)
	}
	n2, e2 := makeGraph()
	layoutGraphDeterministic(n2, e2)
	if n1[42].X != 0 || n1[42].Y != 0 {
		t.Fatalf("active node not pinned at origin: (%v, %v)", n1[42].X, n1[42].Y)
	}
	for i := range n {
		if n1[i].X != n2[i].X || n1[i].Y != n2[i].Y {
			t.Fatalf("layout not deterministic at node %d", i)
		}
		if math.IsNaN(float64(n1[i].X)) || math.IsInf(float64(n1[i].X), 0) || math.Abs(float64(n1[i].X)) > 1 ||
			math.IsNaN(float64(n1[i].Y)) || math.IsInf(float64(n1[i].Y), 0) || math.Abs(float64(n1[i].Y)) > 1 {
			t.Fatalf("node %d out of bounds: (%v, %v)", i, n1[i].X, n1[i].Y)
		}
	}
}

func TestHybridRetrieveReadsSnapshotWithoutResync(t *testing.T) {
	SetEmbeddingProvider(nil)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "raft.md"), []byte("# Raft\n\nleader election consensus\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	daemon, err := AcquireVaultDaemon(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ReleaseVaultDaemon(root) })
	if err := daemon.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}

	walksBefore, _, _ := daemon.FSCallCounts()
	hits, err := HybridRetrieveRelevantNotes(context.Background(), root, "leader election consensus", "", 3)
	if err != nil || len(hits) == 0 || hits[0].Relative != "raft.md" {
		t.Fatalf("HybridRetrieveRelevantNotes = %+v, err=%v", hits, err)
	}
	walksAfter, _, _ := daemon.FSCallCounts()
	if walksAfter != walksBefore {
		t.Fatalf("HybridRetrieveRelevantNotes triggered unexpected daemon resync walk: %d -> %d", walksBefore, walksAfter)
	}
}

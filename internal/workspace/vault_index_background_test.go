package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestVaultIndexZeroFSOnKeystrokes(t *testing.T) {
	root := t.TempDir()
	for i := range 200 {
		p := filepath.Join(root, fmt.Sprintf("note-%03d.md", i))
		if err := os.WriteFile(p, []byte(fmt.Sprintf("# Note %d\n\nBody.\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "架构设计.md"), []byte("# 架构设计\n\n## 共识\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	idx := OpenVaultIndex(context.Background(), root, VaultIndexOptions{DisableWatcher: true, BatchSize: 64})
	defer idx.Close()
	if err := idx.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}

	w0, s0, r0 := idx.FSCallCounts()
	// Simulate 5 consecutive [[ keystrokes ("a", "ab", "abc", "jg", "jgsj").
	for _, q := range []string{"a", "ab", "abc", "jg", "jgsj"} {
		snap := idx.Snapshot()
		_ = snap.MatchWikilinks(q, 12)
	}
	w1, s1, r1 := idx.FSCallCounts()
	if w1 != w0 || s1 != s0 || r1 != r0 {
		t.Fatalf("keystroke matching issued FS calls: walks %d->%d stats %d->%d reads %d->%d", w0, w1, s0, s1, r0, r1)
	}
}

func TestVaultIndexMarkDirtyLifecycleAndNoLeak(t *testing.T) {
	beforeG := runtime.NumGoroutine()
	root := t.TempDir()
	a := filepath.Join(root, "alpha.md")
	if err := os.WriteFile(a, []byte("# Alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	idx := OpenVaultIndex(context.Background(), root, VaultIndexOptions{DisableWatcher: true})
	if err := idx.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitCond := func(desc string, pred func(*VaultSnapshot) bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if pred(idx.Snapshot()) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s (notes=%v)", desc, idx.Snapshot().NoteRelatives())
	}

	// Add
	b := filepath.Join(root, "beta.md")
	if err := os.WriteFile(b, []byte("# Beta Initial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx.MarkDirty("beta.md")
	idx.MarkDirty("beta.md") // duplicate coalesced
	waitCond("add beta", func(s *VaultSnapshot) bool { return s.Notes["beta.md"] != nil })

	// Modify
	if err := os.WriteFile(b, []byte("# Beta Updated Title\n\n## New Section\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx.MarkDirty("beta.md")
	waitCond("modify beta", func(s *VaultSnapshot) bool {
		e := s.Notes["beta.md"]
		return e != nil && e.Title == "Beta Updated Title"
	})

	// Rename
	c := filepath.Join(root, "gamma.md")
	if err := os.Rename(b, c); err != nil {
		t.Fatal(err)
	}
	idx.MarkDirty("beta.md")
	idx.MarkDirty("gamma.md")
	waitCond("rename beta->gamma", func(s *VaultSnapshot) bool {
		return s.Notes["beta.md"] == nil && s.Notes["gamma.md"] != nil
	})

	// Delete
	if err := os.Remove(c); err != nil {
		t.Fatal(err)
	}
	idx.MarkDirty("gamma.md")
	waitCond("delete gamma", func(s *VaultSnapshot) bool {
		return s.Notes["gamma.md"] == nil
	})

	indexed, total := idx.Progress()
	if indexed != 1 || total != 1 {
		t.Fatalf("Progress = (%d,%d), want (1,1)", indexed, total)
	}

	if err := idx.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && runtime.NumGoroutine() > beforeG+1 {
		time.Sleep(15 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > beforeG+2 {
		t.Fatalf("goroutine leak after Close: before=%d after=%d", beforeG, got)
	}
}

func TestVaultIndexConcurrentReadWriteRace(t *testing.T) {
	root := t.TempDir()
	for i := range 20 {
		_ = os.WriteFile(filepath.Join(root, fmt.Sprintf("n%02d.md", i)), []byte("# Note\n\ncontent\n"), 0o644)
	}
	idx := OpenVaultIndex(context.Background(), root, VaultIndexOptions{DisableWatcher: true, BatchSize: 4})
	defer idx.Close()

	var wg sync.WaitGroup
	for r := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 150 {
				snap := idx.Snapshot()
				_ = snap.MatchWikilinks(fmt.Sprintf("n%02d", id), 8)
				_ = snap.SearchSectionsBM25("content", "", 4)
			}
		}(r)
	}
	for i := range 40 {
		rel := fmt.Sprintf("dyn-%02d.md", i%10)
		_ = os.WriteFile(filepath.Join(root, rel), []byte(fmt.Sprintf("# Dyn %d\n\ncontent %d\n", i, i)), 0o644)
		idx.MarkDirty(rel)
	}
	wg.Wait()
}

func TestVaultDaemonDrainDirtyEvictsBinaryOverwriteAndClosePreservesNewerDaemon(t *testing.T) {
	root := t.TempDir()
	notePath := filepath.Join(root, "note.md")
	if err := os.WriteFile(notePath, []byte("# Secret\n\nalpha_secret_token\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := OpenVaultIndex(context.Background(), root, VaultIndexOptions{DisableWatcher: true})
	defer d.Close()
	if err := d.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	if snap := d.Snapshot(); snap.Notes["note.md"] == nil || snap.DocFreq["alpha_secret_token"] != 1 {
		t.Fatalf("initial note/docFreq missing: notes=%v df=%d", snap.NoteRelatives(), snap.DocFreq["alpha_secret_token"])
	}

	// Overwrite with NUL-containing binary bytes + different size/mtime and trigger drainDirty.
	if err := os.WriteFile(notePath, []byte("binary\x00content-overwritten-with-nul"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(notePath, future, future)
	d.MarkDirty("note.md")

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := d.Snapshot()
		if snap.Notes["note.md"] == nil && snap.DocFreq["alpha_secret_token"] == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if snap := d.Snapshot(); snap.Notes["note.md"] != nil || snap.DocFreq["alpha_secret_token"] != 0 {
		t.Fatalf("stale note/DocFreq retained after NUL binary overwrite: note=%v df=%d", snap.Notes["note.md"], snap.DocFreq["alpha_secret_token"])
	}

	// Verify an older daemon's late Close() does not evict vaultIdxMem after a newer daemon registers for the same root.
	root2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(root2, "doc.md"), []byte("# Doc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d1, err := AcquireVaultDaemon(root2)
	if err != nil {
		t.Fatal(err)
	}
	// Unregister d1 without finishing d1.Close() yet, then register d2 and seed vaultIdxMem.
	detached := releaseVaultDaemonEntry(root2, false)
	if detached != d1 {
		t.Fatalf("detached = %v, want d1", detached)
	}
	d2, err := AcquireVaultDaemon(root2)
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseVaultDaemon(root2)
	if d2 == d1 {
		t.Fatal("expected distinct newly registered daemon d2")
	}
	vaultIdxMu.Lock()
	vaultIdxMem[d2.root] = &vaultIndexDisk{}
	vaultIdxMu.Unlock()

	if err := d1.Close(); err != nil {
		t.Fatal(err)
	}
	vaultIdxMu.Lock()
	_, preserved := vaultIdxMem[d2.root]
	vaultIdxMu.Unlock()
	if !preserved {
		t.Fatal("stale d1.Close() evicted vaultIdxMem while newer daemon d2 was active")
	}
}

func TestVaultSnapshotReadyTransitions(t *testing.T) {
	// Direct struct literal (no atomic snapshot stored) remains ready for unit tests.
	direct := &VaultDaemon{
		notes:      map[string]*VaultNoteEntry{"a.md": {RelSlash: "a.md"}},
		sortedRels: []string{"a.md"},
	}
	if !direct.Snapshot().Ready {
		t.Fatal("direct VaultDaemon fallback snapshot should report Ready=true")
	}

	// Mid-scan snapshot publish while scanReady is false must keep Ready=false.
	partial := &VaultDaemon{
		notes:   map[string]*VaultNoteEntry{"part.md": {RelSlash: "part.md"}},
		docFreq: make(map[string]int),
	}
	partial.mu.Lock()
	partial.publishSnapshotLocked()
	partial.mu.Unlock()
	if partial.Snapshot().Ready {
		t.Fatal("partial snapshot published before scanReady must keep Ready=false")
	}

	// Empty directory must still transition Ready from false -> true after initial scan.
	emptyRoot := t.TempDir()
	emptyDaemon := OpenVaultIndex(context.Background(), emptyRoot, VaultIndexOptions{DisableWatcher: true})
	defer emptyDaemon.Close()
	if err := emptyDaemon.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	if snap := emptyDaemon.Snapshot(); snap == nil || !snap.Ready || len(snap.SortedRels) != 0 {
		t.Fatalf("empty vault ready snapshot = %+v, want Ready=true with 0 rels", snap)
	}

	// Non-empty directory must report Ready=true with indexed notes once WaitReady finishes.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte("# Note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	daemon := OpenVaultIndex(context.Background(), root, VaultIndexOptions{DisableWatcher: true})
	defer daemon.Close()
	if err := daemon.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	if snap := daemon.Snapshot(); snap == nil || !snap.Ready || snap.Notes["note.md"] == nil {
		t.Fatalf("non-empty vault ready snapshot = %+v, want Ready=true with note.md", snap)
	}
}

func BenchmarkVaultMatch5k(b *testing.B) {
	snap := &VaultSnapshot{
		Notes:      make(map[string]*VaultNoteEntry, 5000),
		SortedRels: make([]string, 0, 5000),
		DocFreq:    make(map[string]int),
	}
	for i := range 5000 {
		rel := fmt.Sprintf("folder-%02d/note-%05d.md", i/250, i)
		title := fmt.Sprintf("Daily Note %d", i)
		if i == 4999 {
			rel = "z/架构设计方案.md"
			title = "系统架构设计方案"
		}
		entry := buildVaultNoteEntry("/vault", rel, filepath.Base(rel), 64, 1, []byte("# "+title+"\n\nBody.\n"))
		snap.Notes[rel] = entry
		snap.SortedRels = append(snap.SortedRels, rel)
	}
	b.ResetTimer()
	for range b.N {
		if got := snap.MatchWikilinks("jgsj", 12); len(got) == 0 {
			b.Fatal("expected match")
		}
	}
}

func BenchmarkVaultInitialIndex50k(b *testing.B) {
	// Synthesize in-memory entries to measure realistic 50k corpus stats + snapshot build without exhausting CI tmpfs.
	const count = 50000
	entries := make(map[string]*VaultNoteEntry, count)
	for i := range count {
		rel := fmt.Sprintf("d%03d/n%05d.md", i/500, i)
		entries[rel] = &VaultNoteEntry{
			RelSlash:   rel,
			Title:      "Note",
			TitleLower: "note",
			RelLower:   rel,
			Pinyin:     "n",
			Sections:   []VaultSectionChunk{{Heading: "Note", Tokens: map[string]int{"note": 1}, Length: 1}},
		}
	}
	b.ResetTimer()
	for range b.N {
		d := &VaultDaemon{notes: entries, docFreq: make(map[string]int)}
		d.rebuildCorpusStatsLocked()
	}
}

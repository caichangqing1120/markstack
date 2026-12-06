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

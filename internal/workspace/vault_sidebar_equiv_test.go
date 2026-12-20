package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func writeSidebarFixture(t *testing.T, root string) {
	t.Helper()
	mustWrite := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("target.md", "---\ntags:\n  - Alpha\n  - beta\n---\n# Target\nAlpha 目标正文\n")
	mustWrite("source.md", "# Source\n#alpha [[target|alias#sec]] [md](target.md) Target\n`#fake` https://x/#anchor #1a2b3c\n目标 is mentioned here\n")
	mustWrite("sub/other.md", "---\ntags: [Gamma]\n---\nLinked [x](../target.md) 目标 again\n")
	oversize := "---\ntags:\n  - Huge\n---\n# Huge\ntarget 目标 " + strings.Repeat("填充文本 padding ", (2500<<10)/20)
	mustWrite("big.md", oversize)
}

func sortedBacklinks(rows []Backlink) []Backlink {
	out := append([]Backlink(nil), rows...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Relative != out[j].Relative {
			return out[i].Relative < out[j].Relative
		}
		return out[i].ByteOffset < out[j].ByteOffset
	})
	return out
}

func sortedMentions(rows []UnlinkedMention) []UnlinkedMention {
	out := append([]UnlinkedMention(nil), rows...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Relative != out[j].Relative {
			return out[i].Relative < out[j].Relative
		}
		return out[i].Start < out[j].Start
	})
	return out
}

func TestH83VaultSidebarSnapshotEquivalence(t *testing.T) {
	root := t.TempDir()
	writeSidebarFixture(t, root)
	d := OpenVaultIndex(context.Background(), root, VaultIndexOptions{DisableWatcher: true})
	defer d.Close()
	if err := d.Sync(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !snap.Ready {
		t.Fatal("snapshot not ready")
	}
	ctx := context.Background()
	target := filepath.Join(root, "target.md")

	ResetVaultSidebarReadCount()
	if _, _, err := snap.Backlinks(ctx, root, target); err != nil {
		t.Fatal(err)
	}
	// The first query materializes the immutable indexes, including the bounded
	// oversize补扫. Every later ready query must stay entirely in memory.
	ResetVaultSidebarReadCount()
	got, inc, err := snap.Backlinks(ctx, root, target)
	if err != nil || inc {
		t.Fatalf("snapshot backlinks: %v %v", err, inc)
	}
	want, coldInc, err := backlinksCold(ctx, root, target)
	if err != nil || coldInc {
		t.Fatalf("cold backlinks: %v %v", err, coldInc)
	}
	if !reflect.DeepEqual(sortedBacklinks(got), sortedBacklinks(want)) {
		t.Fatalf("backlinks differ\nsnapshot=%#v\ncold=%#v", got, want)
	}
	if VaultSidebarReadCount() != 0 {
		t.Fatalf("ready backlink query read files: %d", VaultSidebarReadCount())
	}

	gotMentions, inc, err := snap.UnlinkedMentions(ctx, root, target, "", "")
	if err != nil || inc {
		t.Fatalf("snapshot mentions: %v %v", err, inc)
	}
	wantMentions, coldInc, err := unlinkedMentionsCold(ctx, root, target)
	if err != nil || coldInc {
		t.Fatalf("cold mentions: %v %v", err, coldInc)
	}
	if !reflect.DeepEqual(sortedMentions(gotMentions), sortedMentions(wantMentions)) {
		t.Fatalf("mentions differ\nsnapshot=%#v\ncold=%#v", gotMentions, wantMentions)
	}

	if VaultSidebarReadCount() != 0 {
		t.Fatalf("ready mention query read files: %d", VaultSidebarReadCount())
	}
	gotTags, inc, err := snap.ScanTags(ctx)
	if err != nil || inc {
		t.Fatalf("snapshot tags: %v %v", err, inc)
	}
	wantTags, coldInc, err := scanTagsCold(ctx, root)
	if err != nil || coldInc {
		t.Fatalf("cold tags: %v %v", err, coldInc)
	}
	if len(gotTags) != len(wantTags) {
		t.Fatalf("tag count differ: %d/%d", len(gotTags), len(wantTags))
	}
	findTag := func(rows []TagSummary, name string) []string {
		for _, row := range rows {
			if strings.EqualFold(row.Name, name) {
				return append([]string(nil), row.Files...)
			}
		}
		return nil
	}
	for _, name := range []string{"Alpha", "beta", "Gamma", "Huge"} {
		if !reflect.DeepEqual(findTag(gotTags, name), findTag(wantTags, name)) {
			t.Fatalf("tag %s files differ: %v / %v", name, findTag(gotTags, name), findTag(wantTags, name))
		}
	}
	for _, row := range gotTags {
		if strings.EqualFold(row.Name, "fake") {
			t.Fatalf("inline code tag leaked: %#v", row)
		}
	}

	// Active unsaved content must be reflected without rewriting the snapshot.
	active := "# Source\n[[target]] active target\n"
	activeRows, _, err := snap.BacklinksWithActive(ctx, root, target, filepath.Join(root, "source.md"), active)
	if err != nil {
		t.Fatal(err)
	}
	foundActive := false
	for _, row := range activeRows {
		if row.Relative == "source.md" && strings.Contains(row.Context, "active target") {
			foundActive = true
		}
	}
	if !foundActive {
		t.Fatalf("active backlink missing: %#v", activeRows)
	}
}

func TestH83VaultSnapshotRecoversFromIncrementalScanAnomaly(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	note := filepath.Join(root, "note.md")
	if err := os.WriteFile(target, []byte("# Target\nAlpha 目标正文\n"), 0644); err != nil {
		t.Fatal(err)
	}
	good := []byte("# Note\n#alpha [[target]] 目标\n")
	if err := os.WriteFile(note, good, 0644); err != nil {
		t.Fatal(err)
	}
	d := OpenVaultIndex(context.Background(), root, VaultIndexOptions{DisableWatcher: true})
	defer d.Close()
	if err := d.Sync(); err != nil {
		t.Fatal(err)
	}
	if snap := d.Snapshot(); !snap.Ready || snap.ScanIncomplete {
		t.Fatalf("initial snapshot ready=%v incomplete=%v", snap.Ready, snap.ScanIncomplete)
	}
	waitSnap := func(desc string, pred func(*VaultSnapshot) bool) *VaultSnapshot {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if snap := d.Snapshot(); pred(snap) {
				return snap
			}
			time.Sleep(15 * time.Millisecond)
		}
		cur := d.Snapshot()
		t.Fatalf("timed out waiting for %s: ready=%v incomplete=%v", desc, cur.Ready, cur.ScanIncomplete)
		return nil
	}
	corrupt := func(offset time.Duration) {
		t.Helper()
		if err := os.WriteFile(note, []byte("binary\x00broken"), 0644); err != nil {
			t.Fatal(err)
		}
		stamp := time.Now().Add(offset)
		if err := os.Chtimes(note, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		d.MarkDirty("note.md")
		waitSnap("incomplete snapshot", func(s *VaultSnapshot) bool {
			return s.Ready && s.ScanIncomplete && s.Notes["note.md"] == nil
		})
	}
	repair := func(offset time.Duration) {
		t.Helper()
		if err := os.WriteFile(note, good, 0644); err != nil {
			t.Fatal(err)
		}
		stamp := time.Now().Add(offset)
		if err := os.Chtimes(note, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	// A full resync clears a previous anomaly once the file is valid again.
	corrupt(2 * time.Second)
	repair(4 * time.Second)
	if err := d.Sync(); err != nil {
		t.Fatal(err)
	}
	if snap := d.Snapshot(); !snap.Ready || snap.ScanIncomplete || snap.Notes["note.md"] == nil {
		t.Fatalf("full sync did not clear anomaly: ready=%v incomplete=%v", snap.Ready, snap.ScanIncomplete)
	}
	// Incremental recovery clears the anomaly without a full rescan.
	corrupt(6 * time.Second)
	repair(8 * time.Second)
	d.MarkDirty("note.md")
	snap := waitSnap("recovered snapshot", func(s *VaultSnapshot) bool {
		return s.Ready && !s.ScanIncomplete && s.Notes["note.md"] != nil
	})
	ctx := context.Background()
	if _, _, err := snap.Backlinks(ctx, root, target); err != nil {
		t.Fatal(err)
	}
	ResetVaultSidebarReadCount()
	rows, inc, err := snap.Backlinks(ctx, root, target)
	if err != nil || inc || len(rows) == 0 {
		t.Fatalf("recovered backlinks: rows=%d incomplete=%v err=%v", len(rows), inc, err)
	}
	tags, inc, err := snap.ScanTags(ctx)
	if err != nil || inc || len(tags) == 0 {
		t.Fatalf("recovered tags: tags=%d incomplete=%v err=%v", len(tags), inc, err)
	}
	if _, inc, err := snap.UnlinkedMentions(ctx, root, target, "", ""); err != nil || inc {
		t.Fatalf("recovered mentions: incomplete=%v err=%v", inc, err)
	}
	if VaultSidebarReadCount() != 0 {
		t.Fatalf("recovered snapshot query read files: %d", VaultSidebarReadCount())
	}
}

func BenchmarkVaultSidebarReadyQuery5k(b *testing.B) {
	notes := make(map[string]*VaultNoteEntry, 5000)
	rels := make([]string, 0, 5000)
	for i := 0; i < 5000; i++ {
		rel := filepath.ToSlash(filepath.Join("n", fmt.Sprintf("note-%05d.md", i)))
		rels = append(rels, rel)
		notes[rel] = &VaultNoteEntry{RelSlash: rel, Title: "Note", CleanText: "Mention target", RawSHA256: [32]byte{1}, OrderedTags: []string{"tag"}}
	}
	snap := &VaultSnapshot{Notes: notes, SortedRels: rels, Ready: true, FullTextComplete: true}
	b.Run("Backlinks+ScanTags", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, _, _ = snap.Backlinks(context.Background(), "/vault", "/vault/target.md")
			_, _, _ = snap.ScanTags(context.Background())
		}
	})
	b.Run("UnlinkedMentions", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, _, _ = snap.UnlinkedMentions(context.Background(), "/vault", "/vault/target.md", "", "")
		}
	})
}

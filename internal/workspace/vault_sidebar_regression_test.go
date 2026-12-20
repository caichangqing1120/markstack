package workspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func oversizeSidebarBody(extra string) string {
	return "# Huge\n" + extra + strings.Repeat("填充文本 padding ", (2400<<10)/20)
}

func writeSidebarFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func syncSidebarDaemon(t *testing.T, ctx context.Context, root string) *VaultDaemon {
	t.Helper()
	d := OpenVaultIndex(ctx, root, VaultIndexOptions{DisableWatcher: true})
	if err := d.WaitReady(ctx); err != nil {
		d.Close()
		t.Fatal(err)
	}
	if err := d.Sync(); err != nil {
		d.Close()
		t.Fatal(err)
	}
	return d
}

func tagFileSet(tags []TagSummary, name string) []string {
	for _, row := range tags {
		if strings.EqualFold(row.Name, name) {
			return append([]string(nil), row.Files...)
		}
	}
	return nil
}

func hasRelative(rows []Backlink, rel string) bool {
	for _, row := range rows {
		if row.Relative == rel {
			return true
		}
	}
	return false
}

func hasMention(rows []UnlinkedMention, rel string) bool {
	for _, row := range rows {
		if row.Relative == rel {
			return true
		}
	}
	return false
}

func TestH83OversizeNoteUpdatePublishesSnapshot(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	writeSidebarFile(t, target, "# Target\n目标正文\n")
	big := filepath.Join(root, "big.md")
	writeSidebarFile(t, big, oversizeSidebarBody("#oldtag\n[[target]] target mention "))

	d := syncSidebarDaemon(t, ctx, root)
	defer d.Close()
	snap := d.Snapshot()
	seq := d.SnapshotSeq()
	if !snap.Ready || len(snap.OversizeRels) == 0 {
		t.Fatalf("oversize snapshot missing: ready=%v rels=%v", snap.Ready, snap.OversizeRels)
	}
	rows, inc, err := snap.Backlinks(ctx, root, target)
	if err != nil || inc || !hasRelative(rows, "big.md") {
		t.Fatalf("old backlinks: inc=%v err=%v rows=%#v", inc, err, rows)
	}
	tags, inc, err := snap.ScanTags(ctx)
	if err != nil || inc || !reflect.DeepEqual(tagFileSet(tags, "oldtag"), []string{"big.md"}) {
		t.Fatalf("old tags: inc=%v err=%v tags=%#v", inc, err, tags)
	}
	mentions, inc, err := snap.UnlinkedMentions(ctx, root, target, "", "")
	if err != nil || inc || !hasMention(mentions, "big.md") {
		t.Fatalf("old mentions: inc=%v err=%v mentions=%#v", inc, err, mentions)
	}

	writeSidebarFile(t, big, oversizeSidebarBody("#newtag\n无链接 "))
	stamp := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(big, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := d.Sync(); err != nil {
		t.Fatal(err)
	}
	if d.SnapshotSeq() <= seq {
		t.Fatalf("snapshot sequence did not advance: %d -> %d", seq, d.SnapshotSeq())
	}
	next := d.Snapshot()
	if next.Seq <= snap.Seq {
		t.Fatalf("snapshot seq did not advance: %d -> %d", snap.Seq, next.Seq)
	}
	rows, inc, err = next.Backlinks(ctx, root, target)
	if err != nil || inc || hasRelative(rows, "big.md") {
		t.Fatalf("updated backlinks: inc=%v err=%v rows=%#v", inc, err, rows)
	}
	tags, inc, err = next.ScanTags(ctx)
	if err != nil || inc || len(tagFileSet(tags, "oldtag")) != 0 || !reflect.DeepEqual(tagFileSet(tags, "newtag"), []string{"big.md"}) {
		t.Fatalf("updated tags: inc=%v err=%v tags=%#v", inc, err, tags)
	}
	mentions, inc, err = next.UnlinkedMentions(ctx, root, target, "", "")
	if err != nil || inc || hasMention(mentions, "big.md") {
		t.Fatalf("updated mentions: inc=%v err=%v mentions=%#v", inc, err, mentions)
	}
}

func TestH83BacklinksLimitBoundaryHotColdEquivalence(t *testing.T) {
	ctx := context.Background()
	for _, markdownCount := range []int{498, 499, 500} {
		total := markdownCount + 1
		t.Run(fmt.Sprintf("total=%d", total), func(t *testing.T) {
			root := t.TempDir()
			target := filepath.Join(root, "target.md")
			writeSidebarFile(t, target, "# Target\n正文\n")
			writeSidebarFile(t, filepath.Join(root, "a.md"), "[[target]]\n")
			var z strings.Builder
			for range markdownCount {
				z.WriteString("[x](target.md)\n")
			}
			writeSidebarFile(t, filepath.Join(root, "z.md"), z.String())

			d := syncSidebarDaemon(t, ctx, root)
			defer d.Close()
			snap := d.Snapshot()
			hot, hotInc, err := snap.Backlinks(ctx, root, target)
			if err != nil {
				t.Fatal(err)
			}
			cold, coldInc, err := backlinksCold(ctx, root, target)
			if err != nil {
				t.Fatal(err)
			}
			wantInc := total > referenceResultLimit
			if hotInc != wantInc || coldInc != wantInc {
				t.Fatalf("incomplete hot=%v cold=%v want=%v", hotInc, coldInc, wantInc)
			}
			if !reflect.DeepEqual(hot, cold) {
				t.Fatalf("hot/cold differ at total=%d\nhot=%d first=%v\ncold=%d first=%v",
					total, len(hot), hot[:min(3, len(hot))], len(cold), cold[:min(3, len(cold))])
			}
			wantLen := min(total, referenceResultLimit)
			if len(hot) != wantLen {
				t.Fatalf("len=%d want=%d", len(hot), wantLen)
			}
			if len(hot) > 0 && hot[0].Relative != "a.md" {
				t.Fatalf("first backlink = %q, want wiki a.md", hot[0].Relative)
			}
		})
	}
}

func TestH83SidebarOversizeSymlinkReplacementRejected(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	writeSidebarFile(t, target, "# Target\n目标正文\n")
	writeSidebarFile(t, filepath.Join(root, "big.md"), oversizeSidebarBody("#huge [[target]] 目标 "))
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.md")
	writeSidebarFile(t, secret, "# Secret\n#secret [[target]] 目标\n")

	d := syncSidebarDaemon(t, ctx, root)
	defer d.Close()
	snap := d.Snapshot()
	if err := os.Remove(filepath.Join(root, "big.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "big.md")); err != nil {
		t.Fatal(err)
	}
	rows, inc, err := snap.Backlinks(ctx, root, target)
	if err != nil || !inc {
		t.Fatalf("symlink backlinks: inc=%v err=%v", inc, err)
	}
	if hasRelative(rows, "big.md") {
		t.Fatalf("symlink target leaked into backlinks: %#v", rows)
	}
	tags, inc, err := snap.ScanTags(ctx)
	if err != nil || !inc || len(tagFileSet(tags, "secret")) != 0 {
		t.Fatalf("symlink tags leaked: inc=%v err=%v tags=%#v", inc, err, tags)
	}
}

func TestH83SidebarOversizeParentSymlinkReplacementRejected(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	writeSidebarFile(t, target, "# Target\n目标正文\n")
	sub := filepath.Join(root, "sub")
	writeSidebarFile(t, filepath.Join(sub, "big.md"), oversizeSidebarBody("#huge [[target]] 目标 "))
	outside := t.TempDir()
	writeSidebarFile(t, filepath.Join(outside, "big.md"), "# Secret\n#secret [[target]] 目标\n")

	d := syncSidebarDaemon(t, ctx, root)
	defer d.Close()
	snap := d.Snapshot()
	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, sub); err != nil {
		t.Fatal(err)
	}
	rows, inc, err := snap.Backlinks(ctx, root, target)
	if err != nil || !inc || hasRelative(rows, "sub/big.md") {
		t.Fatalf("parent symlink backlinks: inc=%v err=%v rows=%#v", inc, err, rows)
	}
}

func TestH83SidebarOversizeGrowthRejectedBeforeRead(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	writeSidebarFile(t, target, "# Target\n目标正文\n")
	big := filepath.Join(root, "big.md")
	writeSidebarFile(t, big, oversizeSidebarBody("#huge [[target]] 目标 "))

	d := syncSidebarDaemon(t, ctx, root)
	defer d.Close()
	snap := d.Snapshot()
	if err := os.Truncate(big, maxVaultSidebarBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := readVaultSidebarFile(root, "big.md", vaultFileVersion{}); !errors.Is(err, ErrDocumentTooLarge) {
		t.Fatalf("grown file error = %v, want ErrDocumentTooLarge", err)
	}
	rows, inc, err := snap.Backlinks(ctx, root, target)
	if err != nil || !inc || hasRelative(rows, "big.md") {
		t.Fatalf("grown backlinks: inc=%v err=%v rows=%#v", inc, err, rows)
	}
}

func TestH83SidebarOversizeConcurrentRewriteRejected(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	writeSidebarFile(t, target, "# Target\n目标正文\n")
	big := filepath.Join(root, "big.md")
	writeSidebarFile(t, big, oversizeSidebarBody("#huge [[target]] 目标 "))

	d := syncSidebarDaemon(t, ctx, root)
	defer d.Close()
	snap := d.Snapshot()
	var rewritten bool
	vaultSidebarBeforeReadHook = func() {
		if rewritten {
			return
		}
		rewritten = true
		writeSidebarFile(t, big, oversizeSidebarBody("#changed [[target]] 目标 "))
		stamp := time.Now().Add(3 * time.Second)
		if err := os.Chtimes(big, stamp, stamp); err != nil {
			t.Errorf("chtimes: %v", err)
		}
	}
	defer func() { vaultSidebarBeforeReadHook = nil }()
	rows, inc, err := snap.Backlinks(ctx, root, target)
	if err != nil || !inc || hasRelative(rows, "big.md") {
		t.Fatalf("concurrent rewrite backlinks: inc=%v err=%v rows=%#v", inc, err, rows)
	}
	if !rewritten {
		t.Fatal("rewrite hook did not run")
	}
}

func TestH83SidebarUncachedMentionReadsAreBoundedAndVersioned(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	note := filepath.Join(root, "note.md")
	targetBody := []byte("# Target\n目标正文\n")
	noteBody := []byte("# Note\ntarget mention\n")
	if err := os.WriteFile(target, targetBody, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, noteBody, 0644); err != nil {
		t.Fatal(err)
	}
	statOf := func(path string) os.FileInfo {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	newSnapshot := func() *VaultSnapshot {
		targetInfo, noteInfo := statOf(target), statOf(note)
		return &VaultSnapshot{
			Notes: map[string]*VaultNoteEntry{
				"target.md": {
					RelSlash: "target.md", AbsPath: target,
					Size: targetInfo.Size(), ModTimeNano: targetInfo.ModTime().UnixNano(),
					RawSHA256: sha256.Sum256(targetBody),
				},
				"note.md": {
					RelSlash: "note.md", AbsPath: note,
					Size: noteInfo.Size(), ModTimeNano: noteInfo.ModTime().UnixNano(),
					RawSHA256: sha256.Sum256(noteBody),
				},
			},
			SortedRels: []string{"note.md", "target.md"},
			Ready:      true,
			root:       root,
		}
	}

	t.Run("verified-read", func(t *testing.T) {
		snap := newSnapshot()
		mentions, inc, err := snap.UnlinkedMentions(ctx, root, target, "", "")
		if err != nil || inc || !hasMention(mentions, "note.md") {
			t.Fatalf("mentions: inc=%v err=%v rows=%#v", inc, err, mentions)
		}
		for _, row := range mentions {
			if row.Relative == "note.md" && row.Fingerprint != sha256.Sum256(noteBody) {
				t.Fatal("mention fingerprint does not match verified read")
			}
		}
	})

	t.Run("concurrent-rewrite", func(t *testing.T) {
		snap := newSnapshot()
		var rewritten bool
		vaultSidebarBeforeReadHook = func() {
			if rewritten {
				return
			}
			rewritten = true
			writeSidebarFile(t, note, "# Note\nrewritten\n")
			stamp := time.Now().Add(4 * time.Second)
			if err := os.Chtimes(note, stamp, stamp); err != nil {
				t.Errorf("chtimes: %v", err)
			}
		}
		defer func() { vaultSidebarBeforeReadHook = nil }()
		mentions, inc, err := snap.UnlinkedMentions(ctx, root, target, "", "")
		if err != nil || !inc || hasMention(mentions, "note.md") {
			t.Fatalf("concurrent rewrite mentions: inc=%v err=%v rows=%#v", inc, err, mentions)
		}
	})

	t.Run("growth", func(t *testing.T) {
		snap := newSnapshot()
		if err := os.Truncate(note, maxVaultSidebarBytes+1); err != nil {
			t.Fatal(err)
		}
		mentions, inc, err := snap.UnlinkedMentions(ctx, root, target, "", "")
		if err != nil || !inc || hasMention(mentions, "note.md") {
			t.Fatalf("growth mentions: inc=%v err=%v rows=%#v", inc, err, mentions)
		}
	})

	t.Run("symlink", func(t *testing.T) {
		writeSidebarFile(t, note, string(noteBody))
		snap := newSnapshot()
		outside := t.TempDir()
		secret := filepath.Join(outside, "secret.md")
		writeSidebarFile(t, secret, "# Secret\n目标 secret\n")
		if err := os.Remove(note); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secret, note); err != nil {
			t.Fatal(err)
		}
		mentions, inc, err := snap.UnlinkedMentions(ctx, root, target, "", "")
		if err != nil || !inc || hasMention(mentions, "note.md") {
			t.Fatalf("symlink mentions: inc=%v err=%v rows=%#v", inc, err, mentions)
		}
	})
}

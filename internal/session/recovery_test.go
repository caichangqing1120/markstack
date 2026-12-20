package session

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"markstack/internal/workspace"
)

func TestRecoveryStoreRoundTripIsPrivateAndDoesNotTouchDocuments(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	original := append([]byte{0xef, 0xbb, 0xbf}, []byte("# 原文\r\n")...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	baseline, err := workspace.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	store := RecoveryStore{Path: filepath.Join(root, "MarkStack", "recovery.json")}
	want := RecoverySnapshot{
		Version: 1, Root: root, ActiveID: 2,
		Drafts: []RecoveryDraft{
			{ID: 1, Path: path, Title: "note.md", Body: "# 修改\r\n", Saved: "# 原文\r\n", BOM: true, Newline: "\r\n", DiskExists: true, DiskSHA256: sha256.Sum256(original), DiskLocation: baseline.Location()},
			{ID: 2, Title: "未命名-2.md", Body: "草稿", Saved: "", Newline: "\n"},
		},
	}
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	dirInfo, err := os.Stat(filepath.Dir(store.Path))
	if err != nil || runtime.GOOS != "windows" && dirInfo.Mode().Perm() != 0700 {
		t.Fatalf("recovery directory mode=%v err=%v", dirInfo.Mode(), err)
	}
	fileInfo, err := os.Stat(store.Path)
	if err != nil || runtime.GOOS != "windows" && fileInfo.Mode().Perm() != 0600 {
		t.Fatalf("recovery file mode=%v err=%v", fileInfo.Mode(), err)
	}
	got, err := store.Load()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("recovery roundtrip=%+v err=%v, want=%+v", got, err, want)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, original) {
		t.Fatalf("journal touched Markdown file=%q err=%v", data, err)
	}
	if err := store.Save(RecoverySnapshot{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(store.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("clean journal still exists: %v", err)
	}
}

func TestRecoveryStorePreservesCorruptOrUnsupportedJournal(t *testing.T) {
	store := RecoveryStore{Path: filepath.Join(t.TempDir(), "MarkStack", "recovery.json")}
	if err := os.Mkdir(filepath.Dir(store.Path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{[]byte("{broken"), []byte(`{"version":99,"drafts":[]}`), {0xff}} {
		if err := os.WriteFile(store.Path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Load(); !errors.Is(err, ErrCorruptRecovery) {
			t.Fatalf("corrupt load error=%v", err)
		}
		if err := store.Save(RecoverySnapshot{}); !errors.Is(err, ErrCorruptRecovery) {
			t.Fatalf("clean save erased corrupt journal: %v", err)
		}
		got, err := os.ReadFile(store.Path)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("corrupt journal changed=%x err=%v", got, err)
		}
	}
	if err := os.Truncate(store.Path, maxRecoveryBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrCorruptRecovery) {
		t.Fatalf("oversized journal error=%v", err)
	}
}

func TestRecoveryStoreRejectsSymlinkWithoutFollowingTarget(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "MarkStack")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "outside.json")
	want := []byte("private outside")
	if err := os.WriteFile(target, want, 0600); err != nil {
		t.Fatal(err)
	}
	store := RecoveryStore{Path: filepath.Join(dir, "recovery.json")}
	if err := os.Symlink(target, store.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrUnsafeRecoveryPath) {
		t.Fatalf("symlink load error=%v", err)
	}
	if err := store.Save(RecoverySnapshot{Drafts: []RecoveryDraft{{ID: 1, Title: "未命名.md", Body: "dirty", Newline: "\n"}}}); !errors.Is(err, ErrUnsafeRecoveryPath) {
		t.Fatalf("symlink save error=%v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("outside journal target changed=%q err=%v", got, err)
	}
}

func TestRecoveryStoreRejectsCleanOrMalformedDrafts(t *testing.T) {
	store := RecoveryStore{Path: filepath.Join(t.TempDir(), "MarkStack", "recovery.json")}
	for _, snapshot := range []RecoverySnapshot{
		{Drafts: []RecoveryDraft{{ID: 1, Title: "note.md", Body: "same", Saved: "same", Newline: "\n"}}},
		{Drafts: []RecoveryDraft{{ID: 1, Path: "/tmp/no-baseline.md", Title: "no-baseline.md", Body: "draft", Newline: "\n"}}},
		{Drafts: []RecoveryDraft{{ID: 1, Title: "a.md", Body: "a", Newline: "\n"}, {ID: 1, Title: "b.md", Body: "b", Newline: "\n"}}},
		{Drafts: []RecoveryDraft{{ID: 1, Path: "/tmp/same.md", Title: "a.md", Body: "a", Newline: "\n", DiskExists: true, DiskLocation: "/tmp/same.md"}, {ID: 2, Path: "/tmp/same.md", Title: "b.md", Body: "b", Newline: "\n", DiskExists: true, DiskLocation: "/tmp/same.md"}}},
		{Drafts: []RecoveryDraft{{ID: 1, Title: "bad.md", Body: "\xff", Newline: "\n"}}},
	} {
		if err := store.Save(snapshot); !errors.Is(err, ErrCorruptRecovery) {
			t.Errorf("invalid snapshot %+v accepted: %v", snapshot, err)
		}
	}
	if _, err := os.Lstat(store.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid drafts created journal: %v", err)
	}
}

func TestRecoverySessionCapturesOnlyDirtyTabsAndRestoresActiveDraft(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "named.md")
	original := append([]byte{0xef, 0xbb, 0xbf}, []byte("# 原文\r\n")...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	session := New()
	session.Root = root
	untitled := session.NewDocument()
	untitled.Replace("未保存草稿")
	named, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	named.Replace("# 本地修改\r\n")
	snapshot := session.RecoverySnapshot()
	if len(snapshot.Drafts) != 2 || snapshot.ActiveID != named.ID || snapshot.Drafts[0].ID != untitled.ID || !snapshot.Drafts[1].DiskExists || snapshot.Drafts[1].DiskSHA256 != sha256.Sum256(original) {
		t.Fatalf("dirty-only snapshot=%+v", snapshot)
	}
	restored := New()
	if err := restored.RestoreRecovery(snapshot); err != nil {
		t.Fatal(err)
	}
	if len(restored.Tabs) != 2 || restored.Current().ID != named.ID || restored.Tabs[0].Text() != "未保存草稿" || restored.Current().Text() != "# 本地修改\r\n" || !restored.Tabs[0].Dirty() || !restored.Current().Dirty() {
		t.Fatalf("restored session tabs=%+v active=%d", restored.Tabs, restored.Active)
	}
	if next := restored.NewDocument(); next.ID <= named.ID {
		t.Fatalf("new ID %d reused recovered ID %d", next.ID, named.ID)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, original) {
		t.Fatalf("restore wrote disk=%q err=%v", data, err)
	}
}

func TestRecoveryRestoreExternalChangeKeepsConflictAcrossRestarts(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "named.md")
	original := append([]byte{0xef, 0xbb, 0xbf}, []byte("# 原文\r\n")...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	session := New()
	document, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	document.Replace("# 恢复的草稿\r\n")
	snapshot := session.RecoverySnapshot()
	external := []byte("# 外部更新\n")
	if err := os.WriteFile(path, external, 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		restored := New()
		if err := restored.RestoreRecovery(snapshot); err != nil {
			t.Fatal(err)
		}
		if !restored.Current().Dirty() || restored.Current().Text() != "# 恢复的草稿\r\n" {
			t.Fatalf("conflict recovery lost draft: %+v", restored.Current())
		}
		if err := restored.Save(restored.Active, ""); !errors.Is(err, workspace.ErrConflict) {
			t.Fatalf("external change was overwritten: %v", err)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, external) {
			t.Fatalf("external content changed=%q err=%v", data, err)
		}
		snapshot = restored.RecoverySnapshot()
		if snapshot.Drafts[0].DiskSHA256 != sha256.Sum256(original) {
			t.Fatal("second recovery adopted the external writer as its baseline")
		}
	}
	other := filepath.Join(root, "recovered.md")
	restored := New()
	if err := restored.RestoreRecovery(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := restored.Save(restored.Active, other); err != nil {
		t.Fatal(err)
	}
	want := append([]byte{0xef, 0xbb, 0xbf}, []byte("# 恢复的草稿\r\n")...)
	if data, err := os.ReadFile(other); err != nil || !bytes.Equal(data, want) || restored.Current().Dirty() {
		t.Fatalf("recovered Save As=%q dirty=%v err=%v", data, restored.Current().Dirty(), err)
	}
}

func TestRecoveryRestoreDeletedOrSymlinkSwappedFileCannotSaveInPlace(t *testing.T) {
	for _, action := range []string{"delete", "symlink"} {
		t.Run(action, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "note.md")
			if err := os.WriteFile(path, []byte("original\n"), 0600); err != nil {
				t.Fatal(err)
			}
			session := New()
			document, err := session.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			document.Replace("draft\n")
			snapshot := session.RecoverySnapshot()
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(t.TempDir(), "outside.md")
			if action == "symlink" {
				if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			}
			restored := New()
			if err := restored.RestoreRecovery(snapshot); err != nil {
				t.Fatal(err)
			}
			if err := restored.Save(restored.Active, ""); !errors.Is(err, workspace.ErrConflict) {
				t.Fatalf("%s Save conflict=%v", action, err)
			}
			if action == "delete" {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("deleted path recreated: %v", err)
				}
			} else if data, err := os.ReadFile(outside); err != nil || string(data) != "outside" {
				t.Fatalf("symlink target changed=%q err=%v", data, err)
			}
		})
	}
}

func TestRecoveryConflictCannotBeBypassedThroughParentDirectoryAlias(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(real, "note.md")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	session := New()
	document, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	document.Replace("draft")
	snapshot := session.RecoverySnapshot()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	restored := New()
	if err := restored.RestoreRecovery(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := restored.Save(restored.Active, filepath.Join(alias, "note.md")); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("directory alias bypassed recovered conflict: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing original was silently recreated: %v", err)
	}
}

func TestRecoveryRestoreMalformedSnapshotDoesNotReplaceExistingSession(t *testing.T) {
	session := New()
	session.Current().Replace("keep current unsaved")
	broken := RecoverySnapshot{Version: 1, Drafts: []RecoveryDraft{{ID: 1, Title: "bad.md", Body: "same", Saved: "same", Newline: "\n"}}}
	if err := session.RestoreRecovery(broken); !errors.Is(err, ErrCorruptRecovery) {
		t.Fatalf("malformed restore error=%v", err)
	}
	if len(session.Tabs) != 1 || session.Current().Text() != "keep current unsaved" || !session.Current().Dirty() {
		t.Fatalf("malformed restore replaced session: %+v", session)
	}
}

func TestRecoveryRestoreDoesNotTrustReplacedWorkspaceRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "workspace")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "note.md")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	session := New()
	if changed, err := session.RequestWorkspace(root); err != nil || !changed {
		t.Fatalf("workspace changed=%v err=%v", changed, err)
	}
	document, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	document.Replace("dirty draft")
	snapshot := session.RecoverySnapshot()
	if err := os.Rename(root, filepath.Join(base, "moved")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "note.md")
	if err := os.WriteFile(outsideFile, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, root); err != nil {
		t.Fatal(err)
	}
	restored := New()
	if err := restored.RestoreRecovery(snapshot); err != nil {
		t.Fatal(err)
	}
	if restored.Root != "" || len(restored.Nodes) != 0 || restored.Current().Text() != "dirty draft" || !restored.Current().Dirty() {
		t.Fatalf("untrusted workspace was restored: root=%q nodes=%+v document=%+v", restored.Root, restored.Nodes, restored.Current())
	}
	if err := restored.Save(restored.Active, ""); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("same-byte outside replacement bypassed conflict: %v", err)
	}
	if data, err := os.ReadFile(outsideFile); err != nil || string(data) != "original" {
		t.Fatalf("outside content changed=%q err=%v", data, err)
	}
}

func TestRecoveryStoreRejectsLoosePermissionsWithoutTouchingJournal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not enforced via chmod on Windows NTFS")
	}
	root := t.TempDir()
	store := RecoveryStore{Path: filepath.Join(root, "MarkStack", "recovery.json")}
	draft := RecoverySnapshot{Drafts: []RecoveryDraft{{ID: 1, Title: "未命名.md", Body: "dirty", Newline: "\n"}}}
	if err := store.Save(draft); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(store.Path, 0644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrUnsafeRecoveryPath) {
		t.Fatalf("permissive journal load error=%v", err)
	}
	if err := store.Save(RecoverySnapshot{}); !errors.Is(err, ErrUnsafeRecoveryPath) {
		t.Fatalf("permissive journal erased by clean save: %v", err)
	}
	if after, err := os.ReadFile(store.Path); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("permissive journal changed: %q, %v", after, err)
	}
	public := RecoveryStore{Path: filepath.Join(root, "public", "recovery.json")}
	if err := os.Mkdir(filepath.Dir(public.Path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(public.Path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := public.Save(draft); !errors.Is(err, ErrUnsafeRecoveryPath) {
		t.Fatalf("public directory journal save error=%v", err)
	}
	if _, err := public.Load(); !errors.Is(err, ErrUnsafeRecoveryPath) {
		t.Fatalf("public directory journal load error=%v", err)
	}
	if _, err := os.Lstat(public.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("public directory contains a journal: %v", err)
	}
}

func TestRestoreRecoveryFallsBackToMarkdownForUntitledUnsupportedTitle(t *testing.T) {
	store := RecoveryStore{Path: filepath.Join(t.TempDir(), "MarkStack", "recovery.json")}
	snapshot := RecoverySnapshot{
		Version:  recoveryVersion,
		ActiveID: 2,
		Drafts: []RecoveryDraft{
			{ID: 1, Title: "报告 v1.2", Body: "legacy dot title draft", Saved: "", Newline: "\n"},
			{ID: 2, Title: "sibling.md", Body: "must not be lost", Saved: "", Newline: "\n"},
		},
	}
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	restored := New()
	if err := restored.RestoreRecovery(loaded); err != nil {
		t.Fatalf("RestoreRecovery rejected untitled dot title: %v", err)
	}
	if len(restored.Tabs) != 2 || restored.Tabs[0].Kind != workspace.MarkdownKind || restored.Tabs[0].Title != "报告 v1.2" || restored.Tabs[0].Text() != "legacy dot title draft" {
		t.Fatalf("unexpected untitled fallback tab: %+v", restored.Tabs)
	}
	if restored.Current().ID != 2 || restored.Current().Text() != "must not be lost" {
		t.Fatalf("sibling draft lost: %+v", restored.Current())
	}

	// Named drafts with unsupported file extensions must still be rejected.
	badNamed := RecoverySnapshot{
		Version: recoveryVersion,
		Drafts: []RecoveryDraft{
			{ID: 1, Path: filepath.Join(t.TempDir(), "bad.docx"), Title: "bad.docx", Body: "x", Saved: "", Newline: "\n", DiskExists: true, DiskLocation: filepath.Join(t.TempDir(), "bad.docx")},
		},
	}
	if err := New().RestoreRecovery(badNamed); !errors.Is(err, ErrCorruptRecovery) {
		t.Fatalf("named unsupported draft = %v, want ErrCorruptRecovery", err)
	}
}

func TestRecoveryStoreSupportsMoreThan32DraftsAndEnforcesCeiling(t *testing.T) {
	store := RecoveryStore{Path: filepath.Join(t.TempDir(), "MarkStack", "recovery.json")}
	snapshot := RecoverySnapshot{Version: recoveryVersion, ActiveID: 40}
	for id := 1; id <= maxRecoveryDraft; id++ {
		snapshot.Drafts = append(snapshot.Drafts, RecoveryDraft{
			ID: id, Title: "draft.md", Body: "dirty", Saved: "", Newline: "\n",
		})
	}
	if maxRecoveryDraft <= 32 {
		t.Fatalf("expected maxRecoveryDraft > 32, got %d", maxRecoveryDraft)
	}
	if err := store.Save(snapshot); err != nil {
		t.Fatalf("Save with %d drafts failed: %v", maxRecoveryDraft, err)
	}
	got, err := store.Load()
	if err != nil || len(got.Drafts) != maxRecoveryDraft {
		t.Fatalf("Load returned %d drafts, err=%v", len(got.Drafts), err)
	}
	snapshot.Drafts = append(snapshot.Drafts, RecoveryDraft{
		ID: maxRecoveryDraft + 1, Title: "overflow.md", Body: "dirty", Saved: "", Newline: "\n",
	})
	if err := store.Save(snapshot); !errors.Is(err, ErrCorruptRecovery) {
		t.Fatalf("Save with %d drafts = %v, want ErrCorruptRecovery", len(snapshot.Drafts), err)
	}
}

func TestRecoveryStoreFourFactorIntegrityFastPathAndTamperRejection(t *testing.T) {
	root := t.TempDir()
	store := RecoveryStore{Path: filepath.Join(root, "MarkStack", "recovery.json")}
	makeSnap := func(seq int) RecoverySnapshot {
		return RecoverySnapshot{
			Version:  recoveryVersion,
			ActiveID: 1,
			Drafts: []RecoveryDraft{
				{ID: 1, Title: "note.md", Body: fmt.Sprintf("draft revision %04d", seq), Saved: "", Newline: "\n"},
			},
		}
	}

	// 1. Consecutive 10 Saves: after the first Save creates the file and primes the
	// 4-factor verified cache (SameFile + Size + ModTime + SHA-256), the next 9 Saves
	// must skip JSON unmarshaling completely (decode delta == 0).
	if err := store.Save(makeSnap(0)); err != nil {
		t.Fatal(err)
	}
	beforeDecodes := recoveryJSONDecodeCount.Load()
	for i := 1; i <= 9; i++ {
		if err := store.Save(makeSnap(i)); err != nil {
			t.Fatalf("consecutive Save #%d failed: %v", i, err)
		}
	}
	if got := recoveryJSONDecodeCount.Load() - beforeDecodes; got != 0 {
		t.Fatalf("9 consecutive Saves performed %d JSON decodes, want 0", got)
	}

	// 2. Same inode, same size, forged identical mtime, in-place corrupted JSON:
	// SHA-256 mismatch must force fallback to full readRecovery -> ErrCorruptRecovery
	// without overwriting the corrupted journal.
	origInfo, err := os.Lstat(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte("{corrupt"), bytes.Repeat([]byte(" "), int(origInfo.Size())-len("{corrupt"))...)
	if int64(len(tampered)) != origInfo.Size() {
		t.Fatalf("tampered size %d != orig %d", len(tampered), origInfo.Size())
	}
	f, err := os.OpenFile(store.Path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(tampered, 0); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(store.Path, origInfo.ModTime(), origInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	afterTamperInfo, err := os.Lstat(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(origInfo, afterTamperInfo) || afterTamperInfo.Size() != origInfo.Size() || !afterTamperInfo.ModTime().Equal(origInfo.ModTime()) {
		t.Fatalf("tamper setup failed to preserve inode/size/mtime: orig=%v/%d/%v after=%v/%d/%v",
			origInfo.Name(), origInfo.Size(), origInfo.ModTime(),
			afterTamperInfo.Name(), afterTamperInfo.Size(), afterTamperInfo.ModTime())
	}
	if err := store.Save(makeSnap(10)); !errors.Is(err, ErrCorruptRecovery) {
		t.Fatalf("in-place same-inode/size/mtime tamper Save = %v, want ErrCorruptRecovery", err)
	}
	if disk, err := os.ReadFile(store.Path); err != nil || !bytes.Equal(disk, tampered) {
		t.Fatalf("tampered journal was modified: err=%v", err)
	}

	// 3. Replacement with a new inode containing corrupt JSON -> ErrCorruptRecovery.
	if err := os.Remove(store.Path); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(makeSnap(11)); err != nil {
		t.Fatal(err)
	}
	newInodePath := filepath.Join(filepath.Dir(store.Path), "replacement.json")
	if err := os.WriteFile(newInodePath, []byte("{bad-new-inode"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(newInodePath, store.Path); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(makeSnap(12)); !errors.Is(err, ErrCorruptRecovery) {
		t.Fatalf("replaced new-inode corrupt Save = %v, want ErrCorruptRecovery", err)
	}

	// 4. Truncated corrupt file -> ErrCorruptRecovery.
	if err := os.Remove(store.Path); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(makeSnap(13)); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(store.Path, 5); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(makeSnap(14)); !errors.Is(err, ErrCorruptRecovery) {
		t.Fatalf("truncated corrupt Save = %v, want ErrCorruptRecovery", err)
	}

	// 5. Symlink swap after cached Save -> ErrUnsafeRecoveryPath without touching target.
	if err := os.Remove(store.Path); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(makeSnap(15)); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, store.Path); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(makeSnap(16)); !errors.Is(err, ErrUnsafeRecoveryPath) {
		t.Fatalf("symlink swap Save = %v, want ErrUnsafeRecoveryPath", err)
	}
	if got, err := os.ReadFile(outside); err != nil || string(got) != "untouched" {
		t.Fatalf("symlink target changed: %q err=%v", got, err)
	}

	// 6. Loose 0644 permissions after cached Save -> ErrUnsafeRecoveryPath (POSIX).
	if runtime.GOOS != "windows" {
		if err := os.Remove(store.Path); err != nil {
			t.Fatal(err)
		}
		if err := store.Save(makeSnap(17)); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(store.Path, 0644); err != nil {
			t.Fatal(err)
		}
		if err := store.Save(makeSnap(18)); !errors.Is(err, ErrUnsafeRecoveryPath) {
			t.Fatalf("0644 loose-mode Save = %v, want ErrUnsafeRecoveryPath", err)
		}
		if err := os.Chmod(store.Path, 0600); err != nil {
			t.Fatal(err)
		}
	}

	// 7. Load() primes the verified cache so subsequent Save skips JSON decode;
	// clean Save(empty) removes the file and evicts the cache entry.
	if err := os.Remove(store.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := store.Save(makeSnap(19)); err != nil {
		t.Fatal(err)
	}
	// Evict via forget to simulate cold process Load().
	_, _, canonical, err := store.openRootWithKey(false)
	if err != nil {
		t.Fatal(err)
	}
	forgetVerifiedRecovery(canonical)
	if _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	beforeLoadSave := recoveryJSONDecodeCount.Load()
	if err := store.Save(makeSnap(20)); err != nil {
		t.Fatal(err)
	}
	if got := recoveryJSONDecodeCount.Load() - beforeLoadSave; got != 0 {
		t.Fatalf("Save after Load performed %d JSON decodes, want 0", got)
	}
	if err := store.Save(RecoverySnapshot{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := lookupVerifiedRecovery(canonical); ok {
		t.Fatal("empty Save did not evict cache entry")
	}

	// 8. Concurrent Save/Load across >16 stores exercises bounded cache eviction under -race.
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			s := RecoveryStore{Path: filepath.Join(root, fmt.Sprintf("store-%02d", idx), "recovery.json")}
			for step := range 3 {
				snap := RecoverySnapshot{
					Version:  recoveryVersion,
					ActiveID: 1,
					Drafts:   []RecoveryDraft{{ID: 1, Title: "c.md", Body: strings.Repeat("x", step+1), Saved: "", Newline: "\n"}},
				}
				if err := s.Save(snap); err != nil {
					t.Errorf("concurrent Save store-%02d step %d: %v", idx, step, err)
					return
				}
				if _, err := s.Load(); err != nil {
					t.Errorf("concurrent Load store-%02d step %d: %v", idx, step, err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	verifiedRecoveryCache.mu.Lock()
	cacheLen := len(verifiedRecoveryCache.entries)
	verifiedRecoveryCache.mu.Unlock()
	if cacheLen > maxVerifiedRecoveryEntries {
		t.Fatalf("verifiedRecoveryCache grew to %d, want <= %d", cacheLen, maxVerifiedRecoveryEntries)
	}
}

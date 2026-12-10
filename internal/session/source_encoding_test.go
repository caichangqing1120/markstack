package session

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
	"markstack/internal/editing"
	"markstack/internal/workspace"
)

func legacyDocument(t *testing.T, raw []byte) (*Session, *Document, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s := New()
	d, err := s.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, d, path
}
func assertDiskBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("disk=%x want=%x err=%v", got, want, err)
	}
}

func TestLegacyEncodingOpenNoopSaveKeepsExactBytes(t *testing.T) {
	for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE, workspace.EncodingUTF16BE, workspace.EncodingGBK, workspace.EncodingGB18030} {
		t.Run(kind.String(), func(t *testing.T) {
			value := "中文\r\nbody\n"
			if kind == workspace.EncodingGB18030 {
				value += "😀"
			}
			raw, err := workspace.EncodeText(value, kind, kind == workspace.EncodingUTF8 || kind == workspace.EncodingUTF16LE || kind == workspace.EncodingUTF16BE)
			if err != nil {
				t.Fatal(err)
			}
			s, d, path := legacyDocument(t, raw)
			if kind == workspace.EncodingGBK {
				if err := s.ReopenEncoding(s.Active, kind); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Save(s.Active, ""); err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(path)
			if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) || d.Dirty() {
				t.Fatalf("no-op save replaced or dirtied the original file: %v", err)
			}
			assertDiskBytes(t, path, raw)
		})
	}
}
func TestLegacyEncodingNativeUndoRedoAcrossSavePreservesAliases(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	s, d, path := legacyDocument(t, raw)
	if err := d.EditRange(3, 4, "X"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0x80, 'X', 0xa2, 0xe3})
	d.Editor.Undo()
	if d.Text() != "€|€" {
		t.Fatal("native Undo did not restore text")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, raw)
	d.Editor.Redo()
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0x80, 'X', 0xa2, 0xe3})
}
func TestLegacyEncodingSourceSliceMoveRetainsRawAliases(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	s, d, path := legacyDocument(t, raw)
	source := d.Text()
	edits := []editing.SourceSliceEdit{{Start: 0, End: len(source), Fragments: []editing.SourceFragment{{Start: 4, End: 7, Suffix: "|"}, {Start: 0, End: 3, Suffix: "!"}}}}
	if err := d.ApplySourceSliceEdits(source, edits, text.Range{}, text.Range{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0xa2, 0xe3, '|', 0x80, '!'})
	d.Editor.Undo()
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, raw)
	d.Editor.Redo()
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0xa2, 0xe3, '|', 0x80, '!'})
}
func TestLegacyEncodingGBKUnsupportedSaveAndUTF8CopyPreserveDraft(t *testing.T) {
	raw, err := workspace.EncodeText("中文\r\n", workspace.EncodingGBK, false)
	if err != nil {
		t.Fatal(err)
	}
	s, d, path := legacyDocument(t, raw)
	if err := s.ReopenEncoding(s.Active, workspace.EncodingGBK); err != nil {
		t.Fatal(err)
	}
	d.Editor.MoveTo(d.Editor.RuneCount(), false)
	d.Editor.Insert("😀")
	if err := d.SyncEncoding(); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(s.Active, ""); !errors.Is(err, workspace.ErrUnrepresentableEncoding) {
		t.Fatalf("GBK save=%v", err)
	}
	assertDiskBytes(t, path, raw)
	copyPath := filepath.Join(t.TempDir(), "copy.md")
	if err := s.SaveUTF8Copy(s.Active, copyPath); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, copyPath, []byte("中文\r\n😀"))
	if !d.Dirty() || d.Path != path || d.Encoding() != workspace.EncodingGBK || !d.Editor.CanUndo() {
		t.Fatal("UTF8 copy mutated the original document")
	}
}
func TestLegacyEncodingNativeCompositionCommitsOnlyFinalText(t *testing.T) {
	raw, err := workspace.EncodeText("a中b\r\n", workspace.EncodingUTF16LE, true)
	if err != nil {
		t.Fatal(err)
	}
	s, d, path := legacyDocument(t, raw)
	d.Editor.SetSelection(text.Range{Start: 1, End: 2})
	if !d.Editor.TentativeCompositionEnabled() || !d.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionUpdate, Text: "pin", Selected: text.Range{Start: 3, End: 3}}) {
		t.Fatal("source editor did not enable the native history-aware composition route")
	}
	if d.Text() != "apinb\r\n" || d.Editor.CommittedString() != "ab\r\n" || !d.Dirty() {
		t.Fatalf("preedit public text=%q committed=%q dirty=%v", d.Text(), d.Editor.CommittedString(), d.Dirty())
	}
	if err := s.Save(s.Active, ""); !errors.Is(err, ErrCompositionPending) {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, raw)
	d.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionResult, Text: "新"})
	d.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionCommit})
	if err := d.SyncEncoding(); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	want, err := workspace.EncodeText("a新b\r\n", workspace.EncodingUTF16LE, true)
	if err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, want)
	d.Editor.Undo()
	if d.Editor.CommittedString() == "ab\r\n" {
		d.Editor.Undo()
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, raw)
}

func TestLegacyEncodingRecoveryKeepsRawOriginAcrossEarlierSave(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	s, d, path := legacyDocument(t, raw)
	if err := d.EditRange(3, 4, "X"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	if err := d.EditRange(len(d.Text()), len(d.Text()), "!"); err != nil {
		t.Fatal(err)
	}
	recovery := s.RecoverySnapshot()
	restored := New()
	if err := restored.RestoreRecovery(recovery); err != nil {
		t.Fatal(err)
	}
	if err := restored.Save(restored.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0x80, 'X', 0xa2, 0xe3, '!'})
	// A conflict must retain the same provenance when the draft is saved under
	// another name, rather than reconstructing it from the changed disk file.
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	conflicted := New()
	if err := conflicted.RestoreRecovery(recovery); err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(t.TempDir(), "recovered.md")
	if err := conflicted.Save(conflicted.Active, copyPath); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, copyPath, []byte{0x80, 'X', 0xa2, 0xe3, '!'})
}

func TestLegacyEncodingManifestPreservesExplicitGBK(t *testing.T) {
	raw, err := workspace.EncodeText("中文", workspace.EncodingGBK, false)
	if err != nil {
		t.Fatal(err)
	}
	s, _, _ := legacyDocument(t, raw)
	if err := s.ReopenEncoding(s.Active, workspace.EncodingGBK); err != nil {
		t.Fatal(err)
	}
	restored := New()
	if _, err := restored.RestoreManifest(s.Manifest()); err != nil {
		t.Fatal(err)
	}
	if restored.Current().Encoding() != workspace.EncodingGBK || !restored.Current().EncodingExplicit() {
		t.Fatal("restart replaced the explicit GBK choice with an automatic guess")
	}
}

func TestLegacyEncodingRestoreHistoryRetainsBothRawOriginsThroughUndoAndRecovery(t *testing.T) {
	current := []byte{0x80, '|', 0xa2, 0xe3}
	historical := []byte{0xa2, 0xe3, '!', 0x80}
	s, d, path := legacyDocument(t, current)
	if err := d.RestoreEncodedSnapshot(historical); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, historical)
	d.Editor.Undo()
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, current)
	d.Editor.Redo()
	if err := d.EditRange(len(d.Text()), len(d.Text()), "?"); err != nil {
		t.Fatal(err)
	}
	store := RecoveryStore{Path: filepath.Join(t.TempDir(), "MarkStack", "recovery.json")}
	if err := store.Save(s.RecoverySnapshot()); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	restored := New()
	if err := restored.RestoreRecovery(loaded); err != nil {
		t.Fatal(err)
	}
	if err := restored.Save(restored.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, append(append([]byte(nil), historical...), '?'))
}

func TestLegacyEncodingRestoreSameTextDifferentRawIsDirtyAndUndoable(t *testing.T) {
	current := []byte{0x80, '|', 0xa2, 0xe3}
	historical := []byte{0xa2, 0xe3, '|', 0x80}
	s, d, path := legacyDocument(t, current)
	if err := d.RestoreEncodedSnapshot(historical); err != nil {
		t.Fatal(err)
	}
	if !d.Dirty() || d.Text() != "€|€" {
		t.Fatal("a real raw-byte restoration was treated as unchanged text")
	}
	store := RecoveryStore{Path: filepath.Join(t.TempDir(), "MarkStack", "recovery.json")}
	if err := store.Save(s.RecoverySnapshot()); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	restored := New()
	if err := restored.RestoreRecovery(loaded); err != nil {
		t.Fatal(err)
	}
	if !restored.Current().Dirty() {
		t.Fatal("restart discarded a raw-only draft")
	}
	if err := restored.Save(restored.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, historical)
	// The original in-memory tab keeps both native Undo directions, even when
	// both text values compare equal and Save has moved the disk baseline.
	if err := s.Save(s.Active, filepath.Join(t.TempDir(), "other.md")); err != nil {
		t.Fatal(err)
	}
	d.Editor.Undo()
	if !d.Dirty() {
		t.Fatal("Undo to a different raw spelling looked clean after Save")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, d.Path, current)
	d.Editor.Redo()
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, d.Path, historical)
}

func TestLegacyEncodingSnapshotLineCountUsesDecodedCharacters(t *testing.T) {
	for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF16LE, workspace.EncodingUTF16BE} {
		raw, err := workspace.EncodeText("上\n下", kind, true)
		if err != nil {
			t.Fatal(err)
		}
		store := SnapshotStore{Dir: t.TempDir()}
		entry, err := store.Record("note.md", raw)
		if err != nil || entry.Lines != 2 {
			t.Fatalf("line metadata=%+v err=%v", entry, err)
		}
		got, err := store.Load("note.md", entry.ID)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("snapshot raw changed=%x err=%v", got, err)
		}
	}
}

func TestLegacyEncodingNativeCompositionCancelPreservesAliasesAndCommittedRecovery(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	s, d, path := legacyDocument(t, raw)
	d.Editor.SetSelection(text.Range{Start: 1, End: 2})
	d.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionUpdate, Text: "pin"})
	recovery := s.RecoverySnapshot()
	if len(recovery.Drafts) != 1 || recovery.Drafts[0].Body != "€€" || !recovery.Drafts[0].SourceUnavailable {
		t.Fatalf("preedit leaked into recovery or claimed unproved provenance: %+v", recovery)
	}
	if !d.Editor.CancelComposition() {
		t.Fatal("native cancel was rejected")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0x80, 0xa2, 0xe3})
	d.Editor.Undo() // Native semantics keep the ordinary selected-source deletion.
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, raw)
	d.Editor.SetSelection(text.Range{Start: 1, End: 1})
	d.Editor.ApplyComposition(text.CompositionEvent{Phase: text.CompositionUpdate, Text: "new"})
	d.Editor.CancelComposition()
	if d.Dirty() {
		t.Fatal("an unselected cancelled preedit made the document dirty")
	}
}

func TestLegacyEncodingUnsupportedLegacyIMEFailsClosedWithDraftAndUTF8Copy(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	s, d, path := legacyDocument(t, raw)
	d.Editor.SetSelection(text.Range{Start: 1, End: 2})
	d.Editor.SetMarkedText("new", text.Range{})
	d.Editor.Unmark()
	if err := s.Save(s.Active, ""); !errors.Is(err, workspace.ErrSourceProvenance) {
		t.Fatalf("unproved legacy IME save=%v", err)
	}
	assertDiskBytes(t, path, raw)
	if !d.Dirty() || d.Text() != "€new€" {
		t.Fatal("unproved provenance discarded the committed draft")
	}
	recovery := s.RecoverySnapshot()
	if len(recovery.Drafts) != 1 || !recovery.Drafts[0].SourceUnavailable || recovery.Drafts[0].Body != d.Editor.CommittedString() {
		t.Fatalf("unproved draft recovery=%+v", recovery)
	}
	copyPath := filepath.Join(t.TempDir(), "copy.md")
	if err := s.SaveUTF8Copy(s.Active, copyPath); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, copyPath, []byte("€new€"))
}

func TestLegacyEncodingNativeBranchAndMultiRangePreserveUntouchedBytes(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3, '|', 0x80}
	s, d, path := legacyDocument(t, raw)
	if err := d.ApplyPatches([]Patch{{Start: 3, End: 4, Text: "A"}, {Start: 7, End: 8, Text: "B"}}, text.Range{}, text.Range{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0x80, 'A', 0xa2, 0xe3, 'B', 0x80})
	d.Editor.Undo()
	if err := d.EditRange(3, 4, "C"); err != nil {
		t.Fatal(err)
	}
	if d.Editor.CanRedo() {
		t.Fatal("a fresh edit retained the discarded native redo branch")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0x80, 'C', 0xa2, 0xe3, '|', 0x80})
	d.Editor.Undo()
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, raw)
}

func TestLegacyEncodingClearedAndExpiredNativeHistoryNeverGuessesTextDiff(t *testing.T) {
	for _, mode := range []string{"drained-clear", "pending-clear", "expired-window"} {
		t.Run(mode, func(t *testing.T) {
			raw := append([]byte{0x80, '|', 0xa2, 0xe3}, []byte(strings.Repeat("a", 4096))...)
			s, d, path := legacyDocument(t, raw)
			d.Editor.MoveTo(d.Editor.RuneCount(), false)
			d.Editor.Insert("!")
			switch mode {
			case "drained-clear":
				if err := d.SyncEncoding(); err != nil {
					t.Fatal(err)
				}
				d.Editor.ClearHistory()
			case "pending-clear":
				d.Editor.ClearHistory()
			case "expired-window":
				for range 300 {
					d.Editor.Insert("x")
				}
			}
			err := s.Save(s.Active, "")
			if mode == "drained-clear" {
				if err != nil {
					t.Fatal(err)
				}
				assertDiskBytes(t, path, append(raw, '!'))
				return
			}
			if !errors.Is(err, workspace.ErrSourceProvenance) || !d.Dirty() || !strings.Contains(d.Text(), "!") {
				t.Fatalf("history loss failed open or lost draft: err=%v text=%q", err, d.Text())
			}
			assertDiskBytes(t, path, raw)
		})
	}
}

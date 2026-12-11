package session

import (
	"bytes"
	"errors"
	"github.com/vivaui/viva/text"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"markstack/internal/workspace"
)

func TestSaveLeadingFEFFKeepsByteOwnershipAndRecovery(t *testing.T) {
	s, d, path := legacyDocument(t, []byte("body\n"))
	if err := d.EditRange(0, 0, "\ufeff"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Save(s.Active, ""); err != nil {
			t.Fatal(err)
		}
		assertDiskBytes(t, path, []byte("\ufeffbody\n"))
	}
	if err := d.EditRange(len(d.Text()), len(d.Text()), "draft"); err != nil {
		t.Fatal(err)
	}
	recovered := New()
	if err := recovered.RestoreRecovery(s.RecoverySnapshot()); err != nil {
		t.Fatal(err)
	}
	got, err := recovered.Current().EncodeCurrent()
	if err != nil || !bytes.Equal(got, []byte("\ufeffbody\ndraft")) {
		t.Fatalf("recovered=%x err=%v", got, err)
	}
}

func TestRestoreEncodedSnapshotRestoresNewlineUndoValue(t *testing.T) {
	for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE, workspace.EncodingGB18030} {
		t.Run(kind.String(), func(t *testing.T) {
			raw, err := workspace.EncodeText("中文\r\nbody\r\n", kind, kind == workspace.EncodingUTF16LE)
			if err != nil {
				t.Fatal(err)
			}
			_, d, _ := legacyDocument(t, raw)
			if _, err := d.ConvertLineEndings("\n"); err != nil {
				t.Fatal(err)
			}
			if err := d.RestoreEncodedSnapshot(raw); err != nil {
				t.Fatal(err)
			}
			if d.Newline() != "\r\n" {
				t.Fatalf("restored newline=%q", d.Newline())
			}
			if !d.Editor.Undo() || d.Newline() != "\n" {
				t.Fatal("Undo lost LF policy")
			}
			if !d.Editor.Redo() || d.Newline() != "\r\n" {
				t.Fatal("Redo lost CRLF policy")
			}
		})
	}
}

func TestLegacyEncodingHistoryRetentionKeepsSaving(t *testing.T) {
	for _, kind := range []workspace.TextEncoding{workspace.EncodingGBK, workspace.EncodingGB18030, workspace.EncodingUTF16LE} {
		t.Run(kind.String(), func(t *testing.T) {
			raw, err := workspace.EncodeText("中文\r\n", kind, kind == workspace.EncodingUTF16LE)
			if err != nil {
				t.Fatal(err)
			}
			s, d, path := legacyDocument(t, raw)
			if kind == workspace.EncodingGBK {
				if err := s.ReopenEncoding(s.Active, kind); err != nil {
					t.Fatal(err)
				}
			}
			for index := range 300 {
				d.Editor.MoveTo(d.Editor.RuneCount(), false)
				d.Editor.BreakUndoGroup()
				d.Editor.Insert("中")
				if err := d.SyncEncoding(); err != nil {
					t.Fatal(err)
				}
				if index%60 == 59 {
					if err := s.Save(s.Active, ""); err != nil {
						t.Fatal(err)
					}
				}
			}
			want, _ := workspace.EncodeText("中文\r\n"+strings.Repeat("中", 300), kind, kind == workspace.EncodingUTF16LE)
			assertDiskBytes(t, path, want)
		})
	}
}

func TestLegacyEncodingLargePasteKeepsSaving(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	s, d, path := legacyDocument(t, raw)
	d.Editor.MoveTo(d.Editor.RuneCount(), false)
	d.Editor.Paste(strings.Repeat("x", 5<<20))
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, append(raw, bytes.Repeat([]byte("x"), 5<<20)...))
}

func TestApplyPatchesAndSaveKeepsRedoOnDiskConflict(t *testing.T) {
	s, d, path := legacyDocument(t, []byte{0x80, '|', 0xa2, 0xe3})
	if err := d.EditRange(3, 4, "draft"); err != nil {
		t.Fatal(err)
	}
	d.Editor.Undo()
	before := d.Text()
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	err := s.ApplyPatchesAndSave(s.Active, []Patch{{Start: 3, End: 4, Text: "replacement"}}, d.Editor.Selection(), text.Range{})
	if !errors.Is(err, workspace.ErrConflict) || d.Text() != before || !d.Editor.CanRedo() {
		t.Fatalf("err=%v text=%q redo=%v", err, d.Text(), d.Editor.CanRedo())
	}
	assertDiskBytes(t, path, []byte("external"))
	if !d.Editor.Redo() || d.Text() != "€draft€" {
		t.Fatal("failed save discarded original Redo")
	}
}

func TestApplyPatchesAndSaveRetainsRawAliasesAndUndo(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	s, d, path := legacyDocument(t, raw)
	if err := s.ApplyPatchesAndSave(s.Active, []Patch{{Start: 3, End: 4, Text: "new"}}, d.Editor.Selection(), text.Range{}); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0x80, 'n', 'e', 'w', 0xa2, 0xe3})
	if d.Dirty() {
		t.Fatal("saved document dirty")
	}
	if !d.Editor.Undo() {
		t.Fatal("missing Undo")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, raw)
}

func TestLegacyEncodingBatchLineConversionRetainsAliases(t *testing.T) {
	raw := bytes.Repeat([]byte{0x80, '|', 0xa2, 0xe3, '\r', '\n'}, 4000)
	s, d, path := legacyDocument(t, raw)
	changed, err := d.ConvertLineEndings("\n")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")))
	if !d.Editor.Undo() {
		t.Fatal("batch conversion lost Undo")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, raw)
}

func BenchmarkLegacyEncodingLineConversion(b *testing.B) {
	for _, lines := range []int{1000, 10000} {
		b.Run(strconv.Itoa(lines), func(b *testing.B) {
			raw := bytes.Repeat([]byte{0x80, '|', 0xa2, 0xe3, '\r', '\n'}, lines)
			decoded, err := workspace.DecodeText(raw)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for range b.N {
				d := &Document{Editor: text.NewEditor(decoded.Text), saved: decoded.Text, snapshot: workspace.Snapshot{Bytes: raw, Text: decoded.Text, Encoding: decoded.Encoding, Newline: "\r\n"}}
				d.initializeEncoding(workspace.NewSourceMap(decoded))
				if changed, err := d.ConvertLineEndings("\n"); err != nil || !changed {
					b.Fatalf("changed=%v err=%v", changed, err)
				}
				if _, err := d.EncodeCurrent(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestRestoreEncodedSnapshotNewlineUndoSurvivesSave(t *testing.T) {
	s, d, _ := legacyDocument(t, []byte("before\r\n"))
	if err := d.RestoreEncodedSnapshot([]byte("remote\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	if !d.Editor.Undo() || d.Newline() != "\r\n" {
		t.Fatalf("Undo newline=%q text=%q", d.Newline(), d.Text())
	}
}

func TestLegacyEncodingRuneBudgetKeepsSaving(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	s, d, path := legacyDocument(t, raw)
	chunk := strings.Repeat("x", 160<<10)
	for range 3 {
		d.Editor.MoveTo(d.Editor.RuneCount(), false)
		d.Editor.Paste(chunk)
		if err := s.Save(s.Active, ""); err != nil {
			t.Fatal(err)
		}
	}
	assertDiskBytes(t, path, append(raw, bytes.Repeat([]byte("x"), 3*(160<<10))...))
	if !d.Editor.Undo() {
		t.Fatal("retained large-paste Undo missing")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, append(raw, bytes.Repeat([]byte("x"), 2*(160<<10))...))
}

func TestApplyPatchesAndSaveLargeDocumentKeepsPriorUndoAndBeforeSelection(t *testing.T) {
	for _, size := range []int{160 << 10, 3 << 20} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			s, d, path := legacyDocument(t, []byte(strings.Repeat("a", size)))
			d.Editor.MoveTo(5, false)
			if err := d.EditRange(5, 6, "b"); err != nil {
				t.Fatal(err)
			}
			d.Editor.SetSelection(text.Range{Start: 10, End: 10})
			before := text.Range{Start: 7, End: 3}
			if err := s.ApplyPatchesAndSave(s.Active, []Patch{{Start: 0, End: len(d.Text()), Text: d.Text()[:20] + "c" + d.Text()[21:]}}, before, text.Range{Start: 21, End: 21}); err != nil {
				t.Fatal(err)
			}
			if !d.Editor.Undo() || directedNativeSelection(d.Editor) != before {
				t.Fatalf("missing Undo/before selection=%+v", directedNativeSelection(d.Editor))
			}
			if d.Text()[20] != 'a' || !d.Editor.Undo() || d.Text()[5] != 'a' {
				t.Fatal("small saved patch discarded previous Undo")
			}
			disk, err := os.ReadFile(path)
			if err != nil || disk[20] != 'c' {
				t.Fatal("save failed", err)
			}
		})
	}
}

func TestBOMlessUTF16LeadingFEFFSaveAndRecovery(t *testing.T) {
	for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF16LE, workspace.EncodingUTF16BE} {
		t.Run(kind.String(), func(t *testing.T) {
			raw, _ := workspace.EncodeText("body\n", kind, false)
			path := filepath.Join(t.TempDir(), "note.md")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			snap, err := workspace.LoadViewAs(path, kind)
			if err != nil {
				t.Fatal(err)
			}
			s := New()
			d := newDiskDocument(snap, workspace.MarkdownKind)
			d.ID = 100
			s.Tabs = []*Document{d}
			s.Active = 0
			if err := d.EditRange(0, 0, "\ufeff"); err != nil {
				t.Fatal(err)
			}
			want, _ := workspace.EncodeText("\ufeffbody\n", kind, false)
			for range 2 {
				if err := s.Save(s.Active, ""); err != nil {
					t.Fatal(err)
				}
				assertDiskBytes(t, path, want)
				if d.HasBOM() {
					t.Fatal("text FEFF became metadata BOM")
				}
			}
			if err := d.EditRange(len(d.Text()), len(d.Text()), "draft"); err != nil {
				t.Fatal(err)
			}
			r := New()
			if err := r.RestoreRecovery(s.RecoverySnapshot()); err != nil {
				t.Fatal(err)
			}
			got, err := r.Current().EncodeCurrent()
			want, _ = workspace.EncodeText("\ufeffbody\ndraft", kind, false)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("recovery bytes=%x err=%v", got, err)
			}
			if err := r.Save(r.Active, ""); err != nil {
				t.Fatal(err)
			}
			assertDiskBytes(t, path, want)
			if d.Editor.Undo() { // Undo draft then the leading content character.
				if !d.Editor.Undo() {
					t.Fatal("missing FEFF Undo")
				}
				if got, err := d.EncodeCurrent(); err != nil || !bytes.Equal(got, raw) {
					t.Fatalf("FEFF Undo bytes=%x err=%v", got, err)
				}
			}
		})
	}
}

func TestApplyPatchesAndSaveTrimsOnlyWholeCharactersAndCRLF(t *testing.T) {
	for _, item := range []struct{ before, after string }{{"中a\r\nb", "中文\r\nb"}, {"a\r\nb", "a\r\nnewb"}, {"abc", "abc"}, {"abc", ""}} {
		s, _, path := legacyDocument(t, []byte(item.before))
		if err := s.ApplyPatchesAndSave(s.Active, []Patch{{Start: 0, End: len(item.before), Text: item.after}}, text.Range{}, text.Range{}); err != nil {
			t.Fatal(err)
		}
		assertDiskBytes(t, path, []byte(item.after))
	}
	s, d, path := legacyDocument(t, []byte{0x80, '|', 0xa2, 0xe3})
	if err := s.ApplyPatchesAndSave(s.Active, []Patch{{Start: 0, End: len(d.Text()), Text: "€new€"}}, text.Range{}, text.Range{}); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0x80, 'n', 'e', 'w', 0xa2, 0xe3})
	if !d.Editor.Undo() {
		t.Fatal("Undo missing")
	}
	if got, err := d.EncodeCurrent(); err != nil || !bytes.Equal(got, []byte{0x80, '|', 0xa2, 0xe3}) {
		t.Fatalf("trimmed Undo lost source bytes=%x err=%v", got, err)
	}
}

func TestBOMlessUTF16LeadingFEFFLocalHistoryRestore(t *testing.T) {
	for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF16LE, workspace.EncodingUTF16BE} {
		raw, _ := workspace.EncodeText("body", kind, false)
		decoded, err := workspace.DecodeTextAs(raw, kind)
		if err != nil {
			t.Fatal(err)
		}
		d := newDiskDocument(workspace.Snapshot{Bytes: raw, Text: decoded.Text, Encoding: kind}, workspace.MarkdownKind)
		if err := d.EditRange(0, 0, "\ufeff"); err != nil {
			t.Fatal(err)
		}
		saved, err := d.EncodeCurrent()
		if err != nil {
			t.Fatal(err)
		}
		if err := d.EditRange(len(d.Text()), len(d.Text()), "draft"); err != nil {
			t.Fatal(err)
		}
		if err := d.RestoreEncodedSnapshot(saved); err != nil {
			t.Fatal(kind, err)
		}
		got, err := d.EncodeCurrent()
		if err != nil || !bytes.Equal(got, saved) || d.HasBOM() {
			t.Fatalf("restored=%x err=%v BOM=%v", got, err, d.HasBOM())
		}
	}
}

func TestApplyPatchesAndSaveRejectsUndeliverableBatchBeforeWrite(t *testing.T) {
	raw := append([]byte{0x80}, []byte(strings.Repeat("a|", 100000))...)
	s, d, path := legacyDocument(t, raw)
	patches := make([]Patch, 100000)
	for i := range patches {
		at := 3 + i*2
		patches[i] = Patch{Start: at, End: at + 1, Text: "b"}
	}
	err := s.ApplyPatchesAndSave(s.Active, patches, text.Range{}, text.Range{})
	if !errors.Is(err, text.ErrUndoBudget) {
		t.Fatalf("expected safe preflight refusal, got %v", err)
	}
	assertDiskBytes(t, path, raw)
	got, err := d.EncodeCurrent()
	if err != nil || !bytes.Equal(got, raw) || d.Editor.CanUndo() {
		t.Fatalf("refused batch changed source=%x err=%v", got[:min(len(got), 20)], err)
	}
}

package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
	"markstack/internal/workspace"
)

func convertLineEndingsForMetadataTest(t *testing.T, doc *Document, before, after string) {
	t.Helper()
	if doc.Newline() != before {
		t.Fatal("unexpected initial insertion choice")
	}
	if changed, err := doc.ConvertLineEndings(after); err != nil || !changed {
		t.Fatalf("conversion changed=%v err=%v", changed, err)
	}
}

func TestLineEndingChoiceFollowsNativeUndoRedoAndRawSave(t *testing.T) {
	raw := []byte{0x80, '\r', '\n', 0xa2, 0xe3, '\n'}
	s, d, path := legacyDocument(t, raw)
	convertLineEndingsForMetadataTest(t, d, "\r\n", "\n")
	if d.Newline() != "\n" {
		t.Fatal("conversion did not change insertion choice")
	}
	if err := d.EditRange(len(d.Text()), len(d.Text()), "\nnext"); err != nil {
		t.Fatal(err)
	}
	d.Editor.Undo()
	if d.Newline() != "\n" {
		t.Fatal("Undo of later typing changed the conversion choice")
	}
	d.Editor.Undo()
	if d.Newline() != "\r\n" {
		t.Fatal("Undo of conversion did not restore insertion choice")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, raw)
	d.Editor.Redo()
	if d.Newline() != "\n" {
		t.Fatal("Redo did not restore insertion choice")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte{0x80, '\n', 0xa2, 0xe3, '\n'})
}

func TestLineEndingChoicePrunesDiscardedRedoAndSurvivesClearHistory(t *testing.T) {
	_, d, _ := legacyDocument(t, []byte("a\r\nb\n"))
	convertLineEndingsForMetadataTest(t, d, "\r\n", "\n")
	d.Editor.Undo()
	if d.Newline() != "\r\n" {
		t.Fatal("undo choice")
	}
	if err := d.EditRange(len(d.Text()), len(d.Text()), "\nnext"); err != nil {
		t.Fatal(err)
	}
	if d.Newline() != "\r\n" || d.Editor.CanRedo() {
		t.Fatal("discarded conversion choice survived a branch")
	}
	d.Editor.ClearHistory()
	if d.Newline() != "\r\n" {
		t.Fatal("clearing history changed the current choice")
	}
}

func TestLineEndingChoiceFollowsNativeUndoAfterProducerExpires(t *testing.T) {
	_, d, path := legacyDocument(t, []byte("a\r\nb"))
	if err := d.EditRange(0, 0, "p"); err != nil {
		t.Fatal(err)
	}
	d.Editor.BreakUndoGroup()
	convertLineEndingsForMetadataTest(t, d, "\r\n", "\n")
	converted := d.Text()
	insertions := 0
	for ; insertions < 512; insertions++ {
		d.Editor.MoveTo(d.Editor.RuneCount(), false)
		d.Editor.Insert("x")
		d.Editor.BreakUndoGroup()
		if d.Newline() != "\n" {
			t.Fatal("ordinary typing changed the last known policy")
		}
		if _, _, available := d.Editor.TrackHistory(); !available {
			insertions++
			break
		}
	}
	if _, _, available := d.Editor.TrackHistory(); available {
		t.Fatal("native history did not reach producer invalidation")
	}
	for range insertions {
		if !d.Editor.Undo() {
			t.Fatal("native text Undo was lost with the optional producer")
		}
	}
	if d.Text() != converted || !d.Editor.Undo() || d.Text() != "pa\r\nb" || d.Newline() != "\r\n" {
		t.Fatal("producer loss must preserve native text Undo and restore the insertion policy in the same unit")
	}
	raw, err := d.EncodeCurrent()
	if err != nil || string(raw) != "pa\r\nb" {
		t.Fatalf("UTF-8 text encoding inferred or rewrote line endings: %q, %v", raw, err)
	}
	assertDiskBytes(t, path, []byte("a\r\nb"))
	if !d.Editor.Redo() || d.Text() != converted || d.Newline() != "\n" {
		t.Fatal("producer expiry lost native conversion Redo or its insertion policy")
	}
	if changed, err := d.ConvertLineEndings("\r\n"); err != nil || !changed || d.Text() != "pa\r\nb" || d.Newline() != "\r\n" || d.Editor.CanRedo() {
		t.Fatalf("post-expiry conversion did not create one retained branch: changed=%v err=%v", changed, err)
	}
	if !d.Editor.Undo() || d.Text() != converted || d.Newline() != "\n" || !d.Editor.Redo() || d.Text() != "pa\r\nb" || d.Newline() != "\r\n" {
		t.Fatal("post-expiry conversion lost native source or policy Undo/Redo")
	}
	assertDiskBytes(t, path, []byte("a\r\nb"))
}

func TestLineEndingChoiceUsesSavedPolicyUntilFirstConversionAndKeepsItsBaseline(t *testing.T) {
	s, d, path := legacyDocument(t, []byte("old\r\nline"))
	d.Replace("new\nline")
	if err := s.Save(s.Active, ""); err != nil || d.Newline() != "\n" {
		t.Fatalf("ordinary explicit text Save did not update the unconverted policy: %v", err)
	}
	convertLineEndingsForMetadataTest(t, d, "\n", "\r\n")
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	assertDiskBytes(t, path, []byte("new\r\nline"))
	if !d.Editor.Undo() || d.Text() != "new\nline" || d.Newline() != "\n" || !d.Dirty() {
		t.Fatal("Undo to the pre-conversion state used the later saved snapshot's policy")
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	if !d.Editor.Redo() || d.Text() != "new\r\nline" || d.Newline() != "\r\n" {
		t.Fatal("Save changed native conversion Redo")
	}
	recovery := s.RecoverySnapshot()
	if recovery.Drafts[0].Newline != "\r\n" || recovery.Drafts[0].SavedNewline != "\n" {
		t.Fatal("recovery conflated the restored policy and saved baseline")
	}
	restored := New()
	if err := restored.RestoreRecovery(recovery); err != nil || restored.Current().Newline() != "\r\n" || restored.Current().savedNewline() != "\n" {
		t.Fatalf("recovery lost the current conversion policy: %v", err)
	}
}

func TestLineEndingChoiceBranchesFromTheUnconvertedBaseline(t *testing.T) {
	_, d, _ := legacyDocument(t, []byte("a\nb"))
	convertLineEndingsForMetadataTest(t, d, "\n", "\r\n")
	if !d.Editor.Undo() {
		t.Fatal("conversion Undo refused")
	}
	d.Editor.MoveTo(d.Editor.RuneCount(), false)
	d.Editor.Insert("x")
	if d.Editor.CanRedo() || d.Newline() != "\n" {
		t.Fatal("ordinary branch reused the discarded conversion choice")
	}
	convertLineEndingsForMetadataTest(t, d, "\n", "\r\n")
	if !d.Editor.Undo() || d.Text() != "a\nbx" || d.Newline() != "\n" || !d.Editor.Redo() || d.Newline() != "\r\n" {
		t.Fatal("reconversion lost the branch's baseline")
	}
	d.Editor.ClearHistory()
	d.initViewHistory()
	if d.Newline() != "\r\n" || d.Editor.CanUndo() || d.Editor.CanRedo() {
		t.Fatal("history bootstrap after Clear rebased an explicit choice onto the saved snapshot")
	}
}

func TestLineEndingChoiceSurvivesInvalidationWithoutBypassingRawProvenance(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "utf8", true: "legacy"}[legacy], func(t *testing.T) {
			raw := []byte("a\r\nb")
			if legacy {
				raw = []byte{0x80, '\r', '\n', 0xa2, 0xe3}
			}
			_, d, path := legacyDocument(t, raw)
			original := d.Text()
			convertLineEndingsForMetadataTest(t, d, "\r\n", "\n")
			converted := d.Text()
			d.Editor.MoveTo(d.Editor.RuneCount(), false)
			d.Editor.SetMarkedText("preedit", text.Range{})
			if !d.Editor.CancelComposition() || d.Text() != converted || d.Newline() != "\n" || !d.Editor.Undo() || d.Text() != original || d.Newline() != "\r\n" {
				t.Fatal("legacy composition history invalidation lost native source or policy Undo")
			}
			before, selection, undo, redo := d.Text(), d.Editor.Selection(), d.Editor.CanUndo(), d.Editor.CanRedo()
			changed, err := d.ConvertLineEndings("\n")
			if legacy {
				if changed || !errors.Is(err, workspace.ErrSourceProvenance) || d.Text() != before || d.Editor.Selection() != selection || d.Editor.CanUndo() != undo || d.Editor.CanRedo() != redo {
					t.Fatalf("invalid raw provenance was bypassed: changed=%v err=%v", changed, err)
				}
			} else if err != nil || !changed || d.Text() != converted || d.Newline() != "\n" || !d.Editor.Undo() || d.Newline() != "\r\n" {
				t.Fatalf("a retained UTF-8 conversion was permanently refused: changed=%v err=%v", changed, err)
			}
			assertDiskBytes(t, path, raw)
		})
	}
}

func TestRecoverySeparatesCurrentAndSavedLineEndingChoices(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		raw := []byte("a\r\nb\n")
		if legacy {
			raw = []byte{0x80, '\r', '\n', 0xa2, 0xe3, '\n'}
		}
		s, d, path := legacyDocument(t, raw)
		convertLineEndingsForMetadataTest(t, d, "\r\n", "\n")
		store := RecoveryStore{Path: filepath.Join(t.TempDir(), "private", "recovery.json")}
		snapshot := s.RecoverySnapshot()
		if snapshot.Drafts[0].Newline != "\n" || snapshot.Drafts[0].SavedNewline != "\r\n" {
			t.Fatal("current and saved choices were conflated")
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
			t.Fatal(err)
		}
		d = restored.Current()
		if d.Newline() != "\n" || d.savedNewline() != "\r\n" {
			t.Fatal("recovery lost insertion choice or baseline")
		}
		if err := d.EditRange(len(d.Text()), len(d.Text()), "\nnext"); err != nil {
			t.Fatal(err)
		}
		if err := restored.Save(restored.Active, ""); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil || len(got) == 0 || got[len(got)-5] != '\n' {
			t.Fatalf("restored insertion bytes=%x err=%v", got, err)
		}
	}
}

func TestRecoveryV1NewlineChoiceStillChecksSavedBaseline(t *testing.T) {
	s, d, _ := legacyDocument(t, []byte("a\r\nb"))
	d.Replace("draft")
	snapshot := s.RecoverySnapshot()
	snapshot.Version = 1
	snapshot.Drafts[0].SavedNewline = ""
	snapshot.Drafts[0].Newline = "\n"
	if err := New().RestoreRecovery(snapshot); !errors.Is(err, ErrCorruptRecovery) {
		t.Fatalf("v1 baseline check=%v", err)
	}
}

func TestExplicitLineEndingConversionKeepsRawSpansAndOneUndo(t *testing.T) {
	for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE, workspace.EncodingUTF16BE, workspace.EncodingGBK, workspace.EncodingGB18030} {
		for _, newline := range []string{"\n", "\r\n"} {
			t.Run(kind.String()+strings.ReplaceAll(newline, "\n", "LF"), func(t *testing.T) {
				value := "中\r\n文\n尾\r"
				raw, err := workspace.EncodeText(value, kind, kind == workspace.EncodingUTF8 || kind == workspace.EncodingUTF16LE || kind == workspace.EncodingUTF16BE)
				if err != nil {
					t.Fatal(err)
				}
				if kind == workspace.EncodingGBK || kind == workspace.EncodingGB18030 {
					raw = []byte{0x80, '\r', '\n', 0xa2, 0xe3, '\n', 't', '\r'}
				}
				s, d, path := legacyDocument(t, raw)
				if kind == workspace.EncodingGBK {
					if err := s.ReopenEncoding(s.Active, kind); err != nil {
						t.Fatal(err)
					}
				}
				if changed, err := d.ConvertLineEndings(newline); err != nil || !changed {
					t.Fatalf("convert=%v %v", changed, err)
				}
				if d.Newline() != newline {
					t.Fatal("insertion choice did not follow conversion")
				}
				mismatch := "\r\n"
				if newline == "\r\n" {
					mismatch = "\n"
				}
				if err := d.ApplyPatches([]Patch{{Text: mismatch}}, text.Range{}, text.Range{}); !errors.Is(err, ErrNewlineMismatch) {
					t.Fatalf("ordinary patch validation was weakened: %v", err)
				}
				if err := s.Save(s.Active, ""); err != nil {
					t.Fatal(err)
				}
				if !d.Editor.Undo() || d.Newline() != "\r\n" || d.Editor.CanUndo() {
					t.Fatal("one native Undo did not restore original content and insertion choice")
				}
				if err := s.Save(s.Active, ""); err != nil {
					t.Fatal(err)
				}
				assertDiskBytes(t, path, raw)
				if !d.Editor.Redo() || d.Newline() != newline {
					t.Fatal("native Redo did not restore conversion choice")
				}
				if err := s.Save(s.Active, ""); err != nil {
					t.Fatal(err)
				}
				if kind == workspace.EncodingGBK || kind == workspace.EncodingGB18030 {
					want := append([]byte{0x80}, []byte(newline)...)
					want = append(want, 0xa2, 0xe3)
					want = append(want, []byte(newline)...)
					want = append(want, 't')
					want = append(want, []byte(newline)...)
					assertDiskBytes(t, path, want)
				} else {
					want, err := workspace.EncodeText("中"+newline+"文"+newline+"尾"+newline, kind, true)
					if err != nil {
						t.Fatal(err)
					}
					assertDiskBytes(t, path, want)
				}
			})
		}
	}
}

func TestExplicitLineEndingConversionNoopAndIMEKeepHistory(t *testing.T) {
	for _, scenario := range []struct{ source, target string }{{"", "\r\n"}, {"plain", "\r\n"}, {"a\nb\n", "\n"}, {"a\r\nb\r\n", "\r\n"}} {
		s, d, _ := legacyDocument(t, []byte(scenario.source))
		_ = s
		choice := d.Newline()
		if changed, err := d.ConvertLineEndings(scenario.target); err != nil || changed || d.Newline() != choice || d.Editor.CanUndo() || d.Dirty() {
			t.Fatalf("no-op changed source/history: changed=%v err=%v", changed, err)
		}
	}
	_, d, _ := legacyDocument(t, []byte("a\r\nb"))
	d.Replace("line-free")
	if changed, err := d.ConvertLineEndings("\n"); err != nil || changed || d.Newline() != "\r\n" {
		t.Fatal("line-free conversion changed the remembered choice")
	}
	if !d.Editor.Undo() || d.Text() != "a\r\nb" {
		t.Fatal("line-free no-op added another Undo")
	}
	d.Editor.SetMarkedText("preedit", text.Range{})
	visible, committed := d.Text(), d.Editor.CommittedString()
	if changed, err := d.ConvertLineEndings("\n"); changed || !errors.Is(err, ErrCompositionPending) || !d.Composing() || d.Text() != visible || d.Editor.CommittedString() != committed {
		t.Fatal("conversion mutated or committed IME")
	}
}

func TestExplicitLineEndingConversionMapsDirectedSelection(t *testing.T) {
	_, d, _ := legacyDocument(t, []byte("a\r\nb\nc"))
	d.Editor.SetSelection(text.Range{Start: 6, End: 3})
	if changed, err := d.ConvertLineEndings("\n"); err != nil || !changed {
		t.Fatal(err)
	}
	if d.Editor.Selection() != (text.Range{Start: 2, End: 5}) || d.Editor.Caret() != 2 {
		t.Fatal("conversion lost directed logical selection")
	}
	d.Editor.Undo()
	if d.Editor.Selection() != (text.Range{Start: 3, End: 6}) || d.Editor.Caret() != 3 {
		t.Fatal("Undo lost the original directed selection")
	}
}

func TestExplicitLineEndingConversionRefusesUnretainedUndo(t *testing.T) {
	for _, scenario := range []struct {
		size  int
		prior bool
	}{{3 << 20, false}} {
		_, d, path := legacyDocument(t, []byte("a\n"+strings.Repeat("x", scenario.size)+"\n"))
		if scenario.prior {
			d.Editor.MoveTo(0, false)
			d.Editor.Insert("b")
			d.Editor.BreakUndoGroup()
		}
		before, choice, selection := d.Text(), d.Newline(), d.Editor.Selection()
		undo, redo := d.Editor.CanUndo(), d.Editor.CanRedo()
		if changed, err := d.ConvertLineEndings("\r\n"); changed || !errors.Is(err, text.ErrUndoBudget) || d.Text() != before || d.Newline() != choice || d.Editor.Selection() != selection || d.Editor.CanUndo() != undo || d.Editor.CanRedo() != redo {
			t.Fatalf("budget refusal mutated draft: changed=%v err=%v", changed, err)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != "a\n"+strings.Repeat("x", scenario.size)+"\n" {
			t.Fatal("refused conversion wrote the file")
		}
	}
}

func TestExplicitLineEndingConversionRetiresPriorUndoWithoutLosingDelivery(t *testing.T) {
	_, d, _ := legacyDocument(t, []byte("a\n"+strings.Repeat("x", 1<<20)+"\n"))
	d.Editor.MoveTo(0, false)
	d.Editor.Insert("b")
	d.Editor.BreakUndoGroup()
	before := d.Text()
	if changed, err := d.ConvertLineEndings("\r\n"); err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if !d.Editor.Undo() || d.Text() != before || d.Editor.CanUndo() || d.Newline() != "\n" {
		t.Fatal("conversion failed to retain its Undo or retire the older native unit")
	}
}

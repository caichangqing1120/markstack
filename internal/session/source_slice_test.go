package session

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"markstack/internal/editing"
	"markstack/internal/workspace"
)

func TestSourceSliceMovePreservesMixedNewlinesBOMAndOneUndo(t *testing.T) {
	source := "甲\r\n乙\n<unknown x='  keep '>原样</unknown>\r\n尾"
	want := "乙\n甲\r\n<unknown x='  keep '>原样</unknown>\r\n尾"
	file := filepath.Join(t.TempDir(), "mixed.md")
	if err := os.WriteFile(file, append([]byte{0xef, 0xbb, 0xbf}, []byte(source)...), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New()
	d, err := s.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	first, second := len("甲\r\n"), len("甲\r\n乙\n")
	edits := []editing.SourceSliceEdit{{Start: 0, End: second, Fragments: []editing.SourceFragment{{Start: first, End: second}, {Start: 0, End: first}}}}
	before, after := text.Range{Start: 1, End: 0}, text.Range{Start: 3, End: 2}
	if err := d.ApplySourceSliceEdits(source, edits, before, after); err != nil || d.Text() != want {
		t.Fatalf("move=%q error=%v", d.Text(), err)
	}
	d.Editor.Undo()
	if d.Text() != source || d.Editor.CanUndo() || d.Editor.Caret() != 0 {
		t.Fatalf("one Undo failed: %q", d.Text())
	}
	d.Editor.Redo()
	if d.Text() != want || d.Editor.Caret() != 2 {
		t.Fatalf("Redo bytes/caret=%q/%d", d.Text(), d.Editor.Caret())
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(data, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...)) {
		t.Fatalf("mixed EOL/BOM save=%q error=%v", data, err)
	}
	if err := d.ApplyPatches([]Patch{{Start: 0, End: len(want), Text: source}}, text.Range{}, text.Range{}); !errors.Is(err, ErrNewlineMismatch) {
		t.Fatalf("ordinary patches lost strict EOL validation: %v", err)
	}
}

func TestSourceSliceRejectsStaleAndMalformedBeforeChangingHistory(t *testing.T) {
	source := "中\r\nx\n"
	valid := editing.SourceSliceEdit{Start: 0, End: len(source), Fragments: []editing.SourceFragment{{Start: 5, End: len(source)}, {Start: 0, End: 5}}}
	for _, tc := range []struct {
		name     string
		expected string
		edits    []editing.SourceSliceEdit
		before   text.Range
		after    text.Range
	}{
		{name: "stale", expected: "old", edits: []editing.SourceSliceEdit{valid}},
		{name: "target UTF8", edits: []editing.SourceSliceEdit{{Start: 1, End: 3}}},
		{name: "source UTF8", edits: []editing.SourceSliceEdit{{Fragments: []editing.SourceFragment{{Start: 1, End: 3}}}}},
		{name: "target CRLF", edits: []editing.SourceSliceEdit{{Start: 4, End: 4}}},
		{name: "source CRLF", edits: []editing.SourceSliceEdit{{Fragments: []editing.SourceFragment{{Start: 0, End: 4}}}}},
		{name: "source bounds", edits: []editing.SourceSliceEdit{{Fragments: []editing.SourceFragment{{Start: 0, End: 99}}}}},
		{name: "overlap", edits: []editing.SourceSliceEdit{{Start: 0, End: 5}, {Start: 3, End: 5}}},
		{name: "same start", edits: []editing.SourceSliceEdit{{Start: 0, End: 0}, {Start: 0, End: 0}}},
		{name: "new LF on CRLF", edits: []editing.SourceSliceEdit{{Fragments: []editing.SourceFragment{{Suffix: "\n"}}}}},
		{name: "new NUL", edits: []editing.SourceSliceEdit{{Fragments: []editing.SourceFragment{{Suffix: "\x00"}}}}},
		{name: "new invalid UTF8", edits: []editing.SourceSliceEdit{{Fragments: []editing.SourceFragment{{Suffix: string([]byte{0xff})}}}}},
		{name: "before", edits: []editing.SourceSliceEdit{valid}, before: text.Range{Start: -1}},
		{name: "after", edits: []editing.SourceSliceEdit{valid}, after: text.Range{Start: 99}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := New().Current()
			d.ResetCleanContent("test.md", source)
			d.snapshot.Newline = "\r\n"
			d.Editor.Insert("temporary")
			d.Editor.Undo()
			selection := d.Editor.Selection()
			expected := source
			if tc.expected != "" {
				expected = tc.expected
			}
			if err := d.ApplySourceSliceEdits(expected, tc.edits, tc.before, tc.after); err == nil {
				t.Fatal("invalid source transaction accepted")
			}
			if d.Text() != source || d.Dirty() || d.Editor.Selection() != selection || d.Editor.CanUndo() || !d.Editor.CanRedo() {
				t.Fatal("failed transaction changed text/selection/history")
			}
		})
	}
}

func TestSourceSliceNoopAndOfflineDirtyDraftRemainEditable(t *testing.T) {
	d := New().Current()
	d.ResetCleanContent("test.md", "abc")
	d.Editor.Insert("x")
	d.Editor.Undo()
	selection := d.Editor.Selection()
	if err := d.ApplySourceSliceEdits("abc", []editing.SourceSliceEdit{{Start: 0, End: 3, Fragments: []editing.SourceFragment{{Start: 0, End: 3}}}}, text.Range{}, text.Range{}); err != nil || d.Dirty() || d.Editor.Selection() != selection || !d.Editor.CanRedo() {
		t.Fatalf("noop changed state: %v", err)
	}
	file := filepath.Join(t.TempDir(), "draft.md")
	if err := os.WriteFile(file, []byte("a\nb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New()
	d, err := s.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	d.Editor.MoveTo(d.Editor.RuneCount(), false)
	d.Editor.Insert("draft")
	source := d.Text()
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	edits := []editing.SourceSliceEdit{{Start: 0, End: 4, Fragments: []editing.SourceFragment{{Start: 2, End: 4}, {Start: 0, End: 2}}}}
	if err := d.ApplySourceSliceEdits(source, edits, text.Range{}, text.Range{}); err != nil || d.Text() != "b\na\ndraft" {
		t.Fatalf("offline dirty editing unexpectedly reads disk: %v", err)
	}
	if err := s.Save(s.Active, ""); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("Save lost existing disk conflict gate: %v", err)
	}
}

func TestSourceSliceRejectsNonMarkdownIMEPreviewAndOversize(t *testing.T) {
	for _, kind := range []workspace.DocumentKind{workspace.RichHTMLKind, workspace.PlainKind, workspace.CodeKind} {
		d := New().Current()
		d.Kind = kind
		if err := d.ApplySourceSliceEdits("", nil, text.Range{}, text.Range{}); err == nil {
			t.Fatalf("non-Markdown %d accepted", kind)
		}
	}
	d := New().Current()
	d.snapshot.Preview = true
	if err := d.ApplySourceSliceEdits("", nil, text.Range{}, text.Range{}); !errors.Is(err, workspace.ErrReadOnlyPreview) {
		t.Fatal(err)
	}
	d.snapshot.Preview = false
	d.Editor.SetMarkedText("pinyin", text.Range{})
	if err := d.ApplySourceSliceEdits(d.Text(), nil, text.Range{}, text.Range{}); !errors.Is(err, ErrCompositionPending) || !d.Composing() || d.Editor.CommittedString() != "" {
		t.Fatalf("IME composition changed: %v", err)
	}
	d = New().Current()
	d.snapshot.BOM = true
	large := strings.Repeat("a", workspace.MaxDocumentSize-2)
	err := d.ApplySourceSliceEdits("", []editing.SourceSliceEdit{{Fragments: []editing.SourceFragment{{Suffix: large}}}}, text.Range{}, text.Range{Start: utf8.RuneCountInString(large)})
	if !errors.Is(err, workspace.ErrDocumentTooLarge) || d.Text() != "" || d.Editor.CanUndo() {
		t.Fatalf("saved-size/BOM limit ignored: %v", err)
	}
}

package session

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
)

func TestExactEditRejectsWrongNewlineWithoutChangingHistory(t *testing.T) {
	d := &Document{Editor: newEditor("a\r\nb")}
	d.snapshot.Newline = "\r\n"
	d.Editor.MoveTo(1, false)
	before := d.Editor.Selection()
	err := d.EditRange(1, 1, "\n中", RangeEditSelection{Before: before, After: text.Range{Start: 3, End: 3}})
	if !errors.Is(err, ErrNewlineMismatch) || d.Text() != "a\r\nb" || d.Editor.Selection() != before || d.Editor.CanUndo() {
		t.Fatalf("wrong newline accepted: %q, %v", d.Text(), err)
	}
}

func TestApplyPatchesRandomHistoryRoundTrip(t *testing.T) {
	random := rand.New(rand.NewSource(452555))
	for trial := range 20 {
		nl := "\n"
		if trial%2 == 0 {
			nl = "\r\n"
		}
		initial := "甲" + nl + "<unknown class=' keep '><!-- 未触及 -->&amp;</unknown>" + nl + "尾"
		d := New().Current()
		d.Replace(initial)
		d.snapshot.Newline = nl
		d.Editor.ClearHistory()
		states := []string{initial}
		for step := range 12 {
			source := d.Text()
			_, first := utf8.DecodeRuneInString(source)
			_, last := utf8.DecodeLastRuneInString(source)
			insert := fmt.Sprintf("改%d", random.Intn(1000))
			if random.Intn(2) == 0 {
				insert += nl + "中"
			}
			patches := []Patch{{Start: 0, End: first, Text: insert}, {Start: len(source) - last, End: len(source), Text: "終"}}
			want := insert + source[first:len(source)-last] + "終"
			after := text.Range{Start: utf8.RuneCountInString(want), End: 0}
			if err := d.ApplyPatches(patches, text.Range{}, after); err != nil || d.Text() != want {
				t.Fatalf("trial=%d step=%d: bytes=%q error=%v", trial, step, d.Text(), err)
			}
			states = append(states, want)
		}
		for i := len(states) - 2; i >= 0; i-- {
			d.Editor.Undo()
			if d.Text() != states[i] {
				t.Fatalf("Undo changed untouched bytes at trial=%d step=%d", trial, i)
			}
		}
		if d.Editor.CanUndo() {
			t.Fatal("one batch created multiple Undo units")
		}
		for i := 1; i < len(states); i++ {
			d.Editor.Redo()
			if d.Text() != states[i] {
				t.Fatalf("Redo changed bytes at trial=%d step=%d", trial, i)
			}
		}
	}
}

func TestApplyPatchesAtomicUnicodeAndEncoding(t *testing.T) {
	for _, ext := range []string{".md", ".mh"} {
		for _, nl := range []string{"\n", "\r\n"} {
			t.Run(ext+nl, func(t *testing.T) {
				original := "甲" + nl + "<custom data-x='  keep  '>乙</custom>" + nl + "尾"
				path := filepath.Join(t.TempDir(), "source"+ext)
				raw := append([]byte{0xef, 0xbb, 0xbf}, []byte(original)...)
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
				s := New()
				d, err := s.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				before := text.Range{Start: d.Editor.RuneCount(), End: 0}
				after := text.Range{Start: 1, End: 0}
				patches := []Patch{{Start: 0, End: len("甲"), Text: "新" + nl + "文"}, {Start: len(original) - len("尾"), End: len(original), Text: "末"}}
				if err := d.ApplyPatches(patches, before, after); err != nil {
					t.Fatal(err)
				}
				want := "新" + nl + "文" + original[len("甲"):len(original)-len("尾")] + "末"
				if d.Text() != want || d.Editor.Caret() != 0 || d.Editor.Selection() != (text.Range{Start: 0, End: 1}) {
					t.Fatalf("patch result=%q sel=%v", d.Text(), d.Editor.Selection())
				}
				d.Editor.Undo()
				if d.Text() != original || d.Editor.Caret() != 0 || d.Editor.CanUndo() {
					t.Fatalf("atomic undo=%q", d.Text())
				}
				d.Editor.Redo()
				if d.Text() != want {
					t.Fatal("redo lost exact bytes")
				}
				if err := s.Save(s.Active, ""); err != nil {
					t.Fatal(err)
				}
				saved, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(saved, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...)) {
					t.Fatalf("save=%q err=%v", saved, err)
				}
			})
		}
	}
}

func TestApplyPatchesNoopPreservesRedoAndIsolatesTyping(t *testing.T) {
	d := New().Current()
	d.Editor.Insert("abc")
	d.Editor.BreakUndoGroup()
	d.Editor.Insert("x")
	d.Editor.Undo()
	before := d.Editor.Selection()
	for _, patches := range [][]Patch{nil, {{Start: 0, End: 1, Text: "a"}}} {
		if err := d.ApplyPatches(patches, text.Range{}, text.Range{}); err != nil || d.Editor.Selection() != before || !d.Editor.CanRedo() {
			t.Fatalf("no-op changed selection/Redo: %v", err)
		}
	}
	d.Editor.Redo()
	if d.Text() != "abcx" {
		t.Fatal("no-op discarded Redo")
	}

	d = New().Current()
	d.Editor.Insert("A")
	if err := d.ApplyPatches([]Patch{{Start: 1, End: 1, Text: "B"}}, text.Range{Start: 1, End: 1}, text.Range{Start: 2, End: 2}); err != nil {
		t.Fatal(err)
	}
	d.Editor.Insert("C")
	for _, want := range []string{"AB", "A", ""} {
		d.Editor.Undo()
		if d.Text() != want {
			t.Fatalf("batch merged with adjacent typing: got=%q want=%q", d.Text(), want)
		}
	}
}

func TestApplyPatchesRejectsAtomically(t *testing.T) {
	for _, tc := range []struct {
		name          string
		patches       []Patch
		before, after text.Range
	}{
		{name: "overlap", patches: []Patch{{Start: 0, End: 3, Text: "x"}, {Start: 2, End: 4, Text: "y"}}},
		{name: "same-start", patches: []Patch{{Start: 0, End: 0, Text: "x"}, {Start: 0, End: 0, Text: "y"}}},
		{name: "unsorted", patches: []Patch{{Start: 4, End: 4, Text: "x"}, {Start: 0, End: 0, Text: "y"}}},
		{name: "utf8-boundary", patches: []Patch{{Start: 1, End: 2, Text: "x"}}},
		{name: "invalid-text", patches: []Patch{{Start: 0, End: 0, Text: string([]byte{0xff})}}},
		{name: "negative", patches: []Patch{{Start: -1, End: 0, Text: "x"}}},
		{name: "past-end", patches: []Patch{{Start: 99, End: 99, Text: "x"}}},
		{name: "reversed", patches: []Patch{{Start: 4, End: 3, Text: "x"}}},
		{name: "newline", patches: []Patch{{Start: 0, End: 0, Text: "\n"}}},
		{name: "split-crlf", patches: []Patch{{Start: 4, End: 4, Text: "x"}}},
		{name: "before", patches: []Patch{{Start: 0, End: 0, Text: "x"}}, before: text.Range{Start: -1}},
		{name: "after", patches: []Patch{{Start: 0, End: 0, Text: "x"}}, after: text.Range{End: 100}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &Document{Editor: newEditor("中\r\nx")}
			d.snapshot.Newline = "\r\n"
			d.Editor.Insert("z")
			d.Editor.Undo() // retain a redo branch
			selection := d.Editor.Selection()
			if err := d.ApplyPatches(tc.patches, tc.before, tc.after); err == nil {
				t.Fatal("invalid batch accepted")
			}
			if d.Text() != "中\r\nx" || d.Editor.Selection() != selection || d.Editor.CanUndo() || !d.Editor.CanRedo() {
				t.Fatal("rejected batch mutated state")
			}
		})
	}
	d := &Document{Editor: newEditor("text")}
	d.snapshot.Preview = true
	if err := d.ApplyPatches([]Patch{{Start: 0, End: 0, Text: "x"}}, text.Range{}, text.Range{}); err == nil {
		t.Fatal("read-only accepted")
	}
	d.snapshot.Preview = false
	d.Editor.SetMarkedText("pin", text.Range{})
	original := d.Text()
	if err := d.ApplyPatches([]Patch{{Start: 0, End: 0, Text: "x"}}, text.Range{}, text.Range{}); !errors.Is(err, ErrCompositionPending) || d.Text() != original || !d.Composing() {
		t.Fatal("composition modified")
	}
}

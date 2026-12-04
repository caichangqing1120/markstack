package command_test

import (
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownsyntax"
	"strings"
	"testing"
)

func TestSlotCommandsKeepExactSuffixAndHistoryIntent(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		src := []byte("First" + nl + nl + nl + "Tail" + nl)
		at := len("First" + nl + nl)
		slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at + len(nl), Suffix: nl, Insert: nl + nl}
		r := command.SplitSlot(src, caret(at), slot, nl)
		if r.Err != nil || r.Slot == nil || r.Slot.Depth != 1 || r.Slot.Suffix != nl || r.Sel.Head != at+len(nl) {
			t.Fatalf("slot split %+v", r)
		}
		next := command.Apply(src, r.Patches)
		if string(next) != "First"+strings.Repeat(nl, 4)+"Tail"+nl {
			t.Fatalf("source %q", next)
		}
		back := command.MergeBackwardSlot(next, r.Sel, *r.Slot, nl)
		if back.Err != nil || !back.UndoSlot || len(back.Patches) != 0 {
			t.Fatal("empty Backspace must consume creation history")
		}
		stale := *r.Slot
		stale.End++
		bad := command.SplitSlot(next, r.Sel, stale, nl)
		if bad.Err == nil || len(bad.Patches) != 0 {
			t.Fatal("stale slot accepted")
		}
	}
}

func TestComplexListWithCodeStaysProtected(t *testing.T) {
	src := []byte("- A\n- B\n  - child\n\n    ```go\n    code\n    ```\n- D\n")
	r := command.Indent(src, caret(strings.Index(string(src), "B")), 1, "\n")
	if r.Err == nil || len(r.Patches) != 0 {
		t.Fatalf("unproven code subtree moved: %+v", r)
	}
}

func TestCollapseEmptySlot(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		t.Run("trailing-paragraph", func(t *testing.T) {
			src := []byte("First" + nl + nl)
			at := len(src)
			slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at}
			r := command.CollapseEmptySlot(src, caret(at), slot, nl)
			if r.Err != nil || r.Slot != nil {
				t.Fatalf("unexpected err/slot: %+v", r)
			}
			got := string(command.Apply(src, r.Patches))
			if got != "First" || r.Sel != caret(len("First")) {
				t.Fatalf("got=%q sel=%+v", got, r.Sel)
			}
		})

		t.Run("trailing-paragraph-with-newline", func(t *testing.T) {
			src := []byte("First" + nl + nl + nl)
			at := len("First" + nl + nl)
			slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: len(src), Suffix: nl}
			r := command.CollapseEmptySlot(src, caret(at), slot, nl)
			if r.Err != nil || r.Slot != nil {
				t.Fatalf("unexpected err/slot: %+v", r)
			}
			got := string(command.Apply(src, r.Patches))
			if got != "First"+nl || r.Sel != caret(len("First")) {
				t.Fatalf("got=%q sel=%+v", got, r.Sel)
			}
		})

		t.Run("middle-paragraph", func(t *testing.T) {
			src := []byte("First" + nl + nl + nl + nl + "Last" + nl)
			at := len("First" + nl + nl)
			slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at + len(nl), Suffix: nl}
			r := command.CollapseEmptySlot(src, caret(at), slot, nl)
			if r.Err != nil || r.Slot != nil {
				t.Fatalf("unexpected err/slot: %+v", r)
			}
			got := string(command.Apply(src, r.Patches))
			if got != "First"+nl+nl+"Last"+nl || r.Sel != caret(len("First")) {
				t.Fatalf("got=%q sel=%+v", got, r.Sel)
			}
		})

		t.Run("extra-blank-lines-and-depth", func(t *testing.T) {
			src := []byte("First" + nl + nl + nl + nl + nl + "Last" + nl)
			at := len("First" + nl + nl + nl)
			slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at + len(nl), Suffix: nl, Depth: 1}
			r := command.CollapseEmptySlot(src, caret(at), slot, nl)
			if r.Err != nil || r.Slot == nil || r.Slot.Depth != 0 {
				t.Fatalf("depth step failed: %+v", r)
			}
			got := string(command.Apply(src, r.Patches))
			if got != "First"+nl+nl+nl+nl+"Last"+nl || r.Sel != caret(len("First"+nl+nl)) {
				t.Fatalf("got=%q sel=%+v", got, r.Sel)
			}

			r2 := command.CollapseEmptySlot([]byte(got), r.Sel, *r.Slot, nl)
			if r2.Err != nil || r2.Slot != nil {
				t.Fatalf("collapse after depth step failed: %+v", r2)
			}
			got2 := string(command.Apply([]byte(got), r2.Patches))
			if got2 != "First"+nl+nl+"Last"+nl || r2.Sel != caret(len("First")) {
				t.Fatalf("got2=%q sel=%+v", got2, r2.Sel)
			}

			// Depth==0 with newlines > 2 steps down by one newline first.
			slotNoDepth := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at + len(nl), Suffix: nl}
			r3 := command.CollapseEmptySlot(src, caret(at), slotNoDepth, nl)
			if r3.Err != nil || r3.Slot == nil || string(command.Apply(src, r3.Patches)) != "First"+nl+nl+nl+nl+"Last"+nl {
				t.Fatalf("newlines>2 step failed: %+v", r3)
			}
		})

		t.Run("centered-heading", func(t *testing.T) {
			head := "# Title " + markdownsyntax.CenterHeadingMarker
			src := []byte(head + nl + nl + nl)
			at := len(head + nl + nl)
			slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: len(src), Suffix: nl}
			r := command.CollapseEmptySlot(src, caret(at), slot, nl)
			if r.Err != nil {
				t.Fatal(r.Err)
			}
			got := string(command.Apply(src, r.Patches))
			if got != head+nl || r.Sel != caret(len("# Title")) {
				t.Fatalf("got=%q sel=%+v", got, r.Sel)
			}
		})

		t.Run("styled-list-quote", func(t *testing.T) {
			for _, prefix := range []string{"**bold**", "- item", "> quote"} {
				src := []byte(prefix + nl + nl)
				at := len(src)
				slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at}
				r := command.CollapseEmptySlot(src, caret(at), slot, nl)
				if r.Err != nil {
					t.Fatalf("%q: %v", prefix, r.Err)
				}
				got := string(command.Apply(src, r.Patches))
				if got != prefix || r.Sel != caret(len(prefix)) {
					t.Fatalf("%q: got=%q sel=%+v", prefix, got, r.Sel)
				}
			}
		})

		t.Run("non-editable-and-first-noop", func(t *testing.T) {
			for _, body := range []string{
				"```mermaid" + nl + "A-->B" + nl + "```" + nl + nl,
				"<div>opaque</div>" + nl + nl,
			} {
				src := []byte(body)
				at := len(src)
				slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at}
				r := command.CollapseEmptySlot(src, caret(at), slot, nl)
				if r.Err != nil || len(r.Patches) != 0 {
					t.Fatalf("%q changed non-editable block: %+v", body, r)
				}
			}
			firstSrc := []byte(nl)
			firstSlot := command.Slot{Kind: markdownedit.Paragraph, Start: 0, End: len(firstSrc), Suffix: nl}
			firstRes := command.CollapseEmptySlot(firstSrc, caret(0), firstSlot, nl)
			if firstRes.Err != nil || len(firstRes.Patches) != 0 {
				t.Fatalf("first empty slot changed source: %+v", firstRes)
			}
		})
	}
}

func TestCollapseEmptySlotForward(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		t.Run("leading-paragraph", func(t *testing.T) {
			src := []byte(nl + nl + "Last" + nl)
			slot := command.Slot{Kind: markdownedit.Paragraph, Start: 0, End: len(nl + nl), Suffix: nl + nl}
			r := command.CollapseEmptySlotForward(src, caret(0), slot, nl)
			if r.Err != nil || r.Slot != nil {
				t.Fatalf("unexpected err/slot: %+v", r)
			}
			got := string(command.Apply(src, r.Patches))
			if got != "Last"+nl || r.Sel != caret(0) {
				t.Fatalf("got=%q sel=%+v", got, r.Sel)
			}
		})

		t.Run("middle-paragraph", func(t *testing.T) {
			src := []byte("First" + nl + nl + nl + nl + "Last" + nl)
			at := len("First" + nl + nl)
			slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at + len(nl), Suffix: nl}
			r := command.CollapseEmptySlotForward(src, caret(at), slot, nl)
			if r.Err != nil || r.Slot != nil {
				t.Fatalf("unexpected err/slot: %+v", r)
			}
			got := string(command.Apply(src, r.Patches))
			want := "First" + nl + nl + "Last" + nl
			if got != want || r.Sel != caret(len("First"+nl+nl)) {
				t.Fatalf("got=%q sel=%+v want=%q", got, r.Sel, want)
			}
		})

		t.Run("middle-heading-next", func(t *testing.T) {
			src := []byte("First" + nl + nl + nl + nl + "## Title" + nl)
			at := len("First" + nl + nl)
			slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at + len(nl), Suffix: nl}
			r := command.CollapseEmptySlotForward(src, caret(at), slot, nl)
			if r.Err != nil || r.Slot != nil {
				t.Fatalf("unexpected err/slot: %+v", r)
			}
			got := string(command.Apply(src, r.Patches))
			want := "First" + nl + nl + "## Title" + nl
			if got != want || r.Sel != caret(len("First"+nl+nl+"## ")) {
				t.Fatalf("got=%q sel=%+v want=%q", got, r.Sel, want)
			}
		})

		t.Run("depth-step", func(t *testing.T) {
			src := []byte("First" + nl + nl + nl + nl + nl + "Last" + nl)
			at := len("First" + nl + nl)
			slot := command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at + len(nl), Suffix: nl, Depth: 1}
			r := command.CollapseEmptySlotForward(src, caret(at), slot, nl)
			if r.Err != nil || r.Slot == nil || r.Slot.Depth != 0 {
				t.Fatalf("depth step failed: %+v", r)
			}
			got := string(command.Apply(src, r.Patches))
			if got != "First"+nl+nl+nl+nl+"Last"+nl || r.Sel != caret(at) {
				t.Fatalf("got=%q sel=%+v", got, r.Sel)
			}
		})

		t.Run("card-and-eof-noop", func(t *testing.T) {
			for _, body := range []string{
				nl + nl + "```mermaid" + nl + "A-->B" + nl + "```" + nl,
				"First" + nl + nl + nl + "<div>opaque</div>" + nl,
				"First" + nl + nl,
			} {
				src := []byte(body)
				slot := command.Slot{Kind: markdownedit.Paragraph, Start: 0, End: len(src), Suffix: body}
				if strings.HasPrefix(body, "First") {
					at := len("First" + nl + nl)
					slot = command.Slot{Kind: markdownedit.Paragraph, Start: at, End: len(src), Suffix: body[at:]}
				}
				r := command.CollapseEmptySlotForward(src, caret(slot.Start), slot, nl)
				if r.Err != nil || len(r.Patches) != 0 {
					t.Fatalf("%q changed non-editable/eof block: %+v", body, r)
				}
			}
		})
	}
}

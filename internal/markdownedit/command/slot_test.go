package command_test

import (
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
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

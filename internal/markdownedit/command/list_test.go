package command

import (
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"strings"
	"testing"
)

func TestListWriterKeyboard(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		action              func([]byte, Selection, string) Result
	}{
		{"empty child", "1. A\n   1. child\n   2. |", "1. A\n   1. child\n2. |", Split},
		{"parent with subtree", "1. A|\n   1. child\n      1. grand\n\nTail", "1. A\n   1. child\n      1. grand\n2. |\n\nTail", Split},
		{"repeated prefixes", "3. A\n1. B|", "3. A\n1. B\n5. |", Split},
		{"nested peer", "1. A\n   1. x\n2. B|", "1. A\n   1. x\n   2. B|", func(b []byte, s Selection, n string) Result { return Indent(b, s, 1, n) }},
		{"backspace child", "1. A\n   1. |B", "1. A\n2. |B", MergeBackward},
		{"backspace top", "1. A\n2. |B", "1. A\n\n|B", MergeBackward},
		{"shift tab top", "- A\n- |B", "- A\n\n|B", func(b []byte, s Selection, n string) Result { return Indent(b, s, -1, n) }},
		{"continue after CRLF", "1) 甲|\r\n   1. 乙\r\n", "1) 甲\r\n   1. 乙\r\n2) |\r\n", Split},
		{"split middle", "1. 甲|乙", "1. 甲\n2. |乙", Split},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caret := strings.Index(tc.before, "|")
			src := []byte(strings.Replace(tc.before, "|", "", 1))
			nl := "\n"
			if strings.Contains(tc.before, "\r\n") {
				nl = "\r\n"
			}
			r := tc.action(src, editing.TextSelection(caret, caret), nl)
			if r.Err != nil {
				t.Fatal(r.Err)
			}
			after := Apply(src, r.Patches)
			got := string(after[:r.Sel.Head]) + "|" + string(after[r.Sel.Head:])
			if got != tc.after {
				t.Errorf("got %q want %q", got, tc.after)
			}
		})
	}
}
func TestListWriterSoftBreak(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		src := []byte("1. 甲乙")
		at := len("1. 甲")
		r := ListBreak(src, editing.TextSelection(at, at), nl)
		if r.Err != nil {
			t.Fatal(r.Err)
		}
		got := Apply(src, r.Patches)
		if string(got) != "1. 甲  "+nl+"   乙" || r.Sel.Head != len(got)-len("乙") {
			t.Fatalf("bad break %q, %+v", got, r)
		}
		if b := markdownedit.Parse(got); len(b) != 1 || b[0].List == nil {
			t.Fatalf("split into %d blocks", len(b))
		}
	}
}

func TestListWriterExitParentKeepsChildren(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		at       int
	}{
		{"1. A\n   1. nested\n      1. second\n2. B", "A\n\n1. nested\n   1. second\n2. B", 3},
		{"1. A\n2. B\n3. C", "1. A\n\nB\n\n3. C", 8},
	} {
		r := Indent([]byte(tc.from), editing.TextSelection(tc.at, tc.at), -1, "\n")
		if r.Err != nil || string(Apply([]byte(tc.from), r.Patches)) != tc.to {
			t.Fatalf("exit %q produced %q, %v", tc.from, Apply([]byte(tc.from), r.Patches), r.Err)
		}
	}
}

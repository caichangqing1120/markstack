package command

import (
	"strings"
	"testing"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

func TestListDeleteEmptyLeafKeepsNeighbor(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, m := range []string{"- ", "1. ", "1) "} {
			for _, gap := range []string{nl, nl + nl} {
				parent := "前文" + nl + nl + m + "甲" + nl + strings.Repeat(" ", len(m)) + m + "乙"
				child := gap + strings.Repeat(" ", 2*len(m)) + m
				tail := nl + m + "末" + nl + nl + "## 代码" + nl + nl + "~~~go" + nl + "x" + nl + "~~~"
				src := []byte(parent + child + tail)
				at := len(parent + child)
				for _, fn := range []func([]byte, Selection, string) Result{MergeBackward, MergeForward} {
					r := fn(src, editing.TextSelection(at, at), nl)
					if r.Err != nil || string(Apply(src, r.Patches)) != parent+tail || r.Sel.Head != len(parent) {
						t.Fatalf("wrong empty delete: %v %q %+v", r.Err, Apply(src, r.Patches), r.Sel)
					}
				}
			}
		}
	}
}

func TestListDeleteDoesNotRemoveUnselectedChild(t *testing.T) {
	src := []byte("- parent\n  - \n    - child\n- end\n")
	blocks := markdownedit.Parse(src)
	if len(blocks) != 4 {
		t.Fatalf("blocks=%d", len(blocks))
	}
	at := blocks[1].Start
	r := MergeBackward(src, editing.TextSelection(at, at), "\n")
	if r.Err != nil || !strings.Contains(string(Apply(src, r.Patches)), "child") {
		t.Fatalf("lost child %q %v", Apply(src, r.Patches), r.Err)
	}
}

func TestListDeleteFullAndPartialRanges(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, tc := range []struct{ body, start, end, expected string }{
			{"- 甲\n  - 乙\n    - 丙", "甲", "丙", ""},
			{"- 甲\n  - 乙\n    - 丙\n- 丁", "乙", "丙", "- 甲\n- 丁"},
			{"- 甲\n  - 乙\n- 丙", "甲", "乙", "- 丙"},
			{"- 甲\n  - 乙\n\n    - ", "甲", "    - ", ""},
			{"1. 甲\n   1. 乙\n      1. 丙\n2. 丁", "乙", "丙", "1. 甲\n2. 丁"},
			{"- 甲甲\n  - 乙\n    - 丙丙", "@甲", "丙", "- 甲丙"},
		} {
			norm := func(s string) string { return strings.ReplaceAll(s, "\n", nl) }
			before, tail := norm("前文\n\n"), norm("\n\n## 后文\n\n~~~go\nx\n~~~")
			src := before + norm(tc.body) + tail
			a := strings.Index(src, strings.TrimPrefix(tc.start, "@"))
			if tc.start[0] == '@' {
				a += len("甲")
			}
			b := strings.Index(src, tc.end) + len(tc.end)
			r := DeleteRenderedRange([]byte(src), editing.TextSelection(a, b), nl)
			if actual := string(Apply([]byte(src), r.Patches)); r.Err != nil || actual != before+norm(tc.expected)+tail {
				t.Errorf("%q -> %q err=%v", tc.body, actual, r.Err)
			}
		}
	}
}

// A drag can start several levels below the parent removed at its far end.
// The surviving child takes its own deleted ancestor's place.
func TestListDeleteFromDeepItemAcrossParents(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, m := range []string{"- ", "1. "} {
			row := func(n int, label string) string { return strings.Repeat(" ", n*len(m)) + m + label }
			for _, level := range []int{1, 2, 3} {
				lines := []string{row(0, "甲"), row(1, "乙"), row(2, "丙"), row(3, "丁"), row(0, "后组"), row(1, "保留"), row(2, "原子项"), row(0, "末尾")}
				tail := nl + nl + "## 后文" + nl
				source := strings.Join(lines, nl) + tail
				blocks := markdownedit.Parse([]byte(source))
				start, stop := blocks[level].Start, blocks[4].End
				want := strings.Join(lines[:level], nl) + nl + row(0, "保留") + nl + row(1, "原子项") + nl + row(0, "末尾") + tail
				for _, sel := range []Selection{editing.TextSelection(start, stop), editing.TextSelection(stop, start)} {
					r := DeleteRenderedRange([]byte(source), sel, nl)
					got := string(Apply([]byte(source), r.Patches))
					if r.Err != nil || got != want || r.Sel.Head != strings.Index(want, "保留") || r.Sel.Head != r.Sel.Anchor {
						t.Fatalf("delete from level %d: %q, caret %v, err %v, want %q", level, got, r.Sel, r.Err, want)
					}
				}
			}
		}
	}
}

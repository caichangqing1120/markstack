package command

import (
	"strings"
	"testing"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

func TestListEnterBeforeLooseNestedItem(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		eol := "LF"
		if nl == "\r\n" {
			eol = "CRLF"
		}
		for _, tc := range []struct {
			name, before, marker, gap, after string
		}{
			{"empty numbered branches", "- a\n  - b\n    - \u00a0正文，。", "    - ", "\n\n", "   2. \n9. "},
			{"unordered parent", "- a\n  - b\n    - c", "    - ", "\n\n", "  - d\n- e"},
			{"same level", "- a\n  - b\n    - c", "    - ", "\n\n", "    - d\n  - e\n- f"},
			{"ordered", "1. a\n   1. b\n      1. c", "      2. ", "\n\n", "   2. d\n2. e"},
			{"different delimiter", "- a\n  1) b\n     1) c", "     2) ", "\n \t\n\n", "  2) d\n- e"},
			{"task after", "- a\n  + b\n    * c", "    * ", "\n\n", "  + [x] d\n- e"},
			{"single line gap", "- a\n  - b\n    - c", "    - ", "\n", "   2. d\n9. e"},
		} {
			t.Run(tc.name+"/"+eol, func(t *testing.T) {
				norm := func(v string) string { return strings.ReplaceAll(v, "\n", nl) }
				head := norm(tc.before)
				tail := norm(tc.gap + tc.after + "\n### tail\n\n~~~go\nx := 1\n~~~\n")
				src := []byte(head + tail)
				old := markdownedit.Parse(src)
				if len(old) < 7 || old[2].List == nil || old[2].List.Depth != 2 || old[3].List == nil || old[3].List.Depth < 1 {
					t.Fatalf("fixture %q lacks a nested continuation", src)
				}
				at := len(head)
				r := Split(src, editing.TextSelection(at, at), nl)
				want := head + nl + tc.marker
				next := Apply(src, r.Patches)
				if r.Err != nil || string(next) != want+tail || r.Sel != editing.TextSelection(len(want), len(want)) {
					t.Fatalf("Enter: %v, patched %q, caret %+v", r.Err, next, r.Sel)
				}
				check := func(data []byte) {
					t.Helper()
					blocks := markdownedit.Parse(data)
					if len(blocks) != len(old)+1 || blocks[3].List == nil || blocks[3].List.Parent != old[2].List.Parent || blocks[3].Start != len(want) {
						t.Fatalf("new sibling missing: %q (%d blocks)", data, len(blocks))
					}
					for i, b := range old[3:] {
						got := blocks[4+i]
						if b.Kind != got.Kind || b.Visible != got.Visible || b.Task != got.Task || b.Checked != got.Checked || (b.List == nil) != (got.List == nil) {
							t.Fatalf("changed following block %d: %s %q -> %s %q", i, b.Kind, b.Visible, got.Kind, got.Visible)
						}
						if m, n := b.List, got.List; m != nil && (n.Depth != m.Depth || n.Parent != m.Parent || n.Ordinal != m.Ordinal) {
							t.Fatalf("changed following list %d: %+v -> %+v", i, m, n)
						}
					}
				}
				check(next)
				typed := InsertText(next, r.Sel, "继续", nl)
				if typed.Err != nil || string(Apply(next, typed.Patches)) != want+"继续"+tail {
					t.Fatalf("typing: %v, %q", typed.Err, Apply(next, typed.Patches))
				}
				check(Apply(next, typed.Patches))
				back := MergeBackward(next, r.Sel, nl)
				if back.Err != nil || string(Apply(next, back.Patches)) != string(src) || back.Sel.Head != at {
					t.Fatalf("backspace: %v, %q", back.Err, Apply(next, back.Patches))
				}
			})
		}
	}
}

func TestListEnterEmptyReturnsToParentMarker(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, tc := range []struct{ parent, child, next, following string }{
			{"- ", "1. ", "- ", "9. "},
			{"* ", "- ", "* ", "- independent"},
			{"9) ", "- ", "10) ", "9. untouched"},
			{"5. ", "1) ", "6. ", "7) untouched"},
		} {
			head := tc.parent + "a" + nl + strings.Repeat(" ", len(tc.parent)) + tc.child + "b" + nl
			marker := strings.Repeat(" ", len(tc.parent)) + tc.child
			tail := nl + tc.following + nl + "### Title" + nl
			src := []byte(head + marker + tail)
			at := len(head + marker)
			r := Split(src, editing.TextSelection(at, at), nl)
			got := Apply(src, r.Patches)
			if r.Err != nil || string(got) != head+tc.next+tail || r.Sel.Head != len(head+tc.next) {
				t.Errorf("outdent %q: %q, %v (want %q)", src, got, r.Err, head+tc.next+tail)
				continue
			}
			again := Split(got, r.Sel, nl)
			if again.Err != nil || string(Apply(got, again.Patches)) != head+nl+tail {
				t.Errorf("exit list %q: %q, %v", got, Apply(got, again.Patches), again.Err)
			}
		}
	}
}

func TestListEnterAfterParentSkipsDescendants(t *testing.T) {
	src := "- root\n  - draft\n    - child\n\n  2. later\n9. independent\n### Title\n"
	at := strings.Index(src, "draft") + len("draft")
	end := strings.Index(src, "child") + len("child")
	r := Split([]byte(src), editing.TextSelection(at, at), "\n")
	got := string(Apply([]byte(src), r.Patches))
	if r.Err != nil || got != src[:end]+"\n  - "+src[end:] || r.Sel.Head != end+len("\n  - ") {
		t.Fatalf("Enter after a parent: %v, %q", r.Err, got)
	}
}

func TestListEnterAdvancesOnlyOrderedSiblings(t *testing.T) {
	for _, head := range []string{"- parent\n  1. child\n     1. text", "- parent\n  - \n  - second\n    1. text"} {
		indent := "     "
		if strings.HasPrefix(head, "- parent\n  - ") {
			indent = "    "
		}
		tail := "\n\n" + indent + "2. sibling\n9. outside\n### Title\n"
		src := []byte(head + tail)
		at := len(head)
		r := Split(src, editing.TextSelection(at, at), "\n")
		if r.Err != nil || string(Apply(src, r.Patches)) != head+"\n"+indent+"2. "+tail {
			t.Errorf("split %q: %v", src, r.Err)
			continue
		}
		blocks := r.Snapshot.Blocks
		for i, want := range []int{1, 2, 3, 9} {
			b := blocks[len(blocks)-5+i]
			if b.List == nil || b.List.Ordinal != want || (i < 3 && b.List.Depth != 2) || (i == 3 && b.List.Depth != 0) {
				t.Errorf("numbering after %q at %d: %+v, want %d", src, i, b.List, want)
			}
		}
	}
}

package command

import (
	"strings"
	"testing"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

func TestListDepthEmptyTailOwnsMarker(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, marker := range []string{"1. ", "- ", "1) "} {
			for _, gap := range []string{nl, nl + nl} {
				t.Run(strings.TrimSpace(marker)+"/"+strings.ReplaceAll(gap, "\n", "LF"), func(t *testing.T) {
					src := "前文" + nl + nl
					for i := 0; i < 8; i++ {
						src += strings.Repeat(" ", i*len(marker)) + marker + "正文" + gap
					}
					at := len(src) + 7*len(marker) + len(marker)
					src += strings.Repeat(" ", 7*len(marker)) + marker
					tail := nl + nl + "## 语法高亮代码块" + nl + nl + "~~~go" + nl + "x := 1" + nl + "~~~" + nl
					src += tail
					snapshot := markdownedit.ParseSnapshot([]byte(src))
					if len(snapshot.Skeleton) != 4 || snapshot.Skeleton[1].Span.End != at+len(nl) {
						t.Errorf("expected marker to be inside list up to %d, got %v", at+len(nl), snapshot.Skeleton[1].Span)
					}
					for depth := 7; depth > 0; depth-- {
						sel := editing.TextSelection(at, at)
						r := Indent([]byte(src), sel, -1, nl)
						if r.Err != nil {
							t.Fatalf("outdent at depth %d: %v", depth, r.Err)
						}
						enter := Split([]byte(src), sel, nl)
						next := string(Apply([]byte(src), r.Patches))
						if enter.Err != nil || string(Apply([]byte(src), enter.Patches)) != next || enter.Sel != r.Sel {
							t.Fatalf("empty Enter and outdent disagree at depth %d: %v", depth, enter.Err)
						}
						at = r.Sel.Head
						if r.Sel.Anchor != at || next[at:] != tail || !strings.HasPrefix(next, "前文"+nl+nl) {
							t.Fatalf("moved caret or changed outside bytes at depth %d: %q", depth, next)
						}
						blocks := markdownedit.Parse([]byte(next))
						if len(blocks) != 12 || blocks[9].List == nil || blocks[9].List.Depth != depth-1 || blocks[9].Start != at {
							t.Fatalf("wrong empty item at depth %d: %q", depth, next)
						}
						src = next
					}
				})
			}
		}
	}
}

func TestListDepthExtraTabOnFirstChildIsNoOp(t *testing.T) {
	src := []byte("1. parent\n\n   1. child\n\n      1. ")
	sel := editing.TextSelection(len(src), len(src))
	r := Indent(src, sel, 1, "\n")
	if r.Err != nil || len(r.Patches) != 0 || r.Sel != sel {
		t.Fatalf("extra Tab must keep selection without an error: %+v", r)
	}
}

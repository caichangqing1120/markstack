package command

import (
	"bytes"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"strings"
	"testing"
)

func TestListContinuationBeforeIndependentBlock(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, marker := range []string{"- ", "* ", "1. ", "1) ", "12. "} {
			for _, depth := range []int{0, 1, 2, 5} {
				for _, tail := range []string{"", "\n\n### 返程\n\n- [x] 保留\n\n~~~go\nvar a = 1\n~~~\n", "\n\n| A | B |\n|---|---|\n|1|2|\n", "\n\n> 引用\n"} {
					var src strings.Builder
					for i := 0; i < depth; i++ {
						src.WriteString(strings.Repeat(" ", i*len(marker)) + marker + "上层" + nl + nl)
					}
					src.WriteString(strings.Repeat(" ", depth*len(marker)) + marker + "潮声")
					prefix := src.String()
					tail = strings.ReplaceAll(tail, "\n", nl)
					in := []byte(prefix + tail)
					r := ListBreak(in, editing.TextSelection(len(prefix), len(prefix)), nl)
					if r.Err != nil {
						t.Fatalf("break: %v", r.Err)
					}
					split := Apply(in, r.Patches)
					for _, value := range []string{"风", "核对时间", "👨‍👩‍👦"} {
						next, ok := ContinueListBreak(string(split), r.Sel.Head, value, nl)
						if !ok || next.Err != nil {
							t.Fatalf("not in same item: %q, %v", split, next.Err)
						}
						want := prefix + "  " + nl + strings.Repeat(" ", (depth+1)*len(marker)) + value + tail
						got := Apply(split, next.Patches)
						if !bytes.Equal(got, []byte(want)) || next.Sel.Head != len(want)-len(tail) || len(next.Patches) != 1 {
							t.Fatalf("unexpected continuation: %q, %v", got, next.Sel)
						}
						before, after := markdownedit.Parse(in), markdownedit.Parse(got)
						if len(before) != len(after) || after[depth].List == nil || after[depth].List.Depth != depth || after[depth].Visible != "潮声\n"+value {
							t.Fatal("changed structure")
						}
					}
				}
			}
		}
	}
}
func TestListContinuationRejectsUnownedOrStructuralText(t *testing.T) {
	for _, s := range []string{"正文  \n  ", "- 文字  \n   ", "~~~\n- 文  \n  ", "- 文\n  ", "- 文  \n\n  "} {
		if _, ok := ContinueListBreak(s, len(s), "续", "\n"); ok {
			t.Errorf("accepted unowned continuation: %q", s)
		}
	}
	src := "- 行  \n  "
	for _, value := range []string{"\n## 绝不能换块", "- 不能变成孩子", "### 下一个标题", "~~~", "\xff"} {
		if _, ok := ContinueListBreak(src, len(src), value, "\n"); ok {
			t.Errorf("accepted %q", value)
		}
	}
}

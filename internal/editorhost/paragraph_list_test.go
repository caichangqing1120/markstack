package editorhost

import (
	"strings"
	"testing"
)

func TestListBeginsAfterParagraph(t *testing.T) {
	for _, tc := range []struct {
		prior, typed, want string
		trailing, focus    int
	}{
		{"充电服务", "充电服务\n- 1\n2", "充电服务\n- 1\n- 2", 0, 3},
		{"充电服务\n", "充电服务\n- 1\n2", "充电服务\n- 1\n- 2", 1, 3},
		{"充电服务\n", "充电服务\n- 1\n", "充电服务\n- 1\n- ", 1, 3},
		{"充电服务", "充电服务\n\n- 1\n2", "充电服务\n\n- 1\n- 2", 0, 3},
		{"充电服务", "充电服务\n- 1\n- 2", "充电服务\n- 1\n- 2", 0, 3},
		{"充电服务", "充电服务\n- [x] 1\n2", "充电服务\n- [x] 1\n- [ ] 2", 0, 3},
		{"充电服务", "充电服务\n1. 1\n2", "充电服务\n1. 1\n2. 2", 0, 3},
		{"充电服务", "充电服务\n- 1\n2\n3", "充电服务\n- 1\n- 2\n- 3", 0, 4},
		{"充电服务", "充电服务\n- 1\n\n正文", "充电服务\n- 1\n\n正文", 0, 3},
		{"充电服务", "充电服务\n普通换行\n2", "充电服务\n普通换行\n2", 0, -1},
		{"充电服务", "充电服务\n9. 普通换行\n2", "充电服务\n9. 普通换行\n2", 0, -1},
		{"充电服务", "充电服务\n```\n- 1\n2\n```", "充电服务\n```\n- 1\n2\n```", 0, -1},
	} {
		for _, nl := range []string{"\n", "\r\n"} {
			src := func(t string) string { return "\ufeff# title" + nl + nl + strings.ReplaceAll(t, "\n", nl) + nl }
			b := Buffer{Source: src(tc.prior)}
			change := Change{Index: 1, Text: tc.typed, Trailing: tc.trailing, Start: len(tc.typed), End: len(tc.typed)}
			e, err := b.Change(change)
			if err != nil || e.Next != src(tc.want) || (tc.focus >= 0 && (e.Focus == nil || e.Focus.Index != tc.focus)) {
				t.Errorf("prior=%q typed=%q got=%q focus=%+v err=%v want=%q", tc.prior, tc.typed, e.Next, e.Focus, err, src(tc.want))
				continue
			}
			if b.Source[:e.From]+e.Text+b.Source[e.To:] != e.Next {
				t.Fatal("patch mismatch")
			}
		}
	}
}

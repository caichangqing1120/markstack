//go:build markstackintegration && vivahead

package workbench

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkStackDragStructuredText(t *testing.T) {
	for _, tc := range []struct {
		name, src, end, copy, want string
		startX                     float32
		reverse                    bool
	}{
		{"heading", "# 中文标题\r\n\r\n下文段落\r\n\r\n保留", "编辑 2", "标题\n\n下文", "# 中文新段落\r\n\r\n保留", 77, false},
		{"bullets", "- 中文列表\n- 下文条目\n- 保留", "编辑 2", "列表\n下文", "- 中文新条目\n- 保留", 34, true},
		{"mixed", "中文正文\n\n# 中间标题\n\n- 下文条目\n\n保留", "编辑 3", "正文\n\n中间标题\n\n下文", "中文新条目\n\n保留", 34, false},
		{"quote", "> 中文引用\n\n下文段落\n\n保留", "编辑 2", "引用\n\n下文", "> 中文新段落\n\n保留", 34, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, d, shot := launchMarkStack(t, tc.src, "light", "zh-Hans", true)
			a, b := h.hitLabeled("编辑 1"), h.hitLabeled(tc.end)
			x1, y1, x2, y2 := a.X+tc.startX, a.Y+a.Height/2, b.X+34, b.Y+b.Height/2
			if tc.reverse {
				x1, x2, y1, y2 = x2, x1, y2, y1
			}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(h.driver.Press(x1, y1, gfx.PointerButtonPrimary))
			must(h.driver.Move(x2, y2))
			must(h.driver.Release(x2, y2, gfx.PointerButtonPrimary))
			h.settle()
			shot("drag-structure-" + tc.name)
			_, err := h.driver.ShortcutChord(primaryModifier(), 'c')
			must(err)
			h.settle()
			if got := h.driver.Clipboard(); got != tc.copy {
				t.Fatalf("copied %q want %q", got, tc.copy)
			}
			must(h.driver.Type("新"))
			h.clickLabeled("保存")
			h.await("save structured selection", func() bool { return h.shows("已保存") && !d.dirty() })
			if got := readText(t, d.path); got != tc.want {
				t.Fatalf("saved %q want %q", got, tc.want)
			}
			if !d.view.Undo() || d.view.TextSnapshot().String() != tc.src {
				t.Fatalf("undo %q", d.view.TextSnapshot().String())
			}
		})
	}
}

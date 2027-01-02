//go:build markstackintegration && vivahead

package workbench

import (
	"runtime"
	"testing"

	"github.com/vivaui/viva/gfx"
)

// Exercise pointer delivery and native keyboard history without preselecting
// text or leaving the original Markdown tab.
func TestMarkStackWritingFlow(t *testing.T) {
	const src = "中文正文\n\n下一段落"
	for _, tc := range []struct{ name, want string }{
		{"reverse-drag", "中新文\n\n下一段落"},
		{"switch", "中文正文甲\n\n下一乙段落"},
		{"composition-history", "中文你好正文\n\n下一段落"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, d, shot := launchMarkStack(t, src, "dark", "zh-Hans", true)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			focused := func() bool {
				return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
			}
			a := h.hitLabeled("编辑 1")
			y := a.Y + a.Height/2
			switch tc.name {
			case "reverse-drag":
				must(h.driver.Press(a.X+48, y, gfx.PointerButtonPrimary))
				must(h.driver.Move(a.X+16, y))
				must(h.driver.Release(a.X+16, y, gfx.PointerButtonPrimary))
				h.await("reverse selection", focused)
				shot("reverse-selection")
				must(h.driver.Type("新"))
			case "switch":
				must(h.driver.Click(a.X+185, y))
				h.await("first paragraph", focused)
				must(h.driver.Type("甲"))
				// Do not wait for the first edit acknowledgement before switching.
				b := h.hitLabeled("编辑 2")
				must(h.driver.Click(b.X+32, b.Y+b.Height/2))
				h.await("second paragraph", func() bool { return focused() && h.controlNamed("编辑 1") })
				must(h.driver.Type("乙"))
			case "composition-history":
				must(h.driver.Click(a.X+32, y))
				h.await("composition target", focused)
				for _, marked := range []string{"n", "ni", "nihao"} {
					must(h.driver.Compose(marked))
					must(h.driver.Paint())
					if d.dirty() || d.view.TextSnapshot().String() != src || readText(t, d.path) != src {
						t.Fatalf("preedit %q changed document", marked)
					}
				}
				shot("inline-composition")
				must(h.driver.Type("你好"))
				h.await("committed candidate", func() bool {
					return focused() && d.view.TextSnapshot().String() == tc.want && h.shows("已修改")
				})
				markStackUndo(t, h, 0)
				h.await("single undo", func() bool { return focused() && d.view.TextSnapshot().String() == src })
				if runtime.GOOS == "darwin" {
					markStackUndo(t, h, gfx.ModifierShift)
				} else {
					_, err := h.driver.ShortcutChord(primaryModifier(), 'y')
					must(err)
				}
				h.await("single redo", func() bool { return focused() && d.view.TextSnapshot().String() == tc.want })
			}
			h.clickLabeled("保存")
			h.await("save while editing", func() bool { return h.shows("已保存") && !d.dirty() })
			if got := readText(t, d.path); got != tc.want || d.view.TextSnapshot().String() != tc.want {
				t.Fatalf("disk %q, buffer %q, want %q", got, d.view.TextSnapshot().String(), tc.want)
			}
			if d.custom.view == nil || h.app.project.selectedDocument(d.group) != d {
				t.Fatal("left the original MarkStack editor")
			}
		})
	}
}

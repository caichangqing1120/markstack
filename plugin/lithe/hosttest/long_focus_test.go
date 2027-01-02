//go:build markstackintegration && vivahead

package workbench

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

// Exercise inactive rows after virtualisation, including a return to an
// editor whose previous undo history should have been retired.
func TestMarkStackLongFocus(t *testing.T) {
	const first = "开篇正文"
	const second = "下一段落"
	const third = "第三段落"
	const sep = "\r\n\r\n"
	tail := strings.Repeat(sep+"长文 **保留** 😀", 180)
	initial := first + sep + second + sep + third + tail
	h, d, shot := launchMarkStack(t, initial, "light", "zh-Hans", true)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	h.settle()
	focus := func(name string, x float32) {
		t.Helper()
		a := h.hitLabeled(name)
		must(h.driver.Click(a.X+x, a.Y+a.Height/2))
		h.await("clicked row owns input", func() bool {
			return h.controlNamed("编辑段落") && !h.controlNamed(name) && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
		})
	}
	focus("编辑 1", 160)
	must(h.driver.Type("甲"))
	focus("编辑 2", 36)
	must(h.driver.Compose("yi"))
	must(h.driver.Paint())
	must(h.driver.CancelComposition())
	must(h.driver.Type("乙"))
	before := first + "甲" + sep + "下一乙段落" + sep + third + tail
	h.await("edits retained across switch", func() bool { return d.view.TextSnapshot().String() == before })
	h.settle()
	focus("编辑 1", 37)
	must(h.driver.Type("丙"))
	after := strings.Replace(before, first, "开篇丙正文", 1)
	h.await("returned to first row", func() bool { return d.view.TextSnapshot().String() == after })
	markStackUndo(t, h, 0)
	h.await("undo only last insertion", func() bool { return d.view.TextSnapshot().String() == before && h.shows("已修改") })
	h.settle()
	a := h.hitLabeled("编辑 3")
	y := a.Y + a.Height/2
	must(h.driver.Press(a.X+6, y, gfx.PointerButtonPrimary))
	must(h.driver.Move(a.X+36, y))
	must(h.driver.Release(a.X+36, y, gfx.PointerButtonPrimary))
	h.settle()
	_, err := h.driver.ShortcutChord(primaryModifier(), 'c')
	must(err)
	if got := h.driver.Clipboard(); got != "第三" {
		t.Fatalf("first drag copied %q", got)
	}
	must(h.driver.Type("替换"))
	want := strings.Replace(before, third, "替换段落", 1)
	h.clickLabeled("保存")
	h.await("long draft saved", func() bool { return h.shows("已保存") && !d.dirty() })
	if readText(t, d.path) != want || d.view.TextSnapshot().String() != want {
		t.Fatalf("saved wrong content: %.100q", readText(t, d.path))
	}
	shot("long-focus")
}

//go:build markstackintegration && vivahead

package workbench

import (
	"math"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkStackTableInline(t *testing.T) {
	const src = "# 充电服务\n\n| 站点 | 状态 |\n| :--- | ---: |\n| 北站 | 中文正文 |\n| 南站 | 使用中 |\n\n下一段\n"
	h, d, shot := launchMarkStack(t, src, "light", "zh-Hans", true)
	h.app.settings.DisableAutoSave = true
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := h.hitLabeled("表格 2 第 2 行第 2 列")
	b := h.hitLabeled("表格 2 第 3 行第 2 列")
	tail := h.hitLabeled("编辑 3")
	if a.Y >= b.Y || math.Abs(float64(a.X-b.X)) > 2 {
		t.Fatalf("unaligned cells: %v, %v", a, b)
	}
	y := a.Y + a.Height/2
	must(h.driver.Press(a.X+16, y, gfx.PointerButtonPrimary))
	must(h.driver.Move(a.X+48, y))
	must(h.driver.Release(a.X+48, y, gfx.PointerButtonPrimary))
	h.await("cell selected", func() bool { return h.controlNamed("编辑段落") && h.shows("第 2 行") })
	h.settle()
	first, next := h.hitLabeled("编辑段落"), h.hitLabeled("编辑 3")
	if math.Abs(float64(first.X-a.X)) > 2 || math.Abs(float64(first.Y-a.Y)) > 6 || math.Abs(float64(next.Y-tail.Y)) > 6 {
		t.Fatalf("editing moved the table: %v -> %v, next %v -> %v", a, first, tail, next)
	}
	shot("table-selected")
	must(h.driver.Compose("xin"))
	must(h.driver.Paint())
	if d.dirty() {
		t.Fatal("preedit changed document")
	}
	must(h.driver.CancelComposition())
	must(h.driver.Type("新"))
	want := strings.Replace(src, "中文正文", "中新文", 1)
	h.await("first edit", func() bool { return d.view.TextSnapshot().String() == want })
	h.clickLabeled("表格 2 第 3 行第 2 列")
	h.await("other cell", func() bool { return h.shows("第 3 行") })
	must(h.driver.Type("！"))
	h.clickLabeled("保存")
	h.await("save", func() bool { return h.shows("已保存") && !d.dirty() })
	shot("table-saved")
	if got := readText(t, d.path); got != strings.Replace(want, "使用中", "使用中！", 1) {
		t.Fatalf("saved %q", got)
	}
	if !d.view.Undo() || d.view.TextSnapshot().String() != want {
		t.Fatal("undo crossed cell boundary")
	}
}

func TestMarkStackLongTableFind(t *testing.T) {
	src := "| A | B |\n|---|---|\n" + strings.Repeat("| red | blue |\n", 45) + "| fin | target |\n\nAfter\n"
	h, d, shot := launchMarkStack(t, src, "dark", "en", true)
	h.clickLabeled("Find")
	h.await("find", func() bool { return h.controlNamed("Find in document") })
	h.clickLabeled("Find in document")
	h.typeText("target")
	h.clickLabeled("Find next")
	h.await("result cell", func() bool { return h.shows("Row 47") && h.controlNamed("Edit paragraph") })
	h.settle()
	shot("table-found")
	a := h.hitLabeled("Edit paragraph")
	if a.Y < 90 || a.Y+a.Height > 820 {
		t.Fatalf("cell offscreen %v", a)
	}
	h.typeText("替换")
	h.clickLabeled("Save")
	h.await("save", func() bool { return h.shows("Saved") && !d.dirty() })
	if got := readText(t, d.path); got != strings.Replace(src, "target", "替换", 1) {
		t.Fatalf("unexpected edit %.100q", got)
	}
}

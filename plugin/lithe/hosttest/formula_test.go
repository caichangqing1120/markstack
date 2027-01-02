//go:build markstackintegration && vivahead

package workbench

import (
	"strings"
	"testing"
)

func TestMarkStackFormula(t *testing.T) {
	const src = "# 行程计算\n\n速度 $v=\\frac{s}{t}$ 与时间 $t$。\n\n$$\n\\frac{a}{b}+\\sqrt{x^2+y^2}\n$$\n\n下一段"
	h, d, shot := launchMarkStack(t, src, "light", "zh-Hans", true)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	h.settle()
	row, next := h.hitLabeled("编辑 3"), h.hitLabeled("编辑 4")
	shot("formula")
	if row.Height < 56 {
		t.Errorf("missing space for a fraction and its editor: %v", row)
	}
	must(h.driver.Click(row.X+row.Width-16, row.Y+row.Height/2))
	h.await("math in original editor", func() bool {
		return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
	})
	must(h.driver.Type("+z"))
	want := strings.Replace(src, "\n$$\n\n下一段", "+z\n$$\n\n下一段", 1)
	h.await("formula changed", func() bool { return d.view.TextSnapshot().String() == want })
	shot("formula-edit")
	if after := h.hitLabeled("编辑 4"); after.Y != next.Y {
		t.Errorf("next paragraph shifted %v -> %v", next, after)
	}
	b := h.hitLabeled("编辑 2")
	must(h.driver.Click(b.X+b.Width-15, b.Y+b.Height/2))
	h.await("inline formula paragraph", func() bool { return h.controlNamed("编辑 3") && h.controlNamed("编辑段落") })
	must(h.driver.Compose("jie"))
	must(h.driver.Compose("jieshu"))
	must(h.driver.Paint())
	if got := d.view.TextSnapshot().String(); got != want || readText(t, d.path) != src {
		t.Fatalf("IME touched formula source %q", got)
	}
	if after := h.hitLabeled("编辑 4"); after.Y != next.Y {
		t.Errorf("IME shifted next paragraph %v -> %v", next, after)
	}
	shot("formula-ime")
	must(h.driver.CancelComposition())
	must(h.driver.Type("结束"))
	want = strings.Replace(want, "。", "。结束", 1)
	h.clickLabeled("保存")
	h.await("formula saved", func() bool { return h.shows("已保存") && !d.dirty() })
	shot("formula-saved")
	if got := readText(t, d.path); got != want || d.view.TextSnapshot().String() != want {
		t.Fatalf("disk %q buffer %q want %q", got, d.view.TextSnapshot().String(), want)
	}
}

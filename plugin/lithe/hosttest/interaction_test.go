//go:build markstackintegration && vivahead

package workbench

import (
	"math"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkStackDirectWriting(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
		x, drag         float32
	}{
		{"start", "中文正文", "新中文正文", 1, 0},
		{"middle", "中文正文", "中文新正文", 32, 0},
		{"end", "中文正文", "中文正文新", 185, 0},
		{"selection", "中文正文", "中新文", 16, 48},
		{"heading", "# 中文标题", "# 中文标题新", 200, 0},
		{"style", "欢迎 **中文写作**", "欢迎 **中文写作**新", 190, 0},
		{"list", "- 1", "- 1\n- 新", 150, 0},
		{"long", "第一段" + strings.Repeat("\n\n一行内容", 150), "第一段新" + strings.Repeat("\n\n一行内容", 150), 160, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const tail = "\n\n第二段"
			h, d, shot := launchMarkStack(t, tc.src+tail, "light", "zh-Hans", true)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			a, b := h.hitLabeled("编辑 1"), h.hitLabeled("编辑 2")
			y := a.Y + a.Height/2
			shot("before-" + tc.name)
			if tc.drag == 0 {
				must(h.driver.Click(a.X+tc.x, y))
			} else {
				must(h.driver.Press(a.X+tc.x, y, gfx.PointerButtonPrimary))
				must(h.driver.Move(a.X+tc.drag, y))
				must(h.driver.Release(a.X+tc.drag, y, gfx.PointerButtonPrimary))
			}
			h.settle()
			h.await("focus at first click", func() bool {
				return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
			})
			first, second := h.hitLabeled("编辑段落"), h.hitLabeled("编辑 2")
			t.Logf("before=%v after=%v nextDelta=%.1f", a, first, second.Y-b.Y)
			if math.Abs(float64(a.Y-first.Y)) > 6 || math.Abs(float64(b.Y-second.Y)) > 6 {
				t.Errorf("paragraph moved %.1f / %.1f", first.Y-a.Y, second.Y-b.Y)
			}
			if tc.name == "list" {
				must(h.driver.Key(gfx.KeyEnter, 0))
			}
			if tc.name == "middle" {
				must(h.driver.Compose("x"))
				must(h.driver.Compose("xin"))
				must(h.driver.Paint())
				if d.dirty() {
					t.Fatal("preedit committed")
				}
				must(h.driver.CancelComposition())
			}
			must(h.driver.Type("新"))
			h.clickLabeled("保存")
			h.await("save typed value", func() bool { return h.shows("已保存") && !d.dirty() })
			shot("after-" + tc.name)
			if got := readText(t, d.path); got != tc.want+tail {
				t.Errorf("saved %.60q, want %.60q", got, tc.want+tail)
			}
		})
	}
}

func TestMarkStackHeadingAndStyles(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
		x, drag         float32
	}{
		{"heading-middle", "# 中文标题", "# 中文新标题", 77, 0},
		{"heading-selection", "# 中文标题", "# 中新题", 41, 113},
		{"styled-selection", "**中文正文**", "**中新文**", 21, 53},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const tail = "\n\n这一段保留 **粗体** 和普通文字。\n\n- 第一项\n- 第二项"
			h, d, shot := launchMarkStack(t, tc.src+tail, "light", "zh-Hans", true)
			a := h.hitLabeled("编辑 1")
			y := a.Y + a.Height/2
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.drag == 0 {
				must(h.driver.Click(a.X+tc.x, y))
			} else {
				must(h.driver.Press(a.X+tc.x, y, gfx.PointerButtonPrimary))
				must(h.driver.Move(a.X+tc.drag, y))
				must(h.driver.Release(a.X+tc.drag, y, gfx.PointerButtonPrimary))
			}
			h.await("focus rich paragraph", func() bool {
				return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
			})
			h.settle()
			shot(tc.name + "-focused")
			must(h.driver.Type("新"))
			h.clickLabeled("保存")
			h.await("saved", func() bool { return h.shows("已保存") && !d.dirty() })
			shot(tc.name + "-saved")
			if got := readText(t, d.path); got != tc.want+tail {
				t.Fatalf("saved %q, want %q", got, tc.want+tail)
			}
		})
	}
}

func TestMarkStackLongWriting(t *testing.T) {
	src := strings.Repeat("一段正文\n\n", 150) + "最后一段"
	for _, test := range []string{"scroll", "find"} {
		t.Run(test, func(t *testing.T) {
			h, d, shot := launchMarkStack(t, src, "dark", "zh-Hans", true)
			want := src + "新"
			if test == "scroll" {
				scrollMarkStack(t, h, "编辑 1", 30000)
				h.await("last row", func() bool { return h.controlNamed("编辑 151") })
				h.clickLabeled("编辑 151")
			} else {
				h.clickLabeled("查找")
				h.await("search bar", func() bool { return h.controlNamed("全文查找") })
				h.clickLabeled("全文查找")
				h.typeText("最后")
				h.clickLabeled("下一处")
				h.await("last result with context", func() bool {
					return h.controlNamed("编辑段落") && h.controlNamed("编辑 150") && h.shows("最后一段")
				})
				h.clickLabeled("关闭查找")
				want = strings.Replace(src, "最后", "新", 1)
			}
			h.await("focused last row with previous paragraph", func() bool {
				return h.controlNamed("编辑段落") && h.controlNamed("编辑 150") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
			})
			shot("last-" + test)
			h.typeText("新")
			h.clickLabeled("保存")
			h.await("saved", func() bool { return h.shows("已保存") && !d.dirty() })
			if got := readText(t, d.path); got != want {
				t.Fatalf("unexpected last text %.50q", got[max(0, len(got)-50):])
			}
		})
	}
}

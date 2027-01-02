//go:build markstackintegration && vivahead

package workbench

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

func TestMarkStackQuietWriting(t *testing.T) {
	const src = "# 充电服务接入指南\n\n在城市里找一座充电站，最重要的是**准确的位置**和实时可用的车位。\n\n## 到站之前\n\n- 查找附近的充电站\n- 核对接口和停车费\n- 确认剩余车位\n\n## 开始充电\n\n插好充电枪，扫码确认设备编号。充电结束后，请及时将充电枪放回原处。\n\n> 充电记录可以在订单详情中查看。"
	for _, tc := range []struct {
		theme string
		width int
	}{{"light", 1360}, {"dark", 960}} {
		t.Run(tc.theme, func(t *testing.T) {
			h, d, shot := launchMarkStack(t, src, tc.theme, "zh-Hans", true)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.width != 1360 {
				must(h.driver.Resize(tc.width, 820))
			}
			h.settle()
			first := h.hitLabeled("编辑 1")
			para := h.hitLabeled("编辑 2")
			item := h.hitLabeled("编辑 4")
			next := h.hitLabeled("编辑 5")
			shot("quiet-" + tc.theme)
			t.Logf("title=%.1f body=%.1f list step=%.1f", first.Y, para.Y, next.Y-item.Y)
			if next.Y-item.Y > 36 {
				t.Error("list items have paragraph spacing")
			}
			if first.Y > 124 {
				t.Error("toolbar crowds the document")
			}
			if !h.controlNamed("格式") || h.controlNamed("＋ 新段落") {
				t.Error("missing compact toolbar")
			}
			// Use the first rendered line, even when the paragraph wraps.
			var y float32
			for _, text := range h.driver.Snapshot().Texts {
				if text.Style.Size == 16 && strings.HasPrefix(text.Value, "在城市") && text.Bounds.Y >= para.Y && text.Bounds.Y < para.Y+para.Height {
					y = text.Bounds.Y + text.Bounds.Height/2
					break
				}
			}
			if y == 0 {
				t.Fatal("missing visible first text run")
			}
			must(h.driver.Click(para.X+49, y))
			h.await("body focused", func() bool { return h.controlNamed("编辑段落") })
			h.settle()
			shot("quiet-edit-" + tc.theme)
			if h.controlNamed("H1") || h.controlNamed("跨段") {
				t.Error("format controls appeared on focus")
			}
			check := func(name string) {
				now := h.hitLabeled("编辑段落")
				t.Logf("%s displacement %.1f %.1f", name, now.X-para.X, now.Y-para.Y)
				if math.Abs(float64(now.Y-para.Y)) > 1 || math.Abs(float64(now.X-para.X)) > 1 || math.Abs(float64(h.hitLabeled("编辑 5").Y-next.Y)) > 1 {
					t.Errorf("%s moved content", name)
				}
			}
			check("click")
			must(h.driver.Compose("cheng"))
			must(h.driver.Paint())
			check("IME")
			must(h.driver.CancelComposition())
			h.settle()

			must(h.driver.Press(para.X+6, y, gfx.PointerButtonPrimary))
			must(h.driver.Move(para.X+51, y))
			must(h.driver.Release(para.X+51, y, gfx.PointerButtonPrimary))
			h.settle()
			check("selection")
			_, err := h.driver.ShortcutChord(primaryModifier(), 'c')
			must(err)
			h.settle()
			if got := h.driver.Clipboard(); got != "在城市" {
				t.Fatalf("first line selection %q", got)
			}
			shot("quiet-selection-" + tc.theme)
			if d.dirty() || readText(t, d.path) != src {
				t.Fatal("preview changed the document")
			}
			if h.controlNamed("格式") {
				h.clickLabeled("格式")
				h.await("format popover", func() bool { return h.controlNamed("粗体") })
				check("popover")
				shot("quiet-tools-" + tc.theme)
				h.clickLabeled("粗体")
				h.await("selection applied", func() bool { return strings.Contains(d.view.TextSnapshot().String(), "**在城市**里") })
				h.clickLabeled("保存")
				h.await("saved selection", func() bool {
					return readText(t, d.path) == strings.Replace(src, "在城市", "**在城市**", 1) && !d.dirty()
				})
			}
		})
	}
}

func TestMarkStackWritingTiming(t *testing.T) {
	const first = "开篇"
	tail := strings.Repeat("\n\n把每次出发的时间、地点和**补能选择**记在这里。", 1100)
	h, d, _ := launchMarkStack(t, first+tail, "light", "zh-Hans", true)
	h.settle()
	a := h.hitLabeled("编辑 1")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(h.driver.Click(a.X+135, a.Y+a.Height/2))
	h.settle()
	measure := func(name string, action func(int)) {
		times := make([]int64, 0, 31)
		for i := 0; i < 34; i++ {
			start := time.Now()
			action(i)
			must(h.driver.Paint())
			if i >= 3 {
				times = append(times, time.Since(start).Microseconds())
			}
		}
		slices.Sort(times)
		t.Logf("%s paint median=%d us p95=%d us", name, times[15], times[29])
	}
	measure("input", func(_ int) { must(h.driver.Type("字")) })
	want := first + strings.Repeat("字", 34) + tail
	h.clickLabeled("保存")
	h.await("all typed text", func() bool { return readText(t, d.path) == want && !d.dirty() })
	measure("scroll", func(_ int) {
		must(h.driver.Scroll(gfx.ScrollEvent{X: a.X + 180, Y: a.Y + 170, DeltaY: 72, Precise: true}))
	})
	if d.dirty() || readText(t, d.path) != want {
		t.Fatal("scroll changed file")
	}
}

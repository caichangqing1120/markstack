package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

// Exercise the application window on Viva canvases. Screenshot
// output is opt-in and belongs outside the checkout.
func TestReferenceVisualScenarios(t *testing.T) {
	s, hs, d, _ := openV05HeadlessSession(t, 1320, 820)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "高等数学 · 期末复习.md")
	otherPath := filepath.Join(dir, "参考答案.md")
	exercise := "# 18. 曲线围成的面积\n\n已知抛物线 $y=x^2$ 与直线 $y=2x$ 相交于两点，求两条曲线所围成的面积。\n\n## 我的思路\n\n先求交点，再判断哪条曲线在上方。取区间内的一个点，分别代入两条曲线。\n\n| 横坐标 | 直线 | 抛物线 |\n| --- | --- | --- |\n| 0 | 0 | 0 |\n| 1 | 2 | 1 |\n| 2 | 4 | 4 |\n\n> 想一想，为什么不能将两条曲线的面积直接相加？\n\n"
	solution := "# 18. 用定积分求面积\n\n令 $x^2=2x$，解得两个交点的横坐标分别为 0 和 2。\n\n## 确定积分区间\n\n在区间 $[0, 2]$ 上，直线位于抛物线上方。每一条竖直细条的高度等于上方函数值减去下方函数值。\n\n$$\nS=\\int_0^2(2x-x^2)\\,dx\n$$\n\n$$\n=\\left[x^2-\\frac{x^3}{3}\\right]_0^2=\\frac{4}{3}\n$$\n\n> 易错点：结果为负时，先检查相减的顺序。\n\n"
	next := "# 19. 旋转体的体积\n\n将曲线 $y=x^2$、直线 $x=1$ 和横轴围成的平面图形绕横轴旋转一周，求所得立体的体积。\n\n## 截面法\n\n画出与旋转轴垂直的薄片，找出半径随横坐标的变化规律。\n\n# 20. 变速运动的路程\n\n设速度 $v(t)=t^2-4$，求前三秒内物体经过的路程。\n\n## 提示\n\n先找出运动方向发生变化的时刻。\n\n"
	more := "# 19. 用截面求体积\n\n垂直于旋转轴的截面是半径为 $x^2$ 的圆。由圆面积公式可得截面积为 $\\pi x^4$。\n\n$$\nV=\\pi\\int_0^1x^4\\,dx=\\frac{\\pi}{5}\n$$\n\n# 20. 分段积分\n\n速度在第二秒末由负变正。分别对速率积分后相加，才是经过的总路程。\n\n"
	content := exercise + next + solution + more
	for path, data := range map[string]string{mainPath: content, otherPath: solution + more} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m5OpenWorkspace(t, d, dir)
	s.preferences.SingleDocumentMode = true
	m5OpenFile(t, d, mainPath)
	s.preferences.SingleDocumentMode = false
	s.panes.Sidebar = false
	s.panes.Outline = false
	s.cmdReg().setViewMode(renderedMode)
	s.previewScroll = 0
	s.viewport.PendingAnchor = -1
	capture := func(name string, w, h int) {
		t.Helper()
		if err := hs.Resize(w, h); err != nil {
			t.Fatal(err)
		}
		assertV05LayoutClean(t, hs, d, s, name)
		if output := os.Getenv("MARKSTACK_REFERENCE_AUDIT_DIR"); output != "" {
			if err := os.MkdirAll(output, 0700); err != nil {
				t.Fatal(err)
			}
			if err := hs.Screenshot(filepath.Join(output, name+".png")); err != nil {
				t.Fatal(err)
			}
		}
	}
	current := s.session.Current()
	if !s.referenceDocument(current, strings.Index(content, solution)) {
		t.Fatal(s.message)
	}
	capture("same-document", 1320, 820)
	if len(s.panels.refPane.preview.displayMath) < 2 {
		t.Fatal("display math missing from reading projection")
	}
	if got := s.panels.refPane.position().Byte; got != strings.Index(content, solution) {
		t.Fatalf("wrong reference anchor %d", got)
	}
	if !s.openPathInReferencePane(otherPath) {
		t.Fatal(s.message)
	}
	capture("two-documents", 1260, 790)
	s.dark = true
	s.panes.Sidebar = true
	capture("narrow-window", 740, 500)
	s.panes.Sidebar = false
	capture("night", 1200, 740)
	if current != s.session.Current() || current.Text() != content || current.Dirty() {
		t.Fatal("using comparison changed the document")
	}
}

func TestReferenceLayoutLanguagesAndLargeType(t *testing.T) {
	s, hs, d, _ := openV05HeadlessSession(t, 1200, 810)
	s.session.Current().Replace("# 章节一\n\n阅读界面 · 内容示例。\n\n## 第 18 题\n\n解答。")
	s.panes.Sidebar = false
	s.mode = renderedMode
	for _, lang := range []string{"zh-CN", "zh-TW", "en", "ja", "ko"} {
		s.preferences.Language = lang
		s.preferences.UIZoom = 18
		if !s.panels.refPane.open {
			s.toggleReferencePane()
		}
		for _, width := range []int{740, 980, 1320} {
			s.panes.Sidebar = width == 740
			if err := hs.Resize(width, 560); err != nil {
				t.Fatal(err)
			}
			assertV05LayoutClean(t, hs, d, s, lang)
			for _, id := range []gfx.ID{refPaneCloseID, refPaneOpenTabID, refPaneFindID, refPaneSwapID, refPaneDividerID} {
				h, ok := findHitBounds(d, id)
				if !ok || h.Bounds.X < 0 || h.Bounds.Right() > float32(width) || h.Bounds.Height <= 0 || h.Bounds.Bottom() > 560 {
					t.Fatalf("missing or clipped %v at width %d for %s", id, width, lang)
				}
			}
		}
	}
}

func TestReferenceStableToolbarAcrossLanguages(t *testing.T) {
	s, d := testDriver(t)
	s.panes.Sidebar = false
	s.preferences.Language = "zh-CN"
	referenceFrame(t, d, 1250, 800)
	base, ok := findHitBounds(d, refPaneToggleID)
	if !ok {
		t.Fatal("missing reference command")
	}
	for _, locale := range []string{"en", "zh-TW", "ja", "ko"} {
		s.preferences.Language = locale
		referenceFrame(t, d, 1250, 800)
		btn, ok := findHitBounds(d, refPaneToggleID)
		if !ok || btn.Bounds != base.Bounds {
			t.Errorf("%s button=%+v base=%+v", locale, btn.Bounds, base.Bounds)
		}
	}
}

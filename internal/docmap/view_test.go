package docmap

import (
	"fmt"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"math"
	"strings"
	"testing"
)

const article = "# 导读\n\n甲\n\n## 复盘\n\n- 父\n  - 子\n    - 孙\n- 次项\n\n正文\n\n## 复盘\n\n~~~md\n# 非标题\n- 非列表\n~~~\n\n### 标题<br>续行\n\n末段\n"

func syncTest(v *View, src string, caret int) {
	v.Sync(src, "示例", markdownview.OutlineOf(src), markdownedit.Parse([]byte(src)), caret, 540, 610)
}
func TestTreeAndDuplicateHeadings(t *testing.T) {
	var v View
	syncTest(&v, article, strings.Index(article, "末段"))
	if len(v.Nodes) != 5 || v.Active != 4 || v.Nodes[4].Title != "标题 续行" {
		t.Fatalf("plain map %+v", v.Nodes)
	}
	v.Lists = true
	syncTest(&v, article, strings.Index(article, "孙"))
	if len(v.Nodes) != 9 || v.Active != 5 {
		t.Fatalf("with items: %+v, current=%d", v.Nodes, v.Active)
	}
	for i, parent := range []int{-1, 0, 1, 2, 3, 4, 2, 1, 7} {
		n := v.Nodes[i]
		if n.Parent != parent || n.Last < i || n.Last >= len(v.Nodes) {
			t.Errorf("%d parent %d want %d, last %d", i, n.Parent, parent, n.Last)
		}
	}
	if v.Nodes[2].Start >= v.Nodes[7].Start || v.Nodes[2].Title != v.Nodes[7].Title {
		t.Fatal("lost duplicate")
	}
	if v.At(strings.Index(article, "正文")) != 2 {
		t.Fatal("prose after list still belongs to list item")
	}
	if v.At(strings.Index(article, "非标题")) != 7 {
		t.Fatal("code confused with heading")
	}
}
func closePt(a, b Point) bool {
	return math.Abs(float64(a.X-b.X)) < .01 && math.Abs(float64(a.Y-b.Y)) < .01
}
func TestMapFoldFocusZoomAndBack(t *testing.T) {
	v := View{Lists: true}
	start := strings.Index(article, "甲")
	syncTest(&v, article, start)
	v.Pan(54, -16)
	at := v.Center(2)
	v.Toggle(2)
	if v.Boxes[3].Visible || !v.Boxes[7].Visible || !closePt(v.Center(2), at) {
		t.Fatal("collapsed node moved")
	}
	v.Toggle(2)
	if !v.Boxes[3].Visible || !closePt(v.Center(2), at) {
		t.Fatal("expanded node moved")
	}
	p := Point{153, 117}
	world := v.World(p)
	v.ZoomAt(p, 1.5)
	if !closePt(v.World(p), world) {
		t.Fatal("pointer drift")
	}
	v.Focus(3)
	if v.Root != 3 || v.Boxes[7].Visible || !v.Boxes[5].Visible {
		t.Fatal("focus")
	}
	v.Focus(4)
	if !v.Unfocus() || v.Root != 3 || !v.Unfocus() || v.Root != 0 || v.Unfocus() {
		t.Fatal("focus trail")
	}
	v.Remember(start, v.Nodes[7].Start)
	v.Toggle(2)
	old := v.Center(2)
	syncTest(&v, "前言\n\n"+article, strings.Index("前言\n\n"+article, "甲"))
	if !v.Collapsed[2] || !closePt(old, v.Center(2)) {
		t.Fatal("lost fold on insert")
	}
	if got, ok := v.Back(); !ok || got != start+len("前言\n\n") {
		t.Fatalf("rebased caret %d %v", got, ok)
	}
	if _, ok := v.Back(); ok {
		t.Fatal("stale back")
	}
	v.Fit()
	for i, b := range v.Boxes {
		if !b.Visible {
			continue
		}
		r := v.Rect(i)
		if r.X < 0 || r.Y < 0 || r.X+r.W > 540.1 || r.Y+r.H > 610.1 || v.Hit(v.Center(i)) != i {
			t.Fatalf("bad fit or hit node %d %+v", i, r)
		}
	}
}
func TestDocumentMapLargeAndIndependent(t *testing.T) {
	var s strings.Builder
	for i := 0; i < 1800; i++ {
		fmt.Fprintf(&s, "## Section %d\n\ntext\n\n", i)
	}
	v, other := &View{}, &View{}
	src := s.String()
	syncTest(v, src, len(src))
	syncTest(other, "# Other\n\ntext", 0)
	if len(v.Nodes) != 1801 || v.Active != 1800 || other.Active != 1 {
		t.Fatal("bad outline")
	}
	if p := v.Center(1800); p.Y < 0 || p.Y > 610 {
		t.Fatal("did not follow current heading")
	}
	for i := 2; i < len(v.Nodes); i++ {
		if v.Boxes[i].Y <= v.Boxes[i-1].Y+v.Boxes[i-1].H {
			t.Fatalf("overlap %d", i)
		}
	}
	old := other.Center(1)
	v.Focus(55)
	v.Pan(-51, 90)
	v.Style = 3
	if other.Root != 0 || other.Style != 0 || !closePt(old, other.Center(1)) {
		t.Fatal("shared state")
	}
	v.Fit()
	syncTest(v, "", 0)
	if len(v.Nodes) != 1 || v.Root != 0 || v.Active != 0 || len(v.Boxes) != 1 {
		t.Fatalf("empty state %+v", v.Nodes)
	}
}
func TestDocumentMapRebaseFoldAndDelete(t *testing.T) {
	var v View
	syncTest(&v, article, 0)
	v.Toggle(3)
	before := "## 复盘\n\n插入\n\n"
	next := strings.Replace(article, "## 复盘", before+"## 复盘", 1)
	syncTest(&v, next, 0)
	if !v.Collapsed[4] || v.Collapsed[2] || v.Collapsed[3] {
		t.Fatalf("fold jumped after insertion %v", v.Collapsed)
	}
	v.Focus(4)
	syncTest(&v, next[:strings.LastIndex(next, "## 复盘")], 0)
	if v.Root != 0 || len(v.Collapsed) != 0 {
		t.Fatal("removed branch retained")
	}
}
func TestDocumentMapSingleRootAndFollowAcrossBranches(t *testing.T) {
	const body = "# 开篇\n\n## 第一节\n\n### 子节\n\n## 第二节\n\n尾声"
	var v View
	update := func(at int) { v.Sync(body, "开篇.md", markdownview.OutlineOf(body), nil, at, 640, 560) }
	update(0)
	if v.Boxes[0].Visible || !v.Boxes[1].Visible || v.Top() != 1 || v.Cursor != 1 {
		t.Fatal("duplicate file name and article heading")
	}
	update(strings.Index(body, "子节"))
	v.Focus(2)
	if v.Root != 2 {
		t.Fatal("focus")
	}
	update(strings.Index(body, "尾声"))
	if v.Root != 0 || !v.Boxes[4].Visible || v.Representative() != 4 {
		t.Fatal("focus hid the new writing position")
	}
	v.Lists = true
	update(0)
	if v.Top() != 1 {
		t.Fatal("list visibility created redundant root")
	}
}
func TestMapAvoidsRebuildingOnBodyEdits(t *testing.T) {
	var v View
	const src = "# 标题\n\n前文\n\n## 主体\n\n正文"
	syncTest(&v, src, 0)
	before := v.Boxes
	edited := strings.Replace(src, "前文", "一段完全不同的前文", 1)
	syncTest(&v, edited, len(edited))
	if &v.Boxes[0] != &before[0] || v.Nodes[2].Start != strings.Index(edited, "##") {
		t.Fatal("body edit recomputed layout or lost offsets")
	}
}

func TestShowListBringsNewBranchesIntoView(t *testing.T) {
	const src = "# 计划\n\n## 采写\n\n### 采访\n\n- 渡口\n  - 等待第一班船抵达\n  - 渡河后的路\n"
	var v View
	render := func() {
		v.Sync(src, "计划.md", markdownview.OutlineOf(src), markdownedit.Parse([]byte(src)), 0, 430, 640)
	}
	render()
	v.Lists = true
	render()
	if len(v.Nodes) != 7 {
		t.Fatalf("nodes=%d", len(v.Nodes))
	}
	last := v.Rect(6)
	if last.X+last.W > v.Width || last.Y+last.H > v.Height || last.X < 0 || last.Y < 0 {
		t.Fatalf("enabling lists left all leaves outside canvas: %+v", last)
	}
}

func TestMapNarrowWithBothSidebars(t *testing.T) {
	const src = "# 河岸慢行计划\n\n## 清晨的渡口\n\n清晨六点\n\n### 行走路线\n\n### 采访记录\n\n- 摆渡人\n  - 第一班船的时间\n  - 涨水时的停靠点\n- 早餐摊主\n  - 老街的人流变化\n\n## 沿岸的日常\n\n### 桥下空间\n\n### 采访记录\n\n## 下一步\n\n### 资料核对\n\n### 完稿\n"
	var v View
	render := func(w, h float32) {
		v.Sync(src, "河岸慢行计划.md", markdownview.OutlineOf(src), markdownedit.Parse([]byte(src)), strings.Index(src, "清晨六点"), w, h)
	}
	render(341, 601)
	v.Lists = true
	render(341, 601)
	if len(v.Nodes) != 16 {
		t.Fatal(len(v.Nodes))
	}
	check := func() {
		t.Helper()
		lastBottom := float32(-1)
		for i := 1; i < len(v.Nodes); i++ {
			b := v.Rect(i)
			if !b.Visible || b.X < 0 || b.X+b.W > v.Width || b.Y < 0 || b.Y+b.H > v.Height || b.H < 22 || v.Hit(v.Center(i)) != i {
				t.Fatalf("non-actionable node %d %q %+v at %.2f", i, v.Nodes[i].Title, b, v.Zoom)
			}
			if lastBottom >= b.Y {
				t.Fatalf("row %d overlaps its predecessor", i)
			}
			lastBottom = b.Y + b.H
		}
	}
	check()
	at := v.Center(4)
	v.Toggle(4)
	if v.Boxes[6].Visible || !closePt(at, v.Center(4)) {
		t.Fatal("collapse lost pointer anchor")
	}
	v.Toggle(4)
	check()
	render(730, 480)
	if v.Rect(2).X <= v.Rect(1).X+v.Rect(1).W {
		t.Fatal("wide pane did not restore branching layout")
	}
	render(320, 596)
	check()
	v.Focus(4)
	if v.Root != 4 || !v.Unfocus() {
		t.Fatal("lost branch history")
	}
	check()
}

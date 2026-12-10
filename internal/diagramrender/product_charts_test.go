package diagramrender

import (
	"errors"
	"math"
	"strings"
	"testing"

	"markstack/internal/vectorrender"
)

func chartText(t *testing.T, scene vectorrender.Scene, value string) vectorrender.Op {
	t.Helper()
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Text && op.Text == value {
			return op
		}
	}
	t.Fatalf("chart has no text %q", value)
	return vectorrender.Op{}
}

func chartScene(t *testing.T, source string) vectorrender.Scene {
	t.Helper()
	scene, err := Layout(source, nil)
	if err != nil {
		t.Fatalf("Layout failed: %v\n%s", err, source)
	}
	if scene.Width <= 0 || scene.Height <= 0 || len(scene.Ops) == 0 {
		t.Fatalf("empty chart: %+v", scene)
	}
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Text && (op.At.X < 0 || op.At.X+op.Width > scene.Width+.01 || op.At.Y < 0 || op.At.Y > scene.Height) {
			t.Fatalf("label outside chart: %+v in %.1f x %.1f", op, scene.Width, scene.Height)
		}
		for _, p := range op.Points {
			if math.IsNaN(p.X) || math.IsInf(p.X, 0) || math.IsNaN(p.Y) || math.IsInf(p.Y, 0) || p.X < 0 || p.Y < 0 || p.X > scene.Width+.01 || p.Y > scene.Height+.01 {
				t.Fatalf("invalid chart geometry: %+v in %.1f x %.1f", p, scene.Width, scene.Height)
			}
		}
	}
	return scene
}

func TestProductGitGraphKeepsBranchesAndMergeParents(t *testing.T) {
	scene := chartScene(t, `gitGraph
commit id:"root"
branch feature
commit id:"feature-1"
checkout main
commit id:"main-1"
merge feature id:"merge-1" tag:"v1.0"`)
	root, feature := chartText(t, scene, "root"), chartText(t, scene, "feature-1")
	main, merge := chartText(t, scene, "main-1"), chartText(t, scene, "merge-1")
	chartText(t, scene, "main")
	chartText(t, scene, "feature")
	chartText(t, scene, "v1.0")
	if !(root.At.X < feature.At.X && feature.At.X < main.At.X && main.At.X < merge.At.X) || root.At.Y != main.At.Y || main.At.Y != merge.At.Y || feature.At.Y <= main.At.Y {
		t.Fatalf("commit order or branch lanes lost: root=%+v feature=%+v main=%+v merge=%+v", root, feature, main, merge)
	}
	fx, mx := feature.At.X+feature.Width/2, merge.At.X+merge.Width/2
	mergeParent := false
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Line && len(op.Points) >= 2 {
			a, b := op.Points[0], op.Points[len(op.Points)-1]
			mergeParent = mergeParent || math.Abs(a.X-fx) < .01 && math.Abs(b.X-mx) < .01 && a.Y != b.Y
		}
	}
	if !mergeParent {
		t.Fatal("merge has no incoming edge from the feature commit")
	}
}

func TestProductGitGraphDirections(t *testing.T) {
	for _, direction := range []string{"LR", "TB", "BT"} {
		t.Run(direction, func(t *testing.T) {
			scene := chartScene(t, "gitGraph "+direction+":\ncommit id:\"first\"\ncommit id:\"second\"")
			a, b := chartText(t, scene, "first"), chartText(t, scene, "second")
			if direction == "LR" && a.At.X >= b.At.X || direction == "TB" && a.At.Y >= b.At.Y || direction == "BT" && a.At.Y <= b.At.Y {
				t.Fatalf("git direction %s lost: %+v %+v", direction, a, b)
			}
		})
	}
}

func TestProductTimelineGroupsEventsAndSections(t *testing.T) {
	scene := chartScene(t, `timeline
title 产品演进
section 起步
2025 : 原型 : 内测
section 发布
2026 : 正式发布`)
	prototype, beta := chartText(t, scene, "原型"), chartText(t, scene, "内测")
	release := chartText(t, scene, "正式发布")
	chartText(t, scene, "产品演进")
	chartText(t, scene, "起步")
	chartText(t, scene, "发布")
	chartText(t, scene, "2025")
	chartText(t, scene, "2026")
	if prototype.At.X != beta.At.X || prototype.At.Y >= beta.At.Y || release.At.X <= prototype.At.X {
		t.Fatalf("timeline events were flattened or misordered: %+v %+v %+v", prototype, beta, release)
	}
}

func TestProductJourneyShowsScoresAndActors(t *testing.T) {
	scene := chartScene(t, `journey
title 写作旅程
section 创作
起草: 5: 作者
排版: 1: 作者, 编辑
section 交付
发布: 3: 编辑`)
	first, second, third := chartText(t, scene, "起草"), chartText(t, scene, "排版"), chartText(t, scene, "发布")
	if first.At.X >= second.At.X || second.At.X >= third.At.X {
		t.Fatal("journey task order was lost")
	}
	chartText(t, scene, "作者")
	chartText(t, scene, "编辑")
	high, low := chartText(t, scene, "5"), chartText(t, scene, "1")
	if high.At.Y >= low.At.Y {
		t.Fatal("journey satisfaction scores do not affect the plotted position")
	}
}

func TestProductXYChartUsesSeriesValues(t *testing.T) {
	scene := chartScene(t, `xychart-beta
title 销售
x-axis "季度" [Q1, Q2, Q3]
y-axis "收入" 0 --> 40
bar [10, 20, 30]
line [30, 10, 20]`)
	for _, value := range []string{"销售", "季度", "收入", "Q1", "Q2", "Q3"} {
		chartText(t, scene, value)
	}
	var bars []vectorrender.Op
	var plotted []vectorrender.Point
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Rect && op.Fill != "" && !op.Group {
			bars = append(bars, op)
		}
		if op.Kind == vectorrender.Line && len(op.Points) == 3 {
			plotted = op.Points
		}
	}
	if len(bars) != 3 || len(plotted) != 3 {
		t.Fatalf("expected three bars and one three-point series: bars=%d line=%v", len(bars), plotted)
	}
	if math.Abs(bars[0].Height*2-bars[1].Height) > .01 || math.Abs(bars[0].Height*3-bars[2].Height) > .01 {
		t.Fatalf("bar heights do not encode 10:20:30: %+v", bars)
	}
	if !(plotted[0].Y < plotted[2].Y && plotted[2].Y < plotted[1].Y) {
		t.Fatalf("line does not encode 30,10,20 with an upward y axis: %+v", plotted)
	}
}

func TestProductXYChartHorizontalAndNumericAxes(t *testing.T) {
	scene := chartScene(t, "xychart-beta horizontal\nx-axis 0 --> 10\ny-axis -10 --> 30\nbar [-10, 10, 30]\n")
	chartText(t, scene, "0")
	chartText(t, scene, "10")
	var bars []vectorrender.Op
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Rect && op.Fill != "" && !op.Group {
			bars = append(bars, op)
		}
	}
	if len(bars) != 3 || bars[0].At.Y >= bars[1].At.Y || bars[1].At.Y >= bars[2].At.Y || math.Abs(bars[1].Width*3-bars[2].Width) > .01 {
		t.Fatalf("horizontal data/ordering lost: %+v", bars)
	}
	if bars[0].At.X >= bars[1].At.X {
		t.Fatalf("negative bar should extend to the left of the zero baseline: %+v", bars)
	}
}

func TestProductQuadrantUsesUnitCoordinates(t *testing.T) {
	scene := chartScene(t, `quadrantChart
title 项目排序
x-axis 低收益 --> 高收益
y-axis 低投入 --> 高投入
quadrant-1 战略
quadrant-2 优化
quadrant-3 观察
quadrant-4 快赢
A: [0.25, 0.75]
B: [0.75, 0.25]`)
	a, b := chartText(t, scene, "A"), chartText(t, scene, "B")
	if a.At.X >= b.At.X || a.At.Y >= b.At.Y {
		t.Fatalf("quadrant coordinates do not increase rightwards/upwards: %+v %+v", a, b)
	}
	q1, q2 := chartText(t, scene, "战略"), chartText(t, scene, "优化")
	q3, q4 := chartText(t, scene, "观察"), chartText(t, scene, "快赢")
	if q1.At.X <= q2.At.X || q1.At.Y != q2.At.Y || q3.At.Y <= q2.At.Y || q4.At.X <= q3.At.X {
		t.Fatalf("quadrant numbering/order lost: %+v %+v %+v %+v", q1, q2, q3, q4)
	}
}

func TestProductChartsRejectMalformedAndOversizedData(t *testing.T) {
	for _, source := range []string{
		"gitGraph\ncheckout missing", "gitGraph\ncommit id:\"same\"\ncommit id:\"same\"", "gitGraph\ncommit\nmerge main",
		"timeline\n: orphan event", "timeline\n2026 :", "journey\nTask: 6: A", "journey\nTask: NaN: A",
		"xychart-beta\nx-axis [A, B]\nbar [1]", "xychart-beta\nline [NaN, 2]", "xychart-beta\ny-axis 10 --> 0\nbar [1, 2]",
		"xychart-beta\nbar [1,]", "quadrantChart\nA: [0, 1,]",
		"quadrantChart\nA: [2, 0.5]", "quadrantChart\nA: [NaN, 0]", "quadrantChart\nA: [0, 1, 2]",
		"timeline\n" + strings.Repeat("2026 : event\n", 129),
		"gitGraph\n" + strings.Repeat("commit\n", 129),
	} {
		if scene, err := Layout(source, nil); !errors.Is(err, ErrUnsupported) || len(scene.Ops) != 0 {
			t.Errorf("accepted invalid chart %.100q: err=%v ops=%d", source, err, len(scene.Ops))
		}
	}
}

func TestProductLongChartLabelsStayInBounds(t *testing.T) {
	period := strings.Repeat("漫长阶段", 10)
	branch := strings.Repeat("分支名称", 7)
	for _, source := range []string{
		"timeline\n" + period + " : 事件",
		"gitGraph TB:\ncommit\nbranch \"" + branch + "\"\ncommit",
	} {
		chartScene(t, source)
	}

	scene := chartScene(t, "journey\n"+strings.Repeat("段落排版", 24)+": 5: 作者")
	score := chartText(t, scene, "5")
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Rect && !op.Group && score.At.Y <= op.At.Y+op.Height+8 {
			t.Fatal("long wrapped task label overlaps the satisfaction plot")
		}
	}
}

func TestProductXYChartExtremeFiniteAxes(t *testing.T) {
	scene := chartScene(t, "xychart-beta\nx-axis 0 --> 1e308\ny-axis 0 --> 1e308\nline [0, 5e307, 1e308]")
	chartText(t, scene, "5e+307")
	chartText(t, scene, "1e+308")
	for _, op := range scene.Ops {
		if strings.Contains(op.Text, "Inf") || strings.Contains(op.Text, "NaN") {
			t.Fatalf("finite axis overflowed during interpolation: %+v", op)
		}
	}
}

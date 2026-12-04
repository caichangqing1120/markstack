package diagramrender

import (
	"errors"
	"strings"
	"testing"

	"markstack/internal/vectorrender"
)

func TestFlowchartDirectionsAndShapes(t *testing.T) {
	for _, direction := range []string{"TD", "TB", "LR", "RL"} {
		t.Run(direction, func(t *testing.T) {
			scene, err := Layout("flowchart "+direction+"\nA[开始] -->|yes| B(Check) -.-> C{Decision}\nC --> A", nil)
			if err != nil {
				t.Fatal(err)
			}
			var nodes []vectorrender.Op
			var arrows, lines, dashed int
			for _, op := range scene.Ops {
				switch {
				case op.Kind == vectorrender.Rect || op.Kind == vectorrender.Polygon && op.Size > 0:
					nodes = append(nodes, op)
				case op.Kind == vectorrender.Polygon:
					arrows++
				case op.Kind == vectorrender.Line:
					lines++
					if op.Dashed {
						dashed++
					}
				}
			}
			if len(nodes) != 3 || nodes[0].Radius != 0 || nodes[1].Radius == 0 || nodes[2].Kind != vectorrender.Polygon || arrows != 3 || lines != 3 || dashed != 1 {
				t.Fatalf("nodes=%v arrows=%d lines=%d dashed=%d", nodes, arrows, lines, dashed)
			}
			first, last := nodes[0].At, nodes[2].At
			if direction == "LR" && first.X >= last.X || direction == "RL" && first.X <= last.X || (direction == "TD" || direction == "TB") && first.Y >= last.Y {
				t.Fatalf("wrong rank direction: %v → %v", first, last)
			}
			if !strings.Contains(scene.SVG("Flow", false), ">yes</text>") {
				t.Fatal("edge label missing")
			}
		})
	}
}

func TestCoffeeOrderSequence(t *testing.T) {
	input := `sequenceDiagram
autonumber
actor 顾客 as 顾客 🚀
participant 门店 as ☕ 咖啡小程序
participant 订单
participant 支付
participant 库存
participant 通知
顾客->>+门店: 下单<br />拿铁
activate 订单
门店->>订单: 创建订单
alt 支付成功 ✅
Note over 订单,支付: 第一行<br/>第二行<br>第三行
订单-->>+支付: 确认支付
opt 有优惠
订单->>订单: 应用活动折扣并核对订单金额
end
支付-->>-订单: <script>alert(1)</script> & ok
else 支付失败
Note right of 订单: 需要重新支付
end
deactivate 订单
par 预扣库存
订单->>库存: 确认可用数量
and 发送通知
门店->>通知: 通知制作
end
门店->>-顾客: 完成
Note left of 顾客: 可以取餐`
	scene, err := Layout(input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if scene.Width < 760 || scene.Width > 1050 || scene.Height < 500 {
		t.Fatalf("unexpected sequence dimensions %.1f × %.1f", scene.Width, scene.Height)
	}
	var frames, bars, dividers int
	for _, op := range scene.Ops {
		switch {
		case op.Kind == vectorrender.Line && len(op.Points) == 5 && op.Points[0] == op.Points[4]:
			if op.Dashed {
				t.Fatal("fragment must have a solid outline")
			}
			frames++
		case op.Kind == vectorrender.Rect && op.Width == 8:
			if op.Dashed || op.Height <= 0 {
				t.Fatalf("invalid activation bar: %+v", op)
			}
			bars++
		case op.Kind == vectorrender.Line && op.Dashed && len(op.Points) == 2 && op.Points[0].Y == op.Points[1].Y:
			dividers++
		}
		if op.Kind == vectorrender.Text && (op.At.X < 0 || op.At.X+op.Width > scene.Width || strings.Contains(op.Text, "&lt;")) {
			t.Fatalf("out-of-bounds or pre-escaped text: %+v", op)
		}
	}
	if frames != 3 || bars != 3 || dividers != 4 {
		t.Fatalf("frames=%d bars=%d dashed horizontals=%d", frames, bars, dividers)
	}
	svg := scene.SVG("咖啡", false)
	for _, text := range []string{"☕ 咖啡小程序", "顾客 🚀", "1. 下单 · 拿铁", "8. 完成", "alt", "opt", "par", "支付成功 ✅", "第一行", "第二行", "第三行", "&lt;script&gt;alert(1)&lt;/script&gt; &amp; ok"} {
		if !strings.Contains(svg, text) {
			t.Errorf("SVG missing %q", text)
		}
	}
}

func TestSequenceFragmentPairing(t *testing.T) {
	for _, body := range []string{
		"alt 未结束\nA->>B: x", "opt 未结束\nA->>B: x", "end", "alt x\nend\nend",
		"par x\nopt y\nand z\nend\nend", "alt x\nand y\nend", "else x", "opt x\noption y\nend",
		"par x\ncritical y\nend", "Note over A,B,C: x", "activate A B",
	} {
		if _, err := Layout("sequenceDiagram\n"+body, nil); !errors.Is(err, ErrUnsupported) {
			t.Errorf("accepted %q: %v", body, err)
		}
	}
	scene, err := Layout("sequenceDiagram\nrect rgb(20, 30, 40)\nloop retry\ncritical verify\nA->>B: check\noption not ready\nbreak cancel\nB-->>A: stop\nend\nend\nend\nend", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"rect", "loop", "critical", "not ready", "break"} {
		if !strings.Contains(scene.SVG("", false), ">"+label+"</text>") {
			t.Errorf("missing %s", label)
		}
	}
	edgeNotes, err := Layout("sequenceDiagram\nparticipant A\nparticipant B\nNote left of A: 左侧边界注释内容\nA->>B: ping\nNote right of B: 右侧超长边界注释内容", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range edgeNotes.Ops {
		if op.Kind == vectorrender.Rect && (op.At.X < 0 || op.At.X+op.Width > edgeNotes.Width) {
			t.Fatalf("edge note overflows diagram bounds: rect=%+v width=%v", op, edgeNotes.Width)
		}
	}
}

func TestFlowchartExtendedShapes(t *testing.T) {
	scene, err := Layout(`flowchart LR
A([胶囊]) ==> B[(数据库)] --> C((圆形)) --> D[["子程序<br/>🚀"]]`, nil)
	if err != nil {
		t.Fatal(err)
	}
	var minStroke, maxStroke float64
	for _, op := range scene.Ops {
		if op.Kind != vectorrender.Line {
			continue
		}
		if minStroke == 0 || op.Size < minStroke {
			minStroke = op.Size
		}
		if op.Size > maxStroke {
			maxStroke = op.Size
		}
	}
	if maxStroke <= minStroke || minStroke == 0 {
		t.Fatalf("thick arrow has no wider stroke: min=%v max=%v", minStroke, maxStroke)
	}
	for _, label := range []string{"胶囊", "数据库", "圆形", "子程序", "🚀"} {
		if !strings.Contains(scene.SVG("", false), ">"+label+"</text>") {
			t.Errorf("missing %q", label)
		}
	}
	for _, input := range []string{"A([x)", "A[(x]", "A((x)", "A[[x]", "A[broken", "subgraph X"} {
		if _, err := Layout("graph LR\n"+input, nil); !errors.Is(err, ErrUnsupported) {
			t.Errorf("accepted %q: %v", input, err)
		}
	}
}

func TestFlowchartSubgraphsUserWorkflow(t *testing.T) {
	input := `flowchart TD
    A["一个模糊的想法"] --> B

    subgraph S1["第一步：把问题问清楚"]
        B["为谁解决什么问题"] --> C["定义可衡量的成功标准"]
        C --> D["明确时间、资源与边界"]
    end

    D --> E

    subgraph S2["第二步：用最小成本验证"]
        E["找出最关键的假设"] --> F["制作最小可用原型"]
        F --> G["收集真实用户反馈"]
        G --> H{"关键假设成立？"}
        H -->|否| I["根据证据调整方案"]
        I --> E
    end

    H -->|是| J

    subgraph S3["第三步：把成果交付出去"]
        J["完善核心功能与异常处理"] --> K["检查质量与验收标准"]
        K --> L{"达到交付要求？"}
        L -->|否| J
        L -->|是| M["发布并观察实际效果"]
    end`
	scene, err := Layout(input, nil)
	if err != nil {
		t.Fatalf("subgraph flowchart failed: %v", err)
	}
	var groups []vectorrender.Op
	var texts []string
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Rect && op.Group {
			groups = append(groups, op)
		}
		if op.Kind == vectorrender.Text {
			texts = append(texts, op.Text)
			if op.At.X < 0 || op.At.X+op.Width > scene.Width || op.At.Y < 0 || op.At.Y > scene.Height {
				t.Fatalf("text out of bounds: %+v scene=%.1fx%.1f", op, scene.Width, scene.Height)
			}
		}
		if op.Kind == vectorrender.Rect {
			if op.At.X < 0 || op.At.X+op.Width > scene.Width || op.At.Y < 0 || op.At.Y+op.Height > scene.Height {
				t.Fatalf("rect out of bounds: %+v scene=%.1fx%.1f", op, scene.Width, scene.Height)
			}
		}
	}
	if len(groups) != 3 {
		t.Fatalf("groups=%d, want 3", len(groups))
	}
	for i := range groups {
		for j := i + 1; j < len(groups); j++ {
			a, b := groups[i], groups[j]
			if a.At.X < b.At.X+b.Width && a.At.X+a.Width > b.At.X && a.At.Y < b.At.Y+b.Height && a.At.Y+a.Height > b.At.Y {
				t.Fatalf("subgraph boxes overlap: %+v vs %+v", a, b)
			}
		}
	}
	svg := scene.SVG("Workflow", false)
	for _, want := range []string{
		"第一步：把问题问清楚", "第二步：用最小成本验证", "第三步：把成果交付出去",
		"一个模糊的想法", "为谁解决什么问题", "定义可衡量的成功标准", "明确时间、资源与边界",
		"找出最关键的假设", "制作最小可用原型", "收集真实用户反馈", "关键假设成立？", "根据证据调整方案",
		"完善核心功能与异常处理", "检查质量与验收标准", "达到交付要求？", "发布并观察实际效果",
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG missing %q (texts=%v)", want, texts)
		}
	}
}

func TestFlowchartExtendedSyntax(t *testing.T) {
	scene, err := Layout(`flowchart BT
    style S1 fill:#eee
    classDef cls fill:#fff
    subgraph S1["外层"]
        subgraph S2["内层"]
            step-1{{双边}}:::cls -- 传递 --> step-2[/输入/]
        end
    end
    step-2 & step-1 ==> Z(((完成)))`, nil)
	if err != nil {
		t.Fatalf("extended flowchart failed: %v", err)
	}
	var groups int
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Rect && op.Group {
			groups++
		}
	}
	if groups != 2 {
		t.Fatalf("nested groups=%d, want 2", groups)
	}
	svg := scene.SVG("", false)
	for _, want := range []string{"外层", "内层", "双边", "传递", "输入", "完成"} {
		if !strings.Contains(svg, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"subgraph A\nA-->B", "end\nA-->B"} {
		if _, err := Layout("flowchart TD\n"+bad, nil); !errors.Is(err, ErrUnsupported) {
			t.Errorf("accepted malformed subgraph %q: %v", bad, err)
		}
	}
}

func TestDiagramLabelUnicode(t *testing.T) {
	if !vectorrender.ValidLabel("咖啡 ☕🚀✅\U0010FFFD") {
		t.Fatal("rejected printable Unicode")
	}
	for _, label := range []string{"\x00", "\x1f", "\x7f", "\u0080", "\u009f", "\ufdd0", "\ufdef", "\ufffe", "\U0001FFFF", "\U0010FFFF", "\xed\xa0\x80", "\xff"} {
		if vectorrender.ValidLabel(label) {
			t.Errorf("accepted invalid label %q", label)
		}
	}
}

func TestSequenceAndFallback(t *testing.T) {
	input := "sequenceDiagram\nparticipant A as 客户端\nparticipant B as Server\nA->>B: request\nB-->>A: <script>alert(1)</script>\nA->>A: retry"
	scene, err := Layout(input, nil)
	if err != nil || scene.Height < 200 {
		t.Fatalf("sequence: %+v %v", scene, err)
	}
	svg := scene.SVG("Sequence", false)
	if !strings.Contains(svg, ">客户端</text>") || strings.Contains(svg, "<script>") || !strings.Contains(svg, "&lt;script&gt;") || strings.Count(svg, "stroke-dasharray") != 3 {
		t.Fatalf("missing lifelines or escaped labels: %s", svg)
	}
	for _, input := range []string{"pie\nA : 1", "gantt\ntitle example", "flowchart LR\nA -->|broken B", "graph TD\nA[broken", "sequenceDiagram\nA=>B: unsupported", "graph LR\nsubgraph X"} {
		if scene, err := Layout(input, nil); err == nil || len(scene.Ops) != 0 {
			t.Errorf("unexpected rendering of %q", input)
		}
	}
}

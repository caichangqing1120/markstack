package diagramrender

import (
	"bytes"
	"strings"
	"testing"
)

func TestExtendedMermaidDiagramTypes(t *testing.T) {
	cases := []struct {
		name, src, wantSVG, wantFill string
	}{
		{
			name: "stateDiagram-v2",
			src: "stateDiagram-v2\n" +
				"[*] --> 草稿\n" +
				"state 审核中 {\n" +
				"  初审 --> 终审 : 通过\n" +
				"}\n" +
				"草稿 --> 审核中 : 提交\n" +
				"审核中 --> [*]\n",
			wantSVG: "初审",
		},
		{
			name: "classDiagram",
			src: "classDiagram\n" +
				"class Document {\n" +
				"  +string Path\n" +
				"  +Save() error\n" +
				"}\n" +
				"Document <|-- MarkdownDoc : extends\n",
			wantSVG: "MarkdownDoc",
		},
		{
			name: "erDiagram",
			src: "erDiagram\n" +
				"USER ||--o{ DOCUMENT : owns\n" +
				"DOCUMENT {\n" +
				"  string id PK\n" +
				"  string title\n" +
				"}\n",
			wantSVG: "DOCUMENT",
		},
		{
			name: "pie",
			src: "pie showData\n" +
				"title 语言占比\n" +
				`"Go" : 65` + "\n" +
				`"中文文档" : 35` + "\n",
			wantSVG:  "65.0%",
			wantFill: "#3b82f6",
		},
		{
			name: "mindmap",
			src: "mindmap\n" +
				"  root((墨栈核心))\n" +
				"    原生引擎\n" +
				"      Go 1.26\n" +
				"      Viva GPU\n" +
				"    知识图谱\n" +
				"      双链分析\n",
			wantSVG:  "墨栈核心",
			wantFill: "#dbeafe",
		},
		{
			name: "gantt",
			src: "gantt\n" +
				"  title 旗舰发布排期\n" +
				"  dateFormat YYYY-MM-DD\n" +
				"  section 研发阶段\n" +
				"  知识图谱 :done, g1, 2026-01-01, 5d\n" +
				"  多章成书 :active, g2, after g1, 4d\n" +
				"  无头验收 :crit, g3, after g2, 2d\n",
			wantSVG:  "多章成书",
			wantFill: "#60a5fa",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scene, err := Layout(tc.src, nil)
			if err != nil {
				t.Fatalf("Layout(%s) failed: %v", tc.name, err)
			}
			if scene.Width <= 0 || scene.Height <= 0 || len(scene.Ops) == 0 {
				t.Fatalf("invalid empty scene: %+v", scene)
			}
			svg := scene.SVG(tc.name, false)
			if !strings.Contains(svg, tc.wantSVG) {
				t.Fatalf("SVG missing %q:\n%s", tc.wantSVG, svg)
			}
			if tc.wantFill != "" && !strings.Contains(svg, tc.wantFill) {
				t.Fatalf("SVG missing color %q:\n%s", tc.wantFill, svg)
			}
			pngBytes, w, h, err := scene.PNG(2)
			if err != nil {
				t.Fatalf("scene.PNG failed: %v", err)
			}
			if w <= 0 || h <= 0 || !bytes.HasPrefix(pngBytes, []byte{0x89, 'P', 'N', 'G'}) {
				t.Fatalf("invalid PNG output dims=%dx%d len=%d", w, h, len(pngBytes))
			}
		})
	}

	// Malformed inputs must fail cleanly with ErrUnsupported for AI auto-retry.
	for _, bad := range []string{
		"pie\n\"A\" : -5\n",
		"stateDiagram-v2\nstate A {\n",
		"erDiagram\nA -- B\n",
		"classDiagram\n",
		"mindmap\n",
		"gantt\nsection A\nInvalidRowWithoutColon\n",
	} {
		if _, err := Layout(bad, nil); err == nil {
			t.Errorf("expected ErrUnsupported for malformed %q", bad)
		}
	}
}

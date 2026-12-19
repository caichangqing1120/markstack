package diagramrender

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"markstack/internal/vectorrender"
)

func TestSequencePagesPreserveNestedEventsAndParticipants(t *testing.T) {
	var body strings.Builder
	body.WriteString("sequenceDiagram\nautonumber\nactor A as Client\nparticipant B as Queue\nparticipant C as Worker\nparticipant D as Storage\nparticipant E as Logger\nparticipant F as Service\nactivate B\nalt ready\nA->>B: request01\nelse busy\npar capture\nloop repeat\n")
	for i := 2; i <= 25; i++ {
		fmt.Fprintf(&body, "B->>C: request%02d\n", i)
	}
	body.WriteString("end\nand archive\nopt keep\nNote over C,D: 这是备注<br/>第二行\nC->>C: request26\nC-->>A: request27\nend\nend\nend\ndeactivate B\n")
	pages := SequencePages(body.String(), nil, 820, 628, 685)
	if len(pages) < 2 || len(pages) > 5 {
		t.Fatalf("unexpected page count %d", len(pages))
	}
	var labels []string
	continued := false
	for i, scene := range pages {
		if scene.Height > 685 || i == 0 && scene.Height > 628 || scene.Width > 820 {
			t.Fatalf("page %d exceeded limits %.1f × %.1f", i, scene.Width, scene.Height)
		}
		var lines []string
		active := false
		for _, op := range scene.Ops {
			if op.Kind == vectorrender.Text {
				lines = append(lines, op.Text)
				if strings.Contains(op.Text, "request") {
					labels = append(labels, op.Text)
				}
				if op.At.X < 0 || op.At.X+op.Width > scene.Width+.1 || op.At.Y < 0 || op.At.Y > scene.Height {
					t.Fatalf("clipped label %+v", op)
				}
			}
			if op.Kind == vectorrender.Rect && op.Width == 8 {
				active = true
			}
		}
		text := strings.Join(lines, "/")
		for _, name := range []string{"Client", "Queue", "Worker", "Storage", "Logger", "Service"} {
			if strings.Count(text, name) != 1 {
				t.Fatalf("participant %s lost on page %d: %s", name, i, text)
			}
		}
		if !active {
			t.Fatalf("missing activation on page %d", i)
		}
		if i > 0 && strings.Contains(text, "repeat") {
			continued = true
			for _, word := range []string{"alt", "busy", "par", "loop"} {
				if !strings.Contains(text, word) {
					t.Fatalf("missing active context %q on %d", word, i)
				}
			}
		}
	}
	if !continued || len(labels) != 27 {
		t.Fatalf("continued=%t labels=%v", continued, labels)
	}
	for i, l := range labels {
		if l != fmt.Sprintf("%d. request%02d", i+1, i+1) {
			t.Fatal("message loss, duplication or reordering", labels)
		}
	}
}

func TestSequenceContinuationDrawsLabelsOverActivations(t *testing.T) {
	body := "sequenceDiagram\nA->>+B: open\ncritical Enter\nB->>C: first\noption Recovery\nloop Check\n" + strings.Repeat("B->>C: retry\n", 30) + "end\nend\nB-->>-A: close\n"
	pages := SequencePages(body, nil, 750, 600, 600)
	if len(pages) < 2 {
		t.Fatal("expected continuation")
	}
	sawBranch := false
	for _, page := range pages[1:] {
		labelSeen := false
		for _, op := range page.Ops {
			if op.Kind == vectorrender.Text && (op.Text == "Recovery" || strings.Contains(op.Text, "critical")) {
				labelSeen = true
				if op.Text == "Recovery" {
					sawBranch = true
					if !op.Label {
						t.Error("branch text needs a background over lifelines")
					}
				}
			}
			if labelSeen && op.Kind == vectorrender.Rect && op.Width == 8 {
				t.Error("activation bar painted over a continuation caption")
			}
		}
	}
	if !sawBranch {
		t.Error("missing continuation branch")
	}
}

func TestSequencePagesRejectInvalidOrImpossibleBounds(t *testing.T) {
	for _, body := range []string{"sequenceDiagram\nalt x\nA->>B: broken", "flowchart LR\nA --> B", "sequenceDiagram\nA->>B: " + strings.Repeat("好", 155), "sequenceDiagram\n" + strings.Repeat("A->>B: ok\n", 600)} {
		if pages := SequencePages(body, nil, 120, 180, 180); len(pages) > 0 {
			t.Fatalf("partial result for unsafe split: %d", len(pages))
		}
	}
	if len(SequencePages("sequenceDiagram\nA->>B: ok", nil, 500, math.NaN(), 500)) > 0 {
		t.Fatal("invalid size")
	}
}

func TestSequencePagesKeepWideFragmentInsideParticipantSpan(t *testing.T) {
	src := "sequenceDiagram\nparticipant A\nparticipant B\nparticipant C\nparticipant D\nparticipant E\nparticipant F\nloop This condition can use the space to its left\nE->>F: send\nend\n"
	parts := SequencePages(src, nil, 510, 800, 800)
	if len(parts) != 1 || parts[0].Width > 510 {
		t.Fatalf("wide frame wasted the space on the left: %d", len(parts))
	}
}

func TestSequencePagesSixLanesOnNarrowPaper(t *testing.T) {
	var body strings.Builder
	body.WriteString("sequenceDiagram\nautonumber\nactor A as 用户\nparticipant B as 前端应用\nparticipant C as 服务入口\nparticipant D as 数据库\nparticipant E as 检查服务\nparticipant F as 日志系统\nalt 准备就绪\n")
	for range 4 {
		body.WriteString("A->>B: 登录校验\nB->>C: 获取可访问列表\nC->>D: 查询状态\nD->>E: 提交日志\nE->>E: 验证消息编号\nE->>F: 写入结果\nF-->>A: 返回数据\n")
	}
	body.WriteString("end\n")
	pages := SequencePages(body.String(), nil, 465, 545, 650)
	if len(pages) == 0 || len(pages) > 10 {
		t.Fatalf("6 participants on narrow sheet: %d pages", len(pages))
	}
	n := 0
	for i, page := range pages {
		if page.Width > 465 || page.Height > 650 || i == 0 && page.Height > 545 {
			t.Fatal("overfull part", i)
		}
		for _, op := range page.Ops {
			if op.Kind == vectorrender.Text && strings.HasPrefix(op.Text, fmt.Sprintf("%d. ", n+1)) {
				n++
			}
		}
	}
	if n != 28 {
		t.Fatal("lost message number", n)
	}
}

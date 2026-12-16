package diagramrender

import (
	"errors"
	"strings"
	"testing"
)

func TestMermaidDiagnosticKeepsOriginalLine(t *testing.T) {
	for _, tc := range []struct {
		source string
		line   int
		reason string
	}{
		{"%% header\r\n\r\nflowchart XX\r\nA --> B", 3, "direction"},
		{"%% header\nsequenceDiagram\n\n A->>B: ok\n A->>B", 5, "sequence"},
		{"sequenceDiagram\nloop 重试\n A->>B: 继续", 2, "end"},
		{"flowchart TD\n%% comment\n  A --> B\n  B -->", 4, "flow"},
		{"flowchart LR\n A[开始 --> B[结束]", 2, "bracket"},
		{"flowchart TD\n\n subgraph A[流程]\n n1 --> n2", 3, "end"},
		{"pie\n\n  \"结束\" : 2\n BAD", 4, "statement"},
		{"\nunsupportedChart\n A", 2, "header"},
	} {
		_, err := Layout(tc.source, nil)
		var d *Diagnostic
		if !errors.Is(err, ErrUnsupported) || !errors.As(err, &d) || d.Line != tc.line || d.Reason != tc.reason {
			t.Errorf("%q: got %v, want %d %s", tc.source, err, tc.line, tc.reason)
		}
		if err != nil && strings.Contains(err.Error(), "BAD") {
			t.Fatal("error includes document text")
		}
	}
	if _, err := Layout("flowchart TD\n A[\"示例 [括号] -->\"] --> B[正常]", nil); err != nil {
		t.Fatalf("quoted label: %v", err)
	}
}

package command

import (
	"fmt"
	"strconv"
	"strings"
)

func MermaidTemplate(id, newline string) (string, bool) {
	var body string
	switch id {
	case "mermaid-flowchart":
		return "flowchart TD" + newline + "    A[Start] --> B[End]", true
	case "mermaid-sequence":
		return "sequenceDiagram" + newline + "    Alice->>Bob: Hello", true
	case "mermaid-state":
		return "stateDiagram-v2" + newline + "    [*] --> Draft" + newline + "    Draft --> Ready", true
	case "mermaid-class":
		return "classDiagram" + newline + "    class Document {" + newline + "        +string Title" + newline + "    }", true
	case "mermaid-er":
		return "erDiagram" + newline + "    NOTE ||--o{ TAG : has", true
	case "mermaid-pie":
		return "pie title Focus Distribution" + newline + `    "Writing" : 70` + newline + `    "Review" : 30`, true
	case "mermaid-mindmap":
		body = "mindmap\n  root((写作计划))\n    初稿\n      结构\n      内容\n    审阅"
	case "mermaid-gantt":
		body = "gantt\n  title 写作排期\n  dateFormat YYYY-MM-DD\n  section 初稿\n  写作 :a1, 2026-01-01, 5d\n  审阅 :a2, after a1, 2d"
	case "mermaid-gitgraph":
		body = "gitGraph\n  commit id:\"开始\"\n  branch draft\n  checkout draft\n  commit id:\"初稿\"\n  checkout main\n  merge draft"
	case "mermaid-timeline":
		body = "timeline\n  title 写作历程\n  section 初稿\n  2026 : 计划 : 写作\n  2027 : 审阅"
	case "mermaid-journey":
		body = "journey\n  title 写作旅程\n  section 初稿\n  计划: 4: 作者\n  审阅: 3: 作者, 编辑"
	case "mermaid-xychart":
		body = "xychart-beta\n  title \"写作进度\"\n  x-axis [周一, 周二, 周三]\n  y-axis \"字数\" 0 --> 1200\n  bar [300, 600, 1000]\n  line [300, 700, 1100]"
	case "mermaid-quadrant":
		body = "quadrantChart\n  title 优先级\n  x-axis 低投入 --> 高投入\n  y-axis 低影响 --> 高影响\n  quadrant-1 计划\n  quadrant-2 优先\n  quadrant-3 暂缓\n  quadrant-4 分工\n  初稿: [0.35, 0.75]"
	default:
		return "", false
	}
	return strings.ReplaceAll(body, "\n", newline), true
}

func BuildTable(local func(string, string) string, rows, columns int, newline string) string {
	colLabel := "Col"
	if local != nil {
		colLabel = local("列", "Col")
	}
	var table strings.Builder
	for row := 0; row < rows+1; row++ {
		if row > 0 {
			table.WriteString(newline)
		}
		table.WriteByte('|')
		for column := range columns {
			switch row {
			case 0:
				fmt.Fprintf(&table, " %s %d |", colLabel, column+1)
			case 1:
				table.WriteString(" --- |")
			default:
				table.WriteString("   |")
			}
		}
	}
	return table.String()
}

func NextFootnoteNumber(source string) int {
	maxNum := 0
	for i := 0; i+3 < len(source); i++ {
		if source[i] != '[' || source[i+1] != '^' {
			continue
		}
		j := i + 2
		if j >= len(source) || source[j] < '1' || source[j] > '9' {
			continue
		}
		for j < len(source) && source[j] >= '0' && source[j] <= '9' {
			j++
		}
		if j < len(source) && source[j] == ']' {
			if n, err := strconv.Atoi(source[i+2 : j]); err == nil && n > maxNum {
				maxNum = n
			}
			i = j
		}
	}
	return maxNum + 1
}

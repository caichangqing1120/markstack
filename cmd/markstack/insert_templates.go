package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/icons"
)

type slashCommandSpec struct {
	id                  string
	label, en, keywords string
	syntax              string
	icon                gfx.Icon
}

var slashCommands = []slashCommandSpec{
	{id: "table", label: "表格", en: "Table", keywords: "table grid", syntax: "| |", icon: icons.Table},
	{id: "code", label: "代码块", en: "Code Block", keywords: "code fence", syntax: "```", icon: icons.SquareCode},
	{id: "quote", label: "引用", en: "Quote", keywords: "quote blockquote", syntax: ">", icon: icons.Quote},
	{id: "task", label: "任务列表", en: "Task List", keywords: "task todo checklist", syntax: "- [ ]", icon: icons.ListTodo},
	{id: "rule", label: "水平分割线", en: "Horizontal Rule", keywords: "rule horizontal divider hr", syntax: "---", icon: icons.SeparatorHorizontal},
	{id: "image", label: "本地图片", en: "Local Image", keywords: "image picture photo img", syntax: "![]()", icon: icons.Image},
	{id: "h1", label: "一级标题", en: "Heading 1", keywords: "h1 heading title #", syntax: "#", icon: icons.Type},
	{id: "h2", label: "二级标题", en: "Heading 2", keywords: "h2 heading ##", syntax: "##", icon: icons.Type},
	{id: "h3", label: "三级标题", en: "Heading 3", keywords: "h3 heading ###", syntax: "###", icon: icons.Type},
	{id: "math", label: "公式块", en: "Math Block", keywords: "math latex formula equation $$", syntax: "$$", icon: icons.Sigma},
	{id: "callout", label: "提示框", en: "Callout", keywords: "callout note tip alert warning", syntax: "[!NOTE]", icon: icons.Info},
	{id: "footnote", label: "脚注", en: "Footnote", keywords: "footnote reference note [^1]", syntax: "[^1]", icon: icons.Pilcrow},
	{id: "frontmatter", label: "YAML 属性", en: "Front Matter", keywords: "yaml frontmatter metadata tags", syntax: "---", icon: icons.FileText},
	{id: "mermaid-flowchart", label: "Mermaid 流程图", en: "Mermaid Flowchart", keywords: "mermaid flowchart graph diagram", syntax: "flowchart", icon: icons.Workflow},
	{id: "mermaid-sequence", label: "Mermaid 时序图", en: "Mermaid Sequence Diagram", keywords: "mermaid sequence diagram", syntax: "sequence", icon: icons.Workflow},
	{id: "mermaid-state", label: "Mermaid 状态图", en: "Mermaid State Diagram", keywords: "mermaid state diagram", syntax: "state", icon: icons.Workflow},
	{id: "mermaid-class", label: "Mermaid 类图", en: "Mermaid Class Diagram", keywords: "mermaid class diagram uml", syntax: "class", icon: icons.Workflow},
	{id: "mermaid-er", label: "Mermaid ER 图", en: "Mermaid ER Diagram", keywords: "mermaid er entity database", syntax: "erDiagram", icon: icons.Workflow},
	{id: "mermaid-pie", label: "Mermaid 饼图", en: "Mermaid Pie Chart", keywords: "mermaid pie chart ratio", syntax: "pie", icon: icons.Workflow},
	{id: "mermaid-mindmap", label: "Mermaid 思维导图", en: "Mermaid Mindmap", keywords: "mermaid mindmap mind map", syntax: "mindmap", icon: icons.Workflow},
	{id: "mermaid-gantt", label: "Mermaid 甘特图", en: "Mermaid Gantt Chart", keywords: "mermaid gantt schedule", syntax: "gantt", icon: icons.Workflow},
	{id: "mermaid-gitgraph", label: "Mermaid Git 分支图", en: "Mermaid Git Graph", keywords: "mermaid gitgraph branch commit merge", syntax: "gitGraph", icon: icons.Workflow},
	{id: "mermaid-timeline", label: "Mermaid 时间线", en: "Mermaid Timeline", keywords: "mermaid timeline history", syntax: "timeline", icon: icons.Workflow},
	{id: "mermaid-journey", label: "Mermaid 旅程图", en: "Mermaid User Journey", keywords: "mermaid journey score actors", syntax: "journey", icon: icons.Workflow},
	{id: "mermaid-xychart", label: "Mermaid XY 图", en: "Mermaid XY Chart", keywords: "mermaid xychart bar line chart", syntax: "xychart-beta", icon: icons.Workflow},
	{id: "mermaid-quadrant", label: "Mermaid 象限图", en: "Mermaid Quadrant Chart", keywords: "mermaid quadrant quadrantchart matrix", syntax: "quadrantChart", icon: icons.Workflow},
	{id: "bullet", label: "无序列表", en: "Bullet List", keywords: "bullet list ul", syntax: "- ", icon: icons.List},
	{id: "ordered", label: "有序列表", en: "Ordered List", keywords: "ordered list ol 1.", syntax: "1.", icon: icons.ListOrdered},
	{id: "toc", label: "内容目录", en: "Contents [TOC]", keywords: "toc contents outline directory", syntax: "[TOC]", icon: icons.ListTree},
}

func mermaidTemplateForSlashID(id, newline string) (string, bool) {
	if command, ok := mermaidCommandForSlashID(id); ok {
		return mermaidTemplateBody(command, newline)
	}
	var body string
	switch id {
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

func mermaidTemplateBody(command formatCommand, newline string) (string, bool) {
	switch command {
	case cmdFlowchart:
		return "flowchart TD" + newline + "    A[Start] --> B[End]", true
	case cmdSequence:
		return "sequenceDiagram" + newline + "    Alice->>Bob: Hello", true
	case cmdStateDiagram:
		return "stateDiagram-v2" + newline + "    [*] --> Draft" + newline + "    Draft --> Ready", true
	case cmdClassDiagram:
		return "classDiagram" + newline + "    class Document {" + newline + "        +string Title" + newline + "    }", true
	case cmdERDiagram:
		return "erDiagram" + newline + "    NOTE ||--o{ TAG : has", true
	case cmdPieChart:
		return "pie title Focus Distribution" + newline + `    "Writing" : 70` + newline + `    "Review" : 30`, true
	default:
		return "", false
	}
}

func mermaidCommandForSlashID(id string) (formatCommand, bool) {
	switch id {
	case "mermaid-flowchart":
		return cmdFlowchart, true
	case "mermaid-sequence":
		return cmdSequence, true
	case "mermaid-state":
		return cmdStateDiagram, true
	case "mermaid-class":
		return cmdClassDiagram, true
	case "mermaid-er":
		return cmdERDiagram, true
	case "mermaid-pie":
		return cmdPieChart, true
	default:
		return 0, false
	}
}

func buildMarkdownTable(local func(string, string) string, rows, columns int, newline string) string {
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

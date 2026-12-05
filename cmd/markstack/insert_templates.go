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
	{id: "bullet", label: "无序列表", en: "Bullet List", keywords: "bullet list ul", syntax: "- ", icon: icons.List},
	{id: "ordered", label: "有序列表", en: "Ordered List", keywords: "ordered list ol 1.", syntax: "1.", icon: icons.ListOrdered},
	{id: "toc", label: "内容目录", en: "Contents [TOC]", keywords: "toc contents outline directory", syntax: "[TOC]", icon: icons.ListTree},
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

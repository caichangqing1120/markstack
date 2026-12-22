package command

import (
	"strings"

	"markstack/internal/i18n"
)

type SlashSection uint8

const (
	basic SlashSection = iota
	lists
	media
	technical
)

func (sec SlashSection) Title(locale i18n.Locale) string {
	switch sec {
	case basic:
		return i18n.Legacy(locale, "基础排版", "Basic Blocks")
	case lists:
		return i18n.Legacy(locale, "列表与引用", "Lists & Quotes")
	case media:
		return i18n.Legacy(locale, "表格与媒体", "Tables & Media")
	default:
		return i18n.Legacy(locale, "公式与图表", "Math & Diagrams")
	}
}

type SlashItem struct {
	ID, Label, EN, Syntax string
	Section               SlashSection
	keywords              string
	slot                  int
}

// Menu order and stable action slots intentionally differ. Grouping is fixed
// at definition time so filtering never rescans a second list of IDs.
var slashMenu = [...]SlashItem{
	{slot: 6, Section: basic, ID: "h1", Label: "一级标题", EN: "Heading 1", keywords: "h1 heading title #", Syntax: "#"},
	{slot: 7, Section: basic, ID: "h2", Label: "二级标题", EN: "Heading 2", keywords: "h2 heading ##", Syntax: "##"},
	{slot: 8, Section: basic, ID: "h3", Label: "三级标题", EN: "Heading 3", keywords: "h3 heading ###", Syntax: "###"},
	{slot: 1, Section: basic, ID: "code", Label: "代码块", EN: "Code Block", keywords: "code fence", Syntax: "```"},
	{slot: 4, Section: basic, ID: "rule", Label: "水平分割线", EN: "Horizontal Rule", keywords: "rule horizontal divider hr", Syntax: "---"},
	{slot: 28, Section: basic, ID: "toc", Label: "内容目录", EN: "Contents [TOC]", keywords: "toc contents outline directory", Syntax: "[TOC]"},
	{slot: 12, Section: basic, ID: "frontmatter", Label: "YAML 属性", EN: "Front Matter", keywords: "yaml frontmatter metadata tags", Syntax: "---"},
	{slot: 26, Section: lists, ID: "bullet", Label: "无序列表", EN: "Bullet List", keywords: "bullet list ul", Syntax: "- "},
	{slot: 27, Section: lists, ID: "ordered", Label: "有序列表", EN: "Ordered List", keywords: "ordered list ol 1.", Syntax: "1."},
	{slot: 3, Section: lists, ID: "task", Label: "任务列表", EN: "Task List", keywords: "task todo checklist", Syntax: "- [ ]"},
	{slot: 2, Section: lists, ID: "quote", Label: "引用", EN: "Quote", keywords: "quote blockquote", Syntax: ">"},
	{slot: 10, Section: lists, ID: "callout", Label: "提示框", EN: "Callout", keywords: "callout note tip alert warning", Syntax: "[!NOTE]"},
	{slot: 11, Section: lists, ID: "footnote", Label: "脚注", EN: "Footnote", keywords: "footnote reference note [^1]", Syntax: "[^1]"},
	{slot: 0, Section: media, ID: "table", Label: "表格", EN: "Table", keywords: "table grid", Syntax: "| |"},
	{slot: 5, Section: media, ID: "image", Label: "本地图片", EN: "Local Image", keywords: "image picture photo img", Syntax: "![]()"},
	{slot: 9, Section: technical, ID: "math", Label: "公式块", EN: "Math Block", keywords: "math latex formula equation $$", Syntax: "$$"},
	{slot: 13, Section: technical, ID: "mermaid-flowchart", Label: "Mermaid 流程图", EN: "Mermaid Flowchart", keywords: "mermaid flowchart graph diagram", Syntax: "flowchart"},
	{slot: 14, Section: technical, ID: "mermaid-sequence", Label: "Mermaid 时序图", EN: "Mermaid Sequence Diagram", keywords: "mermaid sequence diagram", Syntax: "sequence"},
	{slot: 15, Section: technical, ID: "mermaid-state", Label: "Mermaid 状态图", EN: "Mermaid State Diagram", keywords: "mermaid state diagram", Syntax: "state"},
	{slot: 16, Section: technical, ID: "mermaid-class", Label: "Mermaid 类图", EN: "Mermaid Class Diagram", keywords: "mermaid class diagram uml", Syntax: "class"},
	{slot: 17, Section: technical, ID: "mermaid-er", Label: "Mermaid ER 图", EN: "Mermaid ER Diagram", keywords: "mermaid er entity database", Syntax: "erDiagram"},
	{slot: 18, Section: technical, ID: "mermaid-pie", Label: "Mermaid 饼图", EN: "Mermaid Pie Chart", keywords: "mermaid pie chart ratio", Syntax: "pie"},
	{slot: 19, Section: technical, ID: "mermaid-mindmap", Label: "Mermaid 思维导图", EN: "Mermaid Mindmap", keywords: "mermaid mindmap mind map", Syntax: "mindmap"},
	{slot: 20, Section: technical, ID: "mermaid-gantt", Label: "Mermaid 甘特图", EN: "Mermaid Gantt Chart", keywords: "mermaid gantt schedule", Syntax: "gantt"},
	{slot: 21, Section: technical, ID: "mermaid-gitgraph", Label: "Mermaid Git 分支图", EN: "Mermaid Git Graph", keywords: "mermaid gitgraph branch commit merge", Syntax: "gitGraph"},
	{slot: 22, Section: technical, ID: "mermaid-timeline", Label: "Mermaid 时间线", EN: "Mermaid Timeline", keywords: "mermaid timeline history", Syntax: "timeline"},
	{slot: 23, Section: technical, ID: "mermaid-journey", Label: "Mermaid 旅程图", EN: "Mermaid User Journey", keywords: "mermaid journey score actors", Syntax: "journey"},
	{slot: 24, Section: technical, ID: "mermaid-xychart", Label: "Mermaid XY 图", EN: "Mermaid XY Chart", keywords: "mermaid xychart bar line chart", Syntax: "xychart-beta"},
	{slot: 25, Section: technical, ID: "mermaid-quadrant", Label: "Mermaid 象限图", EN: "Mermaid Quadrant Chart", keywords: "mermaid quadrant quadrantchart matrix", Syntax: "quadrantChart"},
}

const SlashCount = len(slashMenu)
const SlashAI = -1

var slashBySlot = func() [SlashCount]*SlashItem {
	var slots [SlashCount]*SlashItem
	for i := range slashMenu {
		slots[slashMenu[i].slot] = &slashMenu[i]
	}
	return slots
}()

func SlashAt(slot int) SlashItem {
	if slot < 0 || slot >= SlashCount {
		return SlashItem{Section: technical}
	}
	return *slashBySlot[slot]
}

func SlashMatches(query string) []int {
	query = strings.ToLower(strings.TrimSpace(query))
	order := make([]int, 0, SlashCount)
	for _, cmd := range slashMenu {
		if query == "" || strings.Contains(cmd.Label, query) || strings.Contains(strings.ToLower(cmd.EN), query) || strings.Contains(cmd.keywords, query) || strings.Contains(strings.ToLower(cmd.Syntax), query) {
			order = append(order, cmd.slot)
		}
	}
	return order
}

func SlashPreview(command int, locale i18n.Locale) string {
	if command == SlashAI {
		return i18n.Legacy(locale, "选择文字，让 AI 帮你改写与续写。", "Select text to rewrite or continue with AI.")
	}
	if command < 0 || command >= SlashCount {
		return ""
	}
	if body, ok := MermaidTemplate(SlashAt(command).ID, "\n"); ok {
		return "```mermaid\n" + body + "\n```"
	}
	title := i18n.Legacy(locale, "标题示例", "Sample heading")
	body := i18n.Legacy(locale, "在这里开始写作，保留你的思路。", "Start writing here and keep your ideas flowing.")
	item := i18n.Legacy(locale, "列表项目", "List item")
	switch SlashAt(command).ID {
	case "h1":
		return "# " + title
	case "h2":
		return "## " + title
	case "h3":
		return "### " + title
	case "code":
		return "```go\nfmt.Println(\"Hello\")\n```"
	case "bullet":
		return "- " + item + "\n- " + item
	case "ordered":
		return "1. " + item + "\n2. " + item
	case "task":
		return "- [ ] " + item + "\n- [x] " + item
	case "quote":
		return "> " + body
	case "callout":
		return "> [!NOTE]\n> " + body
	case "rule":
		return body + "\n\n---\n\n" + body
	case "toc":
		return "# " + title + "\n\n[TOC]"
	case "frontmatter":
		return "---\ntitle: " + title + "\ntags: []\n---"
	case "math":
		return "$$\nE = mc^2\n$$"
	case "footnote":
		return body + "[^1]\n\n[^1]: " + i18n.Legacy(locale, "补充说明。", "Additional detail.")
	case "image":
		return i18n.Legacy(locale, "选择一张本地图片后，图片会显示在文档中。", "Choose a local image to show it in your document.")
	}
	return body
}

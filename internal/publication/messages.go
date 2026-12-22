package publication

import (
	"fmt"
	"strings"

	"markstack/internal/i18n"
)

func (issue Issue) Title(locale i18n.Locale) string {
	switch issue.Kind {
	case "wide-table":
		return i18n.Legacy(locale, "表格过宽", "Wide table")
	case "diagram-text":
		return i18n.Legacy(locale, "图表文字小于 8 磅", "Diagram text below 8 pt")
	case "wide-code":
		return i18n.Legacy(locale, "代码行过长", "Long code lines")
	case "orphan-line":
		return i18n.Legacy(locale, "跨页孤行", "Isolated lines")
	case "orphan-heading":
		return i18n.Legacy(locale, "页末标题落单", "Stranded headings")
	case "glyph":
		return i18n.Legacy(locale, "字体缺字", "Missing glyphs")
	case "punctuation":
		return i18n.Legacy(locale, "重复标点", "Repeated punctuation")
	case "task":
		return i18n.Legacy(locale, "未完成的待办", "Open tasks")
	case "missing":
		return i18n.Legacy(locale, "缺少本地图片", "Missing images")
	case "pending":
		return i18n.Legacy(locale, "待上传的图片", "Pending uploads")
	}
	return i18n.Legacy(locale, issue.ZH, issue.EN)
}

func (issue Issue) Location(locale i18n.Locale) string {
	if issue.Page > 0 && strings.HasPrefix(issue.Kind, "orphan-") {
		return fmt.Sprintf(i18n.Legacy(locale, "第 %d 页", "Page %d"), issue.Page)
	}
	if issue.Line > 0 {
		return fmt.Sprintf("L%d", issue.Line)
	}
	if issue.Page > 0 {
		return fmt.Sprintf(i18n.Legacy(locale, "第 %d 页", "Page %d"), issue.Page)
	}
	return ""
}

func (issue Issue) Advice(locale i18n.Locale) string {
	switch issue.Kind {
	case "diagram-text":
		return i18n.Legacy(locale, "请将图表按阶段拆分，或改用更大的纸张。缩小页边距也能给图表留出更多空间。", "Split the diagram into stages, choose larger paper or reduce margins.")
	case "wide-table":
		return i18n.Legacy(locale, "缩短列名，或将表格拆成共享首列的几张表。", "Shorten column names or divide the table into smaller tables with a shared first column.")
	case "missing", "image":
		return i18n.Legacy(locale, "打开文内图片，核对文件路径和授权目录。可自动查找同名图片或手动重连。", "Open Article images to check folders and paths. Find matching files automatically or reconnect manually.")
	case "remote", "pending":
		return i18n.Legacy(locale, "检查图片地址和访问权限，确认发布渠道能加载图片。", "Check the image URL and permissions. Verify that the destination can load it.")
	case "task", "placeholder":
		return i18n.Legacy(locale, "请核对待办或占位文字，确认哪些内容可以发布。", "Review open tasks and placeholders to decide what is ready for publication.")
	case "link", "footnote":
		return i18n.Legacy(locale, "请核对目标地址、标题锚点或脚注定义。", "Check the destination, heading anchor or footnote definition.")
	case "diagram", "math", "fence":
		return i18n.Legacy(locale, "请核对原文语法和结束标记，修正后重新检查。", "Check the syntax and closing markers in the source, then run preflight again.")
	case "glyph":
		return i18n.Legacy(locale, "请换用包含该字符的导出字体，或在原文中改用文字说明。", "Choose an export font containing this character or spell it out in the source.")
	case "orphan-heading", "orphan-line":
		return i18n.Legacy(locale, "请调整正文大小、段落长度或页边距，再检查分页。", "Adjust the body size, paragraph length or margins and check page breaks again.")
	case "punctuation":
		return i18n.Legacy(locale, "打开完整文档并切换到可编辑模式，核对标点后再修改。", "Open the full document in edit mode and check the punctuation before changing it.")
	default:
		return i18n.Legacy(locale, "请定位到原文检查这一项，修改后重新打开预览。", "Review this item in the source, then reopen the preview after editing.")
	}
}

func (m DiagramMeasurement) Outcome(locale i18n.Locale) string {
	layout := i18n.Legacy(locale, "纵向", "Portrait")
	if m.Landscape {
		layout = i18n.Legacy(locale, "横向", "Landscape")
	}
	if m.Last > m.First {
		layout += fmt.Sprintf(i18n.Legacy(locale, " · %d 页", " · %d pages"), m.Last-m.First+1)
	}
	return DiagramPoints(m.Pt) + " · " + layout
}

func (r *ProofFindings) BlockLines(block, index int) int {
	if index < 0 || index >= len(r.Proof.Pages) {
		return 0
	}
	lines := make(map[int]bool)
	for _, op := range r.Proof.Pages[index] {
		if op.Block == block && !op.Running && (op.Text != "" || op.Image != "" || op.Scene != nil) {
			lines[int(op.Y*2)] = true
		}
	}
	return len(lines)
}

func (r *ProofFindings) BlockLineSummary(locale i18n.Locale, block, index int) string {
	var counts []string
	for i := index; i < min(index+2, len(r.Proof.Pages)); i++ {
		lines := r.BlockLines(block, i)
		if lines == 1 {
			counts = append(counts, fmt.Sprintf(i18n.Legacy(locale, "第 %d 页 1 行", "Page %d · 1 line"), i+1))
		} else if lines > 1 {
			counts = append(counts, fmt.Sprintf(i18n.Legacy(locale, "第 %d 页 %d 行", "Page %d · %d lines"), i+1, lines))
		}
	}
	return strings.Join(counts, "  /  ")
}

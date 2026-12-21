package main

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/publication"
)

var publicationLocate = controlTree.ID(page, "publication-locate")
var publicationCodepoints = controlTree.ID(page, "publication-codepoints")

func (p *publicationPanel) paintCodepointPreview(s *model, c *gfx.Canvas, pal colors, box ui.Rect, character rune) {
	width := min(float32(484), box.Width-40)
	card := ui.Rect{X: box.X + (box.Width-width)/2, Y: box.Y + (box.Height-212)/2, Width: width, Height: 212}
	c.RoundedBorder(card, radiusLG, 1, pal.border, pal.elevated)
	area := card.Inset(gfx.All(18))
	title := s.local("PDF 无法直接显示部分字符", "Some characters cannot be printed directly")
	repairLabel(c, ui.Rect{X: area.X, Y: area.Y, Width: area.Width, Height: 24}, title, pal.textSize(15), pal.ink, gfx.WeightSemibold)
	example := fmt.Sprintf("%c   →   [U+%04X]", character, character)
	repairLabel(c, ui.Rect{X: area.X, Y: area.Y + 32, Width: area.Width, Height: 28}, example, pal.textSize(16), pal.accent, gfx.WeightSemibold)
	hint := s.local("可在本次 PDF 中用 Unicode 编号表示这类字符。预览后再决定是否导出，原稿会保留。", "Use Unicode labels for these characters in this PDF. Preview the result before exporting. Your source is preserved.")
	style := gfx.TextStyle{Size: pal.textSize(13), Color: pal.inkSecondary}
	for i, line := range c.WrapLinesStyle(nil, hint, style, area.Width, 3, nil) {
		c.Label(line, ui.Rect{X: area.X, Y: area.Y + 67 + float32(i)*21, Width: area.Width, Height: 21}, style)
	}
	label := s.local("预览兼容版", "Preview with labels")
	paintStyledButton(c, publicationCodepoints, label, label+" · "+example+" · "+hint, gfx.Icon{}, ui.Rect{X: area.X, Y: area.Bottom() - 32, Width: min(area.Width, 184), Height: 32}, btnPrimary, false, false, pal, func() {
		if err := p.verifySource(s); err != nil {
			p.message = err.Error()
			return
		}
		p.applied = &appliedRepair{previous: p.applied, layout: p.request.repairs, page: p.page, scroll: p.scroll}
		p.request.repairs.CodepointLabels = true
		p.start(s, p.request)
		s.invalidator.Invalidate()
	})
}

func manualAdvice(s *model, issue publication.Issue) string {
	local := s.local
	switch issue.Kind {
	case "diagram-text":
		return local("请将图表按阶段拆分，或改用更大的纸张。缩小页边距也能给图表留出更多空间。", "Split the diagram into stages, choose larger paper or reduce margins.")
	case "wide-table":
		return local("缩短列名，或将表格拆成共享首列的几张表。", "Shorten column names or divide the table into smaller tables with a shared first column.")
	case "missing", "image":
		return local("打开文内图片，核对文件路径和授权目录。可自动查找同名图片或手动重连。", "Open Article images to check folders and paths. Find matching files automatically or reconnect manually.")
	case "remote", "pending":
		return local("检查图片地址和访问权限，确认发布渠道能加载图片。", "Check the image URL and permissions. Verify that the destination can load it.")
	case "task", "placeholder":
		return local("请核对待办或占位文字，确认哪些内容可以发布。", "Review open tasks and placeholders to decide what is ready for publication.")
	case "link", "footnote":
		return local("请核对目标地址、标题锚点或脚注定义。", "Check the destination, heading anchor or footnote definition.")
	case "diagram", "math", "fence":
		return local("请核对原文语法和结束标记，修正后重新检查。", "Check the syntax and closing markers in the source, then run preflight again.")
	case "glyph":
		return local("请换用包含该字符的导出字体，或在原文中改用文字说明。", "Choose an export font containing this character or spell it out in the source.")
	case "orphan-heading", "orphan-line":
		return local("请调整正文大小、段落长度或页边距，再检查分页。", "Adjust the body size, paragraph length or margins and check page breaks again.")
	case "punctuation":
		return local("打开完整文档并切换到可编辑模式，核对标点后再修改。", "Open the full document in edit mode and check the punctuation before changing it.")
	default:
		return local("请定位到原文检查这一项，修改后重新打开预览。", "Review this item in the source, then reopen the preview after editing.")
	}
}

// Guidance is entirely local. These items have no safe layout action for
// either a model or the local planner, so never start a provider request.
func (review *publicationRepair) paintGuidance(s *model, p *publicationPanel, c *gfx.Canvas, pal colors, header, body, side ui.Rect) {
	local := s.local
	repairLabel(c, ui.Rect{X: header.X + 108, Y: header.Y, Width: header.Width - 108, Height: 32}, local("处理建议", "Review guidance"), pal.textSize(15), pal.ink, gfx.WeightSemibold)
	title := fmt.Sprintf(local("需要手动检查 · %d 项", "Manual checks · %d"), len(review.changes))
	repairLabel(c, ui.Rect{X: side.X, Y: side.Y, Width: side.Width, Height: 32}, title, pal.textSize(14), pal.ink, gfx.WeightSemibold)
	rows := ui.Rect{X: side.X, Y: side.Y + 40, Width: side.Width, Height: max(0, side.Height-40)}
	p.issueBounds = rows
	p.issueExtent = max(0, float32(len(review.changes))*repairRowHeight-rows.Height)
	review.scroll = min(review.scroll, p.issueExtent)
	c.Clip(rows)
	for i := int(review.scroll / repairRowHeight); i < len(review.changes); i++ {
		row := ui.Rect{X: rows.X, Y: rows.Y + float32(i)*repairRowHeight - review.scroll, Width: rows.Width - 4, Height: repairRowHeight - 3}
		if row.Y >= rows.Bottom() {
			break
		}
		item := review.changes[i].issue
		id := publicationRepairRows.At(i)
		if review.active == i {
			c.Rounded(row, radiusMD, pal.selected)
		} else if c.Hovered() == id || c.FocusVisible() == id {
			c.Rounded(row, radiusMD, pal.hover)
		}
		label := review.changes[i].name(s)
		where := issueLocation(s, item)
		repairLabel(c, ui.Rect{X: row.X + 9, Y: row.Y + 3, Width: row.Width - 18, Height: 24}, label, pal.textSize(12), pal.ink, gfx.WeightMedium)
		repairLabel(c, ui.Rect{X: row.X + 9, Y: row.Y + 27, Width: row.Width - 18, Height: 20}, where, pal.textSize(11), pal.muted, gfx.WeightRegular)
		c.HitWithOptions(id, row, label+" "+where, gfx.HitOptions{Role: gfx.RoleButton, Selected: review.active == i, Hint: manualAdvice(s, item)})
		if c.Clicked(id) {
			review.active = i
			s.invalidator.Invalidate()
		}
	}
	c.Unclip()
	paintRepairScroll(c, rows, review.scroll, p.issueExtent, pal)
	issue := review.changes[review.active].issue
	card := body.Inset(gfx.All(22))
	card.Height = min(card.Height, 244)
	card.Width = min(card.Width, 555)
	card.X = body.X + (body.Width-card.Width)/2
	card.Y = body.Y + (body.Height-card.Height)/2
	c.RoundedBorder(card, radiusLG, 1, pal.border, pal.elevated)
	area := card.Inset(gfx.All(18))
	caption := review.changes[review.active].name(s)
	if issue.DiagramPt > 0 {
		caption += " · " + publication.DiagramPoints(issue.DiagramPt)
	}
	repairLabel(c, ui.Rect{X: area.X, Y: area.Y, Width: area.Width, Height: 30}, caption, pal.textSize(16), pal.ink, gfx.WeightSemibold)
	advice := manualAdvice(s, issue)
	if review.comparison != nil && review.comparison.trial.outsideProof(review.changes[review.active]) ||
		issue.Kind == "diagram-text" && p.result.proof.Truncated && p.result.diagrams[issue.Block].Pt == 0 {
		advice = local("超出预览范围，无法确认", "Beyond the preview · Unverified")
	}
	style := gfx.TextStyle{Size: pal.textSize(13), Color: pal.inkSecondary}
	for i, line := range c.WrapLinesStyle(nil, advice, style, area.Width, 5, nil) {
		c.Label(line, ui.Rect{X: area.X, Y: area.Y + 40 + float32(i)*22, Width: area.Width, Height: 22}, style)
	}
	caption = local("定位原文", "Go to source")
	image := isImageFinding(issue)
	if image {
		caption = local("文内图片", "Article images")
	}
	disabled := p.request.offset < 0 || issue.Start < 0 || p.request.rich
	if image {
		disabled = !p.canOpenImageFinding(s, issue)
	}
	paintStyledButton(c, publicationLocate, caption, caption+" · "+advice, gfx.Icon{}, ui.Rect{X: area.X, Y: area.Bottom() - 32, Width: min(area.Width, 155), Height: 32}, btnPrimary, false, disabled, pal, func() {
		if image {
			p.openImageFinding(s, issue)
			return
		}
		p.jump(s, issue.Start)
	})
	if !p.open {
		return
	}
	info := local("这些问题需要手动处理，查看原因和下一步", "These findings need your input. See what to do next.")
	if s.ai.aiEnabled() {
		info = local("AI 无法自动修复这些项目，请按建议手动检查", "AI cannot fix these items automatically. Review the guidance for each one.")
	}
	repairLabel(c, ui.Rect{X: body.X + 17, Y: body.Bottom() + 10, Width: side.Right() - body.X - 18, Height: 32}, info, pal.textSize(12), pal.inkSecondary, gfx.WeightMedium)
}

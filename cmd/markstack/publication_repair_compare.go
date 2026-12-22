package main

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/exportpdf"
	"markstack/internal/publication"
)

// The same paragraph can land on a different sheet after reflow. Follow its
// proof ID rather than comparing unrelated text at the old page number.
func repairPage(result *publicationResult, issue publication.Issue) int {
	pages := result.proof.Pages
	if len(pages) == 0 {
		return -1
	}
	target := min(len(pages)-1, max(0, issue.Page-1))
	if issue.Block <= 0 {
		return target
	}
	for dist := 0; dist < len(pages); dist++ {
		for _, i := range []int{target + dist, target - dist} {
			if i < 0 || i >= len(pages) {
				continue
			}
			for _, op := range pages[i] {
				if !op.Running && op.Block == issue.Block && (op.Text != "" || op.Image != "" || op.Scene != nil) {
					return i
				}
			}
		}
	}
	return -1
}

func (review *publicationRepair) paintComparison(s *model, p *publicationPanel, c *gfx.Canvas, pal colors, box ui.Rect, wide bool) {
	local := s.local
	if !review.ready() {
		msg := local("正在重新排版和检查…", "Reflowing and checking…")
		switch {
		case review.plan.ready != nil:
			msg = local("AI 正在分析排版…", "AI is analyzing the layout…")
		case review.err != nil:
			msg = local("无法预览此方案，请返回并刷新", "Cannot preview these fixes. Go back and refresh.")
		case review.skippedAll:
			msg = local("AI 跳过了全部建议，可试用本地修复", "AI skipped all changes. Try local fixes.")
		case review.render.ready == nil:
			msg = local("勾选建议即可查看效果", "Select a change to preview it")
		}
		c.LabelCenter(ellipsize(c, msg, box.Width-24, pal.textSize(14)), box, gfx.TextStyle{Size: pal.textSize(14), Color: pal.inkSecondary})
		return
	}
	change := review.changes[review.active]
	afterInk := pal.success
	if !change.selected {
		afterInk = pal.inkSecondary
	} else if review.trial.pending(change) {
		afterInk = pal.warning
	}
	before, after := &p.result, &review.trial.result
	oldPage, oldEnd := repairRange(before, change.issue)
	newPage, newEnd := repairRange(after, change.issue)
	showPages := p.options.Target == publication.PDF && oldPage >= 0 && newPage >= 0
	a, b := review.excerpts(s, p, change, oldPage, newPage)
	content := box.Inset(gfx.All(14))
	review.detailExtent = 0
	if showPages {
		review.paintParts(s, p, c, pal, &content)
		if !review.ready() {
			return
		}
		oldPage = min(oldPage+review.part, oldEnd)
		newPage = min(newPage+review.part, newEnd)
		diffHeight := min(float32(102), content.Height*.29)
		left := content
		left.Height -= diffHeight + 12
		right := left
		both := wide && review.view == 0
		if both {
			left.Width = (content.Width - 14) / 2
			right.X = left.Right() + 14
			right.Width = left.Width
		}
		if both || review.view == 1 {
			p.paintComparisonPage(s, c, pal, left, before, oldPage, change.issue.Block, local("修复前", "Before"), pal.danger)
		}
		if both || review.view != 1 {
			p.paintComparisonPage(s, c, pal, right, after, newPage, change.issue.Block, local("修复后", "After"), afterInk)
		}
		content.Y = left.Bottom() + 12
		content.Height = diffHeight
	} else {
		content.Width = min(content.Width, 680)
		content.X = box.X + (box.Width-content.Width)/2
		content.Height = min(content.Height, 212)
		content.Y = box.Y + (box.Height-content.Height)/2
	}
	c.RoundedBorder(content, radiusMD, 1, pal.border, pal.elevated)
	row := content.Inset(gfx.All(7))
	row.Height /= 2
	for i, value := range []string{a, b} {
		caption, tint := local("修复前", "Before"), pal.danger
		if i == 1 {
			caption, tint = local("修复后", "After"), afterInk
		}
		tag := ui.Rect{X: row.X + 4, Y: row.Y + (row.Height-24)/2, Width: 64, Height: 24}
		c.Rounded(tag, radiusSM, tint.WithAlpha(.09))
		c.LabelCenter(caption, tag, gfx.TextStyle{Size: pal.textSize(11.5), Color: tint, Weight: gfx.WeightSemibold})
		body := ui.Rect{X: tag.Right() + 12, Y: row.Y, Width: row.Width - 90, Height: row.Height}
		repairLabel(c, body, value, pal.textSize(13), pal.ink, gfx.WeightMedium)
		row.Y += row.Height
	}
}

func (p *publicationPanel) paintComparisonPage(s *model, c *gfx.Canvas, pal colors, box ui.Rect, result *publicationResult, index, block int, caption string, tint ui.Color) {
	proof := &result.proof
	if index < 0 || index >= len(proof.Pages) || proof.Width <= 0 || proof.Height <= 0 {
		return
	}
	header := ui.Rect{X: box.X, Y: box.Y, Width: box.Width, Height: 24}
	c.LabelCenter(fmt.Sprintf("%s  ·  %d / %d", caption, index+1, proof.TotalPages), header, gfx.TextStyle{Size: pal.textSize(12), Weight: gfx.WeightSemibold, Color: tint})
	width, height := proof.PageSize(index)
	viewport := ui.Rect{X: box.X, Y: header.Bottom() + 6, Width: box.Width, Height: box.Height - 31}
	if viewport.Height <= 0 {
		return
	}
	scale := box.Width / float32(width)
	review := p.repair
	if !review.detail {
		scale = min(scale, viewport.Height/float32(height))
	}
	if scale <= 0 {
		return
	}
	w, h := float32(width)*scale, float32(height)*scale
	extent := max(0, h-viewport.Height)
	review.detailExtent = max(review.detailExtent, extent)
	offset := review.detailPosition * extent
	sheet := ui.Rect{X: box.X + (box.Width-w)/2, Y: viewport.Y + max(0, (viewport.Height-h)/2) - offset, Width: w, Height: h}
	c.Clip(viewport)
	p.paintProofPage(s, c, viewport, sheet, result, index, block, tint)
	paintRepairScroll(c, viewport, offset, extent, pal)
	c.Unclip()
}

// Keep the changed punctuation visible even when it is far into a long line.
func excerptAt(src string, at, end int) string {
	if at < 0 || at > end || end > len(src) {
		return ""
	}
	a, b := at, end
	for i := 0; i < 8 && a > 0; i++ {
		r, size := utf8.DecodeLastRuneInString(src[:a])
		if r == '\n' || r == '\r' {
			break
		}
		a -= size
	}
	for i := 0; i < 12 && b < len(src); i++ {
		r, size := utf8.DecodeRuneInString(src[b:])
		if r == '\n' || r == '\r' {
			break
		}
		b += size
	}
	return strings.TrimSpace(src[a:b])
}

func (review *publicationRepair) excerpts(s *model, p *publicationPanel, change repairChange, oldPage, newPage int) (string, string) {
	issue := change.issue
	if !change.selected {
		if change.needsVerification() && review.manual[issue.Block] {
			return issue.Title(s.effectiveLocale()), s.local("需手动调整（已排除）", "Needs review · Excluded")
		}
		if change.added {
			return issue.Title(s.effectiveLocale()), s.local("复检新增，勾选后再调整", "New finding. Select to adjust.")
		}
		return issue.Title(s.effectiveLocale()), s.local("未选择", "Not selected")
	}
	if review.trial.outsideProof(change) || change.needsVerification() && (oldPage < 0 || newPage < 0) {
		return issue.Title(s.effectiveLocale()), s.local("超出预览范围，无法确认", "Beyond the preview · Unverified")
	}
	if review.trial.pending(change) {
		if issue.Kind == "wide-table" {
			return issue.Title(s.effectiveLocale()), issue.Advice(s.effectiveLocale())
		}
		if issue.Kind == "diagram-text" {
			if change.orientation == exportpdf.DiagramAuto {
				return publication.DiagramPoints(issue.DiagramPt), s.local("试排仍小于 8 磅，请拆分图表或换用更大纸张", "Still below 8 pt. Split the diagram or use larger paper.")
			}
			return publication.DiagramPoints(issue.DiagramPt), s.local("仍小于 8 磅，请换方向或拆图", "Below 8 pt. Try another orientation or split.")
		}
		if issue.Kind == "orphan-heading" {
			return issue.Title(s.effectiveLocale()), fmt.Sprintf(s.local("第 %d 页仍无法同页排下，请调整标题或版式", "Page %d still has no room. Adjust the heading or layout."), newPage+1)
		}
		return issue.Title(s.effectiveLocale()), fmt.Sprintf(s.local("第 %d 页仍有孤行，请调整段落或版式", "Isolated line on page %d. Adjust the paragraph or layout."), newPage+1)
	}
	switch issue.Kind {
	case "diagram-text":
		return p.result.diagrams[issue.Block].Outcome(s.effectiveLocale()), review.trial.result.diagrams[issue.Block].Outcome(s.effectiveLocale())
	case "wide-table":
		format := s.local("%d 列 · 每列 %.1f mm", "%d columns · %.1f mm each")
		old, newTable := p.result.proof.Tables[issue.Block], review.trial.result.proof.Tables[issue.Block]
		return fmt.Sprintf(format, old.Columns, old.ColumnWidth), fmt.Sprintf(format, newTable.Columns, newTable.ColumnWidth)
	case "punctuation":
		start := issue.Start
		for _, patch := range review.trial.patches {
			if patch.Start >= issue.Start {
				break
			}
			start += len(patch.Text) - (patch.End - patch.Start)
		}
		return excerptAt(p.request.source, issue.Start, issue.End), excerptAt(review.trial.source, start, start+len(issue.Replacement))
	case "glyph":
		return fmt.Sprintf(s.local("%c  ·  字体缺少 U+%04X", "%c  ·  Missing U+%04X"), issue.Number, issue.Number), fmt.Sprintf(s.local("PDF 中显示为 %s", "Shown as %s in PDF"), exportpdf.KeyLabel(rune(issue.Number)))
	case "wide-code":
		return fmt.Sprintf(s.local("%d 行代码过长", "%d long code lines"), change.count), change.description(s)
	case "orphan-heading":
		return fmt.Sprintf(s.local("第 %d 页末仅有标题", "Heading at foot of page %d"), oldPage+1), fmt.Sprintf(s.local("标题与后续内容同在第 %d 页", "Heading and content together on page %d"), newPage+1)
	default:
		return blockLineSummary(s, &p.result, issue.Block, oldPage), blockLineSummary(s, &review.trial.result, issue.Block, newPage)
	}
}

func proofBlockLines(r *publicationResult, block, index int) int {
	if index < 0 || index >= len(r.proof.Pages) {
		return 0
	}
	lines := make(map[int]bool)
	for _, op := range r.proof.Pages[index] {
		if op.Block == block && !op.Running && (op.Text != "" || op.Image != "" || op.Scene != nil) {
			lines[int(op.Y*2)] = true
		}
	}
	return len(lines)
}

func blockLineSummary(s *model, r *publicationResult, block, index int) string {
	var counts []string
	for i := index; i < min(index+2, len(r.proof.Pages)); i++ {
		lines := proofBlockLines(r, block, i)
		if lines == 1 {
			counts = append(counts, fmt.Sprintf(s.local("第 %d 页 1 行", "Page %d · 1 line"), i+1))
		} else if lines > 1 {
			counts = append(counts, fmt.Sprintf(s.local("第 %d 页 %d 行", "Page %d · %d lines"), i+1, lines))
		}
	}
	return strings.Join(counts, "  /  ")
}

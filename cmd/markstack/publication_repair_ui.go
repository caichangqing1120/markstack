package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/exportpdf"
	"markstack/internal/icons"
	"markstack/internal/publication"
)

var (
	publicationDetail       = controlTree.ID(page, "publication-detail")
	publicationRepairCancel = controlTree.ID(page, "publication-repair-cancel")
	publicationRepairApply  = controlTree.ID(page, "publication-repair-apply")
	publicationRepairAll    = controlTree.ID(page, "publication-repair-all")
	publicationRepairRetry  = controlTree.ID(page, "publication-repair-retry")
	publicationRepairRows   = controlTree.Sub(page, controlTree.Name("publication-repair-rows"))
	publicationRepairSelect = controlTree.Sub(page, controlTree.Name("publication-repair-select"))
	publicationRepairViews  = controlTree.Sub(page, controlTree.Name("publication-repair-views"))
)

const repairRowHeight = float32(56)

func (p *publicationPanel) backFromRepair(s *model) {
	if p.repair != nil && p.repair.detail {
		p.repair.toggleDetail()
		s.focusRequest = publicationDetail
		s.invalidator.Invalidate()
		return
	}
	if p.repair != nil && p.repair.comparison != nil {
		p.repair = p.repair.comparison
		s.focusRequest = publicationRepairApply
		s.invalidator.Invalidate()
		return
	}
	p.cancelRepair(s)
}

func (p *publicationPanel) cancelRepair(s *model) {
	p.stopRepair()
	p.issueScroll = 0
	s.focusRequest = publicationRepairStart
	s.invalidator.Invalidate()
}

func (p *publicationPanel) repairKey(s *model, event gfx.KeyEvent) gfx.EventResult {
	review := p.repair
	switch event.Key {
	case gfx.KeyEscape:
		p.backFromRepair(s)
	case gfx.KeyLeft, gfx.KeyRight:
		if review.guidance || !review.ready() {
			return gfx.EventResult{}
		}
		step := 1
		if event.Key == gfx.KeyLeft {
			step = -1
		}
		review.selectPart(review.part+step, review.pageCount(p))
	case gfx.KeyUp, gfx.KeyDown, gfx.KeyPageUp, gfx.KeyPageDown:
		if review.detail {
			delta := float32(45)
			if event.Key == gfx.KeyPageUp || event.Key == gfx.KeyPageDown {
				delta = p.viewport.Height * .5
			}
			if event.Key == gfx.KeyUp || event.Key == gfx.KeyPageUp {
				delta = -delta
			}
			review.scrollDetail(delta)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		step := 1
		if event.Key == gfx.KeyPageUp || event.Key == gfx.KeyPageDown {
			step = max(1, int(p.issueBounds.Height/repairRowHeight))
		}
		if event.Key == gfx.KeyUp || event.Key == gfx.KeyPageUp {
			step = -step
		}
		review.active = max(0, min(len(review.changes)-1, review.active+step))
		review.part = 0
		top := float32(review.active) * repairRowHeight
		review.scroll = min(top, max(review.scroll, top+repairRowHeight-p.issueBounds.Height))
		focus := publicationRepairSelect.At(review.active)
		if review.guidance {
			focus = publicationRepairRows.At(review.active)
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func repairLabel(c *gfx.Canvas, b ui.Rect, value string, size float32, color ui.Color, weight float32) {
	if b.Width <= 0 {
		return
	}
	c.Label(ellipsizeWeight(c, value, b.Width, size, weight), b, gfx.TextStyle{Size: size, Color: color, Weight: weight})
}

func (p *publicationPanel) paintRepair(s *model, c *gfx.Canvas, pal colors, box, header ui.Rect) {
	review := p.repair
	local := s.local
	sideWidth := min(float32(340), max(float32(256), box.Width*.30))
	if review.detail {
		sideWidth = 0
	}
	body := ui.Rect{X: box.X + 1, Y: box.Y + 53, Width: box.Width - sideWidth - 2, Height: box.Height - 107}
	side := ui.Rect{X: body.Right() + 14, Y: body.Y + 13, Width: sideWidth - 28, Height: body.Height - 26}
	wide := body.Width >= 620 && p.options.Target == publication.PDF
	p.viewport = body
	c.Fill(body, pal.well)
	c.Fill(ui.Rect{X: box.X, Y: body.Y, Width: box.Width, Height: 1}, pal.border)
	c.Fill(ui.Rect{X: body.Right(), Y: body.Y, Width: 1, Height: body.Height}, pal.border)
	c.Fill(ui.Rect{X: box.X, Y: body.Bottom(), Width: box.Width, Height: 1}, pal.border)
	back := local("返回预览", "Back")
	backHint := local("放弃本次方案，返回预览", "Discard this plan and return to preview")
	if review.comparison != nil || review.detail {
		back = local("返回对比", "Review")
		backHint = back
	}
	paintStyledButton(c, publicationRepairCancel, back, backHint, icons.ChevronLeft, ui.Rect{X: header.X, Y: header.Y, Width: 96, Height: 32}, btnGhost, false, false, pal, func() { p.backFromRepair(s) })
	if p.repair != review {
		return
	}
	if review.guidance {
		review.paintGuidance(s, p, c, pal, header, body, side)
		return
	}
	repairLabel(c, ui.Rect{X: header.X + 110, Y: header.Y, Width: 147, Height: 32}, local("修复对比", "Review fixes"), pal.textSize(15), pal.ink, gfx.WeightSemibold)
	if p.options.Target == publication.PDF {
		captions := []string{local("并排", "Side by side"), local("修复前", "Before"), local("修复后", "After")}
		buttons := 3
		active := review.view
		if !wide {
			buttons = 2
			if active == 0 {
				active = 2
			}
		}
		x := header.Right() - float32(buttons)*88
		if review.ready() && len(review.trial.result.Proof.Pages) > 0 {
			label := local("放大查看", "Zoom in")
			icon := icons.Maximize2
			if review.detail {
				label = local("整页查看", "Fit page")
				icon = icons.Minimize2
			}
			r := ui.Rect{X: x - 127, Y: header.Y, Width: 112, Height: 32}
			paintStyledButton(c, publicationDetail, label, label, icon, r, btnGhost, review.detail, false, pal, func() {
				review.toggleDetail()
				s.invalidator.Invalidate()
			})
		}
		c.Rounded(ui.Rect{X: x - 3, Y: header.Y - 1, Width: float32(buttons)*88 + 6, Height: 34}, radiusMD, pal.well)
		for i := 3 - buttons; i < 3; i++ {
			r := ui.Rect{X: x, Y: header.Y + 2, Width: 88, Height: 28}
			if i == active {
				c.Rounded(r, radiusSM, pal.elevated)
			}
			labeledButton(c, publicationRepairViews.At(i), captions[i], captions[i], r, i == active, pal, func() {
				review.view = i
				s.invalidator.Invalidate()
			})
			x += 88
		}
	}
	if !review.detail && sideWidth > 0 {
		review.paintList(s, p, c, pal, side)
	}
	if p.repair != review {
		return
	}
	c.Clip(body)
	review.paintComparison(s, p, c, pal, body, wide)
	c.Unclip()
	review.paintActions(s, p, c, pal, ui.Rect{X: box.X + 18, Y: body.Bottom() + 10, Width: box.Width - 36, Height: 32})
}

func (review *publicationRepair) paintActions(s *model, p *publicationPanel, c *gfx.Canvas, pal colors, bottom ui.Rect) {
	local := s.local
	count, edits := review.selectedCounts()
	effective := review.effectiveCount()
	action := local("应用", "Apply")
	if review.ready() {
		action = fmt.Sprintf(local("应用所选 · %d", "Apply selected · %d"), effective)
		if effective < count {
			action = fmt.Sprintf(local("应用有效项 · %d", "Apply verified · %d"), effective)
		}
	}
	showAdvice := review.ready() && effective == 0 && count > 0
	if showAdvice {
		action = local("处理建议", "Review guidance")
	}
	info := local("仅调整本次 PDF，保留原稿", "PDF layout only. Your source is preserved.")
	switch {
	case review.err != nil:
		info = review.err.Error()
	case review.plan.ready != nil:
		action = local("正在检查…", "Checking…")
		info = local("仅发送问题类型和排版数据", "Only issue types and layout data are shared")
	case review.skippedAll:
		action = local("本地修复", "Fix locally")
		info = local("在本机生成方案，对比后再应用", "Preview local changes before applying")
	case count == 0:
		info = local("勾选建议即可查看效果", "Select a change to preview it")
	case !review.ready():
		action = local("正在检查…", "Checking…")
		info = local("正在重新排版和检查…", "Reflowing and checking…")
	case review.trial.needsRecheck && effective > 0:
		action = local("复检有效项", "Recheck verified")
		info = local("分页仍有变化，复检后再应用", "Pagination changed again. Recheck before applying.")
	case len(review.trial.unverified) > 0 && effective == 0:
		info = local("超出预览范围，无法确认", "Beyond the preview · Unverified")
	case effective == 0:
		info = local("这些问题需要手动处理，查看原因和下一步", "These findings need your input. See what to do next.")
	case edits > 0:
		info = fmt.Sprintf(local("将修改原文 %d 处，可一次撤销", "Source edits · %d · Undo in one step"), edits)
		if effective > edits {
			info = fmt.Sprintf(local("原文修改 %d 处，排版仅用于本次 PDF，可一次撤销", "Source edits · %d · Layout for this PDF only · Undo in one step"), edits)
		}
	}
	repairLabel(c, ui.Rect{X: bottom.X, Y: bottom.Y, Width: bottom.Width - 278, Height: 32}, info, pal.textSize(12), pal.inkSecondary, gfx.WeightMedium)
	paintStyledButton(c, publicationClose, local("取消", "Cancel"), "", gfx.Icon{}, ui.Rect{X: bottom.Right() - 266, Y: bottom.Y, Width: 87, Height: 32}, btnSecondary, false, false, pal, func() { p.cancelRepair(s) })
	if p.repair == nil {
		return
	}
	paintStyledButton(c, publicationRepairApply, action, "", gfx.Icon{}, ui.Rect{X: bottom.Right() - 170, Y: bottom.Y, Width: 170, Height: 32}, btnPrimary, false, !review.ready() && !review.skippedAll, pal, func() {
		if review.skippedAll {
			p.stopRepair()
			p.beginRepair(s, false)
			return
		}
		if showAdvice {
			guide := &publicationRepair{guidance: true, comparison: review}
			for i, change := range review.changes {
				if review.trial.pending(change) {
					if i == review.active {
						guide.active = len(guide.changes)
					}
					guide.changes = append(guide.changes, change)
				}
			}
			if len(guide.changes) == 0 {
				return
			}
			guide.scroll = float32(guide.active) * repairRowHeight
			p.repair = guide
			s.focusRequest = publicationRepairRows.At(guide.active)
			s.invalidator.Invalidate()
			return
		}
		if review.trial.needsRecheck {
			for i, change := range review.changes {
				if review.trial.pending(change) {
					review.changes[i].selected = false
				}
			}
			review.reflow(s, p.request)
			return
		}
		p.acceptRepairs(s)
	})
}

func (review *publicationRepair) paintList(s *model, p *publicationPanel, c *gfx.Canvas, pal colors, box ui.Rect) {
	local := s.local
	caption := local("本地方案", "Local plan")
	if review.provider != "" {
		caption = "AI · " + review.provider
	}
	if review.fallback {
		caption = local("AI 不可用，已用本地方案", "AI unavailable · Local plan")
	} else if review.trial.passes > 1 {
		caption += " · " + fmt.Sprintf(local("本地复检 %d 轮", "%d local checks"), review.trial.passes)
	}
	if proof := &review.trial.result.Proof; proof.Truncated {
		caption += " · " + fmt.Sprintf(local("预览 %d/%d 页（部分）", "Partial preview · %d/%d pages"), len(proof.Pages), proof.TotalPages)
	}
	title := ui.Rect{X: box.X, Y: box.Y, Width: box.Width, Height: 25}
	if review.fallback {
		title.Width -= 32
		iconButton(c, publicationRepairRetry, icons.RefreshCw, "", local("重试 AI", "Retry AI"), ui.Rect{X: box.Right() - 28, Y: box.Y, Width: 26, Height: 26}, false, false, pal, func() {
			p.stopRepair()
			p.beginRepair(s, true)
		})
		if p.repair != review {
			return
		}
	}
	repairLabel(c, title, caption, pal.textSize(12), pal.inkSecondary, gfx.WeightMedium)
	count, _ := review.selectedCounts()
	issueCount := p.result.FindingCount()
	after := "…"
	if review.ready() {
		after = fmt.Sprint(review.trial.result.FindingCount())
	} else if count == 0 {
		after = fmt.Sprint(issueCount)
	}
	summary := fmt.Sprintf(local("检查提示   %d → %s 项", "Findings   %d → %s"), issueCount, after)
	if p.result.Proof.Truncated || review.trial.result.Proof.Truncated {
		summary = fmt.Sprintf(local("预览范围   %d → %s 项", "In preview   %d → %s"), issueCount, after)
	}
	ink := pal.ink
	if review.ready() && review.trial.result.FindingCount() == 0 && len(review.trial.unverified) == 0 {
		ink = pal.success
	}
	repairLabel(c, ui.Rect{X: box.X, Y: box.Y + 25, Width: box.Width, Height: 35}, summary, pal.textSize(18), ink, gfx.WeightSemibold)
	c.Fill(ui.Rect{X: box.X, Y: box.Y + 66, Width: box.Width, Height: 1}, pal.border)
	label := fmt.Sprintf(local("已选 %d/%d 项", "Selected %d/%d"), count, len(review.changes))
	repairLabel(c, ui.Rect{X: box.X, Y: box.Y + 73, Width: box.Width - 88, Height: 28}, label, pal.textSize(12), pal.ink, gfx.WeightSemibold)
	all := count == len(review.changes)
	toggle := local("全选", "Select all")
	if all {
		toggle = local("全不选", "Deselect all")
	}
	waiting := review.plan.ready != nil
	paintStyledButton(c, publicationRepairAll, toggle, "", gfx.Icon{}, ui.Rect{X: box.Right() - 86, Y: box.Y + 73, Width: 86, Height: 28}, btnGhost, false, waiting, pal, func() {
		for i := range review.changes {
			review.changes[i].selected = !all
		}
		review.reflow(s, p.request)
	})
	rows := ui.Rect{X: box.X - 5, Y: box.Y + 108, Width: box.Width + 10, Height: max(0, box.Height-108)}
	p.issueBounds = rows
	p.issueExtent = max(0, float32(len(review.changes))*repairRowHeight-rows.Height)
	review.scroll = min(review.scroll, p.issueExtent)
	c.Clip(rows)
	defer c.Unclip()
	for i := int(review.scroll / repairRowHeight); i < len(review.changes); i++ {
		y := rows.Y + float32(i)*repairRowHeight - review.scroll
		if y >= rows.Bottom() {
			break
		}
		row := ui.Rect{X: rows.X, Y: y, Width: rows.Width - 4, Height: repairRowHeight - 3}
		change := &review.changes[i]
		issue := change.issue
		id := publicationRepairRows.At(i)
		if review.active == i {
			c.Rounded(row, radiusMD, pal.selected)
		} else if c.Hovered() == id || c.FocusVisible() == id {
			c.Rounded(row, radiusMD, pal.hover)
		}
		name := change.name(s)
		if change.added {
			name = local("复检新增", "New finding") + " · " + name
		}
		if change.count > 1 {
			name += fmt.Sprintf(" × %d", change.count)
		}
		location := issue.Location(s.effectiveLocale())
		detail := change.description(s)
		detailInk := pal.inkSecondary
		if change.needsVerification() && !change.selected && review.manual[issue.Block] {
			detail = local("需手动调整（已排除）", "Needs review · Excluded")
			detailInk = pal.warning
		} else if change.needsVerification() && review.ready() {
			location = fmt.Sprintf("L%d", issue.Line)
			switch {
			case change.added && !change.selected:
				detail = local("待确认", "Awaiting review")
				detailInk = pal.accent
			case !change.selected:
				detail = local("未选择", "Not selected")
			case review.trial.outsideProof(*change):
				detail = local("超出预览范围，无法确认", "Beyond the preview · Unverified")
				detailInk = pal.warning
			case review.trial.pending(*change):
				detail = local("需手动调整", "Needs review")
				detailInk = pal.warning
			case issue.Kind == "diagram-text":
				detail = publication.DiagramPoints(issue.DiagramPt) + " → " + publication.DiagramPoints(review.trial.result.Diagrams[issue.Block].Pt)
				m := review.trial.result.Diagrams[issue.Block]
				if m.Last > m.First {
					detail += fmt.Sprintf(local(" · %d 页", " · %d pages"), m.Last-m.First+1)
				}
				detailInk = pal.success
			case issue.Kind == "wide-table":
				detail = change.description(s)
				detailInk = pal.success
			default:
				page := repairPage(&review.trial.result, issue) + 1
				detail = fmt.Sprintf(local("已解决 · 第 %d → %d 页", "Resolved · Page %d → %d"), issue.Page, page)
				if page == issue.Page {
					detail = fmt.Sprintf(local("已解决 · 第 %d 页", "Resolved · Page %d"), page)
				}
				detailInk = pal.success
			}
		}
		check := ui.Rect{X: row.X + 9, Y: y + 18, Width: 17, Height: 17}
		if paintCheckbox(c, publicationRepairSelect.At(i), check, name+" · "+location+" · "+detail, change.selected, waiting, pal) {
			change.selected = !change.selected
			review.active = i
			review.reflow(s, p.request)
		}
		area := ui.Rect{X: row.X + 34, Y: y, Width: row.Width - 40, Height: row.Height}
		labelWidth := min(area.Width*.39, c.TextWidth(location, pal.textSize(11))+2)
		repairLabel(c, ui.Rect{X: area.X, Y: y + 4, Width: area.Width - labelWidth - 6, Height: 22}, name, pal.textSize(12), pal.ink, gfx.WeightSemibold)
		repairLabel(c, ui.Rect{X: area.Right() - labelWidth, Y: y + 4, Width: labelWidth, Height: 22}, location, pal.textSize(11), pal.muted, gfx.WeightMedium)
		repairLabel(c, ui.Rect{X: area.X, Y: y + 26, Width: area.Width, Height: 22}, detail, pal.textSize(11.5), detailInk, gfx.WeightRegular)
		c.HitWithOptions(id, area, name+" · "+location, gfx.HitOptions{Role: gfx.RoleButton, Hint: detail, Selected: review.active == i})
		if c.Clicked(id) {
			review.active = i
			review.part = 0
			review.detailPosition = 0
			s.invalidator.Invalidate()
		}
	}
	paintRepairScroll(c, rows, review.scroll, p.issueExtent, pal)
}

func (change repairChange) name(s *model) string {
	if change.title == "" {
		if change.mode == "sequence-pages" {
			return s.local("时序图文字偏小", "Small sequence labels")
		}
		return change.issue.Title(s.effectiveLocale())
	}
	var kind string
	switch change.mode {
	case "sequence-pages":
		kind = s.local("时序图", "Sequence")
	case "compact-flow":
		kind = s.local("流程图", "Flowchart")
	case "fit-diagram":
		kind = s.local("图表", "Diagram")
	case "wide-table":
		kind = s.local("表格", "Table")
	}
	if kind == "" || strings.HasPrefix(change.title, kind) {
		return change.title
	}
	return kind + " · " + change.title
}

func (change repairChange) description(s *model) string {
	switch change.mode {
	case "sequence-pages":
		return s.local("按消息分段，续页重复参与者", "Split at messages and repeat participants")
	case "fit-diagram":
		return s.local("按可用空间放大图表", "Enlarge to fit the page")
	case "wide-table":
		return s.local("单独使用横向页", "Use landscape for this block")
	case "compact-flow":
		return s.local("在 PDF 中纵向紧凑排版", "Compact vertical layout in PDF")
	case "wrap72", "wrap88", "wrap96":
		return fmt.Sprintf(s.local("仅显示折行，最多 %s 字符", "Soft wrap at %s characters"), strings.TrimPrefix(change.mode, "wrap"))
	case "next":
		if change.issue.Kind == "orphan-heading" {
			return s.local("标题随正文移到下一页", "Move heading with its text")
		}
		return s.local("整块移到下一页", "Start block on next page")
	case "balance":
		return s.local("平衡分页处的行数", "Balance lines at page breaks")
	case "dedupe":
		return change.issue.Replacement + change.issue.Replacement + "  →  " + change.issue.Replacement + "  ·  " + s.local("修改原文", "Source edit")
	case "label":
		return fmt.Sprintf("%c  →  %s", change.issue.Number, exportpdf.KeyLabel(rune(change.issue.Number)))
	}
	return ""
}

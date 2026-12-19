package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/publication"
)

var (
	publicationRepairStart = controlTree.ID(page, "publication-repair-start")
	publicationRepairLocal = controlTree.ID(page, "publication-repair-local")
	publicationRepairUndo  = controlTree.ID(page, "publication-repair-undo")
	publicationGroups      = controlTree.Sub(page, controlTree.Name("publication-groups"))
)

func (p *publicationPanel) paintRepairEntry(s *model, c *gfx.Canvas, pal colors, side ui.Rect, y float32) float32 {
	if p.scan.ready != nil || p.applied == nil && len(p.result.issues) == 0 {
		return y
	}
	box := ui.Rect{X: side.X, Y: y + 2, Width: side.Width, Height: 31}
	busy := p.uploading.ready != nil
	labelsOnly := p.applied != nil && p.request.repairs.CodepointLabels && !p.applied.layout.CodepointLabels
	if p.applied != nil {
		undo := box
		if len(p.result.issues) > 0 {
			undo.X = box.Right() - 34
			undo.Width = 34
			box.Width -= 39
		}
		undoLabel := s.local("撤销本次修复", "Undo repairs")
		if labelsOnly {
			undoLabel = s.local("退出兼容预览", "Exit compatibility preview")
		}
		caption := undoLabel
		if undo.Width < 60 {
			caption = ""
		}
		paintStyledButton(c, publicationRepairUndo, caption, undoLabel, icons.Undo2, undo, btnSecondary, false, busy, pal, func() { p.undoRepairs(s) })
		if len(p.result.issues) == 0 || p.scan.ready != nil {
			return y + 40
		}
	}
	enabled := s.ai.aiEnabled()
	if len(p.repairChoices(s)) == 0 {
		title := s.local("处理建议", "Review guidance")
		hint := s.local("这些问题需要手动处理，查看原因和下一步", "These findings need your input. See what to do next.")
		paintStyledButton(c, publicationRepairStart, title, title+" · "+hint, gfx.Icon{}, box, btnPrimary, false, busy, pal, func() { p.beginRepair(s, false) })
		return y + 40
	}
	title := s.local("本地一键修复", "Fix locally")
	hint := s.local("在本机生成方案，对比后再应用", "Preview local changes before applying")
	secondary := s.local("设置 AI", "Set up AI")
	if enabled {
		title = s.local("AI 一键修复", "Fix with AI")
		hint = s.local("AI 只接收检查类型和排版数据，确认后才应用", "Only issue types and layout data go to AI. Review before applying.")
		secondary = s.local("本地修复", "Fix locally")
	}
	if p.applied != nil && !labelsOnly && !enabled {
		title = s.local("继续修复", "Continue fixes")
	}
	w := min(box.Width*.45, max(float32(74), c.TextWidth(secondary, pal.textSize(12))+16))
	box.Width -= w + 6
	icon := icons.Sparkles
	if box.Width < 116 {
		icon = gfx.Icon{}
	}
	paintStyledButton(c, publicationRepairStart, title, title+" · "+hint, icon, box, btnPrimary, false, busy, pal, func() { p.beginRepair(s, enabled) })
	box.X = box.Right() + 6
	box.Width = w
	paintStyledButton(c, publicationRepairLocal, secondary, "", gfx.Icon{}, box, btnSecondary, false, busy, pal, func() {
		if enabled {
			p.beginRepair(s, false)
			return
		}
		p.close(s, true)
		openSettingsClean(s, settingsAI)
	})
	return y + 40
}

type publicationGroup struct {
	kind    string
	indices []int
}

func groupedIssues(issues []publication.Issue) []publicationGroup {
	var groups []publicationGroup
	byKind := make(map[string]int)
	for i, issue := range issues {
		k, exists := byKind[issue.Kind]
		if !exists {
			k = len(groups)
			byKind[issue.Kind] = k
			groups = append(groups, publicationGroup{kind: issue.Kind})
		}
		groups[k].indices = append(groups[k].indices, i)
	}
	return groups
}

func issueTitle(s *model, issue publication.Issue) string {
	switch issue.Kind {
	case "wide-table":
		return s.local("表格过宽", "Wide table")
	case "diagram-text":
		return s.local("图表文字小于 8 磅", "Diagram text below 8 pt")
	case "wide-code":
		return s.local("代码行过长", "Long code lines")
	case "orphan-line":
		return s.local("跨页孤行", "Isolated lines")
	case "orphan-heading":
		return s.local("页末标题落单", "Stranded headings")
	case "glyph":
		return s.local("字体缺字", "Missing glyphs")
	case "punctuation":
		return s.local("重复标点", "Repeated punctuation")
	case "task":
		return s.local("未完成的待办", "Open tasks")
	case "missing":
		return s.local("缺少本地图片", "Missing images")
	case "pending":
		return s.local("待上传的图片", "Pending uploads")
	}
	return s.local(issue.ZH, issue.EN)
}

func issueLocation(s *model, issue publication.Issue) string {
	if issue.Page > 0 && strings.HasPrefix(issue.Kind, "orphan-") {
		return fmt.Sprintf(s.local("第 %d 页", "Page %d"), issue.Page)
	}
	if issue.Line > 0 {
		return fmt.Sprintf("L%d", issue.Line)
	}
	if issue.Page > 0 {
		return fmt.Sprintf(s.local("第 %d 页", "Page %d"), issue.Page)
	}
	return ""
}

func (p *publicationPanel) paintIssueGroups(s *model, c *gfx.Canvas, pal colors, box ui.Rect) {
	const h = float32(36)
	groups := groupedIssues(p.result.issues)
	rows := len(groups)
	for _, group := range groups {
		if group.kind == p.expanded && len(group.indices) > 1 {
			rows += len(group.indices)
		}
	}
	p.issueExtent = max(0, float32(rows)*h-box.Height)
	p.issueScroll = min(p.issueScroll, p.issueExtent)
	y := box.Y - p.issueScroll
	for _, group := range groups {
		if y >= box.Bottom() {
			break
		}
		if len(group.indices) > 1 {
			open := p.expanded == group.kind
			if y+h > box.Y {
				row := ui.Rect{X: box.X, Y: y + 1, Width: box.Width - 5, Height: h - 3}
				n := group.indices[0]
				id := publicationGroups.At(n)
				issue := p.result.issues[n]
				title := issueTitle(s, issue)
				label := fmt.Sprintf("%s · %d", title, len(group.indices))
				if c.Hovered() == id || c.FocusVisible() == id {
					c.Rounded(row, radiusSM, pal.hover)
				}
				icon := icons.ChevronRight
				if open {
					icon = icons.ChevronDown
				}
				c.DrawIcon(icon, ui.Rect{X: row.X + 1, Y: y + 11, Width: 14, Height: 14}, pal.inkSecondary)
				shade, ink := pal.warningBg, pal.warning
				if issue.Severity == publication.Error {
					shade, ink = pal.dangerBg, pal.danger
				}
				if issue.Severity == publication.Info {
					shade, ink = pal.well, pal.inkSecondary
				}
				c.Label(ellipsize(c, title, row.Width-60, pal.textSize(12)), ui.Rect{X: row.X + 21, Y: row.Y, Width: row.Width - 60, Height: row.Height}, gfx.TextStyle{Size: pal.textSize(12), Color: pal.ink})
				badge := ui.Rect{X: row.Right() - 34, Y: y + 7, Width: 32, Height: 21}
				c.Rounded(badge, 7, shade)
				c.LabelCenter(fmt.Sprint(len(group.indices)), badge, gfx.TextStyle{Color: ink, Size: pal.textSize(11), Weight: gfx.WeightSemibold})
				c.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: open, Hint: label})
				if c.Clicked(id) {
					p.expanded = group.kind
					if open {
						p.expanded = ""
					} else {
						p.issueScroll += max(0, y-box.Y)
					}
					s.invalidator.Invalidate()
					return
				}
			}
			y += h
			if !open {
				continue
			}
		}
		for _, i := range group.indices {
			if y >= box.Bottom() {
				break
			}
			if y+h > box.Y {
				row := ui.Rect{X: box.X, Y: y, Width: box.Width - 4, Height: h - 3}
				if len(group.indices) > 1 {
					row.X += 10
					row.Width -= 10
				}
				p.paintIssueRow(s, c, pal, row, i)
				if !p.open || p.scan.ready != nil {
					return
				}
			}
			y += h
		}
	}
	paintRepairScroll(c, box, p.issueScroll, p.issueExtent, pal)
}

func paintRepairScroll(c *gfx.Canvas, box ui.Rect, offset, extent float32, pal colors) {
	if extent <= 0 || box.Height <= 20 {
		return
	}
	h := max(float32(18), box.Height*box.Height/(box.Height+extent))
	c.Rounded(ui.Rect{X: box.Right() - 3, Y: box.Y + (box.Height-h)*offset/extent, Width: 3, Height: h}, 1.5, pal.scrollbar)
}

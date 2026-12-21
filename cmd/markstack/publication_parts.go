package main

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/exportpdf"
	"markstack/internal/publication"
)

var (
	publicationDiagramModes = controlTree.Sub(page, controlTree.Name("publication-diagram-modes"))
	publicationPartPrev     = controlTree.ID(page, "publication-part-prev")
	publicationPartNext     = controlTree.ID(page, "publication-part-next")
)

func (review *publicationRepair) toggleDetail() {
	review.detailPosition = 0
	review.detail = !review.detail
	if !review.detail {
		review.view = review.previousView
		return
	}
	review.previousView = review.view
	if review.view == 0 {
		review.view = 2
	}
}

func (review *publicationRepair) selectPart(part, count int) {
	next := max(0, min(part, count-1))
	if next != review.part {
		review.part = next
		review.detailPosition = 0
	}
}

func (review *publicationRepair) scrollDetail(delta float32) {
	if review.detailExtent > 0 {
		review.detailPosition = max(0, min(1, review.detailPosition+delta/review.detailExtent))
	}
}

// Only verified sheets can be navigated. A truncated continuation is never
// offered as the last sheet of a successful repair.
func repairRange(r *publicationResult, issue publication.Issue) (int, int) {
	var first, last int
	switch issue.Kind {
	case "diagram-text":
		item := r.diagrams[issue.Block]
		first, last = item.First, item.Last
	case "wide-table":
		item := r.proof.Tables[issue.Block]
		first, last = item.FirstPage, item.LastPage
	}
	if first > 0 && last >= first && last <= len(r.proof.Pages) {
		return first - 1, last - 1
	}
	page := repairPage(r, issue)
	return page, page
}

func (review *publicationRepair) pageCount(p *publicationPanel) int {
	if !review.ready() || review.active < 0 || review.active >= len(review.changes) {
		return 1
	}
	issue := review.changes[review.active].issue
	if issue.Kind != "diagram-text" && issue.Kind != "wide-table" {
		return 1
	}
	start, end := repairRange(&review.trial.result, issue)
	oldStart, oldEnd := repairRange(&p.result, issue)
	return 1 + max(end-start, oldEnd-oldStart)
}

func (review *publicationRepair) paintParts(s *model, p *publicationPanel, c *gfx.Canvas, pal colors, content *ui.Rect) {
	change := &review.changes[review.active]
	count := review.pageCount(p)
	switchable := change.issue.Kind == "diagram-text"
	if !switchable && count <= 1 {
		return
	}
	bar := *content
	bar.Height = 30
	content.Y += 38
	content.Height -= 38
	if count > 1 {
		pager := ui.Rect{X: bar.Right() - 125, Y: bar.Y, Width: 125, Height: 30}
		if !switchable {
			pager.X = bar.X + (bar.Width-pager.Width)/2
		}
		paintStyledButton(c, publicationPartPrev, "‹", s.local("上一段", "Previous part"), gfx.Icon{}, ui.Rect{X: pager.X, Y: bar.Y, Width: 30, Height: 30}, btnSecondary, false, review.part == 0, pal, func() { review.selectPart(review.part-1, count); s.invalidator.Invalidate() })
		c.LabelCenter(fmt.Sprintf("%d / %d", review.part+1, count), pager, gfx.TextStyle{Size: pal.textSize(12), Weight: gfx.WeightMedium, Color: pal.ink})
		paintStyledButton(c, publicationPartNext, "›", s.local("下一段", "Next part"), gfx.Icon{}, ui.Rect{X: pager.Right() - 30, Y: bar.Y, Width: 30, Height: 30}, btnSecondary, false, review.part+1 >= count, pal, func() { review.selectPart(review.part+1, count); s.invalidator.Invalidate() })
		bar.Width -= pager.Width + 8
	}
	if !switchable {
		return
	}
	bar.Width = min(306, bar.Width)
	c.Rounded(bar, radiusMD, pal.elevated)
	labels := []string{s.local("自动", "Auto"), s.local("纵向", "Portrait"), s.local("横向", "Landscape")}
	for i, label := range labels {
		r := ui.Rect{X: bar.X + float32(i)*bar.Width/3 + 2, Y: bar.Y + 2, Width: bar.Width/3 - 4, Height: bar.Height - 4}
		mode := exportpdf.DiagramOrientation(i)
		active := change.orientation == mode
		labeledButton(c, publicationDiagramModes.At(i), ellipsize(c, label, r.Width-6, pal.textSize(12)), label, r, active, pal, func() {
			if !active || !change.selected {
				change.orientation = mode
				change.selected = true
				review.reflow(s, p.request)
			}
		})
	}
}

func diagramOutcome(s *model, m diagramMeasurement) string {
	layout := s.local("纵向", "Portrait")
	if m.Landscape {
		layout = s.local("横向", "Landscape")
	}
	if m.Last > m.First {
		layout += fmt.Sprintf(s.local(" · %d 页", " · %d pages"), m.Last-m.First+1)
	}
	return publication.DiagramPoints(m.Pt) + " · " + layout
}

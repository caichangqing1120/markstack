package main

import (
	"sort"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var (
	sourceEditMarks   = controlTree.Sub(page, controlTree.Name("source-edit-marks"))
	sourceIssueMarks  = controlTree.Sub(page, controlTree.Name("source-issue-marks"))
	previewEditMarks  = controlTree.Sub(page, controlTree.Name("preview-edit-marks"))
	previewIssueMarks = controlTree.Sub(page, controlTree.Name("preview-issue-marks"))
)

func previewMarkY(s *model, offset int) (float32, bool) {
	projected := s.preview.embeds.PreviewOffset(offset)
	i := sort.Search(len(s.parsed.Blocks), func(i int) bool { return s.parsed.Blocks[i].Start > projected }) - 1
	if i < 0 || i >= len(s.preview.blocks) {
		return 0, false
	}
	if s.preview.blocks[i].folded {
		for _, span := range s.preview.folds {
			if span.Intersects(offset, offset, len(s.session.Current().CommittedText())) {
				heading := s.preview.embeds.PreviewOffset(span.Heading)
				i = sort.Search(len(s.parsed.Blocks), func(i int) bool { return s.parsed.Blocks[i].Start >= heading })
				break
			}
		}
	}
	if i >= len(s.preview.blocks) {
		return 0, false
	}
	return s.preview.blocks[i].top, true
}

func paintNavigationMarks(s *model, c *gfx.Canvas, p colors, track ui.Rect, source bool) {
	d := s.session.Current()
	view := s.navHistory.views[d]
	if view == nil || track.Height < 40 || s.documentComposing(d) || view.source != d.CommittedText() {
		return
	}
	status := &s.panels.publication.status
	currentIssues := status.documentID == d.ID && status.path == d.Path && status.source == view.source && len(status.issues) > 0
	if len(view.position.Edits) == 0 && !currentIssues {
		return
	}
	extent := s.preview.Height()
	editIDs, issueIDs := previewEditMarks, previewIssueMarks
	if source {
		extent = s.source.MaxScrollY() + track.Height
		editIDs, issueIDs = sourceEditMarks, sourceIssueMarks
	} else {
		if extent <= track.Height {
			return
		}
		c.Rounded(ui.Rect{X: track.X + 3, Y: track.Y, Width: 2, Height: track.Height}, 1, p.muted.WithAlpha(.16))
		thumbH := min(track.Height, max(18, track.Height*track.Height/extent))
		_, maximum := s.preview.scrollLimits(s.mode == renderedMode && s.preferences.TypewriterMode, s.previewRect)
		y := track.Y + (track.Height-thumbH)*min(1, max(0, s.previewScroll/max(1, maximum)))
		c.Rounded(ui.Rect{X: track.X + 2, Y: y, Width: 4, Height: thumbH}, 2, p.muted.WithAlpha(.48))
	}
	paint := func(id gfx.ID, at int, label string, issue bool) {
		if !validViewOffset(view.source, at) {
			return
		}
		var y float32
		var ok bool
		if source {
			y, ok = s.source.YAtOffset(at)
		} else {
			y, ok = previewMarkY(s, at)
		}
		if !ok {
			return
		}
		x, ink := track.X, p.accent
		if issue {
			x, ink = x+5, p.warning
		}
		mark := ui.Rect{X: x, Y: track.Y + min(1, max(0, y/extent))*(track.Height-3), Width: 4, Height: 3}
		c.Rounded(mark, 1, ink)
		hit := mark
		hit.Y -= 2
		hit.Height += 4
		c.HitWithOptions(id, hit, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, SkipFocus: true, Cursor: gfx.PointerCursorHand})
		if c.Clicked(id) {
			expected := view.source
			c.AfterPaint(func() {
				if s.session.Current() == d && d.CommittedText() == expected {
					revealExperienceOffset(s, at)
				}
			})
		}
	}
	for i, at := range view.position.Edits {
		paint(editIDs.At(i), at, s.local("最近修改", "Recent edits"), false)
	}
	if currentIssues {
		for i, issue := range status.issues {
			paint(issueIDs.At(i), issue.Start, s.local(issue.ZH, issue.EN), true)
		}
	}
}

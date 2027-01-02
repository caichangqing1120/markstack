package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editorcore"
	"markstack/internal/icons"
	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

var (
	outlineRecentID   = controlTree.ID(page, "outline-recent")
	outlineRecentRows = controlTree.Sub(page, controlTree.Name("outline-recent-rows"))
)

type sectionPreview struct {
	visible                bool // The preview already provides the hover hint for this frame.
	held, hovered, blocked gfx.ID
	pressing               gfx.ID
	pressDue               time.Duration
	longPress              bool
	due                    time.Duration
	index                  int
	summary, excerpt       string
}

func onSectionKey(s *model, event gfx.KeyEvent) (gfx.EventResult, bool) {
	p := &s.outlinePanel
	handled := gfx.EventResult{Handled: true, Repaint: true}
	if !p.peek.held.IsZero() && (event.Key == gfx.KeyEscape || event.Key == gfx.KeySpace && event.Release) {
		p.peek.blocked, p.peek.held = p.peek.hovered, gfx.ID{}
		return handled, true
	}
	if !event.Release && event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 {
		if i, ok := event.Target.In(outlineRows); ok && i >= 0 && i < len(s.outlines) {
			current := s.session.Current()
			if current != nil && current.Kind == workspace.MarkdownKind && !p.isFiltered() && !p.recent {
				if current.ReadOnly() || s.documentComposing(current) || !s.pendingCompositionFocus().IsZero() {
					handled.Focus = event.Target
					return handled, true
				}
				delta := 1
				if event.Modifiers&gfx.ModifierShift != 0 {
					delta = -1
				}
				p.shiftSubtree(s, i, delta)
				handled.Focus = outlineRows.At(i)
				return handled, true
			}
		}
	}
	if !event.Release && event.Key == gfx.KeyEnter && event.Modifiers == gfx.ModifierAlt {
		if i, ok := event.Target.In(outlineRows); ok && i >= 0 && i < len(s.outlines) {
			s.referenceDocument(s.session.Current(), s.outlines[i].Start)
			return handled, true
		}
	}
	if event.Modifiers != 0 || event.Release || s.session.Current() == nil || s.session.Current().Kind != workspace.MarkdownKind {
		return gfx.EventResult{}, false
	}
	if event.Key == gfx.KeySpace || event.Key == gfx.KeyEnter {
		if i, ok := event.Target.In(outlineRows); ok && i < len(s.outlines) && event.Key == gfx.KeySpace {
			if !event.Repeat && s.pendingCompositionFocus().IsZero() {
				if p.peek.held == event.Target {
					p.peek.blocked, p.peek.held = p.peek.hovered, gfx.ID{}
				} else {
					p.peek.held = event.Target
				}
			}
			return handled, true
		}
		if i, ok := event.Target.In(outlineRecentRows); ok {
			jumpRecentEdit(s, i)
			handled.Focus = s.focusRequest
			return handled, true
		}
		if event.Target == outlineRecentID {
			p.toggleRecent()
			return handled, true
		}
		for _, group := range []gfx.Scope{outlineBodyFolds, sourceFoldBadges, previewFoldBadges, sourceFoldButtons} {
			if i, ok := event.Target.In(group); ok {
				toggleSectionFold(s, i)
				return handled, true
			}
		}
	}
	if event.Key == gfx.KeyEscape && p.recent {
		if _, ok := event.Target.In(outlineRecentRows); ok || event.Target == outlineRecentID {
			p.toggleRecent()
			handled.Focus = outlineRecentID
			return handled, true
		}
	}
	return gfx.EventResult{}, false
}

func (panel *outlinePanel) toggleRecent() {
	panel.recent = !panel.recent
	panel.scroll, panel.active = 0, -1
	panel.peek = sectionPreview{}
	panel.drag = nil
}

func jumpRecentEdit(s *model, index int) {
	view := syncLongDocument(s)
	if view != nil && index >= 0 && index < len(view.position.Edits) {
		revealExperienceOffset(s, view.position.Edits[index])
	}
}

func recentParagraph(source string, at int) string {
	start := strings.LastIndexAny(source[:at], "\r\n") + 1
	end := len(source)
	if lineEnd := strings.IndexAny(source[at:], "\r\n"); lineEnd >= 0 {
		end = at + lineEnd
	}
	if end-start > 512 {
		start = max(start, at-128)
		for !validViewOffset(source, start) {
			start++
		}
		end = min(end, start+512)
		for !validViewOffset(source, end) {
			end--
		}
	}
	return strings.TrimSpace(source[start:end])
}

func paintRecentParagraphs(s *model, c *gfx.Canvas, p colors, bounds ui.Rect, v *longDocument) {
	panel := &s.outlinePanel
	top := bounds.Y + 71
	panel.rowsRect = ui.Rect{X: bounds.X + 6, Y: top, Width: max(0, bounds.Width-12), Height: max(0, bounds.Bottom()-top)}
	const rowH = 32
	c.Clip(panel.rowsRect)
	defer c.Unclip()
	panel.scroll = max(0, min(panel.scroll, float32(len(v.position.Edits)*rowH)-panel.rowsRect.Height))
	for i, at := range v.position.Edits {
		row := ui.Rect{X: panel.rowsRect.X + 1, Y: top + float32(i*rowH) - panel.scroll, Width: max(0, panel.rowsRect.Width-2), Height: rowH - 2}
		if row.Bottom() <= top || row.Y >= bounds.Bottom() {
			continue
		}
		label := recentParagraph(v.source, at)
		if label == "" {
			label = s.local("空行", "Empty line")
		}
		line := s.stats.LineAt(at) + 1
		caption := fmt.Sprintf("%d   %s", line, label)
		id := outlineRecentRows.At(i)
		if c.Hovered() == id || c.FocusVisible() == id {
			c.Rounded(row, radiusSM, p.hover)
		}
		ink := p.inkSecondary
		if i == 0 {
			ink = p.accent
		}
		size := p.textSize(12)
		c.Label(ellipsize(c, caption, max(0, row.Width-16), size), row.Inset(gfx.All(8)), gfx.TextStyle{Size: size, Color: ink})
		c.HitWithOptions(id, row, caption, gfx.HitOptions{Role: gfx.RoleButton})
		if c.Clicked(id) {
			jumpRecentEdit(s, i)
		}
	}
}

func sectionReadingSummary(s *model, body string) string {
	words, cjk := editorcore.CountLineWords(body)
	minutes := editorcore.ReadingMinutes(cjk, words-cjk)
	return fmt.Sprintf(s.local("%d 字 · 约 %d 分钟", "%d words · ~%d min"), words, minutes)
}

// A peek is an independent, passive projection. Holding a row never changes
// the real selection, fold state, scroll position or navigation history.
func paintSectionPeek(s *model, c *gfx.Canvas, p colors, bounds ui.Rect) {
	panel := &s.outlinePanel
	if panel.drag != nil && panel.drag.active {
		return
	}
	peek := &panel.peek
	if peek.hovered != c.Hovered() {
		peek.hovered, peek.blocked = c.Hovered(), gfx.ID{}
		peek.due = c.Now() + 350*time.Millisecond
	}
	if !peek.held.IsZero() && peek.held != c.Focused() {
		peek.held = gfx.ID{}
	}
	target := peek.held
	if c.Pressed() != peek.pressing {
		peek.pressing, peek.longPress = c.Pressed(), false
		peek.pressDue = c.Now() + 350*time.Millisecond
	}
	if _, pressed := peek.pressing.In(outlineRows); pressed {
		if remaining := peek.pressDue - c.Now(); remaining > 0 {
			c.RequestFrameIn(remaining)
		} else {
			peek.longPress = true
			target = peek.pressing
		}
	}
	if target.IsZero() {
		target = peek.hovered
		if target == peek.blocked {
			return
		}
	}
	i, ok := target.In(outlineRows)
	if !ok || i >= len(panel.Entries) || hasBlockingOverlay(s) || !s.pendingCompositionFocus().IsZero() {
		return
	}
	row, visible := slices.BinarySearch(panel.Rows, i)
	if !visible {
		return
	}
	y := panel.rowsRect.Y + float32(row*28) - panel.scroll
	if y+27 <= panel.rowsRect.Y || y >= bounds.Bottom() {
		return
	}
	if !peek.longPress && peek.held.IsZero() && c.Now() < peek.due {
		c.RequestFrameIn(peek.due - c.Now())
		return
	}
	if peek.summary == "" || peek.index != i {
		span := panel.Section(i)
		body := panel.Source[span.Body:span.End]
		peek.index = i
		peek.summary = sectionReadingSummary(s, body)
		end := min(2048, len(body))
		for end < len(body) && !utf8.RuneStart(body[end]) {
			end--
		}
		peek.excerpt = strings.Join(strings.Fields(body[:end]), " ")
	}
	w := min(float32(390), bounds.X-24)
	if w < 130 {
		return
	}
	maxRows := 3
	if peek.longPress || !peek.held.IsZero() {
		maxRows = 11
	}
	bodySize := p.textSize(13)
	lineHeight := bodySize + 6
	rows := c.WrapRows(nil, peek.excerpt, bodySize, gfx.WeightRegular, w-28)
	maxRows = min(maxRows, len(rows), max(0, int((bounds.Height-84)/lineHeight)))
	height := float32(66) + float32(maxRows)*lineHeight
	peek.visible = true
	card := ui.Rect{X: bounds.X - w - 10, Y: max(bounds.Y+4, min(y-5, bounds.Bottom()-height-4)), Width: w, Height: height}
	c.PushLayer(layerInlinePopover)
	defer c.PopLayer()
	paintPopoverSurface(c, p, card)
	text := ui.Rect{X: card.X + 14, Y: card.Y + 9, Width: w - 28, Height: 21}
	titleSize := p.textSize(14)
	title := ellipsizeWeight(c, panel.Entries[i].Title, text.Width, titleSize, gfx.WeightSemibold)
	c.Label(title, text, gfx.TextStyle{Size: titleSize, Weight: gfx.WeightSemibold, Color: p.ink})
	text.Y += 21
	detail := peek.summary
	if !peek.longPress && peek.held.IsZero() {
		detail += s.local(" · 按住标题预览", " · Hold heading to preview")
	}
	c.Label(ellipsize(c, detail, text.Width, p.textSize(11)), text, gfx.TextStyle{Size: p.textSize(11), Color: p.muted})
	text.Y += 24
	text.Height = lineHeight
	for _, r := range rows[:maxRows] {
		c.Label(peek.excerpt[r.Start:r.End], text, gfx.TextStyle{Size: bodySize, Color: p.inkSecondary})
		text.Y += lineHeight
	}
}

func paintSectionDisclosure(s *model, c *gfx.Canvas, p colors, row ui.Rect, index int, entry markdownview.Entry, showReorder bool) float32 {
	v := s.navHistory.views[s.session.Current()]
	if v == nil {
		return 0
	}
	_, folded := slices.BinarySearch(v.position.Folded, entry.Start)
	id := outlineBodyFolds.At(index)
	if !folded && !showReorder && c.Hovered() != id && c.Focused() != outlineRows.At(index) && c.Focused() != id {
		return 0
	}
	span := s.outlinePanel.Section(index)
	if span.End <= span.Body || strings.TrimSpace(s.outlinePanel.Source[span.Body:span.End]) == "" {
		return 0
	}
	edge := row.Right() - 17
	if showReorder {
		edge -= outlineReorderActionsWidth(row.Width)
	}
	button := ui.Rect{X: edge, Y: row.Y + 3, Width: 15, Height: 21}
	label, icon := s.local("折叠章节正文", "Fold section body"), icons.Minus
	if folded {
		label, icon = s.local("展开章节正文", "Expand section body"), icons.Plus
	}
	if c.Hovered() == id || c.FocusVisible() == id {
		c.Rounded(button, radiusSM, p.hover)
	}
	c.DrawIcon(icon, ui.Rect{X: button.X + 2, Y: button.Y + (button.Height-11)/2, Width: 11, Height: 11}, p.muted)
	c.HitWithOptions(id, button, label, gfx.HitOptions{Role: gfx.RoleButton, Expanded: !folded})
	if c.Clicked(id) {
		c.AfterPaint(func() { toggleSectionFold(s, index) })
	}
	return 15
}

func paintFoldBadges(s *model, c *gfx.Canvas, p colors, bounds ui.Rect, x, width, originY float32) {
	if len(s.preview.folds) == 0 {
		return
	}
	panel := &s.outlinePanel
	for _, span := range s.preview.folds {
		heading := s.preview.embeds.PreviewOffset(span.Heading)
		index := sort.Search(len(s.parsed.Blocks), func(i int) bool { return s.parsed.Blocks[i].Start >= heading })
		if index >= len(s.preview.blocks) || s.preview.blocks[index].folded {
			continue
		}
		block := &s.preview.blocks[index]
		y := originY + block.top + (block.height-22)/2
		// A fold toggle belongs to the first line, even for a wrapped title.
		if block.previewBlockContent != nil && !block.lazyPending {
			if len(block.technical) > 0 {
				y = originY + block.top + block.technical[0].rowTop + (block.technical[0].rowHeight-22)/2
			} else if rows := block.view.Headings(); len(rows) == 1 {
				y = originY + block.top + rows[0].Bounds.Y + (rows[0].LineHeight-22)/2
			}
		}
		if y < bounds.Y || y+22 > bounds.Bottom() {
			continue
		}
		i := sort.Search(len(panel.Entries), func(i int) bool { return panel.Entries[i].Start >= span.Heading })
		if i >= len(panel.Entries) || panel.Entries[i].Start != span.Heading {
			continue
		}
		badge := ui.Rect{X: min(bounds.Right()-28, x+width+2), Y: y, Width: 23, Height: 22}
		id := previewFoldBadges.At(i)
		iconButton(c, id, icons.Plus, "", s.local("展开章节正文", "Expand section body")+" · "+panel.Entries[i].Title, badge, true, false, p, func() { c.AfterPaint(func() { toggleSectionFold(s, i) }) })
	}
}

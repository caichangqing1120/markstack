package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/liststyle"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/session"
)

var (
	formatBulletPickerID  = controlTree.ID(page, "format-bullet-picker")
	formatOrderedPickerID = controlTree.ID(page, "format-ordered-picker")
	listMarkerButtons     = controlTree.Sub(page, controlTree.Name("list-marker"))
	listStyleCards        = controlTree.Sub(page, controlTree.Name("list-style-card"))
	listSetDefaultID      = controlTree.ID(page, "list-style-default")
	listSequenceID        = controlTree.ID(page, "list-sequence")
)

func placeListPopover(anchor, active, viewport ui.Rect, width, height float32) ui.Rect {
	x, y := markdownview.PlacePopover(anchor.X, anchor.Y, anchor.Width, anchor.Height, active.X, active.Y, active.Width, active.Height, viewport.Width, viewport.Height, width, height)
	return ui.Rect{X: x, Y: y, Width: width, Height: height}
}
func listMarkerStyle(state *model, ordered bool) string {
	if ordered {
		return liststyle.Default(true, state.preferences.OrderedListStyle)
	}
	return liststyle.Default(false, state.preferences.UnorderedListStyle)
}
func (state *model) reportListSaveWarning(d *session.Document) {
	if d.TakeListSaveWarning() {
		showFeedback(state, feedbackWarning, "样式已应用，本机偏好未保存", "Style applied, but local settings could not be saved.")
	}
}
func (view *previewView) paintListMarker(canvas *gfx.Canvas, index int, x, y, size, lineHeight float32, color gfx.Color) {
	label := view.lists.Label(index)
	if label == "" {
		b := view.blocks[index]
		if b.number > 0 {
			label = liststyle.Marker(liststyle.Decimal, b.number)
		} else {
			label = liststyle.Marker(liststyle.Disc, make([]int, min(65, b.level+1))...)
		}
	}
	style := gfx.TextStyle{Size: size, Color: color, Face: view.fontFace}
	width := canvas.TextWidthStyle(label, style)
	canvas.Label(label, ui.Rect{X: x - 6 - width, Y: y, Width: width + 2, Height: lineHeight}, style)
}
func (m menuBarController) listTrigger(c *gfx.Canvas, p colors, box ui.Rect, ordered bool) float32 {
	s := m.state
	id, label := formatBulletPickerID, s.local("选择无序列表样式", "Choose bullet style")
	if ordered {
		id, label = formatOrderedPickerID, s.local("选择有序列表样式", "Choose numbering style")
	}
	box.X += box.Width
	box.Width = min(20, box.Width*.41)
	box.X -= box.Width
	open := s.chrome.formatMenu.trigger == id
	icon := icons.ChevronDown
	if open {
		c.Rounded(box, radiusSM, p.selected)
		icon = icons.ChevronUp
	} else if c.Hovered() == id {
		c.Rounded(box, radiusSM, p.hover)
	}
	c.Fill(ui.Rect{X: box.X, Y: box.Y + 6, Width: 1, Height: box.Height - 12}, p.borderControl)
	c.DrawIcon(icon, ui.Rect{X: box.X + (box.Width-12)/2, Y: box.Y + (box.Height-12)/2, Width: 12, Height: 12}, p.inkSecondary)
	c.HitWithOptions(id, box, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Selected: open, SkipFocus: true})
	if c.Clicked(id) {
		c.AfterPaint(func() { m.openList(ordered, box, -1) })
	}
	return box.Width
}
func (m menuBarController) markerHit(c *gfx.Canvas, index int, row, clip ui.Rect, size, height float32) {
	s := m.state
	item, ok := s.preview.lists.Item(index)
	if !ok || row.Y+height <= clip.Y || row.Y >= clip.Y+clip.Height {
		return
	}
	x, _, _ := s.preview.renderedTextGeometry(&s.parsed, index, row, s.dark, size)
	title := s.preview.lists.Label(index)
	w := max(20, c.TextWidthStyle(title, gfx.TextStyle{Size: size, Face: s.bodyFace()})+6)
	box := ui.Rect{X: max(clip.X, x-3-w), Y: max(clip.Y, row.Y)}
	box.Width = x - 3 - box.X
	box.Height = min(row.Y+height, clip.Y+clip.Height) - box.Y
	if box.Width <= 0 || box.Height <= 0 {
		return
	}
	id := listMarkerButtons.At(index)
	label := s.local("更换列表样式", "Change list style") + " · " + title
	c.PushLayer(layerCardAction)
	sel := &s.selection
	selected := sel.active && sel.editable && sel.first < sel.last && index >= sel.first && index <= sel.last &&
		(index > sel.first || sel.firstOffset == 0 && sel.last < len(s.preview.mapping) && s.preview.mapping[sel.last] >= 0 &&
			sel.lastOffset == len(s.preview.sourceBlocks[s.preview.mapping[sel.last]].Visible))
	c.HitWithOptions(id, box, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Selected: selected, SkipFocus: true})
	if selected {
		highlight := box
		highlight.Width = x - highlight.X
		c.Fill(highlight, s.preview.appearance.palette.accent.WithAlpha(.25))
		s.renderedContext.selectionHits = append(s.renderedContext.selectionHits, highlight)
	} else if c.Hovered() == id {
		c.Rounded(box, radiusSM, s.preview.appearance.palette.accent.WithAlpha(.1))
	}
	if c.Clicked(id) {
		// Incremental layout may have shifted every source position below
		// the edited paragraph. Resolve the current row at click time.
		offset := s.parsed.Blocks[index].Start
		c.AfterPaint(func() { m.openList(item.Ordered, box, offset) })
	}
	c.PopLayer()
}
func (m menuBarController) openList(ordered bool, box ui.Rect, offset int) {
	s := m.state
	if !s.canFormatMarkdown() || s.refuseComposingFormat() {
		return
	}
	ctx := s.formatContext()
	doc := ctx.document
	v := doc.ListView(s.settingsStore, s.preferences, nil)
	if offset < 0 {
		offset = ctx.caret
	} else if v.GroupAt(offset) < 0 || s.preview.source != doc.Text() {
		return
	}
	id := formatBulletPickerID
	if ordered {
		id = formatOrderedPickerID
	}
	m.toggleMarkdownMenu(id, box)
	pop := &s.chrome.formatMenu
	if pop.trigger != id {
		return
	}
	pop.list = liststyle.NewPicker(doc.ID, v, offset, ordered)
}
func (m menuBarController) applyList(index int, sequence bool) {
	s := m.state
	p := s.chrome.formatMenu.list
	doc := s.session.Current()
	m.dismissMarkdownMenu()
	if !s.canFormatMarkdown() || doc.ID != p.Document || doc.Text() != p.Source || s.refuseComposingFormat() {
		return
	}
	id := ""
	if !sequence {
		id = liststyle.Gallery(p.Ordered)[index].ID
	}
	ctx := s.formatContext()
	created := p.Group < 0
	if created {
		doc.BeginListCreation()
		op := cmdBullet
		if p.Ordered {
			op = cmdOrdered
		}
		if sequence && p.Resume > 0 {
			prefix := p.Prefix()
			s.commitFormat(ctx, p.Line, p.Line, prefix, ctx.caret+len(prefix), p.Line, markdownedit.ListItem, -1)
		} else {
			s.runFormat(op)
		}
		if doc.Text() == p.Source {
			return
		}
		p.Sheet = doc.ListView(s.settingsStore, s.preferences, nil)
		p.Group = p.Sheet.GroupAt(s.formatContext().caret)
		if p.Group < 0 {
			p.Group = p.Sheet.GroupAt(ctx.start)
		}
	}
	if err := doc.ChooseList(p.Sheet, p.Group, id, sequence, created); err != nil {
		showFeedback(s, feedbackWarning, "无法应用列表样式，已保留原文", "Cannot apply this list style. The original text is intact.")
		return
	}
	s.reportListSaveWarning(doc)
	if !created && doc.Text() != p.Source && s.mode == renderedMode {
		s.parseEditableMarkdown(doc.Text())
		s.restoreFormatTarget(ctx.view)
	}
	if p.SetDefault {
		prefs := s.preferences
		if p.Ordered {
			prefs.OrderedListStyle = p.Sheet.Style(p.Group)
		} else {
			prefs.UnorderedListStyle = p.Sheet.Style(p.Group)
		}
		s.changeSettings(prefs)
	}
	s.invalidator.Invalidate()
}
func (m menuBarController) listKeys(event gfx.KeyEvent) gfx.EventResult {
	p := &m.state.chrome.formatMenu.list
	i := p.Current()
	switch event.Key {
	case gfx.KeyTab:
		p.NextSection(event.Modifiers&gfx.ModifierShift != 0)
		focus := []gfx.ID{listStyleCards.At(max(p.Keyboard, 0)), listSequenceID, listSetDefaultID}[p.Section]
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
	case gfx.KeyLeft:
		p.Move(-1)
	case gfx.KeyRight:
		p.Move(1)
	case gfx.KeyUp:
		p.Move(-4)
	case gfx.KeyDown:
		p.Move(4)
	case gfx.KeyHome:
		p.Keyboard = 0
	case gfx.KeyEnd:
		p.Keyboard = 7
	case gfx.KeyEnter, gfx.KeySpace:
		if p.Section == 2 {
			p.SetDefault = !p.SetDefault
			return gfx.EventResult{Handled: true, Repaint: true, Focus: listSetDefaultID}
		} else if p.Section == 1 {
			m.applyList(0, true)
		} else {
			if i < 0 {
				i = max(0, p.Selected)
			}
			if i < 8 {
				m.applyList(i, false)
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: m.state.focusRequest}
	default:
		return gfx.EventResult{}
	}
	p.Section = 0
	return gfx.EventResult{Handled: true, Repaint: true, Focus: listStyleCards.At(p.Keyboard)}
}

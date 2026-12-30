package main

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/liststyle"
)

func (m menuBarController) paintListStylePopover(c *gfx.Canvas, p colors, viewport ui.Rect) {
	s := m.state
	menu := s.chrome.formatMenu
	picker := menu.list
	if picker.Sheet == nil || s.session.Current() == nil || picker.Document != s.session.Current().ID || s.session.Current().Text() != picker.Source {
		c.AfterPaint(func() { m.dismissMarkdownMenu() })
		return
	}
	seq, restart := picker.Sequence()
	pad, gap := float32(11), float32(7)
	width := min(462, viewport.Width-12)
	footer := float32(40)
	if seq != "" {
		footer += 34
	}
	cardW := (width - pad*2 - 3*gap) / 4
	cardH := min(105, max(55, (viewport.Height-64-footer-gap)/2))
	anchor := menu.anchor
	height := float32(36) + cardH*2 + gap + footer
	box := placeListPopover(anchor, s.rich.rect, viewport, width, height)
	x, y := box.X, box.Y
	c.PushLayer(layerDropdownMenu)
	defer c.PopLayer()
	c.HitWithOptions(markdownMenuBackdropID, viewport, s.local("关闭列表样式", "Close list styles"), gfx.HitOptions{SkipFocus: true})
	paintPopoverSurface(c, p, box)
	title := s.local("无序列表样式", "Bullet list style")
	if picker.Ordered {
		title = s.local("有序列表样式", "Ordered list style")
	}
	c.Label(title, ui.Rect{X: x + pad, Y: y + 2, Width: width * .53, Height: 32}, gfx.TextStyle{Size: p.textSize(13), Color: p.ink, Weight: gfx.WeightSemibold})
	scope := s.local(picker.Scope())
	hint := gfx.TextStyle{Size: p.textSize(11), Color: p.muted}
	right := x + width - pad
	drawRight := func(value string, top, h float32) {
		w := c.TextWidthStyle(value, hint) + 2
		c.Label(value, ui.Rect{X: right - w, Y: top, Width: w, Height: h}, hint)
	}
	drawRight(scope, y+2, 32)
	active := picker.Current()
	choice := listMarkerStyle(s, picker.Ordered)
	defaultName := choice
	for i, card := range liststyle.Gallery(picker.Ordered) {
		r := ui.Rect{X: x + pad + float32(i%4)*(cardW+gap), Y: y + 36 + float32(i/4)*(cardH+gap), Width: cardW, Height: cardH}
		label := s.local(card.ZH, card.EN)
		if card.ID == choice {
			defaultName = label
		}
		id := listStyleCards.At(i)
		chosen := i == picker.Selected
		sample := card.Example()
		drawTemplateCard(c, p, r, label, sample, chosen, active == i)
		c.HitWithOptions(id, r, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: strings.Join(sample[:], "  "), Selected: chosen, SkipFocus: true})
		if c.Clicked(id) {
			c.AfterPaint(func() { m.applyList(i, false) })
		}
	}
	top := y + height - footer
	if seq != "" {
		label := s.local("接上文编号", "Continue numbering")
		if restart {
			label = s.local("重新从 1 开始", "Restart at 1")
		}
		r := ui.Rect{X: x + pad, Y: top + 4, Width: width - 2*pad, Height: 30}
		if c.Hovered() == listSequenceID || c.FocusVisible() == listSequenceID || picker.Section == 1 {
			c.Rounded(r, radiusSM, p.hover)
		}
		c.Label(label, ui.Rect{X: r.X + 4, Y: r.Y, Width: r.Width * .6, Height: r.Height}, gfx.TextStyle{Size: p.textSize(12), Color: p.accent, Weight: gfx.WeightMedium})
		drawRight(ellipsize(c, seq+" "+picker.Title(), r.Width*.44, hint.Size), r.Y, r.Height)
		c.HitWithOptions(listSequenceID, r, label+" · "+seq, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if c.Clicked(listSequenceID) {
			c.AfterPaint(func() { m.applyList(0, true) })
		}
		top += 34
	}
	r := ui.Rect{X: x + pad, Y: top + 6, Width: width - 2*pad, Height: 32}
	c.Fill(ui.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: 1}, p.border)
	label := s.local("同时设为默认", "Set as default")
	check := ui.Rect{X: r.X, Y: r.Y + 10, Width: 14, Height: 14}
	paintTaskCheckboxBadge(c, check, picker.SetDefault, c.Hovered() == listSetDefaultID, p)
	if picker.Section == 2 {
		c.RoundedOutline(check.Inset(gfx.All(-3)), radiusSM, 1.5, p.accent)
	}
	c.Label(label, ui.Rect{X: r.X + 20, Y: r.Y + 1, Width: r.Width * .5, Height: r.Height}, gfx.TextStyle{Size: p.textSize(12), Color: p.ink})
	value := s.local("新建默认 · ", "Default · ") + defaultName
	drawRight(ellipsize(c, value, r.Width*.44, hint.Size), r.Y+1, r.Height)
	r.Width = min(r.Width, c.TextWidthStyle(label, gfx.TextStyle{Size: p.textSize(12)})+29)
	c.HitWithOptions(listSetDefaultID, r, label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: picker.SetDefault, SkipFocus: true})
	if c.Clicked(listSetDefaultID) {
		c.AfterPaint(func() { s.chrome.formatMenu.list.SetDefault = !picker.SetDefault; s.invalidator.Invalidate() })
	}
}
func drawTemplateCard(c *gfx.Canvas, p colors, r ui.Rect, label string, sample [4]string, chosen, hot bool) {
	border, fill, ink, thickness := p.border, p.elevated, p.ink, float32(1)
	if hot {
		border, fill = p.accent.WithAlpha(.65), p.hover
	}
	if chosen {
		border, fill, ink, thickness = p.accent, p.selected, p.accent, 1.5
	}
	// Theme overlays may be translucent. Paint them over the paper, never
	// over a solid accent rectangle that would hide the active sample.
	c.Rounded(r, radiusSM+2, fill)
	c.RoundedOutline(r, radiusSM+2, thickness, border)
	if chosen {
		c.DrawIcon(icons.Check, ui.Rect{X: r.X + r.Width - 17, Y: r.Y + 4, Width: 12, Height: 12}, ink)
	}
	rowH := (r.Height - 28) / 4
	style := gfx.TextStyle{Size: min(p.textSize(12), max(9, rowH-1)), Color: ink, Weight: gfx.WeightMedium}
	for j, glyph := range sample {
		indent := float32(0)
		if j == 1 || j == 2 {
			indent = r.Width * .13
		}
		x, y := r.X+7+indent, r.Y+6+float32(j)*rowH
		w := c.TextWidthStyle(glyph, style)
		c.Label(glyph, ui.Rect{X: x, Y: y, Width: w + 2, Height: rowH}, style)
		start := x + max(13, w+4)
		end := r.X + r.Width - 8
		if j == 0 {
			end -= 12
		} else if j == 2 {
			end -= 8
		}
		if end > start {
			c.Rounded(ui.Rect{X: start, Y: y + rowH/2 - 1.5, Width: end - start, Height: 3}, 1.5, ink.WithAlpha(.24))
		}
	}
	c.LabelCenter(ellipsize(c, label, r.Width-6, p.textSize(11)), ui.Rect{X: r.X + 2, Y: r.Y + r.Height - 22, Width: r.Width - 4, Height: 20}, gfx.TextStyle{Size: p.textSize(11), Color: ink, Weight: gfx.WeightMedium})
}

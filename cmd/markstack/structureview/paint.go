package structureview

import (
	"fmt"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/docmap"
	"markstack/internal/i18n"
	"markstack/internal/icons"
	"math"
	"runtime"
	"strings"
)

type Look struct {
	Paper, Bar, Ink, Muted, Line, Accent, Hover gfx.Color
	Dark                                        bool
}

func rgb(n uint32) gfx.Color {
	return gfx.Color{Red: float32(n>>16) / 255, Green: float32((n>>8)&255) / 255, Blue: float32(n&255) / 255, Alpha: 1}
}
func tint(a, b gfx.Color, f float32) gfx.Color {
	return gfx.Color{Red: a.Red*(1-f) + b.Red*f, Green: a.Green*(1-f) + b.Green*f, Blue: a.Blue*(1-f) + b.Blue*f, Alpha: 1}
}
func tone(k Look, style, branch int) gfx.Color {
	if style == 0 {
		return k.Accent
	}
	dark := [6]uint32{0x187870, 0xa55d21, 0x4665aa, 0x8052a2, 0xaf4a60, 0x577c35}
	light := [6]uint32{0x6fd6c7, 0xf2ba77, 0x91bbff, 0xd0a1fc, 0xf8a8b9, 0xb1d994}
	i := (branch + 4) % len(dark)
	if style == 3 {
		i = 2
	}
	if k.Dark {
		return rgb(light[i])
	}
	return rgb(dark[i])
}
func fitText(c *gfx.Canvas, value string, width, size, weight float32) string {
	if width <= 0 {
		return ""
	}
	if c.TextWidthWeight(value, size, weight) <= width {
		return value
	}
	runes := []rune(value)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if c.TextWidthWeight(string(runes[:mid])+"…", size, weight) <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(runes[:lo]) + "…"
}
func (p *Panel) Paint(c *gfx.Canvas, k Look, locale i18n.Locale) {
	if p.View == nil || len(p.View.Nodes) == 0 || p.Rect.Width < 1 {
		return
	}
	t := func(key string) string { return i18n.Text(locale, "document_map."+key) }
	if p.buttonBounds == nil {
		p.buttonBounds = make(map[int]gfx.Rect)
	}
	clear(p.buttonBounds)
	c.Clip(p.Rect)
	defer c.Unclip()
	v := p.View
	background := k.Paper
	if v.Style == 3 {
		background = tint(k.Paper, tone(k, 3, 0), .065)
	}
	c.Fill(p.Rect, background)
	c.Clip(p.Body)
	shortcut := "Ctrl"
	if runtime.GOOS == "darwin" {
		shortcut = "⌘"
	}
	c.HitWithOptions(p.BodyID, p.Body, t("title"), gfx.HitOptions{Role: gfx.RoleGroup, Hint: strings.Replace(t("hint"), "⌘/Ctrl", shortcut, 1)})
	if v.Style == 3 {
		const gap = float32(19)
		for y := p.Body.Y + float32(math.Mod(float64(v.Origin.Y), 19)); y < p.Body.Bottom(); y += gap {
			for x := p.Body.X + float32(math.Mod(float64(v.Origin.X), 19)); x < p.Body.Right(); x += gap {
				c.Fill(gfx.Rect{X: x, Y: y, Width: 1.2, Height: 1.2}, tone(k, 3, 0).WithAlpha(.16))
			}
		}
	}
	p.graph(c, k, locale)
	if len(v.Nodes) == 1 {
		box := p.Body
		box.Y += box.Height/2 + 30
		box.Height = 24
		c.LabelCenter(fitText(c, t("empty"), box.Width-18, 12, gfx.WeightRegular), box, gfx.TextStyle{Size: 12, Color: k.Muted})
	}
	c.Unclip()
	p.controls(c, k, locale)
}

func (p *Panel) controls(c *gfx.Canvas, k Look, locale i18n.Locale) {
	v := p.View
	t := func(key string) string { return i18n.Text(locale, "document_map."+key) }
	top := p.Rect
	top.Height = 36
	c.Fill(top, k.Bar)
	c.Fill(gfx.Rect{X: top.X, Y: top.Bottom() - 1, Width: top.Width, Height: 1}, k.Line)
	button := func(id int, x, y, w float32, icon gfx.Icon, title string, selected, enabled bool) {
		b := gfx.Rect{X: x, Y: y, Width: w, Height: 26}
		col := k.Muted
		key := p.Controls.At(id)
		if selected || c.Hovered() == key || c.FocusVisible() == key {
			fill := k.Hover
			if selected {
				col = k.Accent
				fill = k.Accent.WithAlpha(.12)
			}
			c.Rounded(b, 6, fill)
		}
		if !enabled {
			col = col.WithAlpha(.32)
		}
		if id == ResetButton {
			label := fmt.Sprintf("%.0f%%", 100*v.Zoom)
			if v.Zoom < .01 {
				label = "<1%"
			}
			c.LabelCenter(label, b, gfx.TextStyle{Size: 11.5, Color: col, Weight: gfx.WeightMedium})
		} else {
			c.DrawIcon(icon, gfx.Rect{X: b.X + (w-16)/2, Y: b.Y + 5, Width: 16, Height: 16}, col)
		}
		if enabled {
			c.HitWithOptions(key, b, title, gfx.HitOptions{Role: gfx.RoleButton, Hint: title, Selected: selected, SkipFocus: true})
		}
		p.buttonBounds[id] = b
	}
	right := top.Right() - 5
	action := func(id int, icon gfx.Icon, label string, selected, enabled bool) {
		right -= 28
		button(id, right, top.Y+4, 26, icon, t(label), selected, enabled)
	}
	action(CloseButton, icons.X, "close", false, true)
	action(StyleButton, icons.MapSwatches, "more", p.styles, true)
	list := "lists"
	if v.Lists {
		list = "headings"
	}
	action(ListButton, icons.ListTree, list, v.Lists, true)
	if v.Root > 0 {
		action(BranchButton, icons.ArrowLeft, "parent", true, true)
	}
	if top.Width >= 280 {
		i := v.Cursor
		if v.Nodes[i].Last == i {
			i = v.Nodes[i].Parent
		}
		action(FocusButton, icons.FocusBranch, "focus", false, i > v.Top())
	}
	x := top.X + 10
	c.DrawIcon(icons.DocumentMap, gfx.Rect{X: x, Y: top.Y + 10, Width: 16, Height: 16}, k.Accent)
	x += 23
	title := t("title")
	if v.Root > 0 {
		title = v.Nodes[v.Root].Title
	}
	label := fitText(c, title, right-x-4, 12.5, gfx.WeightMedium)
	c.Label(label, gfx.Rect{X: x, Y: top.Y, Width: max(0, right-x-4), Height: top.Height}, gfx.TextStyle{Size: 12.5, Weight: gfx.WeightMedium, Color: k.Ink})
	if p.Rect.Height >= 125 {
		bar := p.Rect
		bar.Height = 38
		bar.Y = p.Rect.Bottom() - 38
		c.Fill(bar, k.Bar)
		c.Fill(gfx.Rect{X: bar.X, Y: bar.Y, Width: bar.Width, Height: 1}, k.Line)
		y := bar.Y + 6
		button(BackButton, bar.X+6, y, 28, icons.BackToPassage, t("back"), false, v.CanBack())
		button(LocateButton, bar.X+35, y, 28, icons.MapLocate, t("locate"), false, true)
		right = bar.Right() - 6
		button(FitButton, right-27, y, 27, icons.MapExtent, t("fit"), false, true)
		x = right - 141
		button(ZoomOutButton, x, y, 27, icons.Minus, t("out"), false, v.Zoom > .2)
		button(ResetButton, x+27, y, 48, gfx.Icon{}, t("reset"), false, true)
		button(ZoomInButton, x+75, y, 27, icons.Plus, t("in"), false, v.Zoom < 2.5)
	} else {
		action(FitButton, icons.MapExtent, "fit", false, true)
		action(BackButton, icons.BackToPassage, "back", false, v.CanBack())
	}
	if p.styles {
		p.styleMenu(c, k, locale)
	}
}

func (p *Panel) styleMenu(c *gfx.Canvas, k Look, locale i18n.Locale) {
	names := [4]string{"ink", "branch", "note", "print"}
	w := min(float32(310), p.Body.Width-12)
	r := gfx.Rect{X: p.Body.Right() - w - 6, Y: p.Body.Y + 5, Width: w, Height: min(64, p.Body.Height-10)}
	if r.Height < 16 {
		return
	}
	c.Elevate(r, 9, gfx.ShadowMD)
	c.RoundedBorder(r, 9, 1, k.Line, k.Bar)
	c.Block(r)
	for i, name := range names {
		slot := (w - 8) / 4
		b := gfx.Rect{X: r.X + 5 + slot*float32(i), Y: r.Y + 4, Width: slot - 2, Height: r.Height - 8}
		id := p.Controls.At(StyleFirst + i)
		if i == p.View.Style {
			c.RoundedBorder(b, 6, 1, k.Accent, tint(k.Bar, k.Accent, .09))
		} else if c.Hovered() == id {
			c.Rounded(b, 6, k.Hover)
		}
		if b.Height >= 38 {
			for j := 0; j < 3; j++ {
				c.Rounded(gfx.Rect{X: b.X + b.Width/2 - 15 + float32(j*11), Y: b.Y + 8, Width: 9, Height: 9}, 4.5, tone(k, i, j+2))
			}
		}
		text := i18n.Text(locale, "document_map."+name)
		line := b
		line.Height = min(24, b.Height)
		line.Y = b.Bottom() - line.Height
		c.LabelCenter(fitText(c, text, b.Width-4, 11, gfx.WeightRegular), line, gfx.TextStyle{Size: 11, Color: k.Ink})
		c.HitWithOptions(id, b, text, gfx.HitOptions{Role: gfx.RoleButton, Selected: i == p.View.Style, SkipFocus: true})
	}
}
func absolute(box docmap.Box, origin gfx.Rect) gfx.Rect {
	return gfx.Rect{X: box.X + origin.X, Y: box.Y + origin.Y, Width: box.W, Height: box.H}
}

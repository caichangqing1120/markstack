package structureview

import (
	"github.com/vivaui/viva/gfx"
	"markstack/internal/i18n"
	"markstack/internal/icons"
	"strconv"
)

func (p *Panel) graph(c *gfx.Canvas, k Look, locale i18n.Locale) {
	v := p.View
	body := p.Body
	active := v.Representative()
	end := v.Nodes[v.Top()].Last
	// Connections precede the cards. Cull in world coordinates to keep the
	// number of native text measurements proportional to visible rows.
	for i := v.Top() + 1; i <= end; i++ {
		if !v.Boxes[i].Visible {
			continue
		}
		child := v.Rect(i)
		if child.X < 0 {
			continue
		}
		n := v.Nodes[i]
		parent := v.Rect(n.Parent)
		x1, x2 := parent.X+parent.W, child.X
		y1, y2 := parent.Y+parent.H/2, child.Y+child.H/2
		if v.Compact {
			// Continue the stem at the previous sibling instead of overdrawing
			// the entire branch for every child.
			x1 = parent.X + 11*v.Zoom
			y1 = parent.Y + parent.H
			if i > n.Parent+1 {
				j := i - 1
				for j > n.Parent && v.Nodes[j].Parent != n.Parent {
					j = v.Nodes[j].Parent
				}
				if j > n.Parent {
					r := v.Rect(j)
					y1 = r.Y + r.H/2
				}
			}
		}
		if x1 >= body.Width || min(y1, y2) >= body.Height || max(y1, y2) <= 0 {
			continue
		}
		col := tone(k, v.Style, n.Branch)
		width := float32(1.3)
		if active >= i && active <= n.Last {
			width = 2
			col = col.WithAlpha(.82)
		} else {
			col = col.WithAlpha(.32)
		}
		line := c.PathBuilder()
		line.MoveTo(x1, y1)
		mid := (x1 + x2) / 2
		if v.Compact {
			radius := min(6*v.Zoom, (y2-y1)/2)
			if v.Style == 3 {
				radius = 0
			}
			line.LineTo(x1, y2-radius)
			if radius > 0 {
				line.QuadTo(x1, y2, x1+radius, y2)
			}
			line.LineTo(x2, y2)
		} else if v.Style == 3 {
			line.LineTo(mid, y1)
			line.LineTo(mid, y2)
			line.LineTo(x2, y2)
		} else {
			line.CubicTo(mid+3*v.Zoom, y1, mid-3*v.Zoom, y2, x2, y2)
		}
		c.DrawPath(line.Path(body.Width, body.Height), body, gfx.PathStyle{Stroke: col, StrokeWidth: min(2.5, max(.55, width*v.Zoom))})
	}
	for i := v.Top(); i <= end; i++ {
		if !v.Boxes[i].Visible {
			continue
		}
		r := v.Rect(i)
		if r.X+r.W+18 < 0 || r.X >= body.Width || r.Y+r.H < 0 || r.Y >= body.Height {
			continue
		}
		b := absolute(r, body)
		p.node(c, k, locale, i, active, b)
	}
}

func (p *Panel) node(c *gfx.Canvas, k Look, locale i18n.Locale, i, active int, b gfx.Rect) {
	v := p.View
	n := v.Nodes[i]
	zoom := v.Zoom
	id := p.Controls.At(NodeButton(i))
	root := i == v.Top()
	hovered := c.Hovered() == id || c.FocusVisible() == id || c.FocusVisible() == p.BodyID && i == v.Cursor
	current := active == i
	accent := tone(k, v.Style, n.Branch)
	if root {
		accent = k.Accent
	}
	radius := float32(7)
	fill, border, ink := k.Bar, tint(k.Paper, k.Ink, .20), k.Ink
	size, weight := float32(13), float32(gfx.WeightMedium)
	if n.Item {
		size, weight = 12.5, gfx.WeightRegular
	}
	switch v.Style {
	case 1:
		fill, border = tint(k.Paper, accent, .07), tint(k.Paper, accent, .54)
		radius = 14
	case 2:
		fill, border = tint(k.Paper, accent, .16), tint(k.Paper, accent, .22)
		radius = 4
	case 3:
		fill, border = tint(k.Paper, accent, .04), tint(k.Paper, accent, .42)
		radius = 3
	}
	if root {
		fill, border = tint(k.Paper, accent, .16), accent
		size, weight = 14, gfx.WeightSemibold
	}
	if hovered {
		fill, border = tint(k.Paper, accent, .22), accent
	}
	if current {
		fill, border = tint(k.Paper, accent, .16), accent
		weight = gfx.WeightSemibold
		c.Rounded(gfx.Rect{X: b.X - 3*zoom, Y: b.Y - 3*zoom, Width: b.Width + 6*zoom, Height: b.Height + 6*zoom}, (radius+3)*zoom, accent.WithAlpha(.12))
	}
	if zoom < .23 {
		c.Rounded(b, zoom*radius, accent.WithAlpha(.65))
		return
	}
	width := float32(1)
	if current {
		width = 1.8
	}
	c.RoundedBorder(b, radius*zoom, width*zoom, border, fill)
	if v.Style == 2 {
		c.Rounded(gfx.Rect{X: b.X + 2*zoom, Y: b.Y + 4*zoom, Width: 3 * zoom, Height: b.Height - 8*zoom}, 1.5*zoom, accent)
	}
	title := n.Title
	if title == "" {
		title = i18n.Text(locale, "document_map.leaf")
	}
	if zoom >= .43 {
		text := b
		text.X += 9 * zoom
		text.Width -= 18 * zoom
		if root {
			c.DrawIcon(icons.DocumentMap, gfx.Rect{X: text.X, Y: b.Y + (b.Height-16*zoom)/2, Width: 16 * zoom, Height: 16 * zoom}, accent)
			text.X += 21 * zoom
			text.Width -= 21 * zoom
		}
		if current && !root {
			c.Rounded(gfx.Rect{X: text.X, Y: b.Y + b.Height/2 - 2.6*zoom, Width: 5.2 * zoom, Height: 5.2 * zoom}, 3*zoom, accent)
			text.X += 10 * zoom
			text.Width -= 10 * zoom
		}
		name := fitText(c, title, text.Width, size*zoom, weight)
		c.LabelCenter(name, text, gfx.TextStyle{Size: size * zoom, Weight: weight, Color: ink})
	}
	hint := i18n.Text(locale, "document_map.jump")
	c.HitWithOptions(id, b, title, gfx.HitOptions{Role: gfx.RoleButton, Selected: current, Hint: hint, SkipFocus: true})
	if i == 0 || n.Last == i || zoom < .46 {
		return
	}
	fold := p.Controls.At(FoldButton(i))
	d := min(float32(23), max(15, 18*zoom))
	symbol := "−"
	label := "document_map.collapse"
	closed := v.Collapsed[i]
	if closed {
		label = "document_map.expand"
		symbol = strconv.Itoa(n.Last - i)
		if n.Last-i > 99 {
			symbol = "99+"
			d = 25
		}
	}
	tag := gfx.Rect{X: b.Right() + max(0, 3*zoom), Y: b.Y + (b.Height-d)/2, Width: d, Height: d}
	tagFill := k.Paper
	if c.Hovered() == fold || closed {
		tagFill = tint(k.Paper, accent, .15)
	}
	c.RoundedBorder(tag, d/2, 1, tint(k.Paper, accent, .50), tagFill)
	font := float32(12)
	if closed {
		font = 10
	}
	c.LabelCenter(symbol, tag, gfx.TextStyle{Size: font, Weight: gfx.WeightMedium, Color: accent})
	target := tag
	target.Y -= 2
	target.Height += 4
	target.X -= 1
	target.Width += 2
	c.HitWithOptions(fold, target, i18n.Text(locale, label)+" · "+title, gfx.HitOptions{Role: gfx.RoleButton, Selected: closed, SkipFocus: true})
}

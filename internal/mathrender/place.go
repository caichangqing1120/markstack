package mathrender

import (
	"strings"
	"unicode/utf8"

	"markstack/internal/vectorrender"
)

func place(expr expression, size float64, measure vectorrender.Measure) box {
	base := placeBase(expr, size, measure)
	if expr.upper == nil && expr.lower == nil {
		return base
	}
	upper, lower := box{}, box{}
	if expr.upper != nil {
		upper = place(*expr.upper, size*.68, measure)
	}
	if expr.lower != nil {
		lower = place(*expr.lower, size*.68, measure)
	}
	if expr.limits {
		width := max(base.width, max(upper.width, lower.width))
		up, down := base.up, base.down
		upperY, lowerY := 0.0, 0.0
		if upper.position != nil {
			gap := size * .11
			upperY = -(base.up + gap + upper.down)
			up = base.up + gap + upper.up + upper.down
		}
		if lower.position != nil {
			gap := size * .13
			lowerY = base.down + gap + lower.up
			down = base.down + gap + lower.up + lower.down
		}
		return box{width, up, down, func(ops *[]vectorrender.Op, left, baseline float64) {
			base.position(ops, left+(width-base.width)/2, baseline)
			if upper.position != nil {
				upper.position(ops, left+(width-upper.width)/2, baseline+upperY)
			}
			if lower.position != nil {
				lower.position(ops, left+(width-lower.width)/2, baseline+lowerY)
			}
		}}
	}
	upperY, lowerY := -max(size*.57, base.up-size*.27), max(size*.33, base.down+size*.12)
	if containsSubstack(expr.upper) && upper.down > size*.35 {
		upperY = min(upperY, -upper.down-size*.22)
	}
	if containsSubstack(expr.lower) && lower.up > size*.60 {
		lowerY = max(lowerY, lower.up-size*.18)
	}
	x := base.width + size*.05
	return box{x + max(upper.width, lower.width), max(base.up, upper.up-upperY), max(base.down, lowerY+lower.down), func(ops *[]vectorrender.Op, left, baseline float64) {
		base.position(ops, left, baseline)
		if upper.position != nil {
			upper.position(ops, left+x, baseline+upperY)
		}
		if lower.position != nil {
			lower.position(ops, left+x, baseline+lowerY)
		}
	}}
}
func containsSubstack(expr *expression) bool {
	if expr == nil {
		return false
	}
	if expr.kind == "substack" {
		return true
	}
	for i := range expr.children {
		if containsSubstack(&expr.children[i]) {
			return true
		}
	}
	return false
}
func mathAtomClass(expr expression) byte {
	if (expr.kind == "overset" || expr.kind == "underset") && expr.upper == nil && expr.lower == nil && len(expr.children) > 0 {
		return mathAtomClass(expr.children[0])
	}
	if expr.kind != "" || expr.upper != nil || expr.lower != nil {
		return 'o'
	}
	switch expr.value {
	case "=", "<", ">", "≤", "≥", "≠", "≈", "≡", "∼", "≃", "≅", "∝", "∈", "∉", "∋", "⊂", "⊆", "⊃", "⊇", "→", "←", "↔", "⇒", "⇐", "⇔", "↦", ":", "∣", "∤", "⊢", "⊣", "⊨", "≼", "≽", "≺", "≻", "≪", "≫":
		return 'r'
	case "+", "−", "±", "∓", "×", "·", "÷", "∪", "∩", "⊕", "⊗", "∧", "∨":
		return 'b'
	case "(", "[", "{", "⟨", "⌊", "⌈":
		return '('
	case ",", ";":
		return 'p'
	default:
		if expr.upright && expr.value == "mod" {
			return 'b'
		}
		if expr.upright && expr.value != "" {
			return 'f'
		}
		return 'o'
	}
}
func mathInterGap(prevClass, curClass byte, size float64) float64 {
	switch {
	case curClass == 'r' || prevClass == 'r':
		if prevClass == '(' || (prevClass == 'r' && curClass == 'r') {
			return 0
		}
		return size * 0.22
	case curClass == 'b':
		if prevClass == 0 || prevClass == '(' || prevClass == 'r' || prevClass == 'b' || prevClass == 'p' {
			return 0 // unary prefix e.g. -x
		}
		return size * 0.16
	case prevClass == 'b':
		if prevClass == 'b' {
			return size * 0.16
		}
	case prevClass == 'p':
		return size * 0.14
	case prevClass == 'f' && curClass == 'o':
		return size * 0.12
	}
	return 0
}
func placeBase(expr expression, size float64, measure vectorrender.Measure) box {
	switch expr.kind {
	case "row":
		parts := make([]box, len(expr.children))
		gaps := make([]float64, len(expr.children))
		result := box{up: size * .8, down: size * .23}
		var prevClass byte
		for index, child := range expr.children {
			curClass := mathAtomClass(child)
			if index > 0 {
				if prevClass == 'b' {
					// Check if previous binary operator was actually unary!
					prevWasUnary := index == 1
					if index >= 2 {
						beforePrev := mathAtomClass(expr.children[index-2])
						prevWasUnary = beforePrev == '(' || beforePrev == 'r' || beforePrev == 'b' || beforePrev == 'p'
					}
					if !prevWasUnary {
						gaps[index] = size * 0.16
					}
				} else {
					gaps[index] = mathInterGap(prevClass, curClass, size)
				}
			}
			part := place(child, size, measure)
			parts[index] = part
			result.width += gaps[index] + part.width
			result.up, result.down = max(result.up, part.up), max(result.down, part.down)
			prevClass = curClass
		}
		result.position = func(ops *[]vectorrender.Op, x, y float64) {
			for i, part := range parts {
				x += gaps[i]
				part.position(ops, x, y)
				x += part.width
			}
		}
		return result
	case "frac":
		above := place(expr.children[0], size*.83, measure)
		below := place(expr.children[1], size*.83, measure)
		width := max(above.width, below.width) + size*.32
		axis, gap := -size*.28, size*.16
		return box{width, -axis + gap + above.down + above.up, axis + gap + below.up + below.down, func(ops *[]vectorrender.Op, x, y float64) {
			above.position(ops, x+(width-above.width)/2, y+axis-gap-above.down)
			below.position(ops, x+(width-below.width)/2, y+axis+gap+below.up)
			line(ops, max(.6, size*.065), vectorrender.Point{X: x, Y: y + axis}, vectorrender.Point{X: x + width, Y: y + axis})
		}}
	case "binom":
		above := place(expr.children[0], size*.83, measure)
		below := place(expr.children[1], size*.83, measure)
		width := max(above.width, below.width) + size*.24
		axis, gap := -size*.28, size*.16
		return box{width, -axis + gap + above.down + above.up, axis + gap + below.up + below.down, func(ops *[]vectorrender.Op, x, y float64) {
			above.position(ops, x+(width-above.width)/2, y+axis-gap-above.down)
			below.position(ops, x+(width-below.width)/2, y+axis+gap+below.up)
		}}
	case "overline":
		body := place(expr.children[0], size, measure)
		top := -body.up - size*.12
		return box{body.width + size*.08, -top + 1, body.down, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+size*.04, y)
			line(ops, max(.6, size*.065), vectorrender.Point{X: x, Y: y + top}, vectorrender.Point{X: x + body.width + size*.08, Y: y + top})
		}}
	case "underline":
		body := place(expr.children[0], size, measure)
		bot := body.down + size*.14
		return box{body.width + size*.08, body.up, bot + 1, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+size*.04, y)
			line(ops, max(.6, size*.065), vectorrender.Point{X: x, Y: y + bot}, vectorrender.Point{X: x + body.width + size*.08, Y: y + bot})
		}}
	case "overbrace":
		body := place(expr.children[0], size, measure)
		pad := size * .08
		width := max(body.width+2*pad, size*.72)
		tip := max(1.4, size*.11)
		barY := -body.up - size*.14
		strokeW := max(.65, size*.065)
		return box{width, body.up + size*.14 + tip + 1, body.down, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+(width-body.width)/2, y)
			cx := x + width/2
			line(ops, strokeW,
				vectorrender.Point{X: x, Y: y + barY + tip},
				vectorrender.Point{X: x + tip*.7, Y: y + barY},
				vectorrender.Point{X: cx - tip*.7, Y: y + barY},
				vectorrender.Point{X: cx, Y: y + barY - tip},
				vectorrender.Point{X: cx + tip*.7, Y: y + barY},
				vectorrender.Point{X: x + width - tip*.7, Y: y + barY},
				vectorrender.Point{X: x + width, Y: y + barY + tip},
			)
		}}
	case "underbrace":
		body := place(expr.children[0], size, measure)
		pad := size * .08
		width := max(body.width+2*pad, size*.72)
		tip := max(1.4, size*.11)
		barY := body.down + size*.16
		strokeW := max(.65, size*.065)
		return box{width, body.up, body.down + size*.16 + tip + 1, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+(width-body.width)/2, y)
			cx := x + width/2
			line(ops, strokeW,
				vectorrender.Point{X: x, Y: y + barY - tip},
				vectorrender.Point{X: x + tip*.7, Y: y + barY},
				vectorrender.Point{X: cx - tip*.7, Y: y + barY},
				vectorrender.Point{X: cx, Y: y + barY + tip},
				vectorrender.Point{X: cx + tip*.7, Y: y + barY},
				vectorrender.Point{X: x + width - tip*.7, Y: y + barY},
				vectorrender.Point{X: x + width, Y: y + barY - tip},
			)
		}}
	case "overset":
		base := place(expr.children[0], size, measure)
		top := place(expr.children[1], size*.68, measure)
		width := max(base.width, top.width)
		gap := size * .10
		topY := -(base.up + gap + top.down)
		return box{width, base.up + gap + top.up + top.down, base.down, func(ops *[]vectorrender.Op, x, y float64) {
			base.position(ops, x+(width-base.width)/2, y)
			top.position(ops, x+(width-top.width)/2, y+topY)
		}}
	case "underset":
		base := place(expr.children[0], size, measure)
		bot := place(expr.children[1], size*.68, measure)
		width := max(base.width, bot.width)
		gap := size * .12
		botY := base.down + gap + bot.up
		return box{width, base.up, base.down + gap + bot.up + bot.down, func(ops *[]vectorrender.Op, x, y float64) {
			base.position(ops, x+(width-base.width)/2, y)
			bot.position(ops, x+(width-bot.width)/2, y+botY)
		}}
	case "cancel", "bcancel", "xcancel":
		body := place(expr.children[0], size, measure)
		padX, padY := size*.06, size*.06
		width := body.width + 2*padX
		up, down := body.up+padY, body.down+padY
		strokeW := max(.65, size*.065)
		return box{width, up, down, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+padX, y)
			if expr.kind == "cancel" || expr.kind == "xcancel" {
				line(ops, strokeW, vectorrender.Point{X: x, Y: y + down}, vectorrender.Point{X: x + width, Y: y - up})
			}
			if expr.kind == "bcancel" || expr.kind == "xcancel" {
				line(ops, strokeW, vectorrender.Point{X: x, Y: y - up}, vectorrender.Point{X: x + width, Y: y + down})
			}
		}}
	case "accent":
		body := place(expr.children[0], size, measure)
		width := max(body.width, size*.46)
		strokeW := max(.7, size*.068)
		top := -body.up - size*.22
		mid := -body.up - size*.13
		low := -body.up - size*.06
		return box{width, body.up + size*.28, body.down, func(ops *[]vectorrender.Op, x, y float64) {
			body.position(ops, x+(width-body.width)/2, y)
			cx := x + width/2
			hw := min(width*.44, max(size*.18, body.width*.42))
			switch expr.accent {
			case "^":
				line(ops, strokeW,
					vectorrender.Point{X: cx - hw, Y: y + low},
					vectorrender.Point{X: cx, Y: y + top},
					vectorrender.Point{X: cx + hw, Y: y + low},
				)
			case "→":
				ah := max(1.6, size*.11)
				line(ops, strokeW, vectorrender.Point{X: cx - hw, Y: y + mid}, vectorrender.Point{X: cx + hw, Y: y + mid})
				line(ops, strokeW,
					vectorrender.Point{X: cx + hw - ah, Y: y + mid - ah*.75},
					vectorrender.Point{X: cx + hw, Y: y + mid},
					vectorrender.Point{X: cx + hw - ah, Y: y + mid + ah*.75},
				)
			case "~":
				line(ops, strokeW,
					vectorrender.Point{X: cx - hw, Y: y + mid + size*.03},
					vectorrender.Point{X: cx - hw*.33, Y: y + mid - size*.04},
					vectorrender.Point{X: cx + hw*.33, Y: y + mid + size*.04},
					vectorrender.Point{X: cx + hw, Y: y + mid - size*.03},
				)
			case "˙":
				r := max(.9, size*.045)
				line(ops, strokeW*1.35, vectorrender.Point{X: cx - r, Y: y + mid}, vectorrender.Point{X: cx + r, Y: y + mid})
			case "¨":
				r := max(.8, size*.04)
				sep := max(1.8, size*.11)
				line(ops, strokeW*1.35, vectorrender.Point{X: cx - sep - r, Y: y + mid}, vectorrender.Point{X: cx - sep + r, Y: y + mid})
				line(ops, strokeW*1.35, vectorrender.Point{X: cx + sep - r, Y: y + mid}, vectorrender.Point{X: cx + sep + r, Y: y + mid})
			default:
				line(ops, strokeW, vectorrender.Point{X: cx - hw, Y: y + mid}, vectorrender.Point{X: cx + hw, Y: y + mid})
			}
		}}
	case "sqrt":
		body := place(expr.children[0], size, measure)
		lead, top := size*.7, -body.up-size*.12
		var deg box
		extraLead := 0.0
		if len(expr.children) > 1 {
			deg = place(expr.children[1], size*.58, measure)
			extraLead = max(0, deg.width-lead*.45)
		}
		totalLead := lead + extraLead
		return box{totalLead + body.width + size*.12, max(-top+1, deg.up+size*.35), body.down, func(ops *[]vectorrender.Op, x, y float64) {
			if deg.position != nil {
				deg.position(ops, x+extraLead*.3, y-size*.36)
			}
			rx := x + extraLead
			body.position(ops, totalLead+x, y)
			line(ops, max(.6, size*.065), vectorrender.Point{X: rx, Y: y - size*.18}, vectorrender.Point{X: rx + lead*.28, Y: y - size*.28}, vectorrender.Point{X: rx + lead*.55, Y: y + body.down}, vectorrender.Point{X: rx + lead*.92, Y: y + top}, vectorrender.Point{X: rx + lead + body.width + size*.1, Y: y + top})
		}}
	case "matrix", "aligned", "cases", "substack":
		return placeGrid(expr.rows, expr.kind, expr.columnSpec, size, measure)
	case "delimiters":
		body := place(expr.children[1], size, measure)
		fontSize := max(size, (body.up+body.down)*.88)
		left, right := place(expr.children[0], fontSize, measure), place(expr.children[2], fontSize, measure)
		shiftL := (body.down - body.up + left.up - left.down) / 2
		shiftR := (body.down - body.up + right.up - right.down) / 2
		return box{left.width + body.width + right.width, max(body.up, max(left.up-shiftL, right.up-shiftR)), max(body.down, max(left.down+shiftL, right.down+shiftR)), func(ops *[]vectorrender.Op, x, y float64) {
			left.position(ops, x, y+shiftL)
			body.position(ops, x+left.width, y)
			right.position(ops, x+left.width+body.width, y+shiftR)
		}}
	default:
		if strings.Contains("∑∫∏∮∐⋃⋂⨁⨂⋁⋀∬∭", expr.value) && expr.value != "" {
			size *= 1.25
		}
		width := measure(expr.value, size)
		if expr.mono && strings.IndexFunc(expr.value, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
			// Courier, Go Mono and Viva's reference monospace cell use .6 em.
			// Proportional advances put a wide glyph over the cell after an i.
			const asciiMonoAdvance = .6
			width = float64(len(expr.value)) * size * asciiMonoAdvance
		}
		up, down := size*.8, size*.23
		outlineWidth, outlineUp, outlineDown, outline := vectorrender.OutlineMathText(expr.value, size)
		if len(outline) > 0 {
			width, up, down = outlineWidth, max(up, outlineUp), max(down, outlineDown)
		}
		return box{width, up, down, func(ops *[]vectorrender.Op, x, y float64) {
			if expr.value != "" {
				var points []vectorrender.Point
				if len(outline) > 0 {
					points = make([]vectorrender.Point, len(outline))
					for i, point := range outline {
						points[i] = vectorrender.Point{X: x + point.X, Y: y + point.Y}
					}
				}
				*ops = append(*ops, vectorrender.Op{
					Kind:   vectorrender.Text,
					At:     vectorrender.Point{X: x, Y: y},
					Width:  width,
					Size:   size,
					Text:   expr.value,
					Points: points,
					Italic: expr.italic,
					Bold:   expr.bold,
					Mono:   expr.mono,
				})
			}
		}}
	}
}

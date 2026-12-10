package main

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"markstack/internal/diagramrender"
	"markstack/internal/markdownedit"
	"markstack/internal/mathrender"
	"markstack/internal/vectorrender"
)

func nativeMeasure(canvas *gfx.Canvas, face ...gfx.FontFace) vectorrender.Measure {
	style := gfx.TextStyle{}
	if len(face) != 0 {
		style.Face = face[0]
	}
	return func(value string, size float64) float64 {
		style.Size = float32(size)
		return float64(canvas.TextWidthStyle(value, style))
	}
}

func technicalScene(canvas *gfx.Canvas, value string, math bool, size float32, face ...gfx.FontFace) (vectorrender.Scene, error) {
	if math {
		return mathrender.Layout(value, float64(size)*1.3, nativeMeasure(canvas, face...))
	}
	return diagramrender.Layout(value, nativeMeasure(canvas, face...))
}

func technicalBlock(block *markdown.Block, math bool) bool {
	return math || block.Kind == markdown.Code && strings.EqualFold(markdownedit.FenceLanguage(block.Info), "mermaid")
}

func vectorFit(scene vectorrender.Scene, width float32) float32 {
	return min(1, max(1, width)/float32(scene.Width))
}

func vectorVisible(bounds, clip ui.Rect) bool {
	return clip == (ui.Rect{}) || bounds.Right() >= clip.X && bounds.X <= clip.Right() && bounds.Bottom() >= clip.Y && bounds.Y <= clip.Bottom()
}

func paintAxisAlignedLine(canvas *gfx.Canvas, x, y, scale float32, stroke ui.Color, thickness float32, dashed bool, points []vectorrender.Point, clip ui.Rect) bool {
	if len(points) < 2 {
		return true
	}
	for index := 1; index < len(points); index++ {
		a, b := points[index-1], points[index]
		if a.X != b.X && a.Y != b.Y {
			return false
		}
	}
	if thickness < 0.75 {
		thickness = 0.75
	}
	half := thickness * 0.5
	const dashLen, gapLen = float32(5), float32(4)
	dashScaled, period := dashLen*scale, (dashLen+gapLen)*scale
	if period < 2 {
		dashScaled, period = 2, 3.6
	}
	hasClip := clip != (ui.Rect{})
	for index := 1; index < len(points); index++ {
		a, b := points[index-1], points[index]
		ax, ay := x+float32(a.X)*scale, y+float32(a.Y)*scale
		bx, by := x+float32(b.X)*scale, y+float32(b.Y)*scale
		if a.X == b.X {
			lo, hi := min(ay, by), max(ay, by)
			if hi <= lo {
				continue
			}
			if hasClip && (ax+half < clip.X || ax-half > clip.Right() || hi < clip.Y || lo > clip.Bottom()) {
				continue
			}
			if !dashed {
				if hasClip {
					lo = max(lo, clip.Y-half)
					hi = min(hi, clip.Bottom()+half)
				}
				if hi > lo {
					canvas.Fill(ui.Rect{X: ax - half, Y: lo, Width: thickness, Height: hi - lo}, stroke)
				}
				continue
			}
			start := lo
			end := hi
			if hasClip {
				if clip.Y > lo {
					step := float32(int((clip.Y - lo) / period))
					start = lo + step*period
				}
				end = min(hi, clip.Bottom()+period)
			}
			for pos := start; pos < end; pos += period {
				dashEnd := min(pos+dashScaled, hi)
				if dashEnd > pos {
					canvas.Fill(ui.Rect{X: ax - half, Y: pos, Width: thickness, Height: dashEnd - pos}, stroke)
				}
			}
		} else {
			lo, hi := min(ax, bx), max(ax, bx)
			if hi <= lo {
				continue
			}
			if hasClip && (ay+half < clip.Y || ay-half > clip.Bottom() || hi < clip.X || lo > clip.Right()) {
				continue
			}
			if !dashed {
				if hasClip {
					lo = max(lo, clip.X-half)
					hi = min(hi, clip.Right()+half)
				}
				if hi > lo {
					canvas.Fill(ui.Rect{X: lo, Y: ay - half, Width: hi - lo, Height: thickness}, stroke)
				}
				continue
			}
			start := lo
			end := hi
			if hasClip {
				if clip.X > lo {
					step := float32(int((clip.X - lo) / period))
					start = lo + step*period
				}
				end = min(hi, clip.Right()+period)
			}
			for pos := start; pos < end; pos += period {
				dashEnd := min(pos+dashScaled, hi)
				if dashEnd > pos {
					canvas.Fill(ui.Rect{X: pos, Y: ay - half, Width: dashEnd - pos, Height: thickness}, stroke)
				}
			}
		}
	}
	return true
}

func paintVector(canvas *gfx.Canvas, scene vectorrender.Scene, x, y, scale float32, clip ui.Rect, appearance markdownAppearance, textColor ui.Color, selection ...ui.Color) {
	palette := appearance.palette
	connectorStroke := palette.muted.Mix(palette.ink, 0.16)
	nodeStroke := palette.border.Mix(appearance.link, 0.38)
	nodeFill := palette.background.Mix(appearance.link, 0.065)
	if palette.background.Red < 0.25 {
		nodeFill = palette.background.Mix(appearance.link, 0.12)
		nodeStroke = palette.border.Mix(appearance.link, 0.44)
	}
	for _, op := range scene.Ops {
		left, baseline := x+float32(op.At.X)*scale, y+float32(op.At.Y)*scale
		bounds := ui.Rect{X: left, Y: baseline, Width: float32(op.Width) * scale, Height: float32(op.Height) * scale}
		size := float32(op.Size) * scale
		switch op.Kind {
		case vectorrender.Text:
			weight := float32(gfx.WeightRegular)
			if op.Bold {
				weight = gfx.WeightSemibold
			}
			style := gfx.TextStyle{Size: size, Weight: weight, Italic: op.Italic, Mono: op.Mono, Color: textColor, Face: appearance.fontFace, MonoFace: appearance.codeFace}
			actualW := canvas.TextWidthStyle(op.Text, style)
			if len(op.Points) > 0 {
				actualW = bounds.Width
			}
			drawW := max(bounds.Width, actualW) + 4
			drawX := left
			if !op.AlignLeft {
				drawX = left + (bounds.Width-drawW)/2
			}
			textHeight := max(size*1.25, size+4*scale)
			if op.Label {
				background := ui.Rect{X: drawX - 3*scale, Y: baseline - size, Width: drawW + 6*scale, Height: textHeight}
				if vectorVisible(background, clip) {
					canvas.Rounded(background, 3*scale, palette.background)
				}
			}
			textBounds := ui.Rect{X: drawX, Y: baseline - size*.89, Width: drawW, Height: max(size*1.2, size*1.15)}
			if vectorVisible(textBounds, clip) && textBounds.Y+textBounds.Height*0.5 < clip.Bottom() {
				if len(selection) > 0 && selection[0].Alpha > 0 {
					// Highlight measured glyph runs, preserving connectors, axes and
					// node fills. Copy still returns the complete technical source.
					highlight := textBounds
					highlight.Width = actualW
					canvas.Rounded(highlight, 2*scale, selection[0])
				}
				if len(op.Points) > 0 {
					outline := op
					outline.Kind, outline.Size = vectorrender.Polygon, 0
					paintVector(canvas, vectorrender.Scene{Ops: []vectorrender.Op{outline}}, x, y, scale, clip, appearance, textColor)
				} else {
					canvas.Label(op.Text, textBounds, style)
				}
			}
		case vectorrender.Rect:
			if vectorVisible(bounds, clip) {
				rectFill, rectStroke := nodeFill, nodeStroke
				radius := float32(op.Radius) * scale
				if op.Group {
					rectFill = palette.background.Mix(appearance.codeFill, 0.52)
					rectStroke = palette.border.Mix(palette.muted, 0.42)
				} else {
					if radius == 0 {
						radius = 4 * scale
					}
					if custom, ok := vectorFillUIColor(op.Fill); ok {
						if palette.background.Red < 0.25 {
							rectFill = palette.background.Mix(custom, 0.28)
							rectStroke = palette.border.Mix(custom, 0.52)
						} else {
							rectFill = custom
						}
					}
				}
				borderW := max(1, min(size, 1.35*scale))
				canvas.RoundedBorder(bounds, radius, borderW, rectStroke, rectFill)
			}
		case vectorrender.Line, vectorrender.Polygon:
			if len(op.Points) == 0 {
				continue
			}
			if op.Kind == vectorrender.Line && paintAxisAlignedLine(canvas, x, y, scale, connectorStroke, float32(op.Size), op.Dashed, op.Points, clip) {
				continue
			}
			first := op.Points[0]
			minX, maxX, minY, maxY := first.X, first.X, first.Y, first.Y
			for _, point := range op.Points[1:] {
				minX, maxX = min(minX, point.X), max(maxX, point.X)
				minY, maxY = min(minY, point.Y), max(maxY, point.Y)
			}
			pad := max(2, op.Size*2)
			localX, localY := minX-pad, minY-pad
			width, height := float32(maxX+pad-localX), float32(maxY+pad-localY)
			pathBounds := ui.Rect{X: x + float32(localX)*scale, Y: y + float32(localY)*scale, Width: width * scale, Height: height * scale}
			strokeOverhang := float32(pad) * max(0, 1-scale)
			if !vectorVisible(pathBounds.Inset(gfx.All(-strokeOverhang)), clip) {
				continue
			}
			builder := canvas.PathBuilder()
			builder.MoveTo(float32(first.X-localX), float32(first.Y-localY))
			contourStart, closedContour := first, false
			for _, point := range op.Points[1:] {
				if op.Text != "" && closedContour {
					if point == first {
						continue // Skip the zero-area bridge back to the first contour.
					}
					builder.MoveTo(float32(point.X-localX), float32(point.Y-localY))
					contourStart, closedContour = point, false
					continue
				}
				builder.LineTo(float32(point.X-localX), float32(point.Y-localY))
				if op.Text != "" && point == contourStart {
					builder.Close()
					closedContour = true
				}
			}
			style := gfx.PathStyle{Stroke: connectorStroke, StrokeWidth: float32(op.Size), Dashed: op.Dashed}
			if op.Kind == vectorrender.Polygon {
				if !closedContour {
					builder.Close()
				}
				style.Fill = nodeFill
				style.Stroke = nodeStroke
				if op.Size == 0 {
					style.Fill = connectorStroke
					style.Stroke = ui.Color{}
					if op.Text != "" {
						style.Fill = textColor
					}
				}
				if custom, ok := vectorFillUIColor(op.Fill); ok {
					style.Fill = custom
				}
			}
			canvas.DrawPath(builder.Path(width, height), pathBounds, style)
		}
	}
}

func vectorFillUIColor(hex string) (ui.Color, bool) {
	if len(hex) != 7 || hex[0] != '#' {
		return ui.Color{}, false
	}
	nibble := func(b byte) (uint8, bool) {
		switch {
		case b >= '0' && b <= '9':
			return b - '0', true
		case b >= 'a' && b <= 'f':
			return b - 'a' + 10, true
		case b >= 'A' && b <= 'F':
			return b - 'A' + 10, true
		default:
			return 0, false
		}
	}
	pair := func(hi, lo byte) (uint8, bool) {
		a, ok1 := nibble(hi)
		b, ok2 := nibble(lo)
		return a*16 + b, ok1 && ok2
	}
	r, ok1 := pair(hex[1], hex[2])
	g, ok2 := pair(hex[3], hex[4])
	b, ok3 := pair(hex[5], hex[6])
	if !ok1 || !ok2 || !ok3 {
		return ui.Color{}, false
	}
	return ui.RGBA(r, g, b, 1), true
}

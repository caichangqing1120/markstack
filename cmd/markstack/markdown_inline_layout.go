package main

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type inlineDrawRun struct {
	partIndex int
	row       int
	textStart int
	text      string
	markdownPreviewImage
	bounds ui.Rect
}

func inlinePreviewText(parts []inlinePreviewPart) string {
	var value strings.Builder
	for _, part := range parts {
		value.WriteString(part.text)
	}
	return value.String()
}

func layoutInlineMedia(canvas *gfx.Canvas, parts []inlinePreviewPart, style components.MarkdownStyle, width float32) ([]inlineDrawRun, float32) {
	lineHeight := max(style.LineHeight, style.Size*1.4)
	rowHeights := []float32{lineHeight}
	var runs []inlineDrawRun
	row, x := 0, float32(0)
	nextRow := func() {
		row++
		rowHeights = append(rowHeights, lineHeight)
		x = 0
	}
	textStyle := gfx.TextStyle{Size: style.Size, Weight: gfx.WeightRegular, Face: style.Face}
	textOffset := 0
	for partIndex, part := range parts {
		if part.remoteLabel != "" {
			imageWidth := min(width, float32(280))
			if x > 0 && x+imageWidth > width {
				nextRow()
			}
			runs = append(runs, inlineDrawRun{partIndex: partIndex, row: row, markdownPreviewImage: part.markdownPreviewImage, bounds: ui.Rect{X: x, Width: imageWidth, Height: 36}})
			rowHeights[row] = max(rowHeights[row], 44)
			x += imageWidth + 8
			continue
		}
		if part.bitmap.Width > 0 && part.bitmap.Height > 0 {
			scale := min(float32(1), width/float32(part.bitmap.Width), 260/float32(part.bitmap.Height)) * markdownImageScale(part.ref.Title)
			imageWidth, imageHeight := float32(part.bitmap.Width)*scale, float32(part.bitmap.Height)*scale
			if x > 0 && x+imageWidth > width {
				nextRow()
			}
			runs = append(runs, inlineDrawRun{partIndex: partIndex, row: row, markdownPreviewImage: part.markdownPreviewImage,
				bounds: ui.Rect{X: x, Width: imageWidth, Height: imageHeight}})
			rowHeights[row] = max(rowHeights[row], imageHeight+8)
			x += imageWidth + 8
			continue
		}
		remaining, base := part.text, 0
		firstWidth := max(1, width-x)
		rows := canvas.WrapRowsStyle(nil, remaining, textStyle, firstWidth)
		for index := 0; index < len(rows); index++ {
			segment := rows[index]
			value := remaining[segment.Start:segment.End]
			measured := htmlTextAdvance(canvas, value, textStyle)
			if measured > width-x+.5 && x > 0 {
				nextRow()
				rows = canvas.WrapRowsStyle(rows[:0], remaining, textStyle, width)
				firstWidth, index = width, -1
				continue
			}
			if value != "" {
				runs = append(runs, inlineDrawRun{partIndex: partIndex, row: row, text: value, textStart: textOffset + base + segment.Start,
					bounds: ui.Rect{X: x, Width: min(max(1, width-x), measured+2), Height: lineHeight}})
				x += measured + 2
			}
			if index+1 < len(rows) {
				nextRow()
				// Only the first row shares space with an image/earlier part.
				// Rewrap its remainder once at full width, preserving byte ranges.
				if index == 0 && firstWidth != width {
					shift := rows[index+1].Start
					remaining, base = remaining[shift:], base+shift
					rows = canvas.WrapRowsStyle(rows[:0], remaining, textStyle, width)
					firstWidth, index = width, -1
				}
			}
		}
		textOffset += len(part.text)
	}
	y := float32(0)
	rowY := make([]float32, len(rowHeights))
	for index, height := range rowHeights {
		rowY[index] = y
		y += height
	}
	for index := range runs {
		row := runs[index].row
		runs[index].bounds.Y = rowY[row] + rowHeights[row] - runs[index].bounds.Height
	}
	return runs, max(lineHeight, y)
}

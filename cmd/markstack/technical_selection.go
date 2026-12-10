package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (block *previewBlock) technicalOffsetAt(canvas *gfx.Canvas, point ui.Point) int {
	return technicalRunsOffsetAt(canvas, block.technical, block.technicalOrigin, point)
}

func technicalRunsOffsetAt(canvas *gfx.Canvas, runs []technicalRun, origin, point ui.Point) int {
	x, y := point.X-origin.X, point.Y-origin.Y
	row := 0
	for row+1 < len(runs) && y >= runs[row].rowTop+runs[row].rowHeight {
		row++
	}
	for index := row; index < len(runs) && runs[index].rowTop == runs[row].rowTop; index++ {
		run := runs[index]
		if x <= run.bounds.X+run.bounds.Width {
			if run.length > 0 {
				if x > run.bounds.X+run.bounds.Width/2 {
					return run.start + run.visibleLength()
				}
				return run.start
			}
			return run.start + canvas.TextOffsetAtStyle(run.text, run.style, x-run.bounds.X)
		}
		if index+1 == len(runs) || runs[index+1].rowTop != run.rowTop {
			return run.start + run.visibleLength()
		}
	}
	return runs[len(runs)-1].start + runs[len(runs)-1].visibleLength()
}

func (block *previewBlock) technicalCaret(canvas *gfx.Canvas, offset int, upstream bool) ui.Rect {
	runs := block.technical
	for index, run := range runs {
		if run.length <= 0 || offset < run.start || offset > run.start+run.length {
			continue
		}
		last := index
		for last+1 < len(runs) && runs[last+1].start == run.start && runs[last+1].length == run.length {
			last++
		}
		if !upstream && offset == run.start+run.length && last+1 < len(runs) && runs[last+1].start == offset {
			continue
		}
		if offset > run.start {
			run = runs[last]
			return ui.Rect{X: block.technicalOrigin.X + run.bounds.X + run.bounds.Width, Y: block.technicalOrigin.Y + run.rowTop, Width: 1, Height: run.rowHeight}
		}
		return ui.Rect{X: block.technicalOrigin.X + run.bounds.X, Y: block.technicalOrigin.Y + run.rowTop, Width: 1, Height: run.rowHeight}
	}
	index := 0
	for index+1 < len(runs) && (offset > runs[index].start+runs[index].visibleLength() || !upstream && offset == runs[index+1].start) {
		index++
	}
	run := runs[index]
	if run.scene.Width > 0 {
		x := run.bounds.X
		if offset > run.start {
			x += run.bounds.Width
		}
		return ui.Rect{X: block.technicalOrigin.X + x, Y: block.technicalOrigin.Y + run.rowTop, Width: 1, Height: run.rowHeight}
	}
	position := max(0, min(len(run.text), offset-run.start))
	return ui.Rect{
		X: block.technicalOrigin.X + run.bounds.X + canvas.TextCaretStyle(run.text, run.style, position),
		Y: block.technicalOrigin.Y + run.rowTop, Width: 1, Height: run.rowHeight,
	}
}

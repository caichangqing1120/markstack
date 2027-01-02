//go:build litheplugin && cgo

package main

/*
#include "bridge.h"
*/
import "C"

// Keep a paragraph-local position through pointer capture, even when the
// pointer is over another row. Never infer source offsets from pixel widths.
func (r *richLine) hitAt(x, y float32) int {
	if len(r.lines) == 0 || r.lineHeight <= 0 {
		return -1
	}
	n := min(len(r.lines)-1, max(0, int(y/r.lineHeight)))
	stops := r.lines[n].stops
	pos := stops[0].index
	for j := 1; j < len(stops); j++ {
		if x < (stops[j-1].x+stops[j].x)/2 {
			break
		}
		pos = stops[j].index
	}
	return pos
}

// The source row owns pointer capture. Convert the live position to each
// adjacent row's local coordinates, including the document scroll offset.
func (r *richLine) dragTo(x, y float32, release bool) bool {
	p := r.owner
	if p == nil || !selectableBlock(r.block) || p.composing || p.blocked || p.preview || p.adding || p.span != nil {
		return false
	}
	step := 1
	if y < 0 {
		step = -1
	}
	if y >= 0 && y < r.height {
		p.drag = nil
		return false
	}
	for i := r.index + step; i >= 0 && i < len(p.doc.Blocks); i += step {
		row := p.rows[i]
		if !selectableBlock(p.doc.Blocks[i]) || row == nil || !row.ready {
			break
		}
		target, ok := row.rich.(*richLine)
		if !ok || target.frameID != r.frameID || target.text != p.doc.Blocks[i].Text || target.fallback {
			break
		}
		dy := y + float32(C.ms_row_y(r.row)-C.ms_row_y(target.row))
		if step > 0 && dy > target.height+rowGap/2 || step < 0 && dy < -rowGap/2 {
			continue
		}
		pos := target.hitAt(x+float32(C.ms_row_x(r.row)-C.ms_row_x(target.row)), dy)
		if pos < 0 {
			break
		}
		p.drag = &pointerRange{r.index, r.anchor, i, pos, release}
		r.clicked = false
		return true
	}
	p.drag = nil
	return false
}

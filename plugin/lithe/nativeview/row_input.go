//go:build litheplugin && cgo

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// Use a real native editor from the first frame. Changing a label must not
// replace the host editor: pointer capture, IME and selection belong to it.
func (f *frame) writingRow(i int) {
	p := f.panel
	if p.rows == nil {
		p.rows = make(map[int]*writingRow)
	}
	r := p.rows[i]
	if r == nil {
		r = &writingRow{}
		p.rows[i] = r
	}
	b := p.doc.Blocks[i]
	active := p.selected == i && p.span == nil
	value := b.Text
	label := fmt.Sprintf(p.t("编辑 %d", "Edit %d"), i+1)
	if active {
		value = p.draft
		label = p.t("编辑段落", "Edit paragraph")
	}
	height := p.rowHeight(i, b, value)
	f.richInput(i, r, height, func() {
		if s := p.span; s != nil && s.first == i {
			f.spanInput(i, height)
			line := r.rich.(*richLine)
			line.text = b.Text
			line.focused = false
			if line.clicked && !p.composing && !p.local() {
				pos := line.head
				line.clicked = false
				f.afterInput = func() { p.selectBlock(i); p.start, p.end, p.selectHit = pos, pos, true }
			}
			return
		}
		line := r.rich.(*richLine)
		// Off-focus text already has a full pointer surface, layout and hit
		// map. Retain a native field for keyboard focus and fallback text.
		// After a history reset the host must see the next seed, even when
		// the last painted text is identical. A measured row alone is not
		// a live input and must not suppress re-initialization.
		if p.virtual() && r.ready && r.text == value && !active && !r.active && !line.clicked && !line.focused &&
			!line.fallback && line.measuredWidth > 0 && line.measureKey == value &&
			line.enabled() && selectableBlock(b) && p.switchTo == nil {
			line.text = value
			line.focused, line.composing = false, false
			line.start, line.end, line.caret = 0, 0, 0
			line.idleLabel = label
			return
		}
		f.editRow(i, -1, r, value, label, height)
	})
}

func (f *frame) editRow(i, cell int, r *writingRow, value, label string, height int) {
	p := f.panel
	active := p.selected == i && (cell < 0 || p.cell == cell)
	b := p.doc.Blocks[i]
	// Retire old history before a new field takes the same row.
	if r.ready && (active && p.focus || !active && (r.active || r.text != value)) {
		f.err = C.ms_reset_field(f.native, f.ctx, 21)
		r.ready = false
		r.active = false
		if cell >= 0 {
			f.repaint = true
			f.label(value, 16, false)
			return
		}
		r.rich.(*richLine).clicked = false
		f.repaint = true
		if b.Preview != "" {
			f.markdown(22, b.Preview, label)
		} else {
			f.label(" ", 16, true)
		}
		return
	}
	var seed *C.char
	var focus C.int
	start, end := -1, -1
	if !r.ready {
		seed = C.CString(value)
		defer C.free(unsafe.Pointer(seed))
		start, end = 0, 0
		r.text = value
	}
	if active && (p.focus || p.selectHit) {
		focus = 1
		if p.selectHit {
			start, end = p.start, p.end
		}
		p.fieldSeed = value
		p.selectHit = false
	}
	title := C.CString(label)
	defer C.free(unsafe.Pointer(title))
	var state C.VivaInputState
	line, _ := r.rich.(*richLine)
	if line != nil && line.clicked {
		if !p.composing && line.text == value {
			start, end = min(line.anchor, line.head), max(line.anchor, line.head)
			focus = 1
			if !active {
				f.pick = i
			}
			f.repaint = true
		}
		line.clicked = false
	}
	rc := C.ms_input(f.native, f.ctx, 21, title, seed, C.uint32_t(len(value)), focus, C.int(start), C.int(end), C.int(height), &state)
	if rc == 0 && line != nil {
		line.text = C.GoStringN(state.value.data, C.int(state.value.len))
		line.start, line.end, line.caret = int(state.selection_start), int(state.selection_end), int(state.caret)
		line.focused = state.flags&C.VIVA_INPUT_FOCUSED != 0
		line.composing = state.flags&C.VIVA_INPUT_COMPOSING != 0
		line.markA, line.markZ = int(state.composition_start), int(state.composition_end)
	}
	if rc == C.VIVA_ERR_LIMIT {
		if active {
			p.rejectInput()
			f.repaint = true
		}
		return
	}
	if rc != 0 {
		f.err = rc
		return
	}
	r.ready = true
	if active {
		r.active = true
		f.sample(state)
	} else if state.flags&C.VIVA_INPUT_FOCUSED != 0 {
		if cell >= 0 {
			f.afterInput = func() { p.pickCell(i, cell, true) }
		} else {
			f.pick = i
		}
	}
}

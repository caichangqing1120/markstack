//go:build litheplugin && cgo

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"unsafe"
)

func (p *panel) selectionLabel() string {
	if p.blocked && p.local() {
		return p.t("未同步草稿", "Unsynced draft")
	}
	return p.t("跨段选区", "Paragraph selection")
}

// During a cross-paragraph drag, keyboard input and clipboard use one native
// value. The actual paragraphs continue to paint selection in their own runs.
func (f *frame) spanInput(i, height int) {
	p := f.panel
	s := p.span
	if s == nil || i != s.first {
		return
	}
	// Never reuse another drag's native undo history. Keep its original
	// painted selection in place for the reset frame.
	if p.focus && !p.fieldReady {
		f.err = C.ms_reset_field(f.native, f.ctx, 27)
		p.fieldReady = f.err == 0
		f.repaint = true
		return
	}
	name := C.CString(p.selectionLabel())
	defer C.free(unsafe.Pointer(name))
	var seed *C.char
	start, end := -1, -1
	var focus C.int
	if p.focus {
		seed = C.CString(p.draft)
		defer C.free(unsafe.Pointer(seed))
		focus = 1
		start, end = p.start, p.end
		p.fieldSeed = p.draft
		p.selectHit = false
	}
	var state C.VivaInputState
	rc := C.ms_input(f.native, f.ctx, 27, name, seed, C.uint32_t(len(p.draft)), focus, C.int(start), C.int(end), C.int(height), &state)
	if rc == C.VIVA_ERR_LIMIT {
		p.rejectInput()
		f.repaint = true
		return
	}
	if rc != 0 {
		f.err = rc
		return
	}
	visible := p.showSelectionDraft()
	f.sample(state)
	if visible != p.showSelectionDraft() {
		f.repaint = true
	}
}

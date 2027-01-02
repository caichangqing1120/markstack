//go:build litheplugin && cgo

package main

/*
#include "bridge.h"

static VivaStatus ms_formula_line(Panel *p, VivaCtx ctx, float x, float y, float w, float h, float thickness, VivaPathCommand *cmds, uint32_t count) {
    VivaPaintPathArgs a={.size=sizeof a, .x=x,.y=y,.width=w,.height=h,.view_box=w,.view_height=h,
        .stroke_width=thickness,.stroke={.token=VIVA_COLOR_FOREGROUND},.cap=VIVA_CAP_ROUND,.join=VIVA_JOIN_ROUND,
        .commands=cmds,.command_count=count};
    return viva_paint_path(p->call,ctx,&a);
}
*/
import "C"

import (
	"markstack/internal/vectorrender"
	"unsafe"
)

// The native field retains IME, selection and undo. A formula uses the same
// layout engine as the desktop editor, measured against the current host font.
func (r *richLine) measureFormulas(p *C.Panel, ctx C.VivaCtx, size float32) []formulaToken {
	return formulaTokens(r.block, r.text, size, func(s string, em float64) float64 {
		if s == "" {
			return 0
		}
		data := C.CString(s)
		defer C.free(unsafe.Pointer(data))
		w := C.ms_caret(p, ctx, data, C.uint32_t(len(s)), C.int(len(s)), C.float(em), 0)
		if w <= 0 {
			return vectorrender.Approximate(s, em)
		}
		return float64(w)
	})
}

func (r *richLine) editingFormula() int {
	// Keep the layout used for pointer-down until the matching release.
	// Expanding a formula under a stationary pointer would move its hit stops
	// and turn a simple click into a replacement selection.
	if r.dragging {
		return r.activeFormula
	}
	if r.focused {
		for _, s := range r.block.Styles {
			if s.Kind == "math" && r.caret >= s.Start && r.caret <= s.End {
				return s.Start
			}
		}
	}
	return -1
}

func paintFormula(p *C.Panel, ctx C.VivaCtx, scene vectorrender.Scene, x, y, w, h float32) C.VivaStatus {
	if w < 1 || h < 1 {
		return 0
	}
	scale := min(float32(1), w/float32(scene.Width), h/float32(scene.Height))
	sw, sh := float32(scene.Width)*scale, float32(scene.Height)*scale
	left, top := x+(w-sw)/2, y+(h-sh)/2
	for _, op := range scene.Ops {
		var rc C.VivaStatus
		switch op.Kind {
		case vectorrender.Text:
			size := float32(op.Size) * scale
			weight := float32(0)
			if op.Bold {
				weight = .4
			}
			str := C.CString(op.Text)
			rc = C.ms_glyphs(p, ctx, str, C.uint32_t(len(op.Text)), C.float(left+float32(op.At.X)*scale), C.float(top+float32(op.At.Y)*scale-size*.94), C.float(float32(op.Width)*scale+size*.6), C.float(size*1.26), C.float(size), C.float(weight), C.VIVA_COLOR_FOREGROUND)
			C.free(unsafe.Pointer(str))
		case vectorrender.Line:
			if len(op.Points) < 2 || len(op.Points) > 512 {
				continue
			}
			commands := make([]C.VivaPathCommand, len(op.Points))
			for j, pt := range op.Points {
				commands[j] = C.VivaPathCommand{kind: C.VIVA_PATH_LINE, x: C.float(float32(pt.X) * scale), y: C.float(float32(pt.Y) * scale)}
			}
			commands[0].kind = C.VIVA_PATH_MOVE
			rc = C.ms_formula_line(p, ctx, C.float(left), C.float(top), C.float(sw), C.float(sh), C.float(max(.8, float32(op.Size)*scale)), &commands[0], C.uint32_t(len(commands)))
		}
		if rc != 0 {
			return rc
		}
	}
	return 0
}

// Keep the preview and its original editable body together. During editing
// only the upper strip is occupied by the one-line native text area. Wrapped
// or multiline input always keeps the whole text area unobscured.
func (r *richLine) paintDisplayFormula(p *C.Panel, ctx C.VivaCtx, width, height float32) C.VivaStatus {
	if r.displayKey != r.text || r.displayWidth != width {
		r.displayKey, r.displayWidth = r.text, width
		r.displayTokens = r.measureFormulas(p, ctx, 20)
		r.displayOneLine = false
		if len(r.displayTokens) > 0 && width > 20 {
			data := C.CString(r.text)
			defer C.free(unsafe.Pointer(data))
			var ends [64]C.uint32_t
			r.displayOneLine = C.ms_wrap(p, ctx, data, C.uint32_t(len(r.text)), C.float(width-14), 16, 0, &ends[0]) == 1
		}
	}
	if len(r.displayTokens) == 0 || r.composing {
		return 0
	}
	y := float32(0)
	if r.focused {
		if !r.displayOneLine {
			return 0
		}
		y = 34
	}
	if height-y < 12 {
		return 0
	}
	C.ms_rect(p, ctx, 0, C.float(y), C.float(width), C.float(height-y), C.VIVA_COLOR_BACKGROUND)
	return paintFormula(p, ctx, r.displayTokens[0].scene, 5, y+3, width-10, height-y-6)
}

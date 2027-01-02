//go:build litheplugin && cgo

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"markstack/internal/editorhost/protocol"
	"markstack/internal/markdownview"
	"runtime/cgo"
	"slices"
	"strings"
	"unicode/utf8"
	"unsafe"
)

type richLine struct {
	idleLabel                                     string
	picture, measuredPicture                      inlinePicture
	stackPicture                                  bool
	owner                                         *panel
	index                                         int
	height                                        float32
	frameID                                       uint64
	displayKey                                    string
	displayWidth                                  float32
	displayTokens                                 []formulaToken
	displayOneLine                                bool
	activeFormula                                 int
	formulaHeight                                 float32
	stylesCurrent                                 bool
	row                                           *C.RichRow
	text                                          string
	block                                         protocol.Block
	focused, composing, dragging, clicked         bool
	anchor, head, start, end, caret, markA, markZ int
	lines                                         []visualLine
	measureKey                                    string
	measuredWidth                                 float32
	measuredSize                                  float32
	measuredStyles                                []protocol.Style
	lineHeight                                    float32
	preferredHeight                               int
	fallback                                      bool
}
type visualLine struct {
	pictureX float32
	stops    []stop
	runs     []richRun
}
type stop struct {
	index int
	x     float32
}

//export msDropRow
func msDropRow(handle C.uintptr_t) { cgo.Handle(handle).Delete() }

//export msRowPointer
func msRowPointer(handle C.uintptr_t, kind, button C.uint32_t, x, y C.float, modifiers, clicks C.uint32_t) C.int32_t {
	r := cgo.Handle(handle).Value().(*richLine)
	if r.composing || len(r.lines) == 0 || r.lineHeight <= 0 {
		return 0
	}
	pos := r.hitAt(float32(x), float32(y))
	switch kind {
	case C.VIVA_POINTER_DOWN:
		if button != C.VIVA_POINTER_BUTTON_PRIMARY {
			return 0
		}
		if r.owner != nil {
			r.owner.drag = nil
		}
		r.anchor, r.head, r.dragging = pos, pos, true
		if modifiers&C.VIVA_MODIFIER_SHIFT != 0 {
			r.anchor = r.start
		}
		if clicks >= 2 {
			r.anchor, r.head, r.dragging = 0, len(r.text), false
		}
	case C.VIVA_POINTER_MOVE, C.VIVA_POINTER_UP:
		if !r.dragging {
			return 0
		}
		if r.dragTo(float32(x), float32(y), kind == C.VIVA_POINTER_UP) {
			if kind == C.VIVA_POINTER_UP {
				r.dragging = false
			}
			return 1
		}
		r.head = pos
		if kind == C.VIVA_POINTER_UP {
			r.dragging = false
		}
	default:
		return 0
	}
	// Selecting the row can reflow the toolbar in a narrow window.
	// Keep the current layout until pointer capture ends.
	r.clicked = !r.dragging
	return 1
}

func (f *frame) richInput(i int, r *writingRow, height int, draw func()) {
	if r.rich == nil {
		line := &richLine{}
		h := cgo.NewHandle(line)
		line.row = C.ms_new_row(f.native, C.uintptr_t(h))
		if line.row == nil {
			h.Delete()
			f.err = C.VIVA_ERR_INTERNAL
			return
		}
		r.rich = line
	}
	line := r.rich.(*richLine)
	line.idleLabel = ""
	line.block = f.panel.doc.Blocks[i]
	line.owner, line.index, line.height, line.frameID = f.panel, i, float32(height), f.panel.frameID
	h := cgo.NewHandle(children{f, func() {
		draw()
		line.picture, _ = f.panel.flowPicture(line.block, line.text)
		if line.picture.w > 0 {
			line.picture.handle = f.pictureHandle(line.picture.index)
		}
		// Never cover the live IME or a pending replacement with old runs.
		if f.panel.span != nil && f.panel.span.first == i && f.panel.showSelectionDraft() {
			return
		}
		if f.err == 0 && r.ready && line.enabled() {
			var passive C.int
			if line.fallback || isDisplayMath(line.block) {
				passive = 1
			}
			var label *C.char
			if line.idleLabel != "" {
				label = C.CString(line.idleLabel)
				defer C.free(unsafe.Pointer(label))
			}
			f.err = C.ms_rich_surface(line.row, f.ctx, passive, label)
		}
	}})
	defer h.Delete()
	f.err = C.ms_row_layout(line.row, f.ctx, C.float(height), C.uintptr_t(h))
}

func (r *richLine) enabled() bool {
	if isDisplayMath(r.block) {
		return len(r.text) <= 4096
	}
	return (r.block.Kind == "heading" || len(r.block.Styles) > 0 || selectableBlock(r.block) && len(r.text) > 0) && len(r.text) <= 8192 && !strings.ContainsAny(r.text, "\r\n")
}
func (r *richLine) size() float32 {
	if r.block.Kind != "heading" {
		return 16
	}
	size, _ := markdownview.HeadingGeometry(headingLevel(r.block), r.owner != nil && r.owner.dark, 16)
	return size
}

type face struct {
	weight                   float32
	color                    uint32
	strike, highlight, under bool
}

func (r *richLine) faceAt(pos int) face {
	s := face{color: C.VIVA_COLOR_FOREGROUND}
	if r.block.Kind == "heading" {
		s.weight = .4
	}
	for _, sty := range r.block.Styles {
		if pos < sty.Start || pos >= sty.End {
			continue
		}
		switch sty.Kind {
		case "strong":
			s.weight = .4
		case "emphasis":
			s.weight = max(s.weight, .15)
		case "link":
			s.color = C.VIVA_COLOR_PRIMARY
			s.under = true
		case "strike":
			s.strike = true
		case "highlight", "code":
			s.highlight = true
		}
	}
	return s
}

type richRun struct {
	formula *formulaToken
	a, z    int
	x, w    float32
	style   face
}

// One soft wrap boundary is both the end of the previous line and the start
// of the next. Keep both positions, without inserting bytes into the field.
func (v visualLine) offset(at int) float32 {
	for i, s := range v.stops {
		if s.index >= at {
			if i+1 < len(v.stops) && s.index == at && v.stops[i+1].index == at {
				return v.stops[i+1].x
			}
			return s.x
		}
	}
	return v.stops[len(v.stops)-1].x
}

func (r *richLine) measure(p *C.Panel, ctx C.VivaCtx, data *C.char, width, size float32) []visualLine {
	if width <= 10 || len(r.text) == 0 {
		return nil
	}
	// Use the same host shaping and wrapping services as the native canvas.
	// Every returned boundary must map to the original UTF-8 string.
	tokens := r.measureFormulas(p, ctx, size)
	r.formulaHeight = 0
	// Unfolding a token under the caret should not collapse its line.
	for _, token := range tokens {
		r.formulaHeight = max(r.formulaHeight, float32(token.scene.Height)+7)
	}
	var ends [64]C.uint32_t
	n := int(C.ms_wrap(p, ctx, data, C.uint32_t(len(r.text)), C.float(width-10), C.float(size), C.float(r.faceAt(0).weight), &ends[0]))
	if n <= 0 || n > len(ends) {
		return nil
	}
	lines := make([]visualLine, 0, n)
	from := 0
	for _, end := range ends[:n] {
		to := int(end)
		if to <= from || to > len(r.text) || to < len(r.text) && !utf8.RuneStart(r.text[to]) {
			return nil
		}
		x := float32(5)
		line := visualLine{stops: []stop{{from, x}}}
		for a := from; a < to; {
			if r.picture.handle != 0 && !r.stackPicture && a == r.picture.at {
				line.pictureX = x + 4
				x += float32(r.picture.w + 8)
				line.stops = append(line.stops, stop{a, x})
			}
			style := r.faceAt(a)
			for len(tokens) > 0 && (tokens[0].open < a || tokens[0].a == r.activeFormula) {
				tokens = tokens[1:]
			}
			limit := to
			if len(tokens) > 0 && tokens[0].close <= to {
				item := &tokens[0]
				if a == item.open {
					w := float32(item.scene.Width)
					line.runs = append(line.runs, richRun{a: a, z: item.close, x: x, w: w, style: style, formula: item})
					line.stops = append(line.stops, stop{item.a, x + w*.18}, stop{item.z, x + w*.82}, stop{item.close, x + w})
					x += w
					a = item.close
					continue
				}
				limit = item.open
			}
			if r.picture.handle != 0 && !r.stackPicture && r.picture.at > a {
				limit = min(limit, r.picture.at)
			}
			z := a
			for z < limit && r.faceAt(z) == style {
				_, sz := utf8.DecodeRuneInString(r.text[z:])
				z += sz
			}
			var w float32
			for j := a; j < z; {
				_, sz := utf8.DecodeRuneInString(r.text[j:])
				j += sz
				w = float32(C.ms_caret(p, ctx, (*C.char)(unsafe.Add(unsafe.Pointer(data), a)), C.uint32_t(z-a), C.int(j-a), C.float(size), C.float(style.weight)))
				if w < 0 {
					return nil
				}
				line.stops = append(line.stops, stop{j, x + w})
			}
			line.runs = append(line.runs, richRun{a: a, z: z, x: x, w: w, style: style})
			x += w
			a = z
		}
		if x > width-1 {
			return nil
		}
		lines = append(lines, line)
		from = to
	}
	if from != len(r.text) {
		return nil
	}
	return lines
}

//export msPaintRow
func msPaintRow(handle C.uintptr_t, p *C.Panel, ctx C.VivaCtx, width, height C.float) C.VivaStatus {
	r := cgo.Handle(handle).Value().(*richLine)
	if !r.enabled() || width <= 0 || height <= 0 {
		return 0
	}
	if isDisplayMath(r.block) {
		return r.paintDisplayFormula(p, ctx, float32(width), float32(height))
	}
	data := C.CString(r.text)
	defer C.free(unsafe.Pointer(data))
	size := r.size()
	active := r.editingFormula()
	current := r.block.Text == r.text
	if r.measuredPicture != r.picture || r.activeFormula != active || r.stylesCurrent != current || r.measureKey != r.text || r.measuredWidth != float32(width) || r.measuredSize != size || !slices.Equal(r.measuredStyles, r.block.Styles) {
		r.activeFormula, r.stylesCurrent = active, current
		wasStacked := r.stackPicture
		r.measuredPicture, r.stackPicture = r.picture, false
		r.lines = r.measure(p, ctx, data, float32(width), size)
		if r.picture.w > 0 && (r.picture.handle == 0 || len(r.lines) != 1 || r.lines[0].pictureX == 0) {
			r.stackPicture = true
			r.lines = r.measure(p, ctx, data, float32(width), size)
		}
		if wasStacked != r.stackPicture {
			C.ms_wake(p)
		}
		r.measureKey, r.measuredWidth, r.measuredSize = r.text, float32(width), size
		r.measuredStyles = append(r.measuredStyles[:0], r.block.Styles...)
		r.preferredHeight = int(float32(len(r.lines))*max(size+10, r.formulaHeight) + 6)
		if len(r.lines) == 1 && r.block.Kind == "list-item" && !r.block.Task && r.formulaHeight == 0 {
			r.preferredHeight = 28
		}
		if r.picture.handle != 0 && !r.stackPicture {
			r.preferredHeight = max(r.preferredHeight, r.picture.h+8)
		}
		if r.preferredHeight > 440 {
			r.lines = nil
			r.preferredHeight = 0
		}
		if len(r.lines) == 0 {
			r.preferredHeight = 0
		}
		// A freshly measured row can move a search result after the first
		// scroll has finished. Re-anchor only when actual geometry changed.
		resized := max(estimatedHeight(r.block, r.text), r.preferredHeight) != int(height)
		if resized && r.owner != nil && r.owner.trackingMatch && r.index <= r.owner.match {
			r.owner.reveal = true
		}
		if len(r.lines) == 0 || r.fallback || resized {
			C.ms_wake(p)
		}
	}
	if len(r.lines) == 0 {
		r.fallback = true
		return 0
	}
	r.fallback = false
	h := float32(height)
	r.lineHeight = min(h/float32(len(r.lines)), max(size+10, r.formulaHeight))
	if len(r.lines) == 1 && (h <= 56 || r.lines[0].pictureX > 0) {
		r.lineHeight = h
	}
	rect := func(x, y, w, h float32, c uint32) {
		if w > 0 && h > 0 {
			C.ms_rect(p, ctx, C.float(x), C.float(y), C.float(w), C.float(h), C.uint32_t(c))
		}
	}
	rect(0, 0, float32(width), h, C.VIVA_COLOR_BACKGROUND)
	if r.block.Kind == "heading" && headingLevel(r.block) <= 2 && !r.owner.dark {
		rect(5, h-1, float32(width)-10, 1, C.VIVA_COLOR_BORDER)
	}
	for j, line := range r.lines {
		y := float32(j) * r.lineHeight
		top := y + (r.lineHeight-size-5)/2
		for _, run := range line.runs {
			if run.style.highlight {
				rect(run.x, top, run.w, size+5, C.VIVA_COLOR_MUTED)
			}
		}
		if a, z, yes := r.owner.highlight(r.index); yes {
			rect(line.offset(a), top, line.offset(z)-line.offset(a), size+5, 0)
		} else if r.dragging {
			a, z := min(r.anchor, r.head), max(r.anchor, r.head)
			rect(line.offset(a), top, line.offset(z)-line.offset(a), size+5, 0)
		} else if r.focused && r.start != r.end {
			rect(line.offset(r.start), top, line.offset(r.end)-line.offset(r.start), size+5, 0)
		}
		if line.pictureX > 0 && r.picture.handle != 0 {
			pic := r.picture
			rc := C.ms_paint_picture(p, ctx, C.uint64_t(pic.handle), C.float(line.pictureX), C.float((h-float32(pic.h))/2), C.float(pic.w), C.float(pic.h))
			if rc != 0 {
				return rc
			}
		}
		for _, run := range line.runs {
			if run.formula != nil {
				rc := paintFormula(p, ctx, run.formula.scene, run.x, y, run.w, r.lineHeight)
				if rc != 0 {
					return rc
				}
				continue
			}
			s := (*C.char)(unsafe.Add(unsafe.Pointer(data), run.a))
			rc := C.ms_glyphs(p, ctx, s, C.uint32_t(run.z-run.a), C.float(run.x), C.float(y), C.float(run.w+1), C.float(r.lineHeight), C.float(size), C.float(run.style.weight), C.uint32_t(run.style.color))
			if rc != 0 {
				return rc
			}
			if run.style.strike {
				rect(run.x, y+r.lineHeight/2, run.w, 1, run.style.color)
			}
			if run.style.under {
				rect(run.x, top+size+5, run.w, 1, run.style.color)
			}
		}
		if r.composing {
			rect(line.offset(r.markA), top+size+5, line.offset(r.markZ)-line.offset(r.markA), 1, C.VIVA_COLOR_PRIMARY)
		}
		if r.owner.span == nil && r.owner.drag == nil && r.focused && r.start == r.end && r.caret >= line.stops[0].index && (j == len(r.lines)-1 || r.caret < line.stops[len(line.stops)-1].index) {
			rect(line.offset(r.caret), top, 1.3, size+5, C.VIVA_COLOR_PRIMARY)
		}
	}
	return 0
}

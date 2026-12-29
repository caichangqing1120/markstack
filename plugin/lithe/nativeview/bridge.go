//go:build litheplugin && cgo

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"encoding/json"
	"runtime"
	"runtime/cgo"
	"strings"
	"unicode/utf8"
	"unsafe"

	"markstack/internal/editorhost/protocol"
)

// C retains only a numeric handle, never a pointer into the Go heap.
// All state changes run on Lithe's UI thread, including backend completions.

//export msNew
func msNew(surface, locale *C.char) C.uintptr_t {
	if C.GoString(surface) != "toolWindow:"+protocol.ViewID {
		return 0
	}
	p := newPanel()
	p.chinese = strings.HasPrefix(strings.ToLower(C.GoString(locale)), "zh")
	return C.uintptr_t(cgo.NewHandle(p))
}

//export msTitle
func msTitle(h C.uintptr_t, title *C.char) C.int32_t {
	p := cgo.Handle(h).Value().(*panel)
	name := C.GoString(title)
	if !utf8.ValidString(name) || len(name) > 256 || !strings.HasPrefix(name, "MarkStack · ") {
		return C.LITHE_NATIVE_INVALID
	}
	p.title = name
	p.navigate("read", 0)
	return C.LITHE_NATIVE_OK
}

//export msFind
func msFind(h C.uintptr_t) C.int {
	p := cgo.Handle(h).Value().(*panel)
	if p.title == "" || p.composing || p.preview || (p.selected < 0 && !p.adding) {
		return 0
	}
	p.finding, p.focusFind, p.noMatch = true, true, false
	return 1
}

//export msDestroy
func msDestroy(h C.uintptr_t) {
	handle := cgo.Handle(h)
	drafts.remember(handle.Value().(*panel))
	handle.Delete()
}

//export msComplete
func msComplete(h C.uintptr_t, id C.uint64_t, status C.uint32_t, data unsafe.Pointer, n C.uint32_t) {
	p := cgo.Handle(h).Value().(*panel)
	if p.pending == nil || p.serial != uint64(id) {
		return
	}
	var r protocol.Reply
	if status != 0 || n == 0 || n > 1<<20 || data == nil || json.Unmarshal(C.GoBytes(data, C.int(n)), &r) != nil {
		r = protocol.Reply{Code: "failed"}
	}
	// Lithe delivers the response before draw. The editor can already
	// contain newer keystrokes or marked text from this same frame.
	if p.selected >= 0 || p.adding {
		p.received = &r
		return
	}
	p.complete(r)
}

type frame struct {
	panel   *panel
	native  *C.Panel
	ctx     C.VivaCtx
	err     C.VivaStatus
	repaint bool
}

//export msDraw
func msDraw(native *C.Panel, ctx C.VivaCtx) (status C.VivaStatus) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		if recover() != nil {
			status = C.VIVA_ERR_INTERNAL
		}
	}()
	p := cgo.Handle(native.handle).Value().(*panel)
	f := frame{panel: p, native: native, ctx: ctx}
	f.draw()
	if f.err != 0 {
		return f.err
	}
	if p.received != nil && !p.composing {
		p.complete(*p.received)
		p.received = nil
		f.repaint = true
	}
	if q, ok := p.next(); ok {
		f.invoke(q)
		f.repaint = true
	}
	if f.repaint {
		C.ms_wake(native)
	}
	return 0
}

func (f *frame) invoke(q protocol.Request) {
	p := f.panel
	msg, err := json.Marshal(q)
	if err != nil || len(msg) > 256<<10 {
		p.complete(protocol.Reply{Code: "limit"})
		return
	}
	name := C.CString(protocol.Function)
	defer C.free(unsafe.Pointer(name))
	status := C.ms_request(f.native, C.uint64_t(p.serial), name, (*C.char)(unsafe.Pointer(&msg[0])), C.uint32_t(len(msg)))
	if status != C.LITHE_NATIVE_OK {
		p.complete(protocol.Reply{Code: "failed"})
	}
}

type children struct {
	f    *frame
	draw func()
}

//export msChildren
func msChildren(h C.uintptr_t, ctx C.VivaCtx) (status C.VivaStatus) {
	defer func() {
		if recover() != nil {
			status = C.VIVA_ERR_INTERNAL
		}
	}()
	body := cgo.Handle(h).Value().(children)
	prev := body.f.ctx
	body.f.ctx = ctx
	defer func() { body.f.ctx = prev }()
	body.draw()
	return body.f.err
}

const (
	column = iota
	row
	scroll
)

func (f *frame) box(key, kind int, grow, gap, pad float32, draw func()) {
	if f.err != 0 {
		return
	}
	h := cgo.NewHandle(children{f, draw})
	defer h.Delete()
	reset := 0
	if kind == scroll && f.panel.resetScroll {
		reset = 1
		f.panel.resetScroll = false
	}
	f.err = C.ms_box(f.native, f.ctx, C.uint32_t(key), C.int(kind), C.float(grow), C.float(gap), C.float(pad), C.int(reset), C.uintptr_t(h))
}

func (f *frame) button(key int, label string, primary bool) bool {
	if primary {
		return f.control(key, label, 1)
	}
	return f.control(key, label, 0)
}

const editIcon = C.int(2)

func (f *frame) control(key int, label string, accent C.int) bool {
	if f.err != 0 {
		return false
	}
	s := C.CString(label)
	defer C.free(unsafe.Pointer(s))
	var click C.uint32_t
	f.err = C.ms_button(f.native, f.ctx, C.uint32_t(key), s, accent, &click)
	if click != 0 {
		f.repaint = true
	}
	return f.err == 0 && click != 0
}

func (f *frame) label(text string, size float32, muted bool) {
	if f.err != 0 || text == "" {
		return
	}
	s := C.CString(text)
	defer C.free(unsafe.Pointer(s))
	var m C.int
	if muted {
		m = 1
	}
	f.err = C.ms_label(f.native, f.ctx, s, C.uint32_t(len(text)), C.float(size), m)
}

func (f *frame) markdown(key int, text, label string) {
	if f.err != 0 || text == "" {
		return
	}
	s, n := C.CString(text), C.CString(label)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(n))
	f.err = C.ms_markdown(f.native, f.ctx, C.uint32_t(key), s, C.uint32_t(len(text)), n)
}

func (f *frame) field(key int) {
	if f.err != 0 {
		return
	}
	p := f.panel
	if p.focus && !p.fieldReady {
		f.err = C.ms_reset_field(f.native, f.ctx, C.uint32_t(key))
		p.fieldReady = f.err == 0
		f.repaint = true
		return
	}
	var seed *C.char
	var focus C.int
	if p.focus {
		p.fieldSeed = p.draft
		seed = C.CString(p.draft)
		defer C.free(unsafe.Pointer(seed))
		focus = 1
	}
	label := C.CString(p.t("编辑段落", "Edit paragraph"))
	defer C.free(unsafe.Pointer(label))
	var state C.VivaInputState
	start, end := -1, -1
	// A distinct selection ends the initial programmatic insertion group.
	if seed != nil {
		start, end = 0, 0
	}
	if p.selectHit {
		start, end = p.start, p.end
		focus = 1
		p.selectHit = false
	}
	rc := C.ms_input(f.native, f.ctx, C.uint32_t(key), label, seed, C.uint32_t(len(p.draft)), focus, C.int(start), C.int(end), &state)
	if rc == C.VIVA_ERR_LIMIT {
		if !p.focus {
			f.repaint = true
		}
		p.rejectInput()
		return
	}
	if rc != 0 {
		f.err = rc
		return
	}
	p.focus, p.fieldReady = false, false
	value := C.GoStringN(state.value.data, C.int(state.value.len))
	composing := state.flags&C.VIVA_INPUT_COMPOSING != 0
	if composing {
		a, z := int(state.composition_start), int(state.composition_end)
		if a >= 0 && a <= z && z <= len(value) {
			p.markedPrefix, p.markedSuffix = value[:a], value[z:]
		}
	} else if p.composing {
		if committed := p.commitCandidate(value); committed != value {
			p.input(committed, false, p.start, p.end)
			f.repaint = true
			return
		}
	}
	// The host records setting the initial value as an undoable insertion.
	// Its undo and a deliberate full deletion can both return an empty field.
	// Keep the last committed text and require an explicit clear for code.
	selectedAll := p.start == 0 && p.end == len(p.draft)
	if !composing && value == "" && p.draft != "" && (p.draft == p.fieldSeed && !selectedAll || p.isCode()) {
		p.composing, p.focus, p.offerClear = false, true, p.isCode() || p.selected >= 0 && p.doc.Blocks[p.selected].Kind == "paragraph"
		p.saveNext, p.command = false, nil
		f.repaint = true
		return
	}
	p.input(value, composing, int(state.selection_start), int(state.selection_end))
	if state.flags&C.VIVA_INPUT_FOCUSED != 0 && !p.composing && !p.blocked && !p.doc.ReadOnly && C.ms_save_shortcut(f.native, f.ctx) != 0 {
		p.save()
		f.repaint = true
	}
}

func (f *frame) findBar() {
	p := f.panel
	f.box(500, row, 0, 5, 0, func() {
		label := C.CString(p.t("段内查找", "Find in paragraph"))
		defer C.free(unsafe.Pointer(label))
		var focus C.int
		if p.focusFind {
			focus = 1
		}
		var state C.VivaInputState
		rc := C.ms_find_field(f.native, f.ctx, label, focus, &state)
		p.focusFind = false
		if rc == C.VIVA_ERR_LIMIT {
			p.finding = false
			f.repaint = true
			return
		}
		if rc != 0 {
			f.err = rc
			return
		}
		if state.flags&C.VIVA_INPUT_CHANGED != 0 {
			p.noMatch = false
		}
		next := f.button(503, p.t("下一处", "Find next"), false)
		if (next || state.flags&C.VIVA_INPUT_SUBMITTED != 0) && state.flags&C.VIVA_INPUT_COMPOSING == 0 && !p.composing {
			query := C.GoStringN(state.value.data, C.int(state.value.len))
			if query != "" {
				from := min(p.end, len(p.draft))
				at := strings.Index(p.draft[from:], query)
				if at < 0 {
					at = strings.Index(p.draft, query)
				} else {
					at += from
				}
				p.noMatch = at < 0
				if at >= 0 {
					p.start, p.end, p.selectHit = at, at+len(query), true
				}
				f.repaint = true
			}
		}
		if p.noMatch {
			f.label(p.t("未找到", "No matches"), 13, true)
		}
		if f.button(504, p.t("关闭查找", "Close find"), false) {
			p.finding = false
		}
	})
}

//go:build litheplugin && cgo

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"fmt"
	"runtime/cgo"
	"unsafe"

	"markstack/internal/editorhost/protocol"
)

// All chrome lives in one row. Keep the same button identities across
// selection changes so entering a field never reflows the writing surface.
func (f *frame) tool(key int, name string) bool {
	if f.err != 0 {
		return false
	}
	label := C.CString(name)
	defer C.free(unsafe.Pointer(label))
	var click C.uint32_t
	f.err = C.ms_tool(f.native, f.ctx, C.uint32_t(key), label, &click)
	if f.err != 0 || click == 0 {
		return false
	}
	f.repaint = true
	return true
}

func (f *frame) toolbar() {
	p := f.panel
	if p.doc.ID == "" {
		if f.button(5, p.t("刷新", "Refresh"), false) {
			p.navigate("read", p.doc.Page)
		}
		return
	}
	f.box(6, row, 0, 3, 0, func() {
		f.box(100, column, 1, 0, 0, func() {
			if p.selected >= 0 && p.selected < len(p.doc.Blocks) {
				cells := p.doc.Blocks[p.selected].Cells
				if p.cell >= 0 && p.cell < len(cells) {
					c := cells[p.cell]
					f.label(fmt.Sprintf(p.t("第 %d 行 · 第 %d 列", "Row %d · Column %d"), c.Row+1, c.Column+1), 12, true)
				}
			}
		})
		if p.preview {
			if f.tool(1, p.t("排版编辑", "Edit")) {
				p.navigate("read", p.doc.Page)
			}
		} else {
			if p.selected >= 0 && f.tool(8, p.t("完成", "Done")) {
				f.done = true
			}
			if !p.doc.ReadOnly && !p.adding && !p.blocked && p.span == nil {
				f.formatMenu()
			} else {
				p.formatOpen = false
			}
			if f.tool(7, p.t("查找", "Find")) && !p.composing {
				p.finding, p.focusFind = true, true
			}
			if f.tool(2, p.t("阅读", "Read")) {
				p.navigate("preview", p.doc.Page)
			}
		}
		if !p.custom && f.tool(4, p.t("源码", "Source")) {
			p.navigate("source", 0)
		}
		if !(p.blocked && p.local()) && f.tool(5, p.t("刷新", "Refresh")) {
			if p.preview {
				p.navigate("preview", p.doc.Page)
			} else {
				p.navigate("read", p.doc.Page)
			}
		}
		if !p.preview && !p.doc.ReadOnly && f.tool(3, p.t("保存", "Save")) {
			p.save()
		}
	})
	if p.blocked && p.local() && f.button(83, p.t("放弃草稿并重载", "Discard draft and reload"), false) && !p.composing && p.pending == nil {
		p.dropping, p.discardDraft = true, p.draft
		p.command = &protocol.Request{Op: "read", Page: p.doc.Page}
	}
	if p.resumable && p.blocked && p.code == "recovered" && f.button(82, p.t("继续编辑草稿", "Resume draft"), false) {
		p.blocked, p.resumable, p.code = false, false, ""
	}
}

func (f *frame) formatMenu() {
	p := f.panel
	if f.tool(80, p.t("格式", "Format")) && !p.composing {
		p.formatOpen = !p.formatOpen
	}
	if f.err != 0 || !p.formatOpen {
		return
	}
	h := cgo.NewHandle(children{f, func() {
		f.box(85, flow, 0, 4, 0, func() {
			if p.selected < 0 {
				if f.button(81, p.t("＋ 新段落", "+ New paragraph"), false) {
					p.beginAppend()
				}
			} else {
				f.formatting(p.selected, p.doc.Blocks[p.selected])
			}
		})
	}})
	defer h.Delete()
	var state C.uint32_t
	f.err = C.ms_format_menu(f.native, f.ctx, C.uintptr_t(h), &state)
	if state&C.VIVA_OVERLAY_OPEN == 0 || p.command != nil || f.afterInput != nil || p.adding {
		p.formatOpen, p.confirmDelete, p.more, p.linking, p.focusLink = false, false, false, false, false
		f.repaint = true
	}
}

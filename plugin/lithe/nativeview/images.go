//go:build litheplugin && cgo

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"markstack/internal/editorhost/protocol"
	"strings"
	"unsafe"
)

func (f *frame) pictureHandle(i int) uint64 {
	p := f.panel
	if i < 0 || i >= len(p.pictureHandles) || i >= len(p.doc.Pictures) || f.err != 0 {
		return 0
	}
	if p.pictureHandles[i] == 0 {
		data := p.doc.Pictures[i].Data
		if len(data) > 0 {
			p.pictureHandles[i] = uint64(C.ms_register(f.native, f.ctx, (*C.char)(unsafe.Pointer(&data[0])), C.uint32_t(len(data))))
		}
	}
	return p.pictureHandles[i]
}

func (f *frame) pictures(text string, targets ...string) {
	p := f.panel
	for i, pic := range p.doc.Pictures {
		if !pictureMatches(pic, text, targets) || i >= len(p.pictureHandles) || f.err != 0 {
			continue
		}
		if handle := f.pictureHandle(i); handle != 0 {
			f.err = C.ms_picture(f.native, f.ctx, C.uint64_t(handle), C.float(pic.Width), C.float(pic.Height))
		}
	}
}

// A Markdown control still owns native link hits and text selection between
// pictures. Split only after complete lines, never in an image destination.
func (f *frame) reading() {
	p := f.panel
	rest := p.doc.Source
	for i, pic := range p.doc.Pictures {
		at := strings.Index(rest, pic.Markup)
		if at < 0 {
			continue
		}
		end := at + len(pic.Markup)
		if n := strings.IndexByte(rest[end:], '\n'); n >= 0 {
			end += n + 1
		} else {
			end = len(rest)
		}
		f.markdown(50+i, rest[:end], p.title)
		f.pictures(rest[:end])
		rest = rest[end:]
	}
	f.markdown(5, rest, p.title)
}

// A full-width preview remains available if the window is too narrow to
// fit the inline image and the text together. Placement is recalculated when
// the host measures a different width or the visible text changes.
func (p *panel) rowPicture(i int, b protocol.Block, text string) (inlinePicture, bool) {
	pic, ok := p.flowPicture(b, text)
	if !ok {
		return inlinePicture{}, false
	}
	if row := p.rows[i]; row != nil {
		if line, ok := row.rich.(*richLine); ok && line.stackPicture {
			return inlinePicture{}, false
		}
	}
	return pic, true
}

func (p *panel) pictureSpace(i int, b protocol.Block) int {
	if len(p.doc.Pictures) == 0 {
		return 0
	}
	text := b.Text
	if i == p.selected && p.span == nil {
		text = p.draft
	}
	if _, ok := p.rowPicture(i, b, text); ok {
		return 0
	}
	return p.stackedPictureHeight(b)
}

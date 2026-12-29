//go:build litheplugin && cgo

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"strings"
	"unsafe"
)

func (f *frame) pictures(text string) {
	p := f.panel
	for i, pic := range p.doc.Pictures {
		if !strings.Contains(text, pic.Markup) || len(pic.Data) == 0 || f.err != 0 {
			continue
		}
		if p.pictureHandles[i] == 0 {
			p.pictureHandles[i] = uint64(C.ms_register(f.native, f.ctx, (*C.char)(unsafe.Pointer(&pic.Data[0])), C.uint32_t(len(pic.Data))))
		}
		if handle := p.pictureHandles[i]; handle != 0 {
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

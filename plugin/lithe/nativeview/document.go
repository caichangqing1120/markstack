//go:build litheplugin && cgo

package main

/*
#include "bridge.h"
*/
import "C"

import (
	"markstack/internal/editorhost/protocol"
	"strings"
)

const rowGap = 8

func headingLevel(b protocol.Block) int {
	src := strings.TrimSpace(strings.TrimPrefix(b.Preview, "\ufeff"))
	if n := len(src) - len(strings.TrimLeft(src, "#")); n > 0 {
		return min(n, 6)
	}
	if at := strings.LastIndexByte(src, '\n'); at >= 0 && strings.HasPrefix(strings.TrimSpace(src[at+1:]), "-") {
		return 2
	}
	return 1
}

// Keep the scroll spacers and the actual input at the same measured height.
func (p *panel) rowHeight(i int, b protocol.Block, text string) int {
	if p.span != nil && i == p.span.first && p.showSelectionDraft() {
		if p.composing {
			return estimatedHeight(b, p.markedPrefix+p.markedSuffix)
		}
		return estimatedHeight(b, p.draft)
	}
	if cols := tableColumns(b); cols > 0 && !p.adding {
		height := 0
		for j := 0; j < len(b.Cells); j += cols {
			height += p.tableRowHeight(i, b, j, cols)
		}
		return height
	}
	height := estimatedHeight(b, text)
	if pic, ok := p.rowPicture(i, b, text); ok {
		height = max(height, pic.h+8)
	}
	if row := p.rows[i]; row != nil && (b.Kind == "heading" || len(b.Styles) > 0 || selectableBlock(b)) {
		// Native preedit can be ahead of the committed draft. Its measured
		// geometry still belongs to this row until the next text sample.
		if line, ok := row.rich.(*richLine); ok && (line.measureKey == text || i == p.selected && line.focused) {
			if !line.fallback && len(line.lines) == 1 && !isDisplayMath(b) && line.formulaHeight == 0 && line.picture.w == 0 {
				if b.Kind == "list-item" && !b.Task {
					return 28
				}
				if b.Kind == "paragraph" || b.Kind == "quote" {
					return 34
				}
			}
			height = max(height, line.preferredHeight)
		}
	}
	return height
}

func estimatedHeight(b protocol.Block, text string) int {
	if isDisplayMath(b) {
		return min(440, max(90, 16+22*(1+strings.Count(text, "\n")+len(text)/145)))
	}
	if strings.Contains(text, "\n") || len(text) > 90 {
		return min(440, max(64, 16+22*(1+strings.Count(text, "\n")+len(text)/145)))
	}
	if b.Kind == "heading" {
		return [...]int{0, 56, 45, 40, 36, 34, 34}[headingLevel(b)]
	}
	if b.Kind == "list-item" && !b.Task {
		return 28
	}
	return 34
}

// Use the document's scroll area in both short and long files. A native list
// claims pointer selection on the entire row, including its text editor.
func (f *frame) document() {
	p := f.panel
	if p.preview {
		f.box(9, scroll, 1, rowGap, 0, func() {
			f.reading()
			if p.doc.Source == "" {
				f.label(p.t("空文档", "Empty document"), 15, true)
			}
		})
		return
	}
	y, h := float32(f.native.scroll.offset), float32(f.native.scroll.viewport)
	if h <= 0 {
		h = 640
	}
	n := len(p.doc.Blocks)
	target := -1
	if p.reveal && p.match >= 0 {
		target = p.match
		p.trackingMatch = true
	} else if p.focus && p.selected >= 0 {
		target = p.selected
	}
	p.reveal = false
	if !p.finding || p.match < 0 {
		p.trackingMatch = false
	}
	if p.resetScroll {
		y = 0
	}
	var top float32
	for i := 0; i < target && i < n; i++ {
		top += p.extent(i)
	}
	jumped := false
	if target >= 0 && target < n {
		top, height := p.focusRect(target, top)
		if top < y || top+height > y+h {
			y = max(0, top-h/3)
			jumped = true
			f.native.jump = 1
			f.native.target = C.float(y)
			f.repaint = true
		}
	}
	f.box(4, scroll, 1, rowGap, 0, func() {
		if !p.virtual() {
			for i := range p.doc.Blocks {
				f.block(i)
			}
			return
		}
		gap := float32(0)
		flush := func(id int) {
			if gap > 0 {
				f.box(1000000+id, 5, 0, gap-rowGap, 0, func() {})
				gap = 0
			}
		}
		var at float32
		for i := range p.doc.Blocks {
			size := p.extent(i)
			if i == p.selected || i == target || at+size >= y-h/3 && at <= y+h+h/3 {
				flush(i)
				f.block(i)
			} else {
				gap += size
			}
			at += size
		}
		flush(n)
	})
	// The host reports its last painted offset here. A jump's own offset
	// arrives a frame later. Once the user scrolls, stop following the match.
	if !jumped && !p.awaitJump && float32(f.native.scroll.offset) != y {
		p.trackingMatch = false
	}
	p.awaitJump = jumped
	if p.virtual() && (float32(f.native.scroll.offset) != y || float32(f.native.scroll.viewport) > h) {
		f.repaint = true
	}
}

func (p *panel) extent(i int) float32 {
	if p.hiddenByDraft(i) {
		return 0
	}
	b := p.doc.Blocks[i]
	text := b.Text
	if i == p.selected && p.span == nil {
		text = p.draft
	}
	return float32(p.rowHeight(i, b, text) + p.pictureSpace(i, b) + rowGap)
}

// Reveal the selected row of a tall table, even when the table starts
// above the current viewport and the match lies near its bottom.
func (p *panel) focusRect(i int, top float32) (float32, float32) {
	b := p.doc.Blocks[i]
	cols := tableColumns(b)
	if i != p.selected || cols == 0 || p.cell < 0 || p.cell >= len(b.Cells) {
		return top, p.extent(i)
	}
	top += float32(p.pictureHeight(b))
	first := p.cell / cols * cols
	for j := 0; j < first; j += cols {
		top += float32(p.tableRowHeight(i, b, j, cols))
	}
	return top, float32(p.tableRowHeight(i, b, first, cols))
}

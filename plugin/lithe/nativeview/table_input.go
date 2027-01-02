//go:build litheplugin && cgo

package main

/*
#include "bridge.h"

// With equal bases even a long value cannot push its column out of alignment.
static VivaStatus ms_cell_style(Panel *p, VivaCtx ctx, int header, int active, int height) {
    VivaLayoutArgs size = {.size=sizeof size,.mask=VIVA_LAYOUT_BASIS|VIVA_LAYOUT_MIN_WIDTH|
        VIVA_LAYOUT_HEIGHT|VIVA_LAYOUT_CLIP,.basis=0,.min_width=0,.height=height,.clip=1};
    VivaStatus st=viva_layout(p->call,ctx,&size);
    if (st) return st;
    VivaStyleArgs style={.size=sizeof style,.mask=VIVA_STYLE_BACKGROUND|VIVA_STYLE_BORDER_COLOR|
        VIVA_STYLE_BORDER_WIDTH|VIVA_STYLE_RADIUS,
        .background={.token=header ? VIVA_COLOR_MUTED : VIVA_COLOR_BACKGROUND},
        .border_color={.token=active ? VIVA_COLOR_PRIMARY : VIVA_COLOR_BORDER},
        .border_width=active ? 1.5f : 0.5f,.radius=0};
    return viva_style(p->call,ctx,&style);
}
*/
import "C"

import (
	"fmt"
	"markstack/internal/editorhost/protocol"
	"strings"
	"unicode/utf8"
)

func (p *panel) tableRowHeight(i int, b protocol.Block, first, cols int) int {
	height := 34
	for j := first; j < first+cols; j++ {
		text := b.Cells[j].Text
		if p.selected == i && p.cell == j {
			text = p.draft
		}
		lines := 1 + strings.Count(text, "\n") + utf8.RuneCountInString(text)*cols/52
		height = max(height, min(264, 12+22*lines))
	}
	return height
}

func (f *frame) table(i int) bool {
	p := f.panel
	b := p.doc.Blocks[i]
	cols := tableColumns(b)
	if cols == 0 || p.adding {
		return false
	}
	f.box(30, column, 0, 0, 0, func() {
		for first := 0; first < len(b.Cells); first += cols {
			height := p.tableRowHeight(i, b, first, cols)
			f.box(100+first/cols, row, 0, 0, 0, func() {
				for j := first; j < first+cols; j++ {
					c := b.Cells[j]
					value := c.Text
					label := fmt.Sprintf(p.t("表格 %d 第 %d 行第 %d 列", "Table %d row %d column %d"), i+1, c.Row+1, c.Column+1)
					if j == 0 {
						label = fmt.Sprintf(p.t("编辑 %d", "Edit %d"), i+1)
					}
					var header, active C.int
					if c.Row == 0 {
						header = 1
					}
					if p.selected == i && p.cell == j {
						active = 1
						value = p.draft
						label = p.t("编辑段落", "Edit paragraph")
					}
					if f.err != 0 {
						return
					}
					f.err = C.ms_cell_style(f.native, f.ctx, header, active, C.int(height))
					f.box(100+c.Column, column, 1, 0, 0, func() {
						f.editRow(i, j, p.cellField(i, c), value, label, height)
					})
				}
			})
		}
	})
	return true
}

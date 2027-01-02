package main

import "markstack/internal/editorhost/protocol"

// A pointer click already gave the target field focus and a text selection.
// Toolbar and search moves must instead explicitly focus the destination.
type cellChoice struct {
	index   int
	target  protocol.Cell
	pointer bool
}

func (p *panel) pickCell(i, j int, pointer bool) {
	if p.adding || p.blocked || p.composing || i < 0 || i >= len(p.doc.Blocks) {
		return
	}
	b := p.doc.Blocks[i]
	if !b.Editable || j < 0 || j >= len(b.Cells) {
		return
	}
	p.selectBlock(i)
	if p.switchTo != nil {
		p.switchTo.cell = &cellChoice{j, b.Cells[j], pointer}
		return
	}
	if p.selected != i || !p.idle() {
		return
	}
	p.cell, p.draft = j, b.Cells[j].Text
	if pointer {
		p.focus = false
		p.fieldSeed = p.draft
	}
}

// A write to a sibling changes the table preview. Check the actual target,
// including its row, column and text, before accepting the deferred switch.
func (p *panel) finishCellSwitch(to *blockChoice) {
	c := to.cell
	b := p.doc.Blocks[to.index]
	if !b.Editable || c.index >= len(b.Cells) || b.Cells[c.index] != c.target ||
		p.selected != to.index && b.Preview != to.preview {
		p.switchTo = nil
		return
	}
	if p.idle() {
		p.pickCell(to.index, c.index, c.pointer)
	}
}

// Only lay out a complete rectangular grid. Preview plus the safe cell
// selector remains available when Markdown contains protected or missing
// cells, or when a large grid would require hundreds of native fields.
func tableColumns(b protocol.Block) int {
	if !b.Editable || len(b.Cells) == 0 || len(b.Cells) > 256 || b.TableSlots != len(b.Cells) {
		return 0
	}
	cols := b.Cells[len(b.Cells)-1].Column + 1
	if cols <= 0 || cols > 8 || len(b.Cells)%cols != 0 {
		return 0
	}
	for j, c := range b.Cells {
		if c.Row != j/cols || c.Column != j%cols {
			return 0
		}
	}
	return cols
}

// The cache key matches the host's nested table, row and column widget keys.
// A flat slot would follow the wrong field when another editor adds a column.
type cellKey struct{ block, row, column int }

func (p *panel) cellField(i int, c protocol.Cell) *writingRow {
	if p.tableRows == nil {
		p.tableRows = make(map[cellKey]*writingRow)
	}
	key := cellKey{i, c.Row, c.Column}
	if p.tableRows[key] == nil {
		p.tableRows[key] = &writingRow{}
	}
	return p.tableRows[key]
}

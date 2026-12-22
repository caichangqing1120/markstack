package main

import (
	"slices"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func snapshotBlockAt(snapshot *markdownedit.Snapshot, start, end int) (int, markdownedit.Block, bool) {
	if snapshot == nil {
		return -1, markdownedit.Block{}, false
	}
	for i := range snapshot.Blocks {
		b := snapshot.Blocks[i]
		if b.Start <= start && b.End >= end {
			return i, b, true
		}
	}
	return -1, markdownedit.Block{}, false
}

type spanFormulaSlot struct {
	block, cell, span int
}

// captureSpanFormulas records each formula binding by its structural position
// so the map can be rebound after the document is rebuilt.
func captureSpanFormulas(doc *markdown.Document, formulas map[*markdown.Span][]markdownview.InlineFormula) map[spanFormulaSlot][]markdownview.InlineFormula {
	if doc == nil || len(formulas) == 0 {
		return nil
	}
	slots := make(map[spanFormulaSlot][]markdownview.InlineFormula)
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if b.Kind == markdown.Table {
			cells := doc.Cells(b)
			for ci := range cells {
				spans := doc.CellSpans(cells[ci])
				for si := range spans {
					if f := formulas[&spans[si]]; len(f) > 0 {
						slots[spanFormulaSlot{block: i, cell: ci, span: si}] = f
					}
				}
			}
			continue
		}
		spans := doc.Spans(b)
		for si := range spans {
			if f := formulas[&spans[si]]; len(f) > 0 {
				slots[spanFormulaSlot{block: i, cell: -1, span: si}] = f
			}
		}
	}
	return slots
}

// rebuildDocumentBlockSpans replaces one block's inline spans through the
// public markdown.Document Builder API. Unedited blocks keep their block
// pointers and metadata; formula bindings are rebound by (block, cell, span).
func rebuildDocumentBlockSpans(doc *markdown.Document, index int, replacement []markdown.Span, formulas map[*markdown.Span][]markdownview.InlineFormula, localFormulas map[*markdown.Span][]markdownview.InlineFormula) bool {
	if doc == nil || index < 0 || index >= len(doc.Blocks) {
		return false
	}
	oldBlocks := slices.Clone(doc.Blocks)
	type savedBlock struct {
		label []markdown.Span
		spans []markdown.Span
		rows  [][]markdown.TableCell
	}
	saved := make([]savedBlock, len(oldBlocks))
	for i := range oldBlocks {
		b := &oldBlocks[i]
		switch b.Kind {
		case markdown.Table:
			cells := doc.Cells(b)
			if b.Columns <= 0 || len(cells) == 0 || len(cells)%b.Columns != 0 {
				return false
			}
			rows := make([][]markdown.TableCell, len(cells)/b.Columns)
			for ci := range cells {
				row := ci / b.Columns
				rows[row] = append(rows[row], markdown.TableCell{Align: cells[ci].Align, Spans: slices.Clone(doc.CellSpans(cells[ci]))})
			}
			saved[i].rows = rows
		case markdown.Code, markdown.Rule:
		case markdown.Labeled:
			saved[i].label = slices.Clone(doc.LabelSpans(b))
			saved[i].spans = slices.Clone(doc.Spans(b))
		case markdown.Paragraph, markdown.Heading, markdown.Item:
			saved[i].spans = slices.Clone(doc.Spans(b))
		default:
			return false
		}
	}
	slots := captureSpanFormulas(doc, formulas)
	doc.Reset()
	for i := range oldBlocks {
		b := &oldBlocks[i]
		spans := saved[i].spans
		if i == index {
			spans = replacement
		}
		switch b.Kind {
		case markdown.Paragraph:
			doc.AppendParagraph(b.Quote, b.Level, spans)
		case markdown.Heading:
			doc.AppendHeading(b.Quote, b.Level, spans)
		case markdown.Item:
			doc.AppendItem(b.Quote, b.Level, b.Number, spans)
		case markdown.Code:
			doc.AppendCode(b.Quote, b.Info, b.Text)
		case markdown.Rule:
			doc.AppendRule(b.Quote)
		case markdown.Labeled:
			doc.AppendLabeled(b.Quote, saved[i].label, spans)
		case markdown.Table:
			doc.AppendTable(b.Quote, b.Columns, saved[i].rows)
		}
	}
	if len(doc.Blocks) != len(oldBlocks) {
		return false
	}
	for i := range doc.Blocks {
		block, old := &doc.Blocks[i], &oldBlocks[i]
		block.Kind, block.Level, block.Quote, block.Number = old.Kind, old.Level, old.Quote, old.Number
		block.Info, block.Text, block.Columns = old.Info, old.Text, old.Columns
		block.Start, block.End = old.Start, old.End
	}
	if formulas == nil {
		return true
	}
	clear(formulas)
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if b.Kind == markdown.Table {
			cells := doc.Cells(b)
			for ci := range cells {
				spans := doc.CellSpans(cells[ci])
				for si := range spans {
					if f := slots[spanFormulaSlot{block: i, cell: ci, span: si}]; len(f) > 0 {
						formulas[&spans[si]] = f
					}
				}
			}
			continue
		}
		spans := doc.Spans(b)
		for si := range spans {
			var f []markdownview.InlineFormula
			if i == index && si < len(replacement) {
				f = localFormulas[&replacement[si]]
			} else {
				f = slots[spanFormulaSlot{block: i, cell: -1, span: si}]
			}
			if len(f) > 0 {
				formulas[&spans[si]] = f
			}
		}
	}
	return true
}

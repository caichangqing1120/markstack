package main

import (
	"strings"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const metadataCardInfo = "markstack:frontmatter"

func (state *model) hasCardDraft() bool {
	rich := &state.rich
	current := state.session.Current()
	if code := &state.codeBlock; current != nil && code.active && code.input != nil && code.documentID == current.ID && code.source == current.Text() && code.input.CommittedString() != code.block.Code.Visible {
		return true
	}
	if cell := &state.table; current != nil && cell.active && cell.input != nil && cell.documentID == current.ID && cell.source == current.Text() && cell.input.CommittedString() != cell.cell.Visible {
		return true
	}
	return current != nil && rich.active && rich.input != nil && rich.documentID == current.ID && rich.block.IsCard() && rich.input.CommittedString() != rich.block.Visible
}

func (state *model) flushCardDraft() bool {
	if !state.hasCardDraft() {
		return true
	}
	state.syncRendered(state.session.Current())
	state.syncCodeBlock(state.session.Current())
	state.syncTableCell(state.session.Current())
	if !state.hasCardDraft() {
		return true
	}
	state.focusRequest = richInputID
	if state.codeBlock.active {
		state.focusRequest = codeInputID
	}
	if state.table.active {
		state.focusRequest = tableInputID
	}
	state.invalidator.Invalidate()
	return false
}

func (state *model) discardCardDraft() {
	if code := &state.codeBlock; code.active && code.input != nil {
		selection := code.pendingBefore
		code.input = text.NewEditor(code.block.Code.Visible)
		if selection != nil {
			code.input.SetSelection(*selection)
		}
		code.pendingBefore = nil
		state.message = ""
		return
	}
	if cell := &state.table; cell.active && cell.input != nil {
		selection := cell.pendingBefore
		cell.input = text.NewEditor(cell.cell.Visible)
		if selection != nil {
			cell.input.SetSelection(*selection)
		}
		cell.pendingBefore = nil
		state.message = ""
		return
	}
	rich := &state.rich
	caret := rich.input.Caret()
	rich.input = text.NewEditor(rich.block.Visible)
	rich.input.MoveTo(caret, false)
	state.message = ""
}

func metadataCardStyle(size float32) gfx.TextStyle {
	return gfx.TextStyle{Size: size * .9, Mono: true, MonoFace: markdownCodeFace}
}

func (card *markdownCardLayout) layoutMetadata(canvas *gfx.Canvas, style components.MarkdownStyle, body string, width float32) float32 {
	card.label, card.glyph = "YAML Front Matter", "≡"
	card.metadataText = body
	card.metadataRows = canvas.WrapLinesStyle(card.metadataRows[:0], body, metadataCardStyle(style.Size), max(1, width-2*markdownCardInset), len(body)+1, nil)
	card.metadataOffsets = card.metadataOffsets[:0]
	cursor := 0
	for _, row := range card.metadataRows {
		if found := strings.Index(body[cursor:], row); found >= 0 {
			cursor += found
		}
		card.metadataOffsets = append(card.metadataOffsets, cursor)
		cursor += len(row)
		if row == "" && cursor < len(body) && body[cursor] == '\n' {
			cursor++
		}
	}
	return markdownCardHeader + markdownCardBottom + float32(max(1, len(card.metadataRows)))*style.LineHeight
}

func (card *markdownCardLayout) paintMetadata(canvas *gfx.Canvas, block *previewBlock, paint components.MarkdownPaint, selection *base.TextRange) {
	style := metadataCardStyle(block.inlineSize)
	style.Color = paint.Look.Text
	start, end := 0, 0
	if selection != nil {
		start, end = selection.Range([]byte(card.readingText()))
	}
	for index, row := range card.metadataRows {
		offset := card.metadataOffsets[index]
		bounds := ui.Rect{X: paint.X, Y: paint.Y + float32(index)*block.lineHeight, Width: block.width - 2*markdownCardInset, Height: block.lineHeight}
		from, to := max(0, start-offset), min(len(row), end-offset)
		if from < to {
			bounds.X += canvas.TextWidthStyle(row[:from], style)
			bounds.Width = canvas.TextWidthStyle(row[from:to], style)
			canvas.Fill(bounds, paint.Look.Selection)
		}
		bounds.X, bounds.Width = paint.X, block.width-2*markdownCardInset
		canvas.Label(row, bounds, style)
	}
}

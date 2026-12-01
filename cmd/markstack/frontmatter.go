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
	return current != nil && rich.active && rich.input != nil && rich.documentID == current.ID && rich.block.IsCard() && rich.input.CommittedString() != rich.block.Visible
}

func (state *model) flushCardDraft() bool {
	if !state.hasCardDraft() {
		return true
	}
	state.syncRendered(state.session.Current())
	if !state.hasCardDraft() {
		return true
	}
	state.focusRequest = richInputID
	state.invalidator.Invalidate()
	return false
}

func (state *model) discardCardDraft() {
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

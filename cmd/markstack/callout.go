package main

import (
	"strings"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
)

const (
	markdownCardInset  = 15
	markdownCardHeader = 34
	markdownCardBottom = 10
)

func markdownCard(block *markdown.Block) bool {
	return block.Kind == markdown.Paragraph && (block.Info == markdownview.MetadataCardInfo || strings.HasPrefix(block.Info, markdownview.CalloutCardInfo) || isExtendedMarkdownCardInfo(block.Info))
}

type markdownCardLayout struct {
	kind              string
	label, glyph      string
	accent            ui.Color
	metadata          bool
	propertyDisplay   propertyDisplay
	propertySummary   propertySummary
	detailsOpen       bool
	alignMode         string
	transcludeTarget  string
	transcludeSection string
	blockIndex        int
	blockStart        int
	blockEnd          int
	activeTab         int
	codeGroupKey      string
	codeTabs          []markdownsyntax.CodeGroupTab
	htmlGrid          htmlTableGrid
	metadataRows      []string
	metadataText      string
	metadataOffsets   []int
	content           *previewView
}

func (view *previewView) layoutCard(canvas *gfx.Canvas, index int, layout *previewBlock, style components.MarkdownStyle, document *markdown.Document, block *markdown.Block, width float32) float32 {
	card := &layout.card
	card.kind = ""
	card.blockIndex = index
	card.blockStart = block.Start
	card.blockEnd = block.End
	if h, handled := view.layoutExtendedCard(canvas, index, layout, style, document, block, width); handled {
		return h
	}
	card.metadata = block.Info == markdownview.MetadataCardInfo
	card.accent = view.appearance.palette.muted
	if card.metadata {
		card.label = view.localText("Properties · 文档属性", "Properties")
		card.propertyDisplay = view.hooks.propertyDisplay
		card.metadataText = block.Text
		card.propertySummary = propertySummary{}
		if view.hooks.onPropertyDisplay == nil || view.mode == renderedMode && index == view.editingInline {
			card.propertyDisplay = propertiesExpanded
		}
		switch card.propertyDisplay {
		case propertiesHidden:
			card.metadataRows, card.metadataOffsets = nil, nil
			return 0
		case propertiesCompact:
			card.metadataRows, card.metadataOffsets = nil, nil
			card.propertySummary = summarizeProperties(block.Text)
			return markdownCardHeader
		default:
			return card.layoutMetadata(canvas, style, block.Text, width)
		}
	}
	kind, title, _ := strings.Cut(strings.TrimPrefix(block.Info, markdownview.CalloutCardInfo), ":")
	alert, _ := markdownsyntax.AlertType(kind)
	card.label, card.glyph = alert.Label(), alert.Glyph
	if title != "" {
		card.label += " · " + title
	}
	accent := alert.RGB
	if view.night {
		accent = alert.DarkRGB
	}
	card.accent = gfx.Color{Red: float32(accent[0]) / 255, Green: float32(accent[1]) / 255, Blue: float32(accent[2]) / 255, Alpha: 1}
	_, contentHeight := card.layoutNestedMarkdown(view, canvas, style, block.Text, width-2*markdownCardInset)
	return markdownCardHeader + markdownCardBottom + contentHeight
}

func (card *markdownCardLayout) layoutNestedMarkdown(view *previewView, canvas *gfx.Canvas, style components.MarkdownStyle, bodyMarkdown string, maxWidth float32) (*markdown.Document, float32) {
	if card.content == nil {
		card.content = &previewView{}
	}
	var body markdown.Document
	card.content.formulas, card.content.displayMath = markdownview.ParseProjection(&body, bodyMarkdown, true, false)
	card.content.appearance, card.content.night, card.content.editingInline = view.appearance, view.night, -1
	card.content.mode = view.mode
	card.content.documentID = view.documentID
	card.content.technicalInteractive = view.technicalInteractive
	card.content.equalTableColumns, card.content.codeTabSize = view.equalTableColumns, view.codeTabSize
	card.content.passiveImages = true
	card.content.hooks.resolveLocalImage = view.hooks.resolveLocalImage
	card.content.hooks.local, card.content.hooks.locale = view.hooks.local, view.hooks.locale
	var images map[int]markdownPreviewImage
	if view.hooks.resolveLocalImage != nil {
		for index := range body.Blocks {
			block := &body.Blocks[index]
			spans := body.Spans(block)
			if block.Kind != markdown.Paragraph || len(spans) != 1 || spans[0].Image == "" {
				continue
			}
			if bitmap, ok := view.hooks.resolveLocalImage(spans[0].Image); ok {
				if images == nil {
					images = make(map[int]markdownPreviewImage)
				}
				images[index] = markdownPreviewImage{bitmap: bitmap, alt: spans[0].Text}
			}
		}
	}
	contentH := card.content.Layout(canvas, style, &body, max(1, maxWidth), images, nil, nil)
	view.links = append(view.links, card.content.links...)
	return &body, contentH
}

func (card *markdownCardLayout) paintNestedBody(canvas *gfx.Canvas, paint components.MarkdownPaint, editing bool, insetX, insetY float32) {
	if editing || card.content == nil {
		return
	}
	part := paint
	part.X += insetX
	part.Y += insetY
	part.Selection = components.MarkdownPaint{}.Selection
	card.content.Paint(canvas, part)
}

func (card *markdownCardLayout) readingText() string {
	if card.metadata {
		if card.propertyDisplay == propertiesHidden {
			return ""
		}
		return card.metadataText
	}
	if card.content == nil {
		return ""
	}
	var parts []string
	for index := range card.content.blocks {
		block := &card.content.blocks[index]
		value := ""
		if block.kind == markdown.Table {
			value = block.table.readingText()
		} else if block.vector.Width > 0 {
			value = block.sourceText
		} else {
			value = block.view.SelectedText(base.TextRange{Focus: block.view.TextLen()})
		}
		if value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, "\n")
}

func calloutSemanticIcon(card *markdownCardLayout) gfx.Icon {
	if card.metadata {
		return icons.FileText
	}
	switch card.glyph {
	case "✦":
		return icons.Sparkles
	case "◆":
		return icons.BookMarked
	case "⚠", "!":
		return icons.TriangleAlert
	default:
		return icons.Info
	}
}

func (card *markdownCardLayout) paint(canvas *gfx.Canvas, view *previewView, block *previewBlock, paint components.MarkdownPaint, editing bool, appearance markdownAppearance, selection *base.TextRange) {
	if card.paintExtended(canvas, view, block, paint, editing, appearance) {
		return
	}
	box := ui.Rect{X: paint.X, Y: paint.Y, Width: block.width, Height: block.height}
	if card.metadata && card.propertyDisplay == propertiesHidden {
		return
	}
	tintMix := float32(0.065)
	borderMix := float32(0.19)
	if view != nil && view.night {
		tintMix = 0.11
		borderMix = 0.25
	}
	fill := appearance.palette.background.Mix(card.accent, tintMix)
	border := appearance.palette.background.Mix(card.accent, borderMix)
	canvas.RoundedBorder(box, 10, 1, border, fill)
	if card.metadata && !editing && view.hooks.onPropertyDisplay != nil {
		card.paintPropertyHeader(canvas, view, box, appearance.palette)
		if card.propertyDisplay == propertiesExpanded {
			paint.X += markdownCardInset
			paint.Y += markdownCardHeader
			card.paintMetadata(canvas, view, block, paint, selection)
		}
		return
	}

	const iconSize = float32(15)
	iconRect := ui.Rect{X: box.X + markdownCardInset, Y: box.Y + 9.5, Width: iconSize, Height: iconSize}
	canvas.DrawIcon(calloutSemanticIcon(card), iconRect, card.accent)

	rightReserve := float32(32)
	if !card.metadata && view != nil && view.mode == renderedMode && view.hooks.onEditCardSource != nil && !editing {
		// Dialect callouts (::: tip / !!! warning) are non-mapped read-only blocks; offer one-click local source editing.
		readOnlyDialect := card.blockIndex >= len(view.mapping) || view.mapping[card.blockIndex] < 0
		if readOnlyDialect {
			rightReserve = 76
			paintCardEditSourceButton(canvas, view, card.blockIndex, ui.Rect{X: box.Right() - 56, Y: box.Y + 6, Width: 46, Height: 22}, card.label, card.blockStart, card.blockEnd, appearance, view.hooks.onEditCardSource)
		}
	}
	label := ui.Rect{X: iconRect.X + iconSize + 8, Y: box.Y + 6, Width: max(0, box.Width-(markdownCardInset+iconSize+8)-rightReserve), Height: 22}
	canvas.Clip(label)
	canvas.Label(card.label, label, gfx.TextStyle{Size: 13, Weight: gfx.WeightSemibold, Color: card.accent})
	canvas.Unclip()
	if editing {
		return
	}
	paint.X += markdownCardInset
	paint.Y += markdownCardHeader
	if card.metadata {
		card.paintMetadata(canvas, view, block, paint, selection)
	} else {
		part := paint
		part.Selection = base.TextRange{}
		if selection == nil {
			card.content.Paint(canvas, part)
		} else {
			first, last, from, to := -1, -1, 0, 0
			start, end := selection.Range([]byte(card.readingText()))
			offset := 0
			for index := range card.content.blocks {
				inner := &card.content.blocks[index]
				length := inner.view.TextLen()
				if inner.kind == markdown.Table {
					length = inner.table.visibleLength()
				} else if inner.vector.Width > 0 {
					length = len(inner.sourceText)
				}
				if length > 0 && start < offset+length && end > offset {
					if first < 0 {
						first, from = index, max(0, start-offset)
					}
					last, to = index, min(length, end-offset)
				}
				if length > 0 {
					offset += length + 1
				}
			}
			if first < 0 {
				card.content.Paint(canvas, part)
			} else {
				card.content.PaintSelectionRange(canvas, part, &renderedSelection{active: true, first: first, last: last, firstOffset: from, lastOffset: to})
			}
		}
	}
}

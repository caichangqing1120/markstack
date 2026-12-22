package main

import (
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/session"
)

type previewCell struct {
	sourceCell     markdownedit.Cell
	document       markdown.Document
	view           components.MarkdownView
	align          markdown.Align
	base           int
	technical      []technicalRun
	technicalWidth float32
	literalLines   []string
	lineHeight     float32
}

type previewTable struct {
	cells       []previewCell
	columns     []float32
	rows        []float32
	width, size float32
	face        gfx.FontFace
	codeFace    gfx.MonoFace
	codeSize    float32
}

func (table *previewTable) layout(view *previewView, canvas *gfx.Canvas, style components.MarkdownStyle, document *markdown.Document, block *markdown.Block, width float32, pinned []float32) float32 {
	table.size = style.Size
	table.face, table.codeFace, table.codeSize = style.Face, style.MonoFace, style.CodeSize
	cells := document.Cells(block)
	var literal []markdownedit.Cell
	startIdx := sort.Search(len(view.sourceBlocks), func(i int) bool { return view.sourceBlocks[i].Start >= block.Start })
	for idx := startIdx; idx < len(view.sourceBlocks) && view.sourceBlocks[idx].Start <= block.Start; idx++ {
		b := view.sourceBlocks[idx]
		if b.Kind == markdownedit.Table && b.Start == block.Start && len(b.Cells) == len(cells) {
			literal = b.Cells
			break
		}
	}
	for len(table.cells) < len(cells) {
		table.cells = append(table.cells, previewCell{})
	}
	table.cells = table.cells[:len(cells)]
	table.columns = make([]float32, block.Columns)
	table.rows = make([]float32, len(cells)/block.Columns)
	for index, source := range cells {
		cell := &table.cells[index]
		spans := document.CellSpans(source)
		cell.sourceCell = markdownedit.Cell{}
		if index < len(literal) && literal[index].Editable {
			cell.sourceCell = literal[index]
			for i := range spans {
				if spans[i].Image != "" && spans[i].Text == "" {
					spans[i].Text = "\ufffc"
				}
			}
		}
		cell.literalLines = nil
		cell.lineHeight = style.LineHeight
		if index < len(literal) && literal[index].Editable && strings.Contains(literal[index].Visible, "\n") {
			cell.literalLines = strings.Split(literal[index].Visible, "\n")
			spans = nil
			for i, line := range cell.literalLines {
				if i > 0 {
					spans = append(spans, markdown.Span{Text: "\n"})
				}
				spans = append(spans, markdown.Span{Text: line})
			}
		}
		setInlineDocument(&cell.document, spans, index < block.Columns)
		cell.align = source.Align
		var plain strings.Builder
		for _, span := range spans {
			plain.WriteString(span.Text)
		}
		weight := gfx.WeightRegular
		if index < block.Columns {
			weight = gfx.WeightSemibold
		}
		column := index % block.Columns
		measure := canvas.TextWidthStyle(plain.String(), gfx.TextStyle{Size: style.Size, Weight: weight, Face: style.Face})
		if cell.literalLines != nil {
			measure = 0
			for _, line := range cell.literalLines {
				measure = max(measure, canvas.TextWidthStyle(line, gfx.TextStyle{Size: style.Size, Weight: weight, Face: style.Face}))
			}
		}
		table.columns[column] = max(table.columns[column], max(64, measure+30))
	}
	var total float32
	for _, column := range table.columns {
		total += column
	}
	if len(pinned) == len(table.columns) && len(pinned) > 0 {
		copy(table.columns, pinned)
	} else if view.equalTableColumns {
		for index := range table.columns {
			table.columns[index] = max(66, width/float32(block.Columns))
		}
	} else if total > width {
		remaining, free := width, block.Columns
		fixed := make([]bool, block.Columns)
		for free > 0 {
			share, changed := remaining/float32(free), false
			for index, column := range table.columns {
				if !fixed[index] && column <= share {
					fixed[index], changed = true, true
					remaining -= column
					free--
				}
			}
			if !changed {
				break
			}
		}
		for index := range table.columns {
			if !fixed[index] {
				table.columns[index] = max(66, remaining/float32(free))
			}
		}
	} else if total < width {
		scale := width / total
		for index := range table.columns {
			table.columns[index] *= scale
		}
	}
	table.width = 0
	for _, column := range table.columns {
		table.width += column
	}
	for index := range table.cells {
		cell := &table.cells[index]
		cellWidth := max(40, table.columns[index%block.Columns]-26)
		height := cell.view.Layout(canvas, components.MarkdownStyle{Size: style.Size, LineHeight: style.LineHeight, Face: style.Face, CodeSize: style.CodeSize, MonoFace: style.MonoFace, TabWidth: style.TabWidth}, &cell.document, cellWidth)
		spans := document.CellSpans(cells[index])
		var technicalHeight float32
		if cell.literalLines != nil {
			cell.technical = nil
			height = float32(len(cell.literalLines)) * style.LineHeight
		} else {
			cell.technical, technicalHeight = view.layoutTechnicalInline(canvas, spans, style, cellWidth, 0)
		}
		cell.technicalWidth = 0
		for _, run := range cell.technical {
			cell.technicalWidth = max(cell.technicalWidth, run.bounds.X+run.bounds.Width)
		}
		if len(cell.technical) > 0 {
			height = technicalHeight
		}
		row := index / block.Columns
		table.rows[row] = max(table.rows[row], max(38, height+12))
	}
	var height float32
	for _, row := range table.rows {
		height += row
	}
	return height
}

func (table *previewTable) visibleLength() int {
	length := max(0, len(table.cells)-1)
	for index := range table.cells {
		length += table.cells[index].textLen()
	}
	return length
}

func (table *previewTable) readingText() string {
	if len(table.columns) == 0 {
		return ""
	}
	var value strings.Builder
	for index := range table.cells {
		if index > 0 {
			if index%len(table.columns) == 0 {
				value.WriteByte('\n')
			} else {
				value.WriteByte('\t')
			}
		}
		cell := &table.cells[index]
		if cell.sourceCell.Editable {
			value.WriteString(cell.sourceCell.Visible)
		} else {
			value.WriteString(cell.view.SelectedText(base.TextRange{Focus: cell.view.TextLen()}))
		}
	}
	return value.String()
}

func (table *previewTable) paintFindMatch(canvas *gfx.Canvas, paint components.MarkdownPaint, match renderedMatch, appearance markdownAppearance) {
	if len(table.columns) == 0 || match.cell < 0 || match.cell >= len(table.cells) || match.cellStart < 0 {
		return
	}
	cell := &table.cells[match.cell]
	end := match.cellStart + match.end - match.start
	if end > cell.textLen() {
		return
	}
	row, column := match.cell/len(table.columns), match.cell%len(table.columns)
	if row >= len(table.rows) {
		return
	}
	for _, height := range table.rows[:row] {
		paint.Y += height
	}
	for _, width := range table.columns[:column] {
		paint.X += width
	}
	width := table.columns[column]
	paint.X += 13
	paint.Y += 6
	paint.Base += cell.base
	paint.Selection = base.TextRange{Anchor: match.cellStart, Focus: end}
	if cell.literalLines != nil {
		cell.paintLiteral(canvas, paint, table.size, table.face, row == 0, width-26)
		return
	}
	if len(cell.technical) > 0 {
		paint.X += tableTextInset(cell.align, width, cell.technicalWidth)
		paintTechnicalInline(canvas, cell.technical, paint, appearance, 0, true)
		return
	}
	if cell.align != markdown.AlignLeft {
		var textWidth float32
		weight := gfx.WeightRegular
		if row == 0 {
			weight = gfx.WeightSemibold
		}
		for _, block := range cell.document.Blocks {
			for _, span := range cell.document.Spans(&block) {
				textWidth += canvas.TextWidthStyle(span.Text, table.spanStyle(span, weight))
			}
		}
		paint.X += tableTextInset(cell.align, width, textWidth)
	}
	cell.view.Paint(canvas, paint)
}

func (table *previewTable) paint(canvas *gfx.Canvas, paint components.MarkdownPaint, skip int, appearance markdownAppearance, linkOffset int, selected bool, charactersOnly ...bool) {
	var totalHeight float32
	for _, h := range table.rows {
		totalHeight += h
	}
	if table.width <= 0 || totalHeight <= 0 {
		return
	}
	fullSelection := false
	if selected && !(len(charactersOnly) > 0 && charactersOnly[0]) {
		visibleLength := table.visibleLength()
		fullSelection = paint.Selection.Anchor == 0 && paint.Selection.Focus >= visibleLength && visibleLength > 0
	}
	outerBox := ui.Rect{X: paint.X, Y: paint.Y, Width: table.width, Height: totalHeight}
	canvas.RoundedBorder(outerBox, 8, 1, paint.Look.Line, appearance.palette.background)
	innerBox := outerBox.Inset(gfx.All(1))
	if innerBox.Width <= 0 || innerBox.Height <= 0 {
		return
	}

	var offsetY float32
	visibleOffset := 0
	for row, height := range table.rows {
		if row == 0 {
			rowH := max(0, height-1)
			if len(table.rows) == 1 {
				rowH = max(0, height-2)
			}
			canvas.Rounded(ui.Rect{X: paint.X + 1, Y: paint.Y + 1, Width: innerBox.Width, Height: rowH}, 7, appearance.tableHeader)
			if len(table.rows) > 1 && rowH > 7 {
				canvas.Fill(ui.Rect{X: paint.X + 1, Y: paint.Y + 1 + rowH - 7, Width: innerBox.Width, Height: 7}, appearance.tableHeader)
			}
		} else if row%2 == 0 {
			if row == len(table.rows)-1 {
				rowH := max(0, height-1)
				canvas.Rounded(ui.Rect{X: paint.X + 1, Y: paint.Y + offsetY, Width: innerBox.Width, Height: rowH}, 7, appearance.tableStripe)
				if rowH > 7 {
					canvas.Fill(ui.Rect{X: paint.X + 1, Y: paint.Y + offsetY, Width: innerBox.Width, Height: 7}, appearance.tableStripe)
				}
			} else {
				canvas.Fill(ui.Rect{X: paint.X + 1, Y: paint.Y + offsetY, Width: innerBox.Width, Height: height}, appearance.tableStripe)
			}
		}
		if fullSelection {
			selY, selH := paint.Y+offsetY, height
			if row == 0 {
				selY, selH = paint.Y+1, max(0, height-1)
			}
			if row == len(table.rows)-1 {
				selH = max(0, selH-1)
			}
			if row == 0 || row == len(table.rows)-1 {
				canvas.Rounded(ui.Rect{X: paint.X + 1, Y: selY, Width: innerBox.Width, Height: selH}, 7, paint.Look.Selection)
			} else {
				canvas.Fill(ui.Rect{X: paint.X + 1, Y: selY, Width: innerBox.Width, Height: selH}, paint.Look.Selection)
			}
		}
		var offsetX float32
		for column, width := range table.columns {
			cellIndex := row*len(table.columns) + column
			if cellIndex > 0 {
				visibleOffset++
			}
			cellLength := table.cells[cellIndex].textLen()
			cellStart := visibleOffset
			visibleOffset += cellLength
			if cellIndex == skip {
				offsetX += width
				continue
			}
			cell := &table.cells[cellIndex]
			part := paint
			part.X, part.Y, part.Base = paint.X+offsetX+13, paint.Y+offsetY+6, paint.Base+cell.base
			part.Selection = base.TextRange{}
			if selected && !fullSelection && paint.Selection.Focus > cellStart && paint.Selection.Anchor < visibleOffset {
				part.Selection = base.TextRange{Anchor: max(0, paint.Selection.Anchor-cellStart), Focus: min(cellLength, paint.Selection.Focus-cellStart)}
			}
			if cell.literalLines != nil {
				cell.paintLiteral(canvas, part, table.size, table.face, row == 0, width-26)
				offsetX += width
				continue
			}
			if len(cell.technical) > 0 {
				part.X += tableTextInset(cell.align, width, cell.technicalWidth)
				paintTechnicalInline(canvas, cell.technical, part, appearance, linkOffset, selected)
				offsetX += width
				continue
			}
			if cell.align != markdown.AlignLeft {
				cellWidth := float32(0)
				weight := gfx.WeightRegular
				if row == 0 {
					weight = gfx.WeightSemibold
				}
				for _, block := range cell.document.Blocks {
					for _, span := range cell.document.Spans(&block) {
						cellWidth += canvas.TextWidthStyle(span.Text, table.spanStyle(span, weight))
					}
				}
				part.X += tableTextInset(cell.align, width, cellWidth)
			}
			cell.view.Paint(canvas, part)
			offsetX += width
		}
		offsetY += height
		if row+1 < len(table.rows) {
			canvas.Fill(ui.Rect{X: paint.X + 1, Y: paint.Y + offsetY - 1, Width: innerBox.Width, Height: 1}, paint.Look.Line)
		}
	}
	var right float32
	for colIdx, column := range table.columns {
		right += column
		if colIdx+1 < len(table.columns) {
			canvas.Fill(ui.Rect{X: paint.X + right - 1, Y: paint.Y + 1, Width: 1, Height: innerBox.Height}, paint.Look.Line)
		}
	}
}

func (cell *previewCell) textLen() int {
	if cell.sourceCell.Editable {
		return len(cell.sourceCell.Visible)
	}
	if cell.literalLines != nil {
		return len(strings.Join(cell.literalLines, "\n"))
	}
	return cell.view.TextLen()
}

func (cell *previewCell) paintLiteral(canvas *gfx.Canvas, paint components.MarkdownPaint, size float32, face gfx.FontFace, header bool, width float32) {
	style := gfx.TextStyle{Size: size, Color: paint.Look.Text, Face: face}
	if header {
		style.Weight = gfx.WeightSemibold
	}
	start := 0
	for index, line := range cell.literalLines {
		band := ui.Rect{X: paint.X, Y: paint.Y + float32(index)*cell.lineHeight, Width: width, Height: cell.lineHeight}
		var x float32
		// markdown alignment enum has a different zero value; map explicitly.
		alignment := gfx.AlignLeft
		if cell.align == markdown.AlignCenter {
			alignment = gfx.AlignCenter
		}
		if cell.align == markdown.AlignRight {
			alignment = gfx.AlignRight
		}
		x = canvas.LabelOrigin(line, band, style, alignment)
		for _, span := range canvas.TextSelectionStyle(nil, line, style, max(0, min(len(line), paint.Selection.Anchor-start)), max(0, min(len(line), paint.Selection.Focus-start))) {
			canvas.Fill(ui.Rect{X: x + span.X, Y: band.Y, Width: span.Width, Height: band.Height}, paint.Look.Selection)
		}
		canvas.LabelAligned(line, band, style, alignment)
		start += len(line) + 1
	}
}

func (table *previewTable) spanStyle(span markdown.Span, weight float32) gfx.TextStyle {
	style := renderedSpanStyle(span, table.size, table.face)
	style.Weight = max(style.Weight, weight)
	if span.Style&markdown.Mono != 0 {
		style.Mono, style.MonoFace = true, table.codeFace
		style.Size = max(table.size-1, 9)
		if table.codeSize != 0 {
			style.Size = table.codeSize
		}
	}
	return style
}

func tableTextInset(align markdown.Align, width, textWidth float32) float32 {
	if align == markdown.AlignLeft {
		return 0
	}
	free := max(0, width-26-textWidth)
	if align == markdown.AlignCenter {
		free /= 2
	}
	return free
}

func setInlineDocument(document *markdown.Document, spans []markdown.Span, header bool) {
	var seed strings.Builder
	for index := range spans {
		if index%2 == 0 {
			seed.WriteString("x")
		} else {
			seed.WriteString("**x**")
		}
	}
	markdownview.ParseFresh(document, seed.String())
	if len(document.Blocks) == 0 {
		return
	}
	output := document.Spans(&document.Blocks[0])
	copy(output, spans)
	if header {
		for index := range output {
			output[index].Style |= markdown.Bold
		}
	}
}

// The read-only side of a split editor can reuse a verified, single paragraph
// change. Structural edits, IME preedit and expanded includes take the full path.
func (view *previewView) splitParagraph(current *session.Document, source string) (*markdownedit.Snapshot, int) {
	previous := view.sourceSnapshot
	if previous == nil || current.Composing() || source != current.CommittedText() || !bytesEqualString(previous.Source, view.source) {
		return nil, -1
	}
	changes, _, ok := current.Editor.EditsSince(view.splitRevision, nil)
	if !ok || len(changes) != 1 {
		return nil, -1
	}
	change := changes[0]
	from, end, after := change.Start, change.Start+change.Removed, change.Start+change.Inserted
	if after > len(source) || !previous.LocalBlockFastPath(from, end) {
		return nil, -1
	}
	for _, part := range []string{source[from:after], view.source[from:end]} {
		for _, r := range part {
			if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !(r > unicode.MaxASCII && unicode.IsPunct(r)) {
				return nil, -1
			}
		}
	}
	next, err := view.typingBuffer.Reparse(previous, from, end, source[from:after], markdownedit.Span{Start: from, End: end})
	if err != nil || !next.Local || next.LocalBlockIndex < 0 || next.Blocks[next.LocalBlockIndex].Kind != markdownedit.Paragraph {
		return nil, -1
	}
	ri := slices.Index(view.mapping, next.LocalBlockIndex)
	if ri < 0 {
		return nil, -1
	}
	return next, ri
}

func (state *model) tryApplyLocalPreviewPatch(canvas *gfx.Canvas, current *session.Document, source string, width, readingSize, bodyLineHeight float32, key previewLayoutKey) bool {
	if state.mode != splitMode && (state.mode != renderedMode || !state.rich.active || state.rich.virtual || state.rich.documentID != current.ID) {
		return false
	}
	prevKey := state.preview.layoutKey
	if prevKey.documentID != key.documentID || prevKey.source == "" || prevKey.source == source {
		return false
	}
	prevKey.source = key.source
	prevKey.editingInline = key.editingInline
	if prevKey != key || state.mode == renderedMode && state.preview.editingInline != state.rich.index || key.codeBlockActive || key.tableActive {
		return false
	}
	snap := state.rich.commandSnapshot
	ri := state.rich.index
	if state.mode == splitMode {
		snap, ri = state.preview.splitParagraph(current, source)
	}
	if snap == nil || !snap.Local || !bytesEqualString(snap.Source, source) {
		return false
	}
	si := snap.LocalBlockIndex
	if si < 0 || si >= len(snap.Blocks) || ri < 0 || ri >= len(state.parsed.Blocks) || ri >= len(state.preview.blocks) ||
		len(state.preview.sourceBlocks) != len(snap.Blocks) || len(state.preview.mapping) != len(state.parsed.Blocks) ||
		state.preview.mapping[ri] != si {
		return false
	}
	rb := &state.parsed.Blocks[ri]
	nb := snap.Blocks[si]
	if state.mode == splitMode && rb.Start != nb.Start {
		return false
	}
	if !nb.Editable || strings.ContainsAny(nb.Visible, "\r\n") {
		return false
	}
	if !((nb.Kind == markdownedit.Paragraph && rb.Kind == markdown.Paragraph && rb.Quote == 0) ||
		(nb.Kind == markdownedit.Quote && rb.Kind == markdown.Paragraph && rb.Quote > 0) ||
		(nb.Kind == markdownedit.Heading && rb.Kind == markdown.Heading) ||
		(nb.Kind == markdownedit.ListItem && rb.Kind == markdown.Item)) {
		return false
	}
	if state.preview.displayMath[ri] || markdownview.IsCard(rb) || state.preview.blocks[ri].lazyPending || state.preview.blocks[ri].folded {
		return false
	}
	if len(state.preview.folds) > 0 && rb.Kind == markdown.Heading {
		return false
	}
	spans := state.parsed.Spans(rb)
	if nb.Styled() {
		localEnd := rb.End + snap.LocalDelta
		if rb.Start < 0 || localEnd > len(source) || localEnd <= rb.Start {
			return false
		}
		var local markdown.Document
		localFormulas, _ := markdownview.Parse(&local, source[rb.Start:localEnd], true)
		if len(local.Blocks) != 1 || local.Blocks[0].Kind != rb.Kind || local.Blocks[0].Quote != rb.Quote {
			return false
		}
		localSpans := local.Spans(&local.Blocks[0])
		if len(localSpans) != len(spans) {
			if !markdownview.RebuildBlockSpans(&state.parsed, ri, localSpans, state.preview.formulas, localFormulas) {
				return false
			}
			rb = &state.parsed.Blocks[ri]
		} else {
			for i := range spans {
				spans[i] = localSpans[i]
				if state.preview.formulas != nil {
					delete(state.preview.formulas, &spans[i])
					if formula := localFormulas[&localSpans[i]]; formula != nil {
						state.preview.formulas[&spans[i]] = formula
					}
				}
			}
		}
	} else if len(spans) != 1 || spans[0].Style != 0 || spans[0].Link != "" || spans[0].Image != "" {
		return false
	}
	if !nb.Styled() && state.preview.formulas != nil && state.preview.formulas[&spans[0]] != nil {
		return false
	}
	if state.media.markdownID == current.ID && state.media.markdownPath == current.Path && state.media.markdownBlocks != nil && state.media.markdownSource == state.preview.source {
		state.media.markdownSource = source
	} else {
		state.markdownPreviewImages(current)
	}
	delta := snap.LocalDelta
	oldEnd := rb.End
	prevSource := state.preview.source
	if !state.localLinks.SpliceBlockLinks(prevSource, source, rb.Start, oldEnd, delta) && !state.localLinks.ShiftAfterLocalEdit(prevSource, source, oldEnd, delta) {
		return false
	}
	if !nb.Styled() {
		spans[0].Text = nb.Visible
	}
	rb.Text = nb.Visible
	if nb.Kind == markdownedit.Paragraph {
		rb.Start = nb.Start
		rb.End = nb.End
	} else {
		rb.End += delta
	}
	for i := ri + 1; i < len(state.parsed.Blocks); i++ {
		state.parsed.Blocks[i].Start += delta
		state.parsed.Blocks[i].End += delta
	}
	state.preview.source = source
	state.preview.sourceBlocks = snap.Blocks
	if len(source) >= editorcore.LocalIncrementalThreshold || state.mode == splitMode {
		state.preview.sourceSnapshot = snap
	} else {
		state.preview.sourceSnapshot = nil
		state.preview.typingBuffer = markdownedit.TypingBuffer{}
	}
	if state.mode == splitMode {
		state.preview.splitRevision = current.Editor.TrackEdits()
	}
	if state.preview.inlineSource == prevSource {
		state.preview.inlineSource = ""
		state.preview.sourceInlines = nil
	}
	state.preview.updateLocalBlockLayout(canvas, state.markdownStyle(readingSize, bodyLineHeight), &state.parsed, ri, width, state.media.markdownBlocks, state.media.markdownInlineBlocks, source)
	return true
}

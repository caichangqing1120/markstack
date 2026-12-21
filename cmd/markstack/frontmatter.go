package main

import (
	"strings"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
)

const metadataCardInfo = "markstack:frontmatter"

func (state *model) hasCardDraft() bool {
	return state.hasCardDraftFor(state.session.Current())
}

func (state *model) hasCardDraftFor(current *session.Document) bool {
	if loc := state.sourceLocation; loc != nil && current != nil && current.ID == loc.documentID && loc.hasDraft() {
		return true
	}
	rich := &state.rich
	if draft := rich.revealState.live; draft != nil && current != nil && draft.docID == current.ID && draft.dirty {
		return true
	}
	if code := &state.codeBlock; current != nil && code.active && code.input != nil && code.documentID == current.ID && code.source == current.Text() && code.input.CommittedString() != code.block.Code.Visible {
		return true
	}
	if cell := &state.table; current != nil && cell.active && cell.input != nil && cell.documentID == current.ID && cell.source == current.Text() && cell.input.CommittedString() != cell.cell.Visible {
		return true
	}
	return current != nil && rich.active && rich.input != nil && rich.documentID == current.ID && rich.block.IsCard() && rich.input.CommittedString() != rich.block.Visible
}

func (state *model) hasCommittedProjectionFor(current *session.Document) bool {
	if state.hasCardDraftFor(current) {
		return true
	}
	rich := &state.rich
	return current != nil && rich.active && rich.input != nil && rich.documentID == current.ID &&
		rich.revealState.live == nil && rich.source == current.Text() && rich.input.CommittedString() != rich.block.Visible
}

func (state *model) flushCardDraft() bool {
	if !(activeSurfaceController{state: state}).flushLiveInlineSpan() {
		state.focusRequest = richInputID
		return false
	}
	if loc := state.sourceLocation; loc != nil && loc.hasDraft() {
		loc.blockPendingExit(state)
		return false
	}
	if !state.hasCardDraft() {
		return true
	}
	state.syncRendered(state.session.Current())
	state.syncCodeBlock(state.session.Current())
	syncTableCell(state, state.session.Current())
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
		cell.rejected = false
		state.message = ""
		return
	}
	rich := &state.rich
	if rich.revealState.live != nil {
		(activeSurfaceController{state: state}).exitLiveSpan(true)
		state.message = ""
		return
	}
	caret := rich.input.Caret()
	rich.input = text.NewEditor(rich.block.Visible)
	rich.input.MoveTo(caret, false)
	state.message = ""
}

func metadataCardStyle(size float32, face ...gfx.MonoFace) gfx.TextStyle {
	style := gfx.TextStyle{Size: size * .9, Mono: true, MonoFace: markdownCodeFace}
	if len(face) != 0 {
		style.MonoFace = face[0]
	}
	return style
}

func (card *markdownCardLayout) layoutMetadata(canvas *gfx.Canvas, style components.MarkdownStyle, body string, width float32) float32 {
	card.glyph = "≡"
	card.metadataText = body
	card.metadataRows = canvas.WrapLinesStyle(card.metadataRows[:0], body, metadataCardStyle(style.Size, style.MonoFace), max(1, width-2*markdownCardInset), len(body)+1, nil)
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

func (card *markdownCardLayout) paintMetadata(canvas *gfx.Canvas, view *previewView, block *previewBlock, paint components.MarkdownPaint, selection *base.TextRange) {
	style := metadataCardStyle(block.inlineSize, view.codeFace)
	style.Color = paint.Look.Text
	start, end := 0, 0
	if selection != nil {
		start, end = selection.Range([]byte(card.readingText()))
	}
	maxW := block.width - 2*markdownCardInset
	pillStyle := gfx.TextStyle{Size: block.inlineSize * 0.78, Weight: gfx.WeightMedium, Color: paint.Look.Link}
	pillBg := paint.Look.InlineCodeFill.Mix(paint.Look.Link, 0.12)
	keyColW := min(float32(116), maxW*0.32)

	for index, row := range card.metadataRows {
		offset := card.metadataOffsets[index]
		bounds := ui.Rect{X: paint.X, Y: paint.Y + float32(index)*block.lineHeight, Width: maxW, Height: block.lineHeight}
		from, to := max(0, start-offset), min(len(row), end-offset)
		if from < to {
			selBounds := bounds
			selBounds.X += canvas.TextWidthStyle(row[:from], style)
			selBounds.Width = canvas.TextWidthStyle(row[from:to], style)
			canvas.Fill(selBounds, paint.Look.Selection)
		}
		if selection == nil {
			lineStart := strings.LastIndexByte(card.metadataText[:offset], '\n') + 1
			if prop, ok := parseFrontmatterRow(row); offset == lineStart && ok && prop.key != "" {
				keyStyle := gfx.TextStyle{Size: block.inlineSize * 0.84, Weight: gfx.WeightMedium, Color: paint.Look.Muted}
				canvas.Label(ellipsizeWeight(canvas, prop.key, keyColW-8, keyStyle.Size, keyStyle.Weight), ui.Rect{X: paint.X, Y: bounds.Y, Width: keyColW - 8, Height: bounds.Height}, keyStyle)
				valX := paint.X + keyColW
				pillH := min(block.lineHeight-4, max(18, block.inlineSize*1.22))
				pillY := bounds.Y + (block.lineHeight-pillH)/2

				if prop.isBool {
					boolID := frontmatterBoolIDs.At(index)
					label := "false"
					bg := paint.Look.InlineCodeFill
					fg := paint.Look.Muted
					if prop.boolVal {
						label = "✓ true"
						bg = pillBg
						fg = paint.Look.Link
					}
					bw := canvas.TextWidthStyle(label, pillStyle) + 16
					bRect := ui.Rect{X: valX, Y: pillY, Width: bw, Height: pillH}
					canvas.PushLayer(layerChromeSurface)
					canvas.Rounded(bRect, pillH/2, bg)
					canvas.LabelCenter(label, bRect, gfx.TextStyle{Size: pillStyle.Size, Weight: gfx.WeightSemibold, Color: fg})
					if view != nil && view.hooks.onToggleFrontBool != nil {
						canvas.HitWithOptions(boolID, bRect, view.localText("切换属性 ", "Toggle property ")+prop.key, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: prop.boolVal, SkipFocus: true})
						if canvas.Clicked(boolID) {
							li, k, next := strings.Count(card.metadataText[:offset], "\n"), prop.key, !prop.boolVal
							canvas.AfterPaint(func() { view.hooks.onToggleFrontBool(li, k, next) })
						}
					}
					canvas.PopLayer()
					continue
				}
				if len(prop.pills) > 0 {
					px := valX
					for _, item := range prop.pills {
						if px+28 > paint.X+maxW {
							break
						}
						label := item
						if !strings.HasPrefix(label, "#") && (strings.EqualFold(prop.key, "tags") || strings.EqualFold(prop.key, "tag")) {
							label = "#" + label
						}
						tw := canvas.TextWidthStyle(label, pillStyle)
						pw := tw + 12
						if px+pw > paint.X+maxW {
							break
						}
						pillRect := ui.Rect{X: px, Y: pillY, Width: pw, Height: pillH}
						canvas.Rounded(pillRect, pillH/2, pillBg)
						canvas.LabelCenter(label, pillRect, pillStyle)
						px += pw + 5
					}
					continue
				}
				valStyle := gfx.TextStyle{Size: block.inlineSize * 0.88, Color: paint.Look.Text}
				canvas.Label(ellipsize(canvas, prop.scalar, max(0, paint.X+maxW-valX), valStyle.Size), ui.Rect{X: valX, Y: bounds.Y, Width: max(0, paint.X+maxW-valX), Height: bounds.Height}, valStyle)
				continue
			}
		}

		lineStyle := style
		if strings.HasPrefix(strings.TrimSpace(row), "#") {
			lineStyle.Color = paint.Look.Muted
		}
		canvas.Label(row, bounds, lineStyle)
	}
}

type frontmatterRowProp struct {
	key     string
	scalar  string
	pills   []string
	isBool  bool
	boolVal bool
}

func parseFrontmatterRow(line string) (frontmatterRowProp, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return frontmatterRowProp{}, true
	}
	if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(trimmed, "-") {
		return frontmatterRowProp{}, false
	}
	colon := strings.IndexByte(trimmed, ':')
	if colon <= 0 {
		return frontmatterRowProp{}, false
	}
	key := strings.TrimSpace(trimmed[:colon])
	val := strings.TrimSpace(trimmed[colon+1:])
	if key == "" {
		return frontmatterRowProp{}, false
	}
	if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
		inner := strings.TrimSpace(val[1 : len(val)-1])
		var pills []string
		if inner != "" {
			for part := range strings.SplitSeq(inner, ",") {
				item := strings.Trim(strings.TrimSpace(part), `"'`)
				if item != "" {
					pills = append(pills, item)
				}
			}
		}
		return frontmatterRowProp{key: key, pills: pills}, true
	}
	if strings.EqualFold(key, "tags") || strings.EqualFold(key, "tag") || strings.EqualFold(key, "aliases") {
		var pills []string
		for part := range strings.FieldsFuncSeq(val, func(r rune) bool { return r == ',' || r == ' ' }) {
			item := strings.Trim(strings.TrimSpace(part), `"'`)
			if item != "" {
				pills = append(pills, item)
			}
		}
		if len(pills) > 0 {
			return frontmatterRowProp{key: key, pills: pills}, true
		}
	}
	if _, value, ok := frontmatterBoolLiteral(val); ok {
		return frontmatterRowProp{key: key, scalar: val, isBool: true, boolVal: value}, true
	}
	return frontmatterRowProp{key: key, scalar: strings.Trim(val, `"'`)}, true
}

func frontmatterBoolLiteral(raw string) (end int, value, ok bool) {
	end = strings.IndexAny(raw, " \t\r\n")
	if end < 0 {
		end = len(raw)
	}
	if tail := strings.TrimSpace(raw[end:]); tail != "" && !strings.HasPrefix(tail, "#") {
		return 0, false, false
	}
	switch strings.ToLower(raw[:end]) {
	case "true":
		return end, true, true
	case "false":
		return end, false, true
	}
	return 0, false, false
}

func (state *model) toggleFrontMatterBool(lineIdx int, key string, nextVal bool) {
	cur := state.session.Current()
	if cur == nil || cur.ReadOnly() || !state.pendingCompositionFocus().IsZero() || !state.flushCardDraft() {
		return
	}
	src := cur.Text()
	meta, ok := markdownsyntax.Metadata(src)
	if !ok {
		return
	}
	lines := strings.Split(src[:meta.BodyEnd], "\n")
	fmLine := lineIdx + 1
	if fmLine <= 0 || fmLine >= len(lines) {
		return
	}
	line := lines[fmLine]
	colon := strings.IndexByte(line, ':')
	if colon <= 0 || !strings.EqualFold(strings.TrimSpace(line[:colon]), key) {
		return
	}
	value := strings.TrimLeft(line[colon+1:], " \t")
	literalEnd, currentVal, ok := frontmatterBoolLiteral(value)
	if !ok || currentVal == nextVal {
		return
	}
	valStr := "false"
	if nextVal {
		valStr = "true"
	}
	byteStart := 0
	for i := 0; i < fmLine; i++ {
		byteStart += len(lines[i]) + 1
	}
	byteStart += len(line) - len(value)
	if err := cur.EditRange(byteStart, byteStart+literalEnd, valStr); err != nil {
		state.message = err.Error()
		return
	}
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
}

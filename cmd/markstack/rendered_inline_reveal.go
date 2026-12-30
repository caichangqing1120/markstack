package main

import (
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

func (state *model) refreshInlineReveal() {
	rich := &state.rich
	current := state.session.Current()
	if state.mode != renderedMode || current == nil || !rich.active || rich.virtual || rich.input == nil || rich.source != current.Text() || rich.documentID != current.ID || rich.placeCaret || rich.caretState.placeDragAnchor || rich.revealState.live != nil {
		return
	}
	if _, composing := rich.input.Composition(); composing {
		return
	}
	// The legacy visible-text editors still own mixed inline navigation/history.
	// Enable the source-prefix surface only when editing a literal heading/task
	// at its beginning. Do not replace an unrelated native editor mid-selection.
	if rich.revealState.active == nil && (rich.input.Caret() != 0 || rich.input.Selection().Start != rich.input.Selection().End || !markdownedit.PrefixRevealSafe(rich.source, rich.block)) {
		return
	}
	var sel editing.Selection
	if rich.revealState.active != nil {
		// A committed display edit must be submitted before replacing its projection.
		if rich.input.String() != rich.revealState.active.Value {
			return
		}
		sel = revealSelection(rich.revealState.active, rich.input)
	} else {
		if rich.input.String() != rich.block.Visible {
			return
		}
		var ok bool
		sel, ok = inlineSourceSelection(rich.source, rich.block, directedCodeSelection(rich.input))
		if !ok {
			return
		}
	}
	if rich.revealState.source != rich.source {
		rich.revealState.inlines = state.preview.parseInlines(rich.source)
		rich.revealState.source = rich.source
	}
	next := markdownedit.BuildInlineReveal(rich.source, rich.block, rich.revealState.inlines, sel.Head)
	if next == nil && rich.revealState.active == nil {
		return
	}
	value := rich.block.Visible
	if next != nil {
		value = next.Value
	}
	if rich.revealState.active != nil && next != nil && rich.revealState.active.Value == next.Value && rich.revealState.active.Active == next.Active {
		return
	}
	if caret, ok := rich.CaretBounds(); ok && rich.rect.Width > 0 {
		rich.revealState.anchorY = caret.Y
		rich.revealState.anchor = true
	}
	rich.revealState.active = next
	rich.revealState.since = time.Now()
	rich.input = text.NewEditor(value)
	if next != nil {
		rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(value[:next.ViewAt(sel.Anchor)]), End: utf8.RuneCountInString(value[:next.ViewAt(sel.Head)])})
	} else {
		locator := markdownedit.NewLocator([]byte(rich.source))
		i := locator.BlockAt(rich.block.Start)
		a, b := locator.SourceToVisible(i, sel.Anchor), locator.SourceToVisible(i, sel.Head)
		rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(value[:a]), End: utf8.RuneCountInString(value[:b])})
	}
	rich.wrapCache.mixed = false
	rich.wrapCache.goalActive = false
	state.preview.layoutKey = previewLayoutKey{}
}

func (state *model) onInlineRevealText(event vivaapp.TextEvent) (vivaapp.TextState, bool) {
	rich := &state.rich
	p := rich.revealState.active
	if p == nil {
		return vivaapp.TextState{}, false
	}
	current := state.session.Current()
	if current == nil || current.ReadOnly() || current.ID != rich.documentID || current.Text() != rich.source {
		return vivaapp.TextStateOf(rich.input), true
	}
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextUndo || event.Command == vivaapp.TextRedo) {
		if _, composing := rich.input.Composition(); !composing {
			return state.stepSourceHistory(event.Command, false), true
		}
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextInsertNewline {
		if _, composing := rich.input.Composition(); !composing {
			sel := revealSelection(p, rich.input)
			applyMarkdownCommandWithSelection(state, sel, command.Split([]byte(rich.source), sel, state.session.Current().Newline()), false)
			state.refreshInlineReveal()
			return renderedInputState(state.rich.input), true
		}
	}
	// Composition edits live only in this native display editor. Keep p fixed from
	// SetMarked through cancellation/commit, including empty marked strings.
	if event.Kind == vivaapp.TextSetMarked {
		if _, composing := rich.input.Composition(); !composing {
			rich.revealState.composition = revealSelection(p, rich.input)
			if event.HasReplacement {
				value := rich.input.String()
				a, b := byteOffsetOfRune(value, event.Replacement.Start), byteOffsetOfRune(value, event.Replacement.End)
				rich.revealState.composition = editing.TextSelection(p.SourceAt(a, false), p.SourceAt(b, true))
			}
		}
	}
	before := revealSelection(p, rich.input)
	if _, composing := rich.input.Composition(); composing {
		before = rich.revealState.composition
	}
	event.Apply(rich.input)
	if _, composing := rich.input.Composition(); composing {
		return vivaapp.TextStateOf(rich.input), true
	}
	value := rich.input.String()
	if value != p.Value {
		patches := command.Diff([]byte(p.Value), []byte(value))
		if len(patches) == 1 {
			d := patches[0]
			a, b := p.SourceAt(d.Start, false), p.SourceAt(d.End, true)
			if d.Start == d.End {
				b = a
			}
			selected := editing.TextSelection(a, b)
			r := command.InsertText([]byte(rich.source), selected, d.Text, state.session.Current().Newline())
			// Commit selection is the original native selection, including IME's replaced range.
			expected := command.Apply([]byte(rich.source), r.Patches)
			applyMarkdownCommandWithSelection(state, before, r, false)
			if r.Err != nil || state.session.Current().Text() != string(expected) {
				rich = &state.rich
				rich.input = text.NewEditor(p.Value)
				rich.revealState.active = p
				rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(p.Value[:p.ViewAt(before.Anchor)]), End: utf8.RuneCountInString(p.Value[:p.ViewAt(before.Head)])})
			}
		}
	}
	state.refreshInlineReveal()
	state.invalidator.Invalidate()
	return renderedInputState(state.rich.input), true
}

func (state *model) anchorInlineReveal(canvas *gfx.Canvas, bounds ui.Rect) {
	rich := &state.rich
	if !rich.revealState.anchor || !rich.active || rich.index < 0 || rich.index >= len(state.preview.blocks) {
		return
	}
	_, width := state.markdownColumn(bounds)
	size, lineHeight, weight := float32(state.preferences.ReadingSize), state.preferences.BodyLineHeight(float32(state.preferences.ReadingSize)), float32(gfx.WeightRegular)
	row := ui.Rect{Width: width}
	inset, size, weight := state.preview.renderedTextGeometry(&state.parsed, rich.index, row, state.dark, size)
	inset -= state.rich.revealedTaskInset(&state.parsed, rich.index, width, float32(state.preferences.ReadingSize))
	if rich.block.Kind == markdownedit.Heading {
		_, lineHeight = markdownHeadingGeometry(state.parsed.Blocks[rich.index].Level, state.dark, float32(state.preferences.ReadingSize))
	}
	rich.wrapCache.rows = canvas.WrapRows(rich.wrapCache.rows[:0], rich.input.String(), size, weight, width-inset)
	at := byteOffsetOfRune(rich.input.String(), rich.input.Caret())
	rowY := float32(rich.caretRow(at, rich.caretState.upstream)) * lineHeight
	if v := rich.markers; v != nil && len(v.layout.technical) > 0 {
		caret := v.layout.technicalCaret(canvas, v.ViewAt(at, rich.caretState.upstream), rich.caretState.upstream)
		rowY = caret.Y - v.layout.technicalOrigin.Y
	}
	y := bounds.Y + previewTopInset - state.previewScroll + state.preview.blocks[rich.index].top + rowY
	state.previewScroll = max(0, state.previewScroll+y-rich.revealState.anchorY)
	rich.revealState.anchor = false
}

func (state *model) setInlineRevealSelection(sel editing.Selection) {
	rich := &state.rich
	if !rich.active || rich.input == nil || rich.virtual || !markdownedit.PrefixRevealSafe(rich.source, rich.block) || sel.Anchor > rich.block.Start || sel.Head > rich.block.Start {
		return
	}
	inlines := state.preview.parseInlines(rich.source)
	p := markdownedit.BuildInlineReveal(rich.source, rich.block, inlines, sel.Head)
	if p == nil {
		return
	}
	state.rich.installInlineRevealSelection(sel, p, inlines)
}

func (state *renderedEditor) installInlineRevealSelection(sel editing.Selection, p *markdownedit.InlineReveal, inlines []markdownedit.InlineSpan) {
	rich := state
	rich.markers = nil
	rich.revealState.active = p
	rich.revealState.source = rich.source
	rich.revealState.inlines = inlines
	rich.revealState.since = time.Now()
	rich.input = text.NewEditor(p.Value)
	a, b := p.ViewAt(sel.Anchor), p.ViewAt(sel.Head)
	rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(p.Value[:a]), End: utf8.RuneCountInString(p.Value[:b])})
	rich.wrapCache.mixed = false
}

func (rich *renderedEditor) paintRevealRow(canvas *gfx.Canvas, row gfx.TextRow, bounds ui.Rect, ink, muted ui.Color) {
	value := rich.input.String()
	// Widths and placement use the same final string as native selection and
	// wrapping. Only the marker ink fades; geometry is final on the first frame.
	alpha := float32(1)
	if !canvas.ReduceMotion() {
		if _, composing := rich.input.Composition(); !composing {
			t := min(float32(1), float32(time.Since(rich.revealState.since))/float32(120*time.Millisecond))
			alpha = 1 - (1-t)*(1-t)
		}
	}
	muted.Alpha *= 0.45 * alpha
	markers := rich.revealMarkerRanges()
	at := row.Start
	for at < row.End {
		marker := false
		end := row.End
		for _, span := range markers {
			if at >= span.Start && at < span.End {
				marker = true
				end = min(end, span.End)
			} else if span.Start > at {
				end = min(end, span.Start)
			}
		}
		color := ink
		if marker {
			color = muted
		}
		x := canvas.TextWidthStyle(value[row.Start:at], rich.wrapTextStyle())
		canvas.Label(value[at:end], ui.Rect{X: bounds.X + x, Y: bounds.Y, Width: bounds.Width - x, Height: bounds.Height}, gfx.TextStyle{Size: rich.wrapSize, Weight: rich.wrapCache.weight, Color: color, Face: rich.face})
		at = end
	}
	if alpha < 1 {
		canvas.RequestFrame()
	}
}

// Exact source navigation distinguishes marker bytes from a nearby visible
// boundary even when the old locator gives both the same upstream affinity.
func (state *model) openInlineSourceLocation(index int, source string, block markdownedit.Block, start, end int) bool {
	inlines := state.preview.parseInlines(source)
	marker := false
	for _, in := range inlines {
		for _, span := range []markdownedit.Span{in.MarkerOpen, in.MarkerClose} {
			marker = marker || start == end && start >= span.Start && start < span.End || start < end && start < span.End && end > span.Start
		}
	}
	if !marker {
		return false
	}
	p := markdownedit.BuildInlineReveal(source, block, inlines, end)
	if p == nil {
		return false
	}
	state.activateRendered(index)
	if !state.rich.active {
		return false
	}
	state.rich.installInlineRevealSelection(editing.TextSelection(start, end), p, inlines)
	state.focusRequest = richInputID
	return true
}

// The source projection is frozen during composition, but marked text changes
// display byte positions. Move surviving marker ranges around that replacement
// instead of slicing the new UTF-8 string with the old source-view offsets.
func (rich *renderedEditor) revealMarkerRanges() []markdownedit.Span {
	marked, composing := rich.input.Composition()
	a, b, delta := 0, 0, 0
	if composing {
		a = rich.revealState.active.ViewAt(min(rich.revealState.composition.Anchor, rich.revealState.composition.Head))
		b = rich.revealState.active.ViewAt(max(rich.revealState.composition.Anchor, rich.revealState.composition.Head))
		value := rich.input.String()
		delta = byteOffsetOfRune(value, marked.End) - byteOffsetOfRune(value, marked.Start) - (b - a)
	}
	var spans []markdownedit.Span
	for _, piece := range rich.revealState.active.Pieces {
		if !piece.Marker {
			continue
		}
		span := piece.View
		if !composing || span.End <= a {
			spans = append(spans, span)
		} else if span.Start >= b {
			spans = append(spans, markdownedit.Span{Start: span.Start + delta, End: span.End + delta})
		} else {
			if span.Start < a {
				spans = append(spans, markdownedit.Span{Start: span.Start, End: a})
			}
			if span.End > b {
				spans = append(spans, markdownedit.Span{Start: b + delta, End: span.End + delta})
			}
		}
	}
	return spans
}

// Find opts into inline source editing. Legacy history/navigation keeps its
// established source inspector until its complete handoff has been verified.
func (state *model) focusMarkdownInlineSource(start, end int) bool {
	if !state.focusMarkdownSource(start, end, true) {
		return false
	}
	current := state.session.Current()
	if current == nil || !state.pendingCompositionFocus().IsZero() {
		return true
	}
	source := current.Text()
	locator := markdownedit.NewLocator([]byte(source))
	owner := locator.BlockAt(start)
	if owner < 0 || !locator.Blocks[owner].Editable {
		return true
	}
	for index, b := range state.parsed.Blocks {
		if start >= b.Start && start <= b.End {
			if state.openInlineSourceLocation(index, source, locator.Blocks[owner], start, end) {
				state.sourceLocation = nil
			}
			break
		}
	}
	return true
}

func (rich *renderedEditor) revealedTaskInset(parsed *markdown.Document, index int, width, size float32) float32 {
	if !rich.active || rich.index != index || !rich.markerTaskPrefix() && (rich.revealState.active == nil || !rich.revealState.active.Prefix || !rich.block.Task) {
		return 0
	}
	native, extra := markdownListInset(&parsed.Blocks[index], size, width)
	return min(native+extra, 24*size/16)
}

func revealSelection(p *markdownedit.InlineReveal, input *text.Editor) editing.Selection {
	sel := directedCodeSelection(input)
	return p.Selection(input.ByteOffset(sel.Start), input.ByteOffset(sel.End))
}

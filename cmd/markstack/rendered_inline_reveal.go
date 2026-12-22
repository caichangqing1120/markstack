package main

import (
	"html"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

type revealPiece struct {
	source, view markdownedit.Span
	marker       bool
}
type inlineReveal struct {
	value  string
	pieces []revealPiece
	active markdownedit.Span
	prefix bool
}

func (p *inlineReveal) sourceAt(at int, upstream bool) int {
	previous := 0
	for _, part := range p.pieces {
		if at < part.view.Start {
			return part.source.Start
		}
		if at < part.view.End || upstream && at == part.view.End {
			if part.view.End-part.view.Start == part.source.End-part.source.Start {
				return part.source.Start + at - part.view.Start
			}
			if at == part.view.End {
				return part.source.End
			}
			return part.source.Start
		}
		previous = part.source.End
	}
	return previous
}
func (p *inlineReveal) viewAt(at int) int {
	previous := 0
	for _, part := range p.pieces {
		if at < part.source.Start {
			return part.view.Start
		}
		if at <= part.source.End {
			if part.view.End-part.view.Start == part.source.End-part.source.Start {
				return part.view.Start + at - part.source.Start
			}
			if at == part.source.End {
				return part.view.End
			}
			return part.view.Start
		}
		previous = part.view.End
	}
	return previous
}
func (p *inlineReveal) selection(input *text.Editor) editing.Selection {
	value := input.String()
	sel := directedCodeSelection(input)
	a, b := byteOffsetOfRune(value, sel.Start), byteOffsetOfRune(value, sel.End)
	x, y := p.sourceAt(min(a, b), false), p.sourceAt(max(a, b), true)
	if a == b {
		y = x
	}
	if a > b {
		x, y = y, x
	}
	return editing.TextSelection(x, y)
}

// buildInlineReveal is a view only projection. Source slices are never changed.
// Opaque/multiline/normalization-sensitive surfaces keep their existing editor.
func buildInlineReveal(source string, block markdownedit.Block, inlines []markdownedit.InlineSpan, caret int, collapsed ...bool) *inlineReveal {
	if block.IsCard() || block.Kind != markdownedit.Paragraph && block.Kind != markdownedit.Heading && block.Kind != markdownedit.ListItem && block.Kind != markdownedit.Quote {
		return nil
	}
	if block.Start < 0 || block.End > len(source) {
		return nil
	}
	if block.Kind != markdownedit.Paragraph && block.Kind != markdownedit.Quote && strings.ContainsAny(source[block.Start:block.End], "\r\n") {
		return nil
	}
	start := block.Start
	prefix := false
	if block.Kind == markdownedit.Heading {
		line := formatLineStart(source, block.Start)
		if line == 0 && strings.HasPrefix(source, "\ufeff") {
			line = 3
		}
		if strings.HasPrefix(strings.TrimLeft(source[line:block.Start], " "), "#") {
			start, prefix = line, true
		}
	}
	if block.Task && block.List != nil {
		start, prefix = block.List.Start, true
	}
	var active markdownedit.Span
	for _, in := range inlines {
		if in.Span.Start < start || in.Span.End > block.End {
			continue
		}
		if in.Kind == "image" {
			return nil
		}
		if caret >= in.Span.Start && caret < in.Span.End && (active.End == 0 || in.Span.End-in.Span.Start < active.End-active.Start) {
			active = in.Span
		}
	}
	if !prefix && active.End == 0 && (len(collapsed) == 0 || !collapsed[0]) {
		return nil
	}
	p := &inlineReveal{prefix: prefix, active: active}
	var value strings.Builder
	for at := start; at < block.End; {
		hidden, marker, literal := false, at < block.Start, false
		end := at
		for _, in := range inlines {
			if in.Span.Start < start || in.Span.End > block.End {
				continue
			}
			if in.Kind == "code" || in.Kind == "math" {
				literal = literal || at >= in.Content.Start && at < in.Content.End
			}
			for _, span := range []markdownedit.Span{in.MarkerOpen, in.MarkerClose} {
				if at >= span.Start && at < span.End {
					end = span.End
					if in.Span == active {
						marker = true
					} else {
						hidden = true
					}
				}
			}
		}
		if hidden {
			at = end
			continue
		}
		raw := ""
		if marker && end > at {
			raw = source[at:end]
		} else if !literal && (source[at] == '\r' || source[at] == '\n') && (block.Kind == markdownedit.Paragraph || block.Kind == markdownedit.Quote) {
			end = at
			if source[end] == '\r' {
				end++
			}
			if end < block.End && source[end] == '\n' {
				end++
			}
			if block.Kind == markdownedit.Quote {
				for end < block.End && (source[end] == ' ' || source[end] == '\t') {
					end++
				}
				if end < block.End && source[end] == '>' {
					end++
					if end < block.End && (source[end] == ' ' || source[end] == '\t') {
						end++
					}
				}
			}
			raw = "\n"
		} else {
			_, n := utf8.DecodeRuneInString(source[at:block.End])
			end = at + n
			raw = source[at:end]
			if !literal && source[at] == '\\' && end < block.End && strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", rune(source[end])) {
				end++
				raw = source[at+1 : end]
			}
			if !literal && source[at] == '&' {
				if n := strings.IndexByte(source[at:block.End], ';'); n >= 0 && n < 32 {
					entity := source[at : at+n+1]
					if decoded := html.UnescapeString(entity); decoded != entity {
						raw = decoded
						end = at + n + 1
					}
				}
			}
		}
		v := value.Len()
		value.WriteString(raw)
		p.pieces = append(p.pieces, revealPiece{source: markdownedit.Span{Start: at, End: end}, view: markdownedit.Span{Start: v, End: value.Len()}, marker: marker})
		at = end
	}
	p.value = value.String()
	return p
}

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
	if rich.revealState.active == nil && (rich.input.Caret() != 0 || rich.input.Selection().Start != rich.input.Selection().End || !prefixRevealSafe(rich.source, rich.block)) {
		return
	}
	var sel editing.Selection
	if rich.revealState.active != nil {
		// A committed display edit must be submitted before replacing its projection.
		if rich.input.String() != rich.revealState.active.value {
			return
		}
		sel = rich.revealState.active.selection(rich.input)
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
		rich.revealState.inlines = state.parseMarkdownInlines(rich.source)
		rich.revealState.source = rich.source
	}
	next := buildInlineReveal(rich.source, rich.block, rich.revealState.inlines, sel.Head)
	if next == nil && rich.revealState.active == nil {
		return
	}
	value := rich.block.Visible
	if next != nil {
		value = next.value
	}
	if rich.revealState.active != nil && next != nil && rich.revealState.active.value == next.value && rich.revealState.active.active == next.active {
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
		rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(value[:next.viewAt(sel.Anchor)]), End: utf8.RuneCountInString(value[:next.viewAt(sel.Head)])})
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
			sel := p.selection(rich.input)
			applyMarkdownCommandWithSelection(state, sel, command.Split([]byte(rich.source), sel, state.session.Current().Newline()), false)
			state.refreshInlineReveal()
			return renderedInputState(state.rich.input), true
		}
	}
	// Composition edits live only in this native display editor. Keep p fixed from
	// SetMarked through cancellation/commit, including empty marked strings.
	if event.Kind == vivaapp.TextSetMarked {
		if _, composing := rich.input.Composition(); !composing {
			rich.revealState.composition = p.selection(rich.input)
			if event.HasReplacement {
				value := rich.input.String()
				a, b := byteOffsetOfRune(value, event.Replacement.Start), byteOffsetOfRune(value, event.Replacement.End)
				rich.revealState.composition = editing.TextSelection(p.sourceAt(a, false), p.sourceAt(b, true))
			}
		}
	}
	before := p.selection(rich.input)
	if _, composing := rich.input.Composition(); composing {
		before = rich.revealState.composition
	}
	event.Apply(rich.input)
	if _, composing := rich.input.Composition(); composing {
		return vivaapp.TextStateOf(rich.input), true
	}
	value := rich.input.String()
	if value != p.value {
		patches := command.Diff([]byte(p.value), []byte(value))
		if len(patches) == 1 {
			d := patches[0]
			a, b := p.sourceAt(d.Start, false), p.sourceAt(d.End, true)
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
				rich.input = text.NewEditor(p.value)
				rich.revealState.active = p
				rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(p.value[:p.viewAt(before.Anchor)]), End: utf8.RuneCountInString(p.value[:p.viewAt(before.Head)])})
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
	inset, size, weight := renderedTextGeometry(&state.parsed, rich.index, row, state.dark, size)
	inset -= state.revealedTaskInset(rich.index, width, float32(state.preferences.ReadingSize))
	if rich.block.Kind == markdownedit.Heading {
		_, lineHeight = markdownHeadingGeometry(state.parsed.Blocks[rich.index].Level, state.dark, float32(state.preferences.ReadingSize))
	}
	rich.wrapCache.rows = canvas.WrapRows(rich.wrapCache.rows[:0], rich.input.String(), size, weight, width-inset)
	at := byteOffsetOfRune(rich.input.String(), rich.input.Caret())
	rowY := float32(rich.caretRow(at, rich.caretState.upstream)) * lineHeight
	if v := rich.markers; v != nil && len(v.layout.technical) > 0 {
		caret := v.layout.technicalCaret(canvas, v.viewAt(at, rich.caretState.upstream), rich.caretState.upstream)
		rowY = caret.Y - v.layout.technicalOrigin.Y
	}
	y := bounds.Y + previewTopInset - state.previewScroll + state.preview.blocks[rich.index].top + rowY
	state.previewScroll = max(0, state.previewScroll+y-rich.revealState.anchorY)
	rich.revealState.anchor = false
}

func (state *model) setInlineRevealSelection(sel editing.Selection) {
	rich := &state.rich
	if !rich.active || rich.input == nil || rich.virtual || !prefixRevealSafe(rich.source, rich.block) || sel.Anchor > rich.block.Start || sel.Head > rich.block.Start {
		return
	}
	inlines := state.parseMarkdownInlines(rich.source)
	p := buildInlineReveal(rich.source, rich.block, inlines, sel.Head)
	if p == nil {
		return
	}
	state.rich.installInlineRevealSelection(sel, p, inlines)
}

func (state *renderedEditor) installInlineRevealSelection(sel editing.Selection, p *inlineReveal, inlines []markdownedit.InlineSpan) {
	rich := state
	rich.markers = nil
	rich.revealState.active = p
	rich.revealState.source = rich.source
	rich.revealState.inlines = inlines
	rich.revealState.since = time.Now()
	rich.input = text.NewEditor(p.value)
	a, b := p.viewAt(sel.Anchor), p.viewAt(sel.Head)
	rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(p.value[:a]), End: utf8.RuneCountInString(p.value[:b])})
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

func prefixRevealSafe(source string, b markdownedit.Block) bool {
	if b.Kind != markdownedit.Heading && !(b.Kind == markdownedit.ListItem && b.Task) {
		return false
	}
	if b.Start < 0 || b.End > len(source) || b.Start > b.End || source[b.Start:b.End] != b.Visible || strings.ContainsAny(b.Visible, "\r\n") {
		return false
	}
	if b.Kind == markdownedit.Heading {
		start := formatLineStart(source, b.Start)
		if start == 0 && strings.HasPrefix(source, "\ufeff") {
			start = 3
		}
		return strings.HasPrefix(strings.TrimLeft(source[start:b.Start], " "), "#")
	}
	return b.List != nil
}

// Exact source navigation distinguishes marker bytes from a nearby visible
// boundary even when the old locator gives both the same upstream affinity.
func (state *model) openInlineSourceLocation(index int, source string, block markdownedit.Block, start, end int) bool {
	inlines := state.parseMarkdownInlines(source)
	marker := false
	for _, in := range inlines {
		for _, span := range []markdownedit.Span{in.MarkerOpen, in.MarkerClose} {
			marker = marker || start == end && start >= span.Start && start < span.End || start < end && start < span.End && end > span.Start
		}
	}
	if !marker {
		return false
	}
	p := buildInlineReveal(source, block, inlines, end)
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
		a = rich.revealState.active.viewAt(min(rich.revealState.composition.Anchor, rich.revealState.composition.Head))
		b = rich.revealState.active.viewAt(max(rich.revealState.composition.Anchor, rich.revealState.composition.Head))
		value := rich.input.String()
		delta = byteOffsetOfRune(value, marked.End) - byteOffsetOfRune(value, marked.Start) - (b - a)
	}
	var spans []markdownedit.Span
	for _, piece := range rich.revealState.active.pieces {
		if !piece.marker {
			continue
		}
		span := piece.view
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

func (state *model) revealedTaskInset(index int, width, size float32) float32 {
	if !state.rich.active || state.rich.index != index || !state.rich.markerTaskPrefix() && (state.rich.revealState.active == nil || !state.rich.revealState.active.prefix || !state.rich.block.Task) {
		return 0
	}
	native, extra := markdownListInset(&state.parsed.Blocks[index], size, width)
	return min(native+extra, 24*size/16)
}

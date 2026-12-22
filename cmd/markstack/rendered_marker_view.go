package main

import (
	"strings"
	"time"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
)

// Automatic reveal is a placement/paint projection, not another native editor.
// Native find ranges, styled typing and history continue to use Block.Visible.
// The explicit source editor remains responsible for editing hidden syntax.
type renderedMarkerView struct {
	projection *markdownedit.InlineReveal
	locator    *markdownedit.Locator
	inlines    []markdownedit.InlineSpan
	owner      int
	base       string
	value      string
	spans      []markdown.Span
	extended   []uint8
	markers    []markdownedit.Span
	layout     previewBlock
	since      time.Time
	// During IME only the replacement's display bytes move. The source
	// projection, active inline and prefix remain frozen.
	inputFrom, inputTo, inputDelta int
	viewFrom, viewTo, viewDelta    int
}

func (v *renderedMarkerView) baseView(at int, upstream bool) int {
	source := v.locator.VisibleToSource(v.owner, at)
	if upstream {
		source = v.locator.VisibleToSourceUpstream(v.owner, at)
	}
	return v.projection.ViewAt(source)
}

func (v *renderedMarkerView) viewAt(at int, upstream bool) int {
	if v.inputDelta != 0 || v.inputFrom != v.inputTo {
		if at > v.inputFrom && at < v.inputTo+v.inputDelta {
			return v.viewFrom + at - v.inputFrom
		}
		if at >= v.inputTo+v.inputDelta {
			return v.baseView(at-v.inputDelta, upstream) + v.viewDelta
		}
	}
	return v.baseView(at, upstream)
}

func (v *renderedMarkerView) inputAt(at int) int {
	if v.inputDelta != 0 || v.inputFrom != v.inputTo {
		if at > v.viewFrom && at < v.viewTo+v.viewDelta {
			return v.inputFrom + at - v.viewFrom
		}
		if at >= v.viewTo+v.viewDelta {
			return v.locator.SourceToVisible(v.owner, v.projection.SourceAt(at-v.viewDelta, false)) + v.inputDelta
		}
	}
	return v.locator.SourceToVisible(v.owner, v.projection.SourceAt(at, false))
}

func (state *model) refreshMarkerView(canvas *gfx.Canvas) {
	rich := &state.rich
	current := state.session.Current()
	if state.mode != renderedMode || current == nil || !rich.active || rich.virtual || rich.revealState.active != nil || rich.revealState.live != nil || rich.input == nil || rich.documentID != current.ID || rich.source != current.Text() {
		rich.markers = nil
		return
	}
	if _, composing := rich.input.Composition(); composing {
		// Never choose a different inline from the preedit caret.
		return
	}
	// Press and release must hit the same text geometry. Revealing a pair of
	// delimiters while the button is held can turn a click into a selection.
	if canvas.Pressed() == richInputID || rich.input.String() != rich.block.Visible || rich.placeCaret || rich.caretState.placeDragAnchor {
		return
	}
	if rich.block.Kind != markdownedit.Heading && !rich.block.Task && !rich.block.Styled() && !strings.ContainsAny(rich.block.Visible, "*_`[~=$^<\\&") {
		rich.markers = nil
		return
	}
	l, i, inlines := inlineMarkerData(state)
	if i < 0 || l.Blocks[i].Visible != rich.input.String() {
		rich.markers = nil
		return
	}
	caret := byteOffsetOfRune(rich.input.String(), rich.input.Caret())
	source := l.VisibleToSource(i, caret)
	if rich.caretState.upstream {
		source = l.VisibleToSourceUpstream(i, caret)
	}
	if rich.atInlineExit() {
		source = rich.caretState.inlineExit
	}
	hasInline := false
	for _, in := range inlines {
		hasInline = hasInline || in.Span.Start >= rich.block.Start && in.Span.End <= rich.block.End
	}
	var p *markdownedit.InlineReveal
	_, _, centered := markdownsyntax.CenterHeadingMarkerRange([]byte(rich.source), markdownedit.FormatLineStart(rich.source, rich.block.Start), markdownedit.FormatLineEnd(rich.source, rich.block.Start))
	// Plain centered headings use the same per-row geometry as the reader.
	// Explicit prefix reveal is still available through refreshInlineReveal.
	if centered && !hasInline {
		rich.markers = nil
		return
	}
	if hasInline || rich.block.Kind == markdownedit.Heading || rich.block.Task || (rich.block.Kind == markdownedit.Quote && strings.ContainsRune(rich.block.Visible, '\n')) {
		p = markdownedit.BuildInlineReveal(rich.source, rich.block, inlines, source, true)
	}
	if p == nil && rich.markers == nil {
		return
	}
	if p != nil && rich.markers != nil && p.Value == rich.markers.projection.Value && p.Active == rich.markers.projection.Active {
		return
	}
	if caret, ok := rich.CaretBounds(); ok && rich.rect.Width > 0 {
		rich.revealState.anchorY, rich.revealState.anchor = caret.Y, true
	}
	rich.markers = nil
	if p != nil {
		rich.markers = &renderedMarkerView{projection: p, locator: l, inlines: inlines, owner: i, base: rich.input.String(), since: time.Now()}
	}
	if state.preview.layoutKey.source == rich.source {
		state.preview.layoutKey = previewLayoutKey{}
	}
	// A pointer activation is resolved against the previous frame's geometry.
	// The next frame uses just the final native selection, without timer work.
	if p != nil {
		canvas.RequestFrame()
	}
}

func inlineMarkerData(state *model) (*markdownedit.Locator, int, []markdownedit.InlineSpan) {
	rich := &state.rich
	var l *markdownedit.Locator
	var i int
	var inlines []markdownedit.InlineSpan
	localStart := markdownedit.FormatLineStart(rich.source, rich.block.Start)
	if localStart == 0 && strings.HasPrefix(rich.source, "\ufeff") {
		localStart = 3
	}
	localEnd := min(len(rich.source), markdownedit.FormatLineEnd(rich.source, rich.block.End)+2)
	if !strings.Contains(rich.source[localStart:localEnd], "][") && !strings.Contains(rich.source[localStart:localEnd], "]:") {
		fragment := []byte(rich.source[localStart:localEnd])
		l = markdownedit.NewLocator(fragment)
		l.Shift(localStart)
		inlines = state.preview.parseInlines(string(fragment))
		for ii := range inlines {
			for _, r := range []*markdownedit.Span{&inlines[ii].Span, &inlines[ii].MarkerOpen, &inlines[ii].Content, &inlines[ii].MarkerClose} {
				r.Start += localStart
				r.End += localStart
			}
		}
		i = l.BlockAt(rich.block.Start)
	}
	if l == nil || i < 0 || l.Blocks[i].Visible != rich.input.String() {
		if rich.markerCache.locator == nil || rich.markerCache.source != rich.source {
			rich.markerCache.locator = markdownedit.NewLocator([]byte(rich.source))
			rich.markerCache.source = rich.source
			rich.markerCache.inlines = state.preview.parseInlines(rich.source)
		}
		l = rich.markerCache.locator
		i = l.BlockAt(rich.block.Start)
		inlines = rich.markerCache.inlines
	}
	return l, i, inlines
}

func (v *renderedMarkerView) prepare(input string, inlines []markdownedit.InlineSpan, heading bool) {
	p := v.projection
	v.value = p.Value
	v.inputFrom, v.inputTo, v.inputDelta, v.viewFrom, v.viewTo, v.viewDelta = 0, 0, 0, 0, 0, 0
	if input != v.base {
		if edits := command.Diff([]byte(v.base), []byte(input)); len(edits) == 1 {
			d := edits[0]
			v.inputFrom, v.inputTo, v.inputDelta = d.Start, d.End, len(d.Text)-(d.End-d.Start)
			v.viewFrom, v.viewTo = v.baseView(d.Start, false), v.baseView(d.End, true)
			if d.Start == d.End {
				v.viewTo = v.viewFrom
			}
			v.viewDelta = len(d.Text) - (v.viewTo - v.viewFrom)
			v.value = p.Value[:v.viewFrom] + d.Text + p.Value[v.viewTo:]
		}
	}
	v.spans, v.markers, v.extended = v.spans[:0], v.markers[:0], v.extended[:0]
	// Group adjacent pieces before shaping; each content run keeps its style.
	lastMarker := false
	appendSpan := func(value string, style markdown.Style, link string, extended uint8, marker bool) {
		if value == "" {
			return
		}
		if n := len(v.spans); n > 0 && lastMarker == marker && v.spans[n-1].Style == style && v.spans[n-1].Link == link && v.extended[n-1] == extended {
			v.spans[n-1].Text += value
			return
		}
		v.spans = append(v.spans, markdown.Span{Text: value, Style: style, Link: link})
		v.extended = append(v.extended, extended)
		lastMarker = marker
	}
	inserted := false
	for _, piece := range p.Pieces {
		style := markdown.Style(0)
		if heading {
			style |= markdown.Bold
		}
		link := ""
		extended := uint8(0)
		if !piece.Marker {
			for _, in := range inlines {
				if piece.Source.Start < in.Content.Start || piece.Source.End > in.Content.End {
					continue
				}
				switch in.Kind {
				case "strong":
					style |= markdown.Bold
				case "emphasis":
					style |= markdown.Italic
				case "strike":
					style |= markdown.Strike
				case "code":
					style |= markdown.Mono
				case "link":
					link = "marker-view-link" // paint uses the theme's link token; no new hit target
				case "highlight":
					extended |= 1 << markdownsyntax.Highlight
				case "underline":
					extended |= 1 << markdownsyntax.Underline
				case "subscript":
					extended |= 1 << markdownsyntax.Subscript
				case "superscript":
					extended |= 1 << markdownsyntax.Superscript
				case "keyboard":
					extended |= 1 << markdownsyntax.Keyboard
				case "colorspan":
					extended |= 1 << markdownsyntax.ColorSpan
				}
			}
		}
		from, to := piece.View.Start, piece.View.End
		if input != v.base && !inserted && (from >= v.viewFrom || to > v.viewFrom) {
			insertStyle, insertLink, insertExtended := style, link, extended
			if n := len(v.spans); piece.Marker && n > 0 && !lastMarker {
				insertStyle, insertLink, insertExtended = v.spans[n-1].Style, v.spans[n-1].Link, v.extended[n-1]
			}
			appendSpan(input[v.inputFrom:v.inputTo+v.inputDelta], insertStyle, insertLink, insertExtended, false)
			inserted = true
		}
		if input != v.base && to > v.viewFrom && from < v.viewTo {
			continue
		}
		if piece.Marker {
			if input != v.base && from >= v.viewTo {
				from += v.viewDelta
				to += v.viewDelta
			}
			v.markers = append(v.markers, markdownedit.Span{Start: from, End: to})
		}
		appendSpan(p.Value[piece.View.Start:piece.View.End], style, link, extended, piece.Marker)
	}
	if input != v.base && !inserted {
		appendSpan(input[v.inputFrom:v.inputTo+v.inputDelta], 0, "", 0, false)
	}
}

func (rich *renderedEditor) layoutMarkerView(canvas *gfx.Canvas, width, size, height, weight float32) float32 {
	v := rich.markers
	v.prepare(rich.input.String(), v.inlines, rich.block.Kind == markdownedit.Heading)
	// Body runs retain the reader's inline weights. The plain editor's
	// whole-block Bold/Medium shortcut is not an inline typography rule.
	if rich.block.Kind != markdownedit.Heading {
		weight = 0
	}
	var layout previewView
	layout.formulas = make(map[*markdown.Span][]markdownview.InlineFormula)
	for i, extended := range v.extended {
		if extended != 0 {
			layout.formulas[&v.spans[i]] = []markdownview.InlineFormula{{Tail: len(v.spans[i].Text), Length: len(v.spans[i].Text), Style: extended}}
		}
	}
	layout.fontFace, layout.codeFace, layout.codeSize = rich.face, rich.codeFace, rich.codeFontSize
	v.layout.technical, v.layout.height = layout.layoutTechnicalInlineInto(v.layout.technical[:0], canvas, v.spans, components.MarkdownStyle{Size: size, LineHeight: height, Face: rich.face, MonoFace: rich.codeFace, CodeSize: rich.codeFontSize}, width, 0, gfx.TextStyle{Weight: weight, Face: rich.face})
	// Shaping and wrapping choose the pieces; adjacent runs on one line can be
	// painted together without turning each CJK character into a separate label.
	runs := v.layout.technical
	merged := runs[:0]
	for _, run := range runs {
		if n := len(merged); n > 0 {
			prev := &merged[n-1]
			if prev.rowTop == run.rowTop && prev.style == run.style && prev.link == run.link && prev.strike == run.strike && prev.mono == run.mono && prev.fallback == run.fallback && prev.extended == run.extended && prev.start+len(prev.text) == run.start && v.isMarker(prev.start) == v.isMarker(run.start) {
				joined := prev.text + run.text
				if width := canvas.TextWidthStyle(joined, prev.style); width <= prev.bounds.Width+run.bounds.Width+.001 {
					prev.text = joined
					prev.bounds.Width = width
					continue
				}
			}
		}
		merged = append(merged, run)
	}
	v.layout.technical = merged
	// Shaping a joined run can slightly shorten its advance (kerning). Use
	// those same final advances for the following runs and native placement.
	x, rowTop := float32(0), float32(-1)
	for i := range v.layout.technical {
		run := &v.layout.technical[i]
		if run.rowTop != rowTop {
			x, rowTop = 0, run.rowTop
		}
		run.bounds.X = x
		x += run.bounds.Width
	}
	if rich.preview != nil && rich.index >= 0 && rich.index < len(rich.preview.centeredHeadings) && rich.preview.centeredHeadings[rich.index] {
		for first := 0; first < len(v.layout.technical); {
			last := first + 1
			for last < len(v.layout.technical) && v.layout.technical[last].rowTop == v.layout.technical[first].rowTop {
				last++
			}
			end := v.layout.technical[last-1]
			shift := max(0, (width-end.bounds.X-end.bounds.Width)/2)
			for i := first; i < last; i++ {
				v.layout.technical[i].bounds.X += shift
			}
			first = last
		}
	}
	return v.layout.height
}

func (v *renderedMarkerView) isMarker(at int) bool {
	for _, m := range v.markers {
		if at >= m.Start && at < m.End {
			return true
		}
	}
	return false
}

func (rich *renderedEditor) paintMarkerView(canvas *gfx.Canvas, bounds ui.Rect, appearance markdownAppearance, ink, muted ui.Color) {
	v := rich.markers
	v.layout.technicalOrigin = ui.Point{X: bounds.X, Y: bounds.Y}
	selection := rich.input.Selection()
	value := rich.input.String()
	a, b := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	paint := components.MarkdownPaint{X: bounds.X, Y: bounds.Y, Selection: base.TextRange{Anchor: v.viewAt(a, false), Focus: v.viewAt(b, true)}}
	paint.Look.Text, paint.Look.Link, paint.Look.InlineCodeFill = ink, appearance.link, appearance.inlineCodeBackground
	paint.Look.Selection = appearance.palette.accent
	paint.Look.Selection.Alpha = .25
	alpha := float32(1)
	if !canvas.ReduceMotion() {
		if _, composing := rich.input.Composition(); !composing {
			t := min(float32(1), float32(time.Since(v.since))/float32(120*time.Millisecond))
			alpha = 1 - (1-t)*(1-t)
		}
	}
	muted.Alpha *= .45 * alpha
	for _, run := range v.layout.technical {
		marker := false
		for _, m := range v.markers {
			marker = marker || run.start >= m.Start && run.start < m.End
		}
		p := paint
		if marker {
			p.Look.Text = muted
			p.Look.Selection.Alpha = 0
		}
		paintTechnicalInline(canvas, []technicalRun{run}, p, appearance, 0, true, true)
	}
	if marked, composing := rich.input.Composition(); composing {
		from, to := v.viewAt(byteOffsetOfRune(value, marked.Start), false), v.viewAt(byteOffsetOfRune(value, marked.End), true)
		for _, run := range v.layout.technical {
			a, b := max(from, run.start)-run.start, min(to, run.start+len(run.text))-run.start
			if a < b {
				for _, span := range canvas.TextSelectionStyle(nil, run.text, run.style, a, b) {
					canvas.Fill(ui.Rect{X: bounds.X + run.bounds.X + span.X, Y: bounds.Y + run.rowTop + run.rowHeight - 2, Width: span.Width, Height: 1}, ink)
				}
			}
		}
	}
	if canvas.Focused() == richInputID {
		if caret, ok := rich.CaretBounds(); ok {
			canvas.Fill(caret, ink)
		}
	}
	if alpha < 1 {
		canvas.RequestFrame()
	}
}

func (rich *renderedEditor) markerCaret(offset int, upstream bool) (ui.Rect, bool) {
	v := rich.markers
	if v == nil || len(v.layout.technical) == 0 || rich.wrapCanvas == nil {
		return ui.Rect{}, false
	}
	at := v.viewAt(offset, upstream)
	return v.layout.technicalCaret(rich.wrapCanvas, at, upstream), true
}

func (rich *renderedEditor) markerOffset(point ui.Point) (int, bool) {
	v := rich.markers
	if v == nil || len(v.layout.technical) == 0 || rich.wrapCanvas == nil {
		return 0, false
	}
	at := v.layout.technicalOffsetAt(rich.wrapCanvas, point)
	return max(0, min(len(rich.input.String()), v.inputAt(at))), true
}

// Keep references to marker spellings out of native editor text and Undo.
// Leading structure spaces still opt into the existing explicit source surface.
func (rich *renderedEditor) markerTaskPrefix() bool {
	return rich.markers != nil && rich.markers.projection.Prefix && rich.block.Task
}

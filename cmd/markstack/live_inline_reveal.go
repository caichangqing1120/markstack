package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// liveSpanDraft is the in-place source editor for a single inline math, link,
// or code span. The document itself is untouched until Enter, leaving the
// span, or an explicit FlushDraft commits the edited raw syntax atomically.
type liveSpanDraft struct {
	docID        int
	baseSource   string
	blockIndex   int
	blockStart   int
	blockEnd     int
	blockKind    markdownedit.Kind
	span         markdownedit.InlineSpan
	viewPrefix   int
	viewSuffix   int
	dirty        bool
	warnUnclosed bool
	caretVisible int
	rawOriginal  string
	linkAddress  string
	labelFrom    int
	labelTo      int
}

func liveEligibleSpan(block markdownedit.Block, source string, in markdownedit.InlineSpan) bool {
	if !block.Editable || block.IsCard() {
		return false
	}
	switch block.Kind {
	case markdownedit.Paragraph, markdownedit.Heading, markdownedit.ListItem, markdownedit.Quote:
	default:
		return false
	}
	if in.Span.Start < block.Start || in.Span.End > block.End || in.Span.Start < 0 || in.Span.End > len(source) {
		return false
	}
	if in.MarkerOpen.Start != in.Span.Start || in.MarkerOpen.End != in.Content.Start ||
		in.Content.End != in.MarkerClose.Start || in.MarkerClose.End != in.Span.End {
		return false
	}
	raw := source[in.Span.Start:in.Span.End]
	if raw == "" || strings.ContainsAny(raw, "\r\n") || in.Content.End <= in.Content.Start {
		return false
	}
	content := source[in.Content.Start:in.Content.End]
	switch in.Kind {
	case "math":
		open := source[in.MarkerOpen.Start:in.MarkerOpen.End]
		close := source[in.MarkerClose.Start:in.MarkerClose.End]
		return (open == "$" || open == "$$") && open == close && strings.TrimSpace(content) != ""
	case "link":
		open := source[in.MarkerOpen.Start:in.MarkerOpen.End]
		close := source[in.MarkerClose.Start:in.MarkerClose.End]
		return open == "[" && strings.HasPrefix(close, "](")
	case "code":
		open := source[in.MarkerOpen.Start:in.MarkerOpen.End]
		close := source[in.MarkerClose.Start:in.MarkerClose.End]
		return open == "`" && close == "`" && !strings.ContainsRune(content, '`') && strings.TrimSpace(content) == content
	}
	return false
}

func (c activeSurfaceController) liveSpanComposing() bool {
	s := c.state
	if s == nil || s.rich.revealState.live == nil || s.rich.input == nil {
		return false
	}
	return s.rich.richComposing()
}

func (c activeSurfaceController) inlineContext() (*markdownedit.Locator, int, []markdownedit.InlineSpan, bool) {
	s := c.state
	rich := &s.rich
	if rich.input == nil || rich.input.String() != rich.block.Visible {
		return nil, -1, nil, false
	}
	locator, index, inlines := inlineMarkerData(s)
	if locator == nil || index < 0 || index >= len(locator.Blocks) {
		return nil, -1, nil, false
	}
	if locator.Blocks[index].Start != rich.block.Start || locator.Blocks[index].End != rich.block.End || locator.Blocks[index].Visible != rich.block.Visible {
		return nil, -1, nil, false
	}
	return locator, index, inlines, true
}

func (c activeSurfaceController) liveGuards() (*model, *session.Document, bool) {
	s := c.state
	if s == nil || s.mode != renderedMode {
		return s, nil, false
	}
	current := s.session.Current()
	rich := &s.rich
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() || !rich.active || rich.virtual || rich.input == nil ||
		rich.documentID != current.ID || rich.source != current.Text() || rich.revealState.live != nil || rich.revealState.active != nil || rich.richComposing() {
		return s, current, false
	}
	return s, current, true
}

func (c activeSurfaceController) enterLiveSpan(span markdownedit.InlineSpan, rawCaret int) bool {
	s, current, ok := c.liveGuards()
	if !ok || !liveEligibleSpan(s.rich.block, s.rich.source, span) {
		return false
	}
	locator, blockIndex, inlines, ok := c.inlineContext()
	if !ok {
		return false
	}
	found := false
	for _, in := range inlines {
		if in == span {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	rich := &s.rich
	vStart := locator.SourceToVisible(blockIndex, span.Span.Start)
	vEnd := locator.SourceToVisible(blockIndex, span.Span.End)
	if vStart < 0 || vEnd < vStart || vEnd > len(rich.block.Visible) {
		return false
	}
	rawSpan := rich.source[span.Span.Start:span.Span.End]
	prefix, suffix := rich.block.Visible[:vStart], rich.block.Visible[vEnd:]
	view := prefix + rawSpan + suffix
	// inlineContext locates the block inside the local marker fragment, while
	// commit validation indexes the full-document snapshot; keep the source
	// block index so drafts commit correctly in multi-block documents.
	draft := &liveSpanDraft{
		docID: current.ID, baseSource: rich.source, blockIndex: rich.sourceIndex,
		blockStart: rich.block.Start, blockEnd: rich.block.End, blockKind: rich.block.Kind,
		span: span, viewPrefix: len(prefix), viewSuffix: len(suffix), rawOriginal: rawSpan,
		caretVisible: byteOffsetOfRune(rich.block.Visible, rich.input.Caret()),
		labelFrom:    locator.SourceToVisible(blockIndex, span.Content.Start),
		labelTo:      locator.SourceToVisible(blockIndex, span.Content.End),
	}
	if span.Kind == "link" && span.Destination != "" {
		draft.linkAddress = resolvedInlineLinkAddress(span)
	}
	rich.revealState.live = draft
	rich.markers = nil
	rich.markerCache = renderedMarkerCache{}
	rich.input = text.NewEditor(view)
	rawCaret = max(0, min(rawCaret, len(rawSpan)))
	caretByte := len(prefix) + rawCaret
	rich.input.MoveTo(utf8.RuneCountInString(view[:caretByte]), false)
	rich.wrapCache.mixed = false
	rich.wrapCache.goalActive = false
	rich.caretState.inlineExit = 0
	rich.caretState.exitByEnd = false
	rich.caretState.upstream = false
	// Entering a draft does not change the document or preview projection, so
	// the cached layout stays valid and no full reparse is needed.
	s.invalidator.Invalidate()
	return true
}

func (c activeSurfaceController) enterLiveSpanAtCaret() bool {
	s, _, ok := c.liveGuards()
	if !ok {
		return false
	}
	rich := &s.rich
	if !rich.block.Editable || rich.block.IsCard() || rich.input.Selection().Start != rich.input.Selection().End {
		return false
	}
	locator, blockIndex, inlines, ok := c.inlineContext()
	if !ok {
		return false
	}
	caretByte := byteOffsetOfRune(rich.block.Visible, rich.input.Caret())
	sourceCaret := locator.VisibleToSource(blockIndex, caretByte)
	if rich.caretState.upstream {
		sourceCaret = locator.VisibleToSourceUpstream(blockIndex, caretByte)
	}
	var best markdownedit.InlineSpan
	bestLen := 0
	found := false
	for _, in := range inlines {
		if !liveEligibleSpan(rich.block, rich.source, in) {
			continue
		}
		if sourceCaret < in.Span.Start || sourceCaret > in.Span.End {
			continue
		}
		length := in.Span.End - in.Span.Start
		if !found || length < bestLen {
			best, bestLen, found = in, length, true
		}
	}
	if !found {
		return false
	}
	rawCaret := sourceCaret - best.Span.Start
	if best.Kind == "link" {
		markerClose := rich.source[best.MarkerClose.Start:best.MarkerClose.End]
		offset := 2
		if best.Destination != "" {
			if at := strings.Index(markerClose, best.Destination); at >= 0 {
				offset = at + len(best.Destination)
			}
		}
		rawCaret = (best.Content.End - best.Span.Start) + offset
	} else {
		rawCaret = max(0, min(rawCaret, best.Span.End-best.Span.Start))
	}
	return c.enterLiveSpan(best, rawCaret)
}

func (c activeSurfaceController) maybeEnterLiveMath() bool {
	s, _, ok := c.liveGuards()
	if !ok {
		return false
	}
	rich := &s.rich
	if rich.input.Selection().Start != rich.input.Selection().End {
		return false
	}
	if rich.block.Start < 0 || rich.block.End > len(rich.source) || rich.block.Start >= rich.block.End ||
		!strings.ContainsRune(rich.source[rich.block.Start:rich.block.End], '$') {
		return false
	}
	locator, blockIndex, inlines, ok := c.inlineContext()
	if !ok {
		return false
	}
	caretByte := byteOffsetOfRune(rich.block.Visible, rich.input.Caret())
	sourceCaret := locator.VisibleToSource(blockIndex, caretByte)
	if rich.liveSuppress && rich.liveSuppressBlock == rich.block.Start && rich.liveSuppressCaret == sourceCaret {
		return false
	}
	rich.liveSuppress = false
	var best markdownedit.InlineSpan
	bestLen := 0
	found := false
	for _, in := range inlines {
		if in.Kind != "math" || !liveEligibleSpan(rich.block, rich.source, in) {
			continue
		}
		if sourceCaret <= in.Span.Start || sourceCaret >= in.Span.End {
			continue
		}
		length := in.Span.End - in.Span.Start
		if !found || length < bestLen {
			best, bestLen, found = in, length, true
		}
	}
	if !found {
		return false
	}
	rawCaret := max(0, min(sourceCaret-best.Span.Start, best.Span.End-best.Span.Start))
	return c.enterLiveSpan(best, rawCaret)
}

func (rich *renderedEditor) liveMarkerHit(point ui.Point) (markdownedit.InlineSpan, int, bool) {
	v := rich.markers
	if v == nil || v.projection == nil || rich.wrapCanvas == nil || rich.block.IsCard() {
		return markdownedit.InlineSpan{}, 0, false
	}
	at := v.layout.technicalOffsetAt(rich.wrapCanvas, point)
	var sourcePos int
	markerStartX := float32(0)
	inMarker := false
	for _, piece := range v.projection.pieces {
		if !piece.marker || piece.view.End <= piece.view.Start {
			continue
		}
		from := v.layout.technicalCaret(rich.wrapCanvas, piece.view.Start, false)
		to := v.layout.technicalCaret(rich.wrapCanvas, piece.view.End, false)
		if point.X < from.X || point.X > to.X || point.Y < from.Y || point.Y > from.Y+from.Height {
			continue
		}
		sourcePos = piece.source.Start
		if at > piece.view.Start {
			sourcePos += min(at-piece.view.Start, piece.source.End-piece.source.Start)
		}
		markerStartX = from.X
		inMarker = true
		break
	}
	if !inMarker {
		return markdownedit.InlineSpan{}, 0, false
	}
	var best markdownedit.InlineSpan
	bestLen := 0
	found := false
	for _, in := range v.inlines {
		if !liveEligibleSpan(rich.block, rich.source, in) {
			continue
		}
		if sourcePos < in.Span.Start || sourcePos > in.Span.End {
			continue
		}
		length := in.Span.End - in.Span.Start
		if !found || length < bestLen {
			best, bestLen, found = in, length, true
		}
	}
	if !found {
		return markdownedit.InlineSpan{}, 0, false
	}
	// A click just past the label edge stays with the established "leave link
	// style" caret placement; only the faded URL region enters the live draft.
	if best.Kind == "link" && sourcePos >= best.MarkerClose.Start && point.X <= markerStartX+rich.wrapSize*2 {
		return markdownedit.InlineSpan{}, 0, false
	}
	rawCaret := max(0, min(sourcePos-best.Span.Start, best.Span.End-best.Span.Start))
	return best, rawCaret, true
}

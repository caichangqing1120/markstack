package markdownedit

import (
	"strings"
	"unicode/utf8"
)

// InlineUnwrapBoundary names the four unambiguous physical collisions between
// a collapsed caret and a closed symmetric inline marker pair.
type InlineUnwrapBoundary uint8

const (
	// UnwrapCloseOuterBackspace: caret just after the closing marker (inline exit), Backspace.
	UnwrapCloseOuterBackspace InlineUnwrapBoundary = iota + 1
	// UnwrapCloseInnerDelete: caret at the content end, Delete hits the closing marker inner edge.
	UnwrapCloseInnerDelete
	// UnwrapOpenOuterDelete: caret at the content start, Delete hits the opening marker outer edge.
	UnwrapOpenOuterDelete
	// UnwrapOpenInnerLineStartBackspace: caret at a line start inside the opening marker, Backspace.
	UnwrapOpenInnerLineStartBackspace
)

type InlineUnwrapResult struct {
	Span    InlineSpan
	Patches []SourcePatch
	// The validated post-edit projection and byte offsets are in document space.
	Next                    []byte
	Block                   Block
	BeforeCaret, AfterCaret int
	ClosingMarker           bool
}

// MayUnwrapInline rejects keystrokes that cannot meet any supported
// delimiter, before building a locator or validating the whole document.
func (block Block) MayUnwrapInline(source string, caretByte int, boundary InlineUnwrapBoundary) bool {
	if !block.Editable || block.IsCard() || block.Start < 0 || block.Start >= block.End || block.End > len(source) || caretByte < 0 || caretByte > len(block.Visible) {
		return false
	}
	if boundary == UnwrapOpenInnerLineStartBackspace && !unwrapLineStart(block.Visible, caretByte) {
		return false
	}
	return strings.ContainsAny(source[block.Start:block.End], "*_`~=")
}

func unwrapLineStart(visible string, caretByte int) bool {
	return caretByte == 0 || visible[caretByte-1] == '\n'
}

// PlanInlineUnwrap resolves the innermost supported symmetric inline span hit
// by boundary and returns the two marker deletion patches. It refuses edits
// that would change block structure, visible text, or adjacent delimiter runs.
func PlanInlineUnwrap(source string, block Block, inlines []InlineSpan, locator *Locator, blockIndex int, boundary InlineUnwrapBoundary, inlineExit, caretByte int) (InlineUnwrapResult, bool) {
	if !block.MayUnwrapInline(source, caretByte, boundary) {
		return InlineUnwrapResult{}, false
	}
	best, bestChar, found := unwrapTarget(source, block, inlines, locator, blockIndex, boundary, inlineExit, caretByte)
	if !found {
		return InlineUnwrapResult{}, false
	}
	// Marker discovery can use a shifted fragment, but structural validation
	// compares whole documents. Recheck the same boundary against the full
	// grammar before deleting anything, including reference-dependent spans.
	if locator.origin != 0 || len(locator.source) != len(source) {
		locator, inlines = LocateInlines(source)
		blockIndex = locator.BlockAt(block.Start)
		target, _, ok := unwrapTarget(source, block, inlines, locator, blockIndex, boundary, inlineExit, caretByte)
		if !ok || target != best {
			return InlineUnwrapResult{}, false
		}
	}
	if string(locator.source) != source || !utf8.ValidString(source) {
		return InlineUnwrapResult{}, false
	}
	openLen, closeLen := best.MarkerOpen.End-best.MarkerOpen.Start, best.MarkerClose.End-best.MarkerClose.Start
	// Adjacent same-character delimiters outside the span would merge or
	// re-associate after deletion (for example *left***beta***right*).
	if best.MarkerOpen.Start > 0 && source[best.MarkerOpen.Start-1] == bestChar {
		return InlineUnwrapResult{}, false
	}
	if best.MarkerClose.End < len(source) && source[best.MarkerClose.End] == bestChar {
		return InlineUnwrapResult{}, false
	}
	next := make([]byte, 0, len(source)-openLen-closeLen)
	next = append(next, source[:best.MarkerOpen.Start]...)
	next = append(next, source[best.MarkerOpen.End:best.MarkerClose.Start]...)
	next = append(next, source[best.MarkerClose.End:]...)
	root, projection := parseInlineBlocks(next)
	if !unwrapPreservesStructure(projection, block, blockIndex, locator, inlines, best, openLen, closeLen) {
		return InlineUnwrapResult{}, false
	}
	patches := []SourcePatch{{Start: best.MarkerOpen.Start, End: best.MarkerOpen.End, Text: ""}, {Start: best.MarkerClose.Start, End: best.MarkerClose.End, Text: ""}}
	updated := projection.Blocks[blockIndex]
	nextLocator := buildLocator(next, root, projection.Blocks)
	if blockIndex >= len(nextLocator.Blocks) || nextLocator.Blocks[blockIndex].Visible != updated.Visible {
		return InlineUnwrapResult{}, false
	}
	result := InlineUnwrapResult{
		Span: best, Patches: patches, Next: next, Block: updated,
		BeforeCaret: locator.VisibleToSource(blockIndex, caretByte),
		AfterCaret:  nextLocator.VisibleToSource(blockIndex, caretByte),
	}
	if boundary == UnwrapCloseOuterBackspace && caretByte == len(updated.Visible) {
		for _, in := range projection.Inlines {
			if in.MarkerClose.End != updated.End {
				continue
			}
			if _, ok := supportedUnwrapSpan(string(next), updated, in); ok {
				result.ClosingMarker = true
				break
			}
		}
	}
	return result, true
}

func unwrapTarget(source string, block Block, inlines []InlineSpan, locator *Locator, blockIndex int, boundary InlineUnwrapBoundary, inlineExit, caretByte int) (InlineSpan, byte, bool) {
	if locator == nil || blockIndex < 0 || blockIndex >= len(locator.Blocks) {
		return InlineSpan{}, 0, false
	}
	oldBlock := locator.Blocks[blockIndex]
	if oldBlock.Start != block.Start || oldBlock.End != block.End || oldBlock.Kind != block.Kind || oldBlock.Visible != block.Visible {
		return InlineSpan{}, 0, false
	}
	best := InlineSpan{}
	bestLen := 0
	bestChar := byte(0)
	found := false
	for _, in := range inlines {
		markerChar, ok := supportedUnwrapSpan(source, block, in)
		if !ok {
			continue
		}
		if !unwrapBoundaryMatches(in, block, locator, blockIndex, boundary, inlineExit, caretByte) {
			continue
		}
		length := in.Span.End - in.Span.Start
		if !found || length < bestLen {
			best, bestLen, bestChar, found = in, length, markerChar, true
		}
	}
	return best, bestChar, found
}

func supportedUnwrapSpan(source string, block Block, in InlineSpan) (byte, bool) {
	if in.Span.Start < block.Start || in.Span.End > block.End || in.Span.Start < 0 || in.Span.End > len(source) {
		return 0, false
	}
	if in.MarkerOpen.Start != in.Span.Start || in.MarkerOpen.End != in.Content.Start ||
		in.Content.End != in.MarkerClose.Start || in.MarkerClose.End != in.Span.End {
		return 0, false
	}
	openLen := in.MarkerOpen.End - in.MarkerOpen.Start
	closeLen := in.MarkerClose.End - in.MarkerClose.Start
	if openLen <= 0 || openLen != closeLen || in.Content.End <= in.Content.Start {
		return 0, false
	}
	raw := source[in.Span.Start:in.Span.End]
	if strings.ContainsAny(raw, "\r\n") {
		return 0, false
	}
	open := source[in.MarkerOpen.Start:in.MarkerOpen.End]
	close := source[in.MarkerClose.Start:in.MarkerClose.End]
	if open != close {
		return 0, false
	}
	content := source[in.Content.Start:in.Content.End]
	switch in.Kind {
	case "strong":
		if openLen != 2 || !(open == "**" || open == "__") {
			return 0, false
		}
		return open[0], true
	case "emphasis":
		if openLen != 1 || !(open[0] == '*' || open[0] == '_') {
			return 0, false
		}
		return open[0], true
	case "code":
		if openLen != 1 || open[0] != '`' || strings.ContainsRune(content, '`') || strings.TrimSpace(content) != content {
			return 0, false
		}
		return '`', true
	case "strike":
		if openLen != 2 || open != "~~" {
			return 0, false
		}
		return '~', true
	case "highlight":
		if openLen != 2 || open != "==" {
			return 0, false
		}
		return '=', true
	}
	return 0, false
}

func unwrapBoundaryMatches(in InlineSpan, block Block, locator *Locator, blockIndex int, boundary InlineUnwrapBoundary, inlineExit, caretByte int) bool {
	switch boundary {
	case UnwrapCloseOuterBackspace:
		return inlineExit != 0 && inlineExit == in.MarkerClose.End
	case UnwrapCloseInnerDelete:
		return locator.VisibleToSourceUpstream(blockIndex, caretByte) == in.MarkerClose.Start
	case UnwrapOpenOuterDelete:
		// The caret sits at the first visible character of the span. When the
		// span starts at the block start there is no preceding visible part, so
		// the upstream mapping resolves to MarkerOpen.End instead of
		// MarkerOpen.Start; accept both physical forms of the same boundary.
		upstream := locator.VisibleToSourceUpstream(blockIndex, caretByte)
		return upstream == in.MarkerOpen.Start || caretByte == 0 && upstream == in.MarkerOpen.End
	case UnwrapOpenInnerLineStartBackspace:
		return unwrapLineStart(block.Visible, caretByte) &&
			locator.VisibleToSource(blockIndex, caretByte) == in.MarkerOpen.End
	}
	return false
}

func unwrapPreservesStructure(projection Projection, block Block, blockIndex int, locator *Locator, inlines []InlineSpan, target InlineSpan, openLen, closeLen int) bool {
	newBlocks := projection.Blocks
	if len(newBlocks) != len(locator.Blocks) {
		return false
	}
	for i := range newBlocks {
		if newBlocks[i].Kind != locator.Blocks[i].Kind {
			return false
		}
	}
	candidate := newBlocks[blockIndex]
	if candidate.Start != block.Start || candidate.End != block.End-openLen-closeLen ||
		!candidate.Editable || candidate.IsCard() || candidate.Visible != block.Visible || candidate.Kind != block.Kind {
		return false
	}
	// Both ranges refer to the original source. A position just after the
	// closing marker must move by both widths, even for adjacent spans.
	adjust := func(pos int) int {
		switch {
		case pos >= target.MarkerClose.End:
			return pos - openLen - closeLen
		case pos >= target.MarkerOpen.End:
			return pos - openLen
		default:
			return pos
		}
	}
	newInlines := projection.Inlines
	for _, in := range inlines {
		if in.Span.Start < block.Start || in.Span.End > block.End || in == target {
			continue
		}
		want := InlineSpan{
			Kind:        in.Kind,
			Destination: in.Destination,
			Span:        Span{adjust(in.Span.Start), adjust(in.Span.End)},
			MarkerOpen:  Span{adjust(in.MarkerOpen.Start), adjust(in.MarkerOpen.End)},
			Content:     Span{adjust(in.Content.Start), adjust(in.Content.End)},
			MarkerClose: Span{adjust(in.MarkerClose.Start), adjust(in.MarkerClose.End)},
			ColorHex:    in.ColorHex,
			BgHex:       in.BgHex,
		}
		matched := false
		for _, candidateInline := range newInlines {
			if candidateInline.Span.Start < candidate.Start || candidateInline.Span.End > candidate.End {
				continue
			}
			if candidateInline.Kind == want.Kind && candidateInline.Destination == want.Destination &&
				candidateInline.Span == want.Span && candidateInline.MarkerOpen == want.MarkerOpen &&
				candidateInline.Content == want.Content && candidateInline.MarkerClose == want.MarkerClose {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

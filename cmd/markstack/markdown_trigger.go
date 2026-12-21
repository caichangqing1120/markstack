package main

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
)

const m2FencePrefix = "(```|~~~|···|、、、|｀｀｀)"
const m2FenceLanguage = "[a-zA-Z0-9_+.#-]*"

var m2Marker = regexp.MustCompile("^(#{1,6}|[-*]|1\\.|>|--[-]?|`{1,2}|·{1,2}|、{1,2}|｀{1,2}|" + m2FencePrefix + m2FenceLanguage + "[ \t]*)$")
var m2Inline = regexp.MustCompile("\\*\\*([^*\\r\\n]+)\\*\\*|`([^`\\r\\n]+)`|~~([^~\\r\\n]+)~~|==([^=\\r\\n]+)==|\\$([^$\\r\\n]+)\\$|\\*([^*\\r\\n]+)\\*")
var m2HalfBold = regexp.MustCompile("(\\*\\*[^*\\r\\n]+\\*|~~[^~\\r\\n]+~|==[^=\\r\\n]+=)$")

func normalizeFenceTrigger(value string) (string, bool) { return command.FenceTrigger(value) }

func literalMarkdown(value string) string {
	var result strings.Builder
	for _, character := range value {
		switch character {
		case '(':
			result.WriteString("&#40;")
			continue
		case ')':
			result.WriteString("&#41;")
			continue
		case '[':
			result.WriteString("&#91;")
			continue
		case ']':
			result.WriteString("&#93;")
			continue
		}
		if strings.ContainsRune("\\`*_{}#+-.!<>|~&$^=:", character) {
			result.WriteByte('\\')
		}
		result.WriteRune(character)
	}
	return result.String()
}

func visibleLiteralMarkdown(value string) string {
	var result strings.Builder
	for index := 0; index < len(value); index++ {
		if value[index] == '\\' && index+1 < len(value) {
			index++
		} else if index+5 <= len(value) {
			var literal byte
			switch value[index : index+5] {
			case "&#40;":
				literal = '('
			case "&#41;":
				literal = ')'
			case "&#91;":
				literal = '['
			case "&#93;":
				literal = ']'
			}
			if literal != 0 {
				result.WriteByte(literal)
				index += 4
				continue
			}
		}
		result.WriteByte(value[index])
	}
	return result.String()
}

func (state *model) m2ParagraphRange() (int, int, bool) {
	rich, current := &state.rich, state.session.Current()
	if current == nil || state.mode != renderedMode || !rich.active || rich.input == nil || rich.source != current.Text() || rich.documentID != current.ID || rich.block.Kind != markdownedit.Paragraph || rich.block.IsCard() {
		return 0, 0, false
	}
	start, end := rich.block.Start, rich.block.End
	if rich.virtual {
		start, end = rich.virtualBlock.start, rich.virtualBlock.end-len(rich.virtualBlock.suffix)
	}
	source := rich.source
	if start < 0 || end < start || end > len(source) || start != 0 && source[start-1] != '\n' {
		return 0, 0, false
	}
	if !rich.virtual {
		if source[start:end] != rich.block.Visible {
			return 0, 0, false
		}
		end += len(source[end:]) - len(strings.TrimLeft(source[end:], " \t"))
	}
	return start, end, end == len(source) || source[end] == '\r' || source[end] == '\n'
}

func (state *model) applyM2Patch(start, end int, replacement string, index, caret, beforeCaret int, target *renderedVirtualState) bool {
	current := state.session.Current()
	prior := &state.rich
	before, beforeIndex, beforeVirtual := prior.source, prior.index, prior.virtualState()
	if current == nil || before != current.Text() || current.Composing() || start < 0 || end < start || end > len(before) {
		return false
	}
	after := before[:start] + replacement + before[end:]
	var parsed markdown.Document
	formulas, display := parseTechnicalMarkdown(&parsed, after, true)
	if after == before || !current.FitsSavedSize(len(after)) || index < 0 || index > len(parsed.Blocks) || target == nil && index == len(parsed.Blocks) {
		return false
	}
	blocks := markdownedit.Parse([]byte(after))
	normalizeRenderedTasks(&parsed, blocks)
	if !validM2Target(&parsed, blocks, after, current.ID, index, caret, target) {
		return false
	}
	targetBefore := state.captureViewTarget(current)
	targetBefore.Index = beforeIndex
	targetBefore.InputSelection = text.Range{Start: beforeCaret, End: beforeCaret}
	if v := beforeVirtual; v != nil {
		targetBefore.Virtual = &session.VirtualSelection{Kind: string(v.kind), Start: v.start, End: v.end, Depth: v.depth, SuffixBytes: len(v.suffix), Insert: v.insert, Literal: v.literal}
	}
	selection := current.Editor.Selection()
	if current.Editor.Caret() == selection.Start {
		selection.Start, selection.End = selection.End, selection.Start
	}
	targetBefore.Selection = editing.TextSelection(current.Editor.ByteOffset(selection.Start), current.Editor.ByteOffset(selection.End))
	current.RememberViewTarget(targetBefore, true)
	afterCaret := utf8.RuneCountInString(after[:start+len(replacement)])
	if err := current.EditRange(start, end, replacement, session.RangeEditSelection{Before: selection, After: text.Range{Start: afterCaret, End: afterCaret}}); err != nil {
		state.message = err.Error()
		return false
	}
	state.preview.layoutKey = previewLayoutKey{}
	state.parsed, state.preview.formulas, state.preview.displayMath = parsed, formulas, display
	if !state.restoreRenderedStructureView(index, caret, target) {
		current.Editor.Undo()
		state.parseEditableMarkdown(before)
		return false
	}
	state.rememberCurrentView(false)
	state.historyReveal = true
	state.invalidator.Invalidate()
	return true
}

func validM2Target(parsed *markdown.Document, blocks []markdownedit.Block, source string, documentID, index, caret int, target *renderedVirtualState) bool {
	if target != nil {
		_, ok := newRenderedVirtualEditor(documentID, source, index, caret, target)
		return ok
	}
	if parsed.Blocks[index].Kind == markdown.Code || parsed.Blocks[index].Kind == markdown.Table {
		position := specialSourceBlockIndex(source, parsed, index, blocks)
		if position < 0 {
			return false
		}
		block := blocks[position]
		if block.Kind == markdownedit.FencedCode {
			return block.Code.Editable && caret <= utf8.RuneCountInString(block.Code.Visible)
		}
		return len(block.Cells) != 0 && block.Cells[0].Editable && caret <= utf8.RuneCountInString(block.Cells[0].Visible)
	}
	position := renderedMapping(parsed, blocks)[index]
	return position >= 0 && caret <= utf8.RuneCountInString(blocks[position].Visible)
}

func commitMarkdownComposition(state *model, before text.Range) bool {
	rich := &state.rich
	value := rich.input.String()
	caret := rich.input.Caret()
	if p := rich.pair; state.preferences.AutoPairs && p.atCloser(value, rich.input.ByteOffset(caret)) && p.markdown() {
		return state.updateM2Typing(before.End)
	}
	if rich.block.Kind != markdownedit.Paragraph || rich.imeState.pendingCross {
		return false
	}
	start, end, plain := state.m2ParagraphRange()
	if plain && (m2Marker.MatchString(value) || m2SpaceKind(value) != "") {
		return state.stageM2Literal(start, end, value, before.End, markdownedit.Paragraph)
	}
	// A single IME commit can contain complete delimiters. Outside an
	// automatic Markdown pair retain them as literal text, escaping only
	// the newly committed bytes so the prior paragraph stays untouched.
	old := rich.block.Visible
	if before.Start != before.End || len(value) <= len(old) || rich.virtualBlock.literal {
		return false
	}
	from := byteOffsetOfRune(old, before.End)
	to := from + len(value) - len(old)
	if !strings.HasPrefix(value, old[:from]) || !strings.HasSuffix(value, old[from:]) {
		return false
	}
	inserted := value[from:to]
	if !m2Inline.MatchString(inserted) || strings.ContainsAny(inserted, "\r\n") || richBlockInsideCode(rich, from) {
		return false
	}
	if plain && rich.source[start:end] == old {
		return state.applyM2Patch(start+from, start+from, literalMarkdown(inserted), rich.index, caret, before.End, nil)
	}
	if !rich.block.Editable || !markdownedit.EditableRange(rich.block, from, from) {
		return false
	}
	at := rich.block.CaretSourceOffsetIn(rich.source, from)
	return patchPair(state, at, at, literalMarkdown(inserted), value, caret, before.End)
}

func (state *model) updateM2Typing(beforeCaret int) bool {
	rich := &state.rich
	value := rich.input.String()
	caret := rich.input.Caret()
	if rich.input.Selection().Start != caret {
		return false
	}
	caretByte := byteOffsetOfRune(value, caret)
	triple := false
	if p := rich.pair; p.atCloser(value, caretByte) && p.markdown() && caretByte > p.start+len(p.open) {
		triple = p.open == "***"
		if !rich.virtual {
			middle := p.start + len(p.open)
			at := p.markerAt + len(p.open)
			if at+len(p.close) <= len(rich.source) && rich.source[p.markerAt:at+len(p.close)] == p.open+p.close &&
				rich.block.Visible == value[:middle]+value[caretByte:] {
				expected := value[:p.start] + value[middle:caretByte] + value[caretByte+len(p.close):]
				if patchPair(state, at, at, value[middle:caretByte], expected, caret-len(p.open), beforeCaret) {
					return true
				}
			}
		}
		caretByte += len(p.close)
	}
	start, end, paragraph := state.m2ParagraphRange()
	marker, suffix := value[:caretByte], value[caretByte:]
	if rich.virtual && rich.block.Kind == markdownedit.ListItem && rich.virtualBlock.insert == "- " && strings.HasPrefix("[ ] ", marker) && marker != "" {
		start, end = rich.virtualBlock.start, rich.virtualBlock.end-len(rich.virtualBlock.suffix)
		if marker != "[ ] " {
			return state.stageM2Literal(start, end, value, beforeCaret, markdownedit.ListItem)
		}
		start -= len("- ")
		marker, paragraph = "- [ ] ", true
	}
	if !paragraph {
		return tryFormattedM2Inline(state, beforeCaret, value, caretByte)
	}
	if kind := m2SpaceKind(marker); kind != "" {
		if !state.stageM2Literal(start, end, marker+suffix, beforeCaret, markdownedit.Paragraph) {
			return false
		}
		end = state.rich.virtualBlock.end
		target := &renderedVirtualState{kind: kind, start: start + len(marker), end: start + len(marker) + len(suffix), insert: marker}
		state.applyM2Patch(start, end, marker+suffix, state.rich.index, 0, utf8.RuneCountInString(marker), target)
		return true
	}
	if caretByte == len(value) && (m2Marker.MatchString(value) || m2HalfBold.MatchString(value)) {
		return state.stageM2Literal(start, end, value, beforeCaret, markdownedit.Paragraph)
	}
	_, _, mathMatch, matched := findM2InlineMatch(value, caretByte)
	if !matched && !triple {
		return false
	}
	next := rich.source[:start] + value + rich.source[end:]
	var parsed markdown.Document
	formulas, _ := parseTechnicalMarkdown(&parsed, next, true)
	if rich.index >= len(parsed.Blocks) || parsed.Blocks[rich.index].Kind != markdown.Paragraph || parsed.Blocks[rich.index].Start != start || parsed.Blocks[rich.index].End != start+len(value) {
		return false
	}
	blocks := markdownedit.Parse([]byte(next))
	normalizeRenderedTasks(&parsed, blocks)
	mapping := renderedMapping(&parsed, blocks)
	if mapping[rich.index] < 0 {
		return false
	}
	visible := blocks[mapping[rich.index]].Visible
	if !strings.HasSuffix(visible, suffix) {
		return false
	}
	if visible == value && !(mathMatch && blockHasInlineFormula(&parsed, formulas, rich.index)) && !blockHasInlineSyntax(next, start) {
		return false
	}
	return state.applyM2Patch(start, end, value, rich.index, utf8.RuneCountInString(visible[:len(visible)-len(suffix)]), beforeCaret, nil)
}

func (state *model) stageM2Literal(start, end int, value string, beforeCaret int, kind markdownedit.Kind) bool {
	rich := &state.rich
	encoded := literalMarkdown(value)
	target := &renderedVirtualState{kind: kind, start: start, end: start + len(encoded), literal: true}
	if kind == markdownedit.ListItem {
		target.insert = rich.virtualBlock.insert
	}
	return state.applyM2Patch(start, end, encoded, rich.index, utf8.RuneCountInString(value), beforeCaret, target)
}

func (state *model) syncM2Literal(beforeCaret int) bool {
	rich := &state.rich
	if !rich.virtualBlock.literal || rich.input.String() == rich.block.Visible {
		return false
	}
	if _, composing := rich.input.Composition(); composing {
		return false
	}
	value := rich.input.String()
	start, end := rich.virtualBlock.start, rich.virtualBlock.end-len(rich.virtualBlock.suffix)
	plain := *rich
	plain.virtualBlock.literal = false
	if _, err := virtualBlockSource(&plain, value); err == nil {
		target := plain.virtualState()
		target.end = start + len(value) + len(target.suffix)
		if state.applyM2Patch(start, end, value, rich.index, rich.input.Caret(), beforeCaret, target) {
			return true
		}
	}
	return state.stageM2Literal(start, end, value, beforeCaret, rich.block.Kind)
}

func m2SpaceKind(value string) markdownedit.Kind {
	switch value {
	case "- ", "* ", "1. ", "- [ ] ":
		return markdownedit.ListItem
	case "> ":
		return markdownedit.Quote
	}
	if prefix, ok := strings.CutSuffix(value, " "); ok && len(prefix) >= 1 && len(prefix) <= 6 && strings.Trim(prefix, "#") == "" {
		return markdownedit.Heading
	}
	return ""
}

func (state *model) enterM2Marker() gfx.EventResult {
	start, end, ok := state.m2ParagraphRange()
	if !ok {
		return gfx.EventResult{}
	}
	rich := &state.rich
	value := rich.input.String()
	_, fenced := normalizeFenceTrigger(value)
	if value != "---" && !fenced {
		return gfx.EventResult{}
	}
	if _, composing := rich.input.Composition(); composing {
		return gfx.EventResult{Handled: true}
	}
	if rich.input.Selection().Start != rich.input.RuneCount() {
		return gfx.EventResult{}
	}
	newline := state.session.Current().Newline()
	if fenced {
		sel := markdownedit.TextSelection(start, end)
		return applyMarkdownCommandWithSelection(state, sel, command.CompleteFence([]byte(rich.source), sel, start, end, value, newline), false)
	}

	if !rich.virtualBlock.literal && !state.stageM2Literal(start, end, value, rich.input.Caret(), markdownedit.Paragraph) {
		return gfx.EventResult{}
	}
	replacement := value + newline + newline
	position := start + len(replacement)
	target := &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: position, insert: newline + newline}
	if state.applyM2Patch(start, state.rich.virtualBlock.end, replacement, state.rich.index+1, 0, rich.input.Caret(), target) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	return gfx.EventResult{}
}

func (state *renderedEditor) m2TextResult() vivaapp.TextState {
	result := renderedInputState(state.input)
	result.Redraw = true
	return result
}

func findM2InlineMatch(value string, caretByte int) (start, end int, isMath, ok bool) {
	if caretByte <= 0 || caretByte > len(value) {
		return 0, 0, false, false
	}
	prefix := value[:caretByte]
	matches := m2Inline.FindAllStringSubmatchIndex(prefix, -1)
	if len(matches) == 0 {
		return 0, 0, false, false
	}
	m := matches[len(matches)-1]
	if m[1] != caretByte {
		return 0, 0, false, false
	}
	ms, me := m[0], m[1]
	// Groups: 1=**bold**, 2=`code`, 3=~~strike~~, 4===highlight==, 5=$math$, 6=*italic*
	switch {
	case m[10] >= 0: // $math$
		if ms > 0 && prefix[ms-1] == '$' {
			return 0, 0, false, false
		}
		inner := prefix[m[10]:m[11]]
		if inner == "" || inner[0] == ' ' || inner[0] == '\t' || inner[len(inner)-1] == ' ' || inner[len(inner)-1] == '\t' {
			return 0, 0, false, false
		}
		return ms, me, true, true
	case m[12] >= 0: // *italic*
		if ms > 0 && prefix[ms-1] == '*' {
			return 0, 0, false, false
		}
		inner := prefix[m[12]:m[13]]
		if inner == "" || inner[0] == ' ' || inner[0] == '\t' || inner[len(inner)-1] == ' ' || inner[len(inner)-1] == '\t' {
			return 0, 0, false, false
		}
		return ms, me, false, true
	case m[6] >= 0: // ~~strike~~
		if ms > 0 && prefix[ms-1] == '~' {
			return 0, 0, false, false
		}
		inner := prefix[m[6]:m[7]]
		if inner == "" || inner[0] == ' ' || inner[0] == '\t' || inner[len(inner)-1] == ' ' || inner[len(inner)-1] == '\t' {
			return 0, 0, false, false
		}
		return ms, me, false, true
	case m[8] >= 0: // ==highlight==
		if ms > 0 && prefix[ms-1] == '=' {
			return 0, 0, false, false
		}
		inner := prefix[m[8]:m[9]]
		if inner == "" || inner[0] == ' ' || inner[0] == '\t' || inner[len(inner)-1] == ' ' || inner[len(inner)-1] == '\t' {
			return 0, 0, false, false
		}
		return ms, me, false, true
	default: // **bold** or `code`
		return ms, me, false, true
	}
}

func blockHasInlineFormula(parsed *markdown.Document, formulas map[*markdown.Span][]inlineFormula, index int) bool {
	if parsed == nil || len(formulas) == 0 || index < 0 || index >= len(parsed.Blocks) {
		return false
	}
	spans := parsed.Spans(&parsed.Blocks[index])
	for i := range spans {
		if len(formulas[&spans[i]]) > 0 {
			return true
		}
	}
	return false
}

func blockHasInlineSyntax(source string, blockStart int) bool {
	loc := markdownedit.NewLocator([]byte(source))
	bi := loc.BlockAt(blockStart)
	if bi < 0 || bi >= len(loc.Blocks) {
		return false
	}
	for _, inl := range loc.Blocks[bi].Inlines {
		if inl.Kind != "block-marker" {
			return true
		}
	}
	return false
}

func tryFormattedM2Inline(state *model, beforeCaret int, value string, caretByte int) bool {
	rich, current := &state.rich, state.session.Current()
	if current == nil || state.mode != renderedMode || !rich.active || rich.virtual || rich.input == nil ||
		rich.source != current.Text() || rich.documentID != current.ID || rich.block.IsCard() {
		return false
	}
	switch rich.block.Kind {
	case markdownedit.Paragraph, markdownedit.ListItem, markdownedit.Quote, markdownedit.Heading:
	default:
		return false
	}
	matchStart, matchEnd, mathMatch, matched := findM2InlineMatch(value, caretByte)
	if !matched {
		return false
	}
	oldVisible := rich.block.Visible
	if beforeCaret < 0 || beforeCaret > utf8.RuneCountInString(oldVisible) {
		return false
	}
	beforeByte := byteOffsetOfRune(oldVisible, beforeCaret)
	suffix := value[caretByte:]
	if matchStart > beforeByte || !strings.HasPrefix(value, oldVisible[:beforeByte]) || !strings.HasSuffix(oldVisible, suffix) || len(oldVisible)-len(suffix) != beforeByte {
		return false
	}
	locator := markdownedit.NewLocator([]byte(rich.source))
	bi := locator.BlockAt(rich.block.Start)
	if bi < 0 || bi >= len(locator.Blocks) || locator.Blocks[bi].Visible != oldVisible {
		return false
	}
	srcStart := locator.VisibleToSource(bi, matchStart)
	srcEnd := locator.VisibleToSourceUpstream(bi, beforeByte)
	if srcStart < rich.block.Start || srcEnd < srcStart || srcEnd > rich.block.End {
		return false
	}
	for _, inl := range locator.Blocks[bi].Inlines {
		if inl.Kind == "block-marker" {
			continue
		}
		if srcEnd > inl.Span.Start && srcStart < inl.Span.End {
			return false
		}
	}
	if visibleLiteralMarkdown(rich.source[srcStart:srcEnd]) != oldVisible[matchStart:beforeByte] {
		return false
	}
	token := value[matchStart:matchEnd]
	next := rich.source[:srcStart] + token + rich.source[srcEnd:]
	var parsed markdown.Document
	formulas, _ := parseTechnicalMarkdown(&parsed, next, true)
	if rich.index >= len(parsed.Blocks) {
		return false
	}
	blocks := markdownedit.Parse([]byte(next))
	normalizeRenderedTasks(&parsed, blocks)
	mapping := renderedMapping(&parsed, blocks)
	if mapping[rich.index] < 0 {
		return false
	}
	visible := blocks[mapping[rich.index]].Visible
	if !strings.HasSuffix(visible, suffix) {
		return false
	}
	if visible == value {
		if !mathMatch || !blockHasInlineFormula(&parsed, formulas, rich.index) {
			afterLoc := markdownedit.NewLocator([]byte(next))
			abi := afterLoc.BlockAt(rich.block.Start)
			if abi < 0 || abi >= len(afterLoc.Blocks) || len(afterLoc.Blocks[abi].Inlines) <= len(locator.Blocks[bi].Inlines) {
				return false
			}
		}
	}
	return state.applyM2Patch(srcStart, srcEnd, token, rich.index, utf8.RuneCountInString(visible[:len(visible)-len(suffix)]), beforeCaret, nil)
}

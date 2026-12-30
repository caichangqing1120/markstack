package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

// Keep ownership of the generated closer in the active editor. A literal
// closing character in an existing document must never cause a paired delete.
type pendingPair struct {
	open, close string
	start, tail int // byte counts outside the pair on the visible surface
	markerAt    int // source position of an empty pair in a formatted block
	parent      *pendingPair
}

func (p *pendingPair) atCloser(value string, at int) bool {
	return p != nil && at >= p.start+len(p.open) && len(value)-at == len(p.close)+p.tail &&
		strings.HasPrefix(value[p.start:], p.open) && strings.HasPrefix(value[at:], p.close)
}

var punctuationPairs = map[string]string{
	"(": ")", "[": "]", "{": "}", "\"": "\"", "'": "'",
	"（": "）", "【": "】", "《": "》", "〈": "〉", "“": "”", "‘": "’", "「": "」", "『": "』",
}

// Return true when the edit is complete. Otherwise the normal native text
// pipeline applies the (possibly paired) insertion as a single undo unit.
func prepareAutoPair(state *model, event *vivaapp.TextEvent) (handled, moveInside bool) {
	rich, current := &state.rich, state.session.Current()
	if current == nil || current.ReadOnly() || current.Kind != workspace.MarkdownKind || !rich.active || rich.block.IsCard() ||
		rich.source != current.Text() || current.ID != rich.documentID || rich.input.String() != rich.block.Visible || rich.imeState.pendingCross || state.slash.documentID != 0 {
		return false, false
	}
	sel := rich.input.Selection()
	if event.HasReplacement && (event.Replacement.Start != sel.Start || event.Replacement.End != sel.End) {
		rich.pair = nil
		return false, false
	}
	if sel.Start != sel.End && !state.preferences.DisableSelectionWrap && event.Kind == vivaapp.TextInsert {
		if close := punctuationPairs[event.Text]; close != "" {
			rich.pair = nil
			source, ok := state.markdownCommandSelection(*event)
			a, b := min(source.Anchor, source.Head), max(source.Anchor, source.Head)
			left, right := rich.input.ByteOffset(sel.Start), rich.input.ByteOffset(sel.End)
			value := rich.input.String()
			if ok && a < b && left < right && !richBlockInsideCode(rich, left) {
				visible := value[:left] + event.Text + value[left:right] + close + value[right:]
				replacement := event.Text + rich.source[a:b] + close
				return patchPair(state, a, b, replacement, visible, sel.End+2, rich.input.Caret()), false
			}
		}
	}
	if sel.Start != sel.End {
		rich.pair = nil
		return false, false
	}
	value, at := rich.input.String(), rich.input.ByteOffset(sel.End)
	left, right := value[:at], value[at:]
	p := rich.pair
	paired := p.atCloser(value, at)
	empty := paired && at == p.start+len(p.open)
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextDeleteBackward && empty {
		event.HasReplacement = true
		event.Replacement = vivaapp.TextRange{Start: sel.End - utf8.RuneCountInString(p.open), End: sel.End + utf8.RuneCountInString(p.close)}
		rich.pair = p.parent
		return false, false
	}
	if event.Kind != vivaapp.TextInsert || event.Text == "" {
		return false, false
	}
	typed := event.Text
	if empty && (p.open == "**" && typed == "*" && p.start == 0 && p.tail == 0 || p.markdown() && strings.TrimSpace(typed) == "" || p.open == "[" && typed == "[" || p.open == "~~" && typed == "~") {
		// Whitespace makes a pending delimiter literal. Keep list, fence and
		// wiki-link triggers available at the same caret.
		event.HasReplacement = true
		event.Replacement = vivaapp.TextRange{Start: sel.End, End: sel.End + utf8.RuneCountInString(p.close)}
		rich.pair = p.parent
		return false, false
	}
	if empty && (p.open == "*" || p.open == "**") && typed == "*" {
		return stageMarkdownPair(state, p.open+typed, left[:p.start], right[len(p.close):]), false
	}
	if paired && typed == p.close {
		rich.input.MoveTo(sel.End+utf8.RuneCountInString(p.close), false)
		rich.pair = p.parent
		return true, false
	}
	if paired && p.open == p.close && len(p.close) == 2 && typed == p.close[:1] {
		rich.input.MoveTo(sel.End+1, false)
		p.close = p.close[1:]
		return true, false
	}
	if rich.atInlineExit() && strings.HasPrefix(rich.remainingCloser, typed) {
		rich.remainingCloser = strings.TrimPrefix(rich.remainingCloser, typed)
		return true, false
	}
	if strings.ContainsAny(typed, "*`~=") && exitInline(state, typed) {
		return true, false
	}
	if punctuationPairs[typed] == "" && typed != "*" && typed != "`" && typed != "~" && typed != "=" {
		return false, false
	}
	backslashes := len(left) - len(strings.TrimRight(left, "\\"))
	if !rich.atInlineExit() && richBlockInsideCode(rich, at) {
		return false, false
	}
	if backslashes%2 != 0 {
		// Commit the literal escape as one source edit. The rendered text
		// replaces the backslash with the character it escapes.
		pos, ok := state.markdownCommandSelection(*event)
		if ok && len(typed) == 1 && pos.Head > 0 && rich.source[pos.Head-1] == '\\' {
			return patchPair(state, pos.Head, pos.Head, typed, left[:at-1]+typed+right, sel.End, sel.End), false
		}
		return false, false
	}
	// An existing word to the right generally means an insertion, not a pair.
	if r, _ := utf8.DecodeRuneInString(right); right != "" && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
		return false, false
	}
	switch typed {
	case "*", "`":
		if !strings.HasSuffix(left, typed) {
			return stageMarkdownPair(state, typed, left, right), false
		}
	case "~", "=":
		if strings.HasSuffix(left, typed) && !strings.HasSuffix(left, typed+typed) {
			return stageMarkdownPair(state, typed+typed, left[:len(left)-1], right), false
		}
	}
	close := punctuationPairs[typed]
	if close == "" || rich.virtualBlock.literal || rich.virtual && rich.block.Kind == markdownedit.ListItem && value == "" && typed == "[" {
		return false, false
	}
	if last, _ := utf8.DecodeLastRuneInString(left); typed == close && (unicode.IsLetter(last) || unicode.IsDigit(last)) {
		return false, false
	}
	rich.pair = &pendingPair{open: typed, close: close, start: at, tail: len(right), parent: p}
	event.Text += close
	return false, true
}

func (p *pendingPair) markdown() bool {
	return p.open == p.close && strings.ContainsAny(p.open, "*~=`")
}

func stageMarkdownPair(state *model, marker, left, right string) bool {
	rich := &state.rich
	// A wider Markdown delimiter replaces the previous one, but the
	// surrounding punctuation still belongs to this editor.
	parent := rich.pair
	if parent != nil && parent.open+"*" == marker && parent.start == len(left) {
		parent = parent.parent
	}
	value := left + marker + marker + right
	caret := utf8.RuneCountInString(left) + len(marker)
	start, end, ok := state.m2ParagraphRange()
	if !ok {
		// Only replace the triggering characters. The rest of the paragraph
		// can contain markup that is absent from the native editor's text.
		pos, valid := state.markdownCommandSelection(vivaapp.TextEvent{})
		visible := rich.block.Visible
		at := rich.input.ByteOffset(rich.input.Caret())
		from := pos.Head - (at - len(left))
		to := pos.Head + len(visible) - at - len(right)
		// When a second star turns italic into bold, a run of adjacent
		// delimiters has multiple equivalent visible-to-source mappings.
		if p := rich.pair; p.atCloser(visible, at) && marker == p.open+"*" {
			from, to = p.markerAt, p.markerAt+len(p.open)+len(p.close)
		}
		if !valid || from < rich.block.Start || to > rich.block.End || rich.source[from:to] != visible[len(left):len(visible)-len(right)] ||
			!patchPair(state, from, to, marker+marker, value, caret, rich.input.Caret()) {
			return false
		}
		rich.pair = &pendingPair{open: marker, close: marker, parent: parent, start: len(left), tail: len(right), markerAt: from}
		return true
	}
	// Empty bold and strike markers can parse as a rule or fence. Reuse the
	// literal trigger surface until the first committed character is present.
	target := &markdownview.VirtualBlock{Kind: markdownedit.Paragraph, Start: start, End: start + len(value)}
	if !state.applyM2Patch(start, end, value, rich.index, caret, rich.input.Caret(), target) {
		encoded := markdownedit.LiteralMarkdown(value)
		target.End, target.Literal = start+len(encoded), true
		if !state.applyM2Patch(start, end, encoded, rich.index, caret, rich.input.Caret(), target) {
			return false
		}
	}
	rich.pair = &pendingPair{open: marker, close: marker, parent: parent, start: len(left), tail: len(right)}
	return true
}

func patchPair(state *model, start, end int, replacement, visible string, caret, before int) bool {
	rich := &state.rich
	next := rich.source[:start] + replacement + rich.source[end:]
	blocks := markdownedit.Parse([]byte(next))
	if rich.sourceIndex < 0 || rich.sourceIndex >= len(blocks) {
		return false
	}
	b := blocks[rich.sourceIndex]
	if b.Start != rich.block.Start || b.Kind != rich.block.Kind || !b.Editable {
		return false
	}
	if b.Visible != visible {
		// CommonMark can project the entire run of adjacent closing and
		// opening stars as literal text. Preserve the typed bytes and place
		// the caret after the content in the actual projection.
		p := rich.pair
		if p == nil || start != end || start != p.markerAt+len(p.open) || !strings.HasPrefix(p.open, "*") || p.start > len(visible) {
			return false
		}
		literal := p.open + p.open
		if b.Visible != visible[:p.start]+literal+visible[p.start:] {
			return false
		}
		caret += len(literal)
	}
	return state.applyM2Patch(start, end, replacement, rich.index, caret, before, nil)
}

// A caret placed beyond the last glyph belongs after its closing markup.
// Use the parser's closing range so trailing literal punctuation stays literal.
func leaveTrailingFormat(rich *renderedEditor, offset int) {
	b := rich.block
	if rich.input == nil || rich.virtual || rich.revealState.active != nil || !b.Styled() || offset != len(b.Visible) || rich.input.String() != b.Visible || b.Start < 0 || b.End > len(rich.source) {
		return
	}
	for _, in := range markdownedit.ParseInlines([]byte(rich.source[b.Start:b.End])) {
		if in.MarkerClose.End != b.End-b.Start || in.MarkerClose.Start >= in.MarkerClose.End {
			continue
		}
		switch in.Kind {
		case "strong", "emphasis", "highlight", "underline", "strike", "colorspan", "code", "math":
			rich.caretState.inlineExit = b.End
			rich.caretState.exitCaret = utf8.RuneCountInString(b.Visible)
			rich.remainingCloser = ""
			rich.pair = nil
			return
		}
	}
}

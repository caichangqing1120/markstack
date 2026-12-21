package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/htmltomd"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// Command-sized rollout gates. A gate has no legacy counterpart once its
// regression suite passes; unsupported editor surfaces explicitly decline it.
const (
	renderedCommandPaste     = true
	renderedCommandSplit     = true
	renderedCommandMerge     = true
	renderedCommandIndent    = true
	renderedCommandBlockKind = true
)

func (state *model) markdownCommandSelection(event vivaapp.TextEvent) (editing.Selection, bool) {
	current, rich := state.session.Current(), &state.rich
	if current == nil || current.ReadOnly() || state.mode != renderedMode || !rich.active || rich.input == nil || rich.documentID != current.ID || rich.source != current.Text() || state.rich.richComposing() || rich.imeState.pendingCross || rich.linkTail.outside || rich.virtualBlock.literal || rich.revealState.active == nil && rich.input.String() != rich.block.Visible {
		return editing.Selection{}, false
	}
	if rich.revealState.active != nil {
		sel := rich.revealState.active.selection(rich.input)
		sel.Affinity = editing.AffinityFromUpstream(rich.caretState.upstream)
		return sel, sel.Validate(current.Text()) == nil
	}
	sel := directedCodeSelection(rich.input)
	if event.HasReplacement {
		sel = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
	}
	if rich.atInlineExit() && sel == rich.input.Selection() {
		at := rich.caretState.inlineExit
		return editing.TextSelection(at, at), true
	}
	value := rich.input.String()
	a, b := byteOffsetOfRune(value, sel.Start), byteOffsetOfRune(value, sel.End)
	if rich.virtual {
		s := editing.TextSelection(rich.virtualBlock.start+a, rich.virtualBlock.start+b)
		return s, s.Validate(current.Text()) == nil
	}
	if rich.block.Start >= 0 && rich.block.End <= len(rich.source) && rich.source[rich.block.Start:rich.block.End] == value {
		s := editing.TextSelection(rich.block.Start+a, rich.block.Start+b)
		return s, s.Validate(current.Text()) == nil
	}
	locator := rich.readOnlyLocator(current.ID, current.Text())
	i := locator.BlockAt(rich.block.Start)
	if i < 0 || locator.Blocks[i].Visible != rich.block.Visible {
		return editing.Selection{}, false
	}
	start, end := locator.VisibleToSource(i, a), locator.VisibleToSource(i, b)
	if a == b && rich.caretState.upstream {
		start = locator.VisibleToSourceUpstream(i, a)
		end = start
	}
	if a != b {
		lo, hi := min(a, b), max(a, b)
		start = locator.VisibleToSource(i, lo)
		end = locator.VisibleToSourceUpstream(i, hi)
		if a > b {
			start, end = end, start
		}
	}
	s := editing.TextSelection(start, end)
	s.Affinity = editing.AffinityFromUpstream(rich.caretState.upstream)
	return s, s.Validate(current.Text()) == nil
}

func runeSelection(src []byte, s editing.Selection) text.Range {
	return text.Range{Start: utf8.RuneCount(src[:s.Anchor]), End: utf8.RuneCount(src[:s.Head])}
}

// applyMarkdownCommandWithSelection validates source and native history before
// committing. Formatting can retain a multi-block selection through Undo;
// ordinary replacement retains its established anchor-caret restoration.
func applyMarkdownCommandWithSelection(state *model, before editing.Selection, r command.Result, preserveFormattingSelection bool) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if state.selection.active {
		result.Focus = renderedSelectionID
	}
	current := state.session.Current()
	if current == nil || current.ReadOnly() || !state.pendingCompositionFocus().IsZero() {
		return result
	}
	if r.Err != nil {
		state.message = state.commandErrorText(r.Err)
		state.invalidator.Invalidate()
		return result
	}
	if len(r.Patches) > 0 && len(r.SourceEdits) > 0 {
		state.message = state.local("编辑事务含有冲突的补丁，原文未改", "Conflicting edit channels; source unchanged")
		return result
	}
	if len(r.Patches) == 0 && len(r.SourceEdits) == 0 {
		return result
	}
	source := current.Text()
	var next []byte
	if len(r.SourceEdits) > 0 {
		if r.Snapshot == nil || string(r.Snapshot.Source) != source {
			state.message = state.local("原文已变化，请重新移动", "Source changed; repeat the move")
			return result
		}
		materialized, err := editing.MaterializeSourceSliceEdits(source, r.SourceEdits, current.Newline(), workspace.MaxDocumentSize)
		if err != nil {
			state.message = err.Error()
			return result
		}
		next = []byte(materialized)
	} else {
		next = command.Apply([]byte(source), r.Patches)
	}
	if string(next) == source {
		return result
	}
	if !current.FitsSavedSize(len(next)) {
		state.message = state.local("内容超过文档大小限制，原文未改", "Content exceeds the document size limit; the source is unchanged")
		return result
	}
	if before.Validate(source) != nil || r.Sel.Validate(string(next)) != nil {
		return result
	}
	prior := state.rich
	targetBefore := state.captureViewTarget(current)
	if preserveFormattingSelection && state.selection.active && state.selection.first != state.selection.last {
		targetBefore.CrossBlock = true
	}
	if prior.imeState.pendingView != nil {
		targetBefore = *prior.imeState.pendingView
	}
	targetBefore.Selection = before
	current.RememberViewTarget(targetBefore, true)
	patches := make([]session.Patch, len(r.Patches))
	for i, p := range r.Patches {
		patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	current.RememberViewSelection(before)
	var err error
	if len(r.SourceEdits) > 0 {
		err = current.ApplySourceSliceEdits(source, r.SourceEdits, runeSelection([]byte(source), before), runeSelection(next, r.Sel))
	} else {
		err = current.ApplyPatches(patches, runeSelection([]byte(source), before), runeSelection(next, r.Sel))
	}
	if err != nil {
		state.message = err.Error()
		return result
	}
	current.RememberViewSelection(r.Sel)
	state.rich = renderedEditor{}
	state.table = tableEditor{}
	state.codeBlock = codeBlockEditor{}
	state.selection = renderedSelection{}
	state.parseEditableMarkdown(current.Text())
	restored := false
	if r.Slot != nil {
		s := r.Slot
		index := prior.index
		if s.Kind == markdownedit.Quote {
			index = 0
			for _, b := range state.parsed.Blocks {
				if b.Start < s.Start {
					index++
				}
			}
		}
		v := &renderedVirtualState{kind: s.Kind, start: s.Start, end: s.End, suffix: s.Suffix, insert: s.Insert, depth: s.Depth}
		restored = state.restoreRenderedStructureView(index, 0, v)
	} else {
		restored = restoreRenderedTextSelection(state, r.Sel) || state.restoreMarkdownCommandCaret(r.Sel)
	}
	if restored {
		targetAfter := state.captureViewTarget(current)
		if preserveFormattingSelection && state.selection.active && state.selection.first != state.selection.last {
			targetAfter.CrossBlock = true
		}
		targetAfter.Selection = r.Sel
		targetAfter.BackspaceUndo = !(state.rich.virtual && state.rich.input != nil && state.rich.input.String() == "" && len(r.Patches) == 1 && r.Patches[0].Text == "" && prior.block.Kind != markdownedit.ListItem)
		current.RememberViewTarget(targetAfter, false)
		result.Focus = state.focusRequest
		state.message = ""
	} else {
		// The source selection remains authoritative even for a newly inserted raw
		// block. Retain the edit and offer the existing exact-source inspection.
		state.revealSourceLocation(r.Sel.Head, r.Sel.Head, "已定位插入位置")
		result.Focus = renderedModeID
	}
	state.historyReveal = true
	state.invalidator.Invalidate()
	return result
}

func (state *model) restoreMarkdownCommandCaret(sel editing.Selection) bool {
	current := state.session.Current()
	src := current.Text()
	at := sel.Head
	locator := state.rich.readOnlyLocator(current.ID, src)
	blocks := markdownedit.Parse([]byte(src))
	normalizeRenderedTasks(&state.parsed, blocks)
	mapping := renderedMapping(&state.parsed, blocks)
	for row, rendered := range state.parsed.Blocks {
		if rendered.Kind == markdown.Table {
			index := specialSourceBlockIndex(src, &state.parsed, row, blocks)
			if index >= 0 && restoreTableCellSourceSelection(state, row, blocks[index], sel) {
				return true
			}
		}
	}
	for row, mapped := range mapping {
		if mapped < 0 {
			continue
		}
		b := blocks[mapped]
		li := locator.BlockAt(b.Start)
		if li < 0 {
			continue
		}
		span := locator.Spans[li]
		if at < span.Start || at > b.End {
			continue
		}
		if b.Visible == "" && b.Kind == markdownedit.ListItem {
			start := b.Start
			line := strings.LastIndexByte(src[:start], '\n') + 1
			v := &renderedVirtualState{kind: b.Kind, start: start, end: start, insert: src[line:start]}
			if line > 0 {
				v.insert = current.Newline() + v.insert
			}
			if !state.restoreRenderedStructureView(row, 0, v) {
				return false
			}
			state.rich.block = b
			state.focusRequest = richInputID
			state.setInlineRevealSelection(sel)
			return true
		}
		a, z := locator.SourceToVisible(li, sel.Anchor), locator.SourceToVisible(li, sel.Head)
		if a < 0 || z < 0 || a > len(b.Visible) || z > len(b.Visible) {
			continue
		}
		state.activateRendered(row)
		if state.rich.active {
			state.rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(b.Visible[:a]), End: utf8.RuneCountInString(b.Visible[:z])})
			state.focusRequest = richInputID
			state.setInlineRevealSelection(sel)
			return true
		}
	}
	for row, b := range state.parsed.Blocks {
		if b.Kind != markdown.Code {
			continue
		}
		for _, block := range blocks {
			if block.Kind == markdownedit.FencedCode && block.Code.Editable && at >= block.Code.Start && at <= b.End {
				state.activateCodeBlock(row)
				if state.codeBlock.active {
					end := min(at, block.Code.Start+len(strings.ReplaceAll(block.Code.Visible, "\n", current.Newline())))
					p := strings.ReplaceAll(src[block.Code.Start:end], "\r\n", "\n")
					state.codeBlock.input.MoveTo(utf8.RuneCountInString(p), false)
					state.focusRequest = codeInputID
					return true
				}
			}
		}
	}
	// A blank paragraph has no AST node. Keep its exact gap in the view metadata.
	if at == len(src) || at < len(src) && strings.Trim(src[at:sourceLineEnd(src, at)], " \t\r") == "" {
		row := 0
		for _, b := range state.parsed.Blocks {
			if b.Start < at {
				row++
			}
		}
		end := at
		for end < len(src) && src[end] != '\n' {
			end++
		}
		if end < len(src) {
			end++
		}
		if strings.Trim(src[at:], "\r\n") == "" {
			end = len(src)
		}
		if strings.ContainsAny(src[at:end], " \t") {
			end = at
		}
		v := &renderedVirtualState{kind: markdownedit.Paragraph, start: at, end: end, suffix: src[at:end]}
		if at >= len(current.Newline()) && strings.HasSuffix(src[:at], current.Newline()) {
			v.insert = current.Newline()
			if at >= 2*len(current.Newline()) && strings.HasSuffix(src[:at], current.Newline()+current.Newline()) {
				v.insert += current.Newline()
			}
		}
		if state.restoreRenderedStructureView(row, 0, v) {
			state.focusRequest = richInputID
			state.setInlineRevealSelection(sel)
			return true
		}
	}
	return false
}

func pastedWebAddress(value string) string {
	scheme, rest, found := strings.Cut(value, "://")
	if !found || !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https") {
		return ""
	}
	// A sentence pasted from a Chinese document often has no space between
	// the URL and punctuation. Let the regular Markdown parser split it.
	if strings.ContainsAny(value, "，。；！？、：」』》”）】") || strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return ""
	}
	// Preserve the authority verbatim, including brackets around IPv6.
	address := value
	if at := strings.IndexAny(rest, "/?#"); at >= 0 {
		address = scheme + "://" + rest[:at] + escapeLinkTarget.Replace(rest[at:])
	}
	if !markdownedit.SafeLinkURL(address) {
		return ""
	}
	return address
}

var escapeLinkTarget = strings.NewReplacer("(", "%28", ")", "%29", "[", "%5B", "]", "%5D", " ", "%20")

// Bound the destination explicitly so adjacent letters typed afterwards
// cannot silently change it. Selection pastes are handled by smart wrap.
func pastedWebLink(rich *renderedEditor, sel editing.Selection, value string) (editing.Selection, string) {
	if sel.Anchor != sel.Head || rich.revealState.active != nil {
		return sel, value
	}
	destination := pastedWebAddress(value)
	if destination == "" {
		return sel, value
	}
	if !rich.virtual && (rich.block.Styled() || rich.block.HasRawInlineHTML) {
		for _, in := range markdownedit.ParseInlines([]byte(rich.source)) {
			if in.Kind == "link" && sel.Head == in.Content.End && in.MarkerClose.End > in.Content.End {
				sel = editing.TextSelection(in.Span.End, in.Span.End)
				break
			}
			if (in.Kind == "link" || in.Kind == "code" || in.Kind == "math" || in.Kind == "image") && sel.Head >= in.Content.Start && sel.Head <= in.Content.End {
				return sel, value
			}
		}
	}
	// A generated '[' after an unescaped '!' starts an image. After an
	// odd backslash it is literal. Preserve the clipboard text in both cases.
	prefix := rich.source[:sel.Head]
	withoutBang, bang := strings.CutSuffix(prefix, "!")
	escaped := (len(withoutBang)-len(strings.TrimRight(withoutBang, "\\")))%2 == 1
	if bang != escaped {
		return sel, value
	}
	label := strings.NewReplacer("[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "~", "\\~", "`", "\\`", "$", "\\$", "&", "\\&").Replace(value)
	return sel, "[" + label + "](" + destination + ")"
}

func (state *model) pasteRenderedCommand(event vivaapp.TextEvent, automatic bool) (vivaapp.TextState, bool) {
	if !renderedCommandPaste || event.Kind != vivaapp.TextPaste || state.rich.block.IsCard() || state.rich.richComposing() {
		return vivaapp.TextState{}, false
	}
	if automatic {
		allowTabular := state.rich.input != nil && strings.TrimSpace(state.rich.input.String()) == ""
		if md, ok := state.smartPasteMarkdown(event.Text, allowTabular, htmltomd.ConvertAutomaticPaste); ok {
			event.Text = md
		}
	}
	sel, ok := state.markdownCommandSelection(event)
	if !ok {
		return vivaapp.TextState{}, false
	}
	rich := &state.rich
	if rich.linkTail.continuePending && !event.HasReplacement && max(rich.input.Selection().Start, rich.input.Selection().End) == rich.linkTail.continueCaret {
		if rich.linkTail.continueSourceEnd > 0 {
			sel = editing.TextSelection(rich.linkTail.continueSourceEnd, rich.linkTail.continueSourceEnd)
		} else if rich.block.StandaloneLink() {
			sel = editing.TextSelection(rich.block.End, rich.block.End)
		}
	}
	sel, event.Text = pastedWebLink(rich, sel, event.Text)
	r := command.InsertMarkdown([]byte(state.rich.source), sel, event.Text, state.session.Current().Newline())

	if !strings.ContainsAny(event.Text, "\r\n\u0085\u2028\u2029") && !rich.virtual {
		fragment := markdownedit.NewLocator([]byte(event.Text))
		if len(fragment.Blocks) == 1 && fragment.Blocks[0].Kind == markdownedit.Paragraph {
			locator := rich.readOnlyLocator(rich.documentID, rich.source)
			if i := locator.BlockAt(rich.block.Start); i >= 0 {
				a, b := locator.SourceToVisible(i, sel.Anchor), locator.SourceToVisible(i, sel.Head)
				a, b = min(a, b), max(a, b)
				inserted := event.Text
				if len(markdownedit.ParseInlines([]byte(event.Text))) > 0 {
					inserted = fragment.Blocks[0].Visible
				}
				if a >= 0 && b <= len(rich.block.Visible) {
					r = state.rich.validateRenderedReplacement(r, rich.block.Visible[:a]+inserted+rich.block.Visible[b:])
				}
			}
		}
	}

	before := rich.source
	result := applyMarkdownCommandWithSelection(state, sel, r, false)
	state.focusRequest = result.Focus
	input := state.rich.input
	if strings.HasSuffix(event.Text, ")") && rich.active && rich.source != before && input != nil && r.Sel.Head > 0 && r.Sel.Head <= rich.block.End {
		_, _, inlines := inlineMarkerData(state)
		for _, in := range inlines {
			if in.Kind == "link" && in.Span.End == r.Sel.Head && in.MarkerClose.End > in.MarkerClose.Start {
				rich.caretState.inlineExit, rich.caretState.exitCaret = in.Span.End, input.Caret()
				state.rememberCurrentView(false)
				break
			}
		}
	}
	if state.codeBlock.active {
		input = state.codeBlock.input
	}
	next := renderedInputState(input)
	next.Redraw = true
	return next, true
}

func (state *model) splitRenderedCommand() (gfx.EventResult, bool) {
	if !renderedCommandSplit || state.rich.block.IsCard() {
		return gfx.EventResult{}, false
	}
	sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
	if !ok {
		return gfx.EventResult{}, false
	}

	var r command.Result
	if slot := state.rich.markdownCommandSlot(); slot != nil {
		r = command.SplitSlot([]byte(state.rich.source), sel, *slot, state.session.Current().Newline())
	} else {
		r = command.Split([]byte(state.rich.source), sel, state.session.Current().Newline())
	}

	return applyMarkdownCommandWithSelection(state, sel, r, false), true
}

func (state *renderedEditor) markdownCommandSlot() *command.Slot {
	if !state.virtual {
		return nil
	}
	v := state.virtualState()
	return &command.Slot{Kind: v.kind, Start: v.start, End: v.end, Suffix: v.suffix, Insert: v.insert, Depth: v.depth}
}

func (state *model) mergeRenderedCommand() (gfx.EventResult, bool) {
	if !renderedCommandMerge || state.rich.block.IsCard() || state.rich.input == nil || state.rich.input.Selection() != (text.Range{}) {
		return gfx.EventResult{}, false
	}
	sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
	if !ok {
		return gfx.EventResult{}, false
	}
	if slot := state.rich.markdownCommandSlot(); slot != nil {
		if state.rich.input.String() != "" {
			if state.rich.index == 0 && slot.Kind == markdownedit.Paragraph {
				return gfx.EventResult{}, false
			}
			r := command.MergeBackward([]byte(state.rich.source), sel, state.session.Current().Newline())
			if r.Err == nil && len(r.Patches) == 0 {
				return gfx.EventResult{}, false
			}
			return applyMarkdownCommandWithSelection(state, sel, r, false), true
		}
		if state.rich.typed {
			switch slot.Kind {
			case markdownedit.ListItem:
				r := command.MergeBackward([]byte(state.rich.source), sel, state.session.Current().Newline())
				if r.Err == nil && len(r.Patches) == 0 {
					return gfx.EventResult{}, false
				}
				return applyMarkdownCommandWithSelection(state, sel, r, false), true
			case markdownedit.Paragraph:
				if state.rich.index == 0 && slot.Depth == 0 {
					return gfx.EventResult{}, false
				}
				r := command.CollapseEmptySlot([]byte(state.rich.source), sel, *slot, state.session.Current().Newline())
				if r.Err != nil {
					return gfx.EventResult{}, false
				}
				if len(r.Patches) == 0 {
					if state.rich.index > 0 {
						if cardRes, selected := selectRenderedCard(state, state.rich.index-1); selected {
							return cardRes, true
						}
					}
					return gfx.EventResult{}, false
				}
				res := applyMarkdownCommandWithSelection(state, sel, r, false)
				if r.Slot != nil && state.rich.active && state.rich.virtual {
					state.rich.typed = true
				}
				return res, true
			default:
				return gfx.EventResult{}, false
			}
		}
		if state.rich.index == 0 && slot.Depth == 0 {
			return gfx.EventResult{}, false
		}
		r := command.MergeBackwardSlot([]byte(state.rich.source), sel, *slot, state.session.Current().Newline())
		if r.UndoSlot {
			if target, ok := state.session.Current().ViewTarget(false); ok && !target.BackspaceUndo {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
			}
			state.stepSourceHistory(vivaapp.TextUndo, false)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}, true
		}
		return applyMarkdownCommandWithSelection(state, sel, r, false), true
	}
	if state.rich.block.Kind == markdownedit.Paragraph && state.rich.revealState.active == nil && state.rich.index > 0 {
		if _, atomic := renderedAtomicRange(state, state.rich.index-1); atomic {
			if cardRes, selected := selectRenderedCard(state, state.rich.index-1); selected {
				return cardRes, true
			}
		}
	}
	return applyMarkdownCommandWithSelection(state, sel, command.MergeBackward([]byte(state.rich.source), sel, state.session.Current().Newline()), false), true
}

func (state *model) mergeRenderedForward() (gfx.EventResult, bool) {
	if !renderedCommandMerge || state.rich.block.IsCard() || state.rich.input == nil || state.rich.richComposing() {
		return gfx.EventResult{}, false
	}
	selInput := state.rich.input.Selection()
	runes := state.rich.input.RuneCount()
	if selInput.Start != runes || selInput.End != runes {
		return gfx.EventResult{}, false
	}
	sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
	if !ok {
		return gfx.EventResult{}, false
	}
	nextRow := state.rich.index
	if !state.virtualParagraphNeedsPlaceholder() {
		nextRow++
	}
	if slot := state.rich.markdownCommandSlot(); slot != nil {
		if nextRow < len(state.parsed.Blocks) && state.parsed.Blocks[nextRow].Start < slot.Start {
			nextRow++
		}
		if state.rich.input.String() == "" {
			r := command.CollapseEmptySlotForward([]byte(state.rich.source), sel, *slot, state.session.Current().Newline())
			if r.Err == nil && len(r.Patches) > 0 {
				res := applyMarkdownCommandWithSelection(state, sel, r, false)
				if r.Slot != nil && state.rich.active && state.rich.virtual {
					state.rich.typed = true
				}
				return res, true
			}
			if nextRow >= 0 && nextRow < len(state.parsed.Blocks) {
				if cardRes, selected := selectRenderedCard(state, nextRow); selected {
					return cardRes, true
				}
			}
			return gfx.EventResult{}, false
		}
		r := command.MergeForward([]byte(state.rich.source), sel, state.session.Current().Newline())
		if r.Err == nil && len(r.Patches) > 0 {
			return applyMarkdownCommandWithSelection(state, sel, r, false), true
		}
		if nextRow >= 0 && nextRow < len(state.parsed.Blocks) {
			if cardRes, selected := selectRenderedCard(state, nextRow); selected {
				return cardRes, true
			}
		}
		return gfx.EventResult{}, false
	}
	r := command.MergeForward([]byte(state.rich.source), sel, state.session.Current().Newline())
	if r.Err == nil && len(r.Patches) > 0 {
		return applyMarkdownCommandWithSelection(state, sel, r, false), true
	}
	if nextRow >= 0 && nextRow < len(state.parsed.Blocks) {
		if cardRes, selected := selectRenderedCard(state, nextRow); selected {
			return cardRes, true
		}
	}
	return gfx.EventResult{}, false
}

func (state *model) applyRenderedSelectionCommand(inserted string, split bool) gfx.EventResult {
	current := state.session.Current()
	selection := state.selection
	if current == nil || !selection.active || selection.documentID != current.ID || selection.source != current.Text() || !state.pendingCompositionFocus().IsZero() {
		return gfx.EventResult{Handled: true, Focus: renderedSelectionID}
	}
	if table := selection.tableText; table != nil {
		if split {
			return addRowAfterTableSelection(state)
		}
		return applyTableSelectionReplacement(state, inserted, nil)
	}
	sel, deletable := renderedDeletionSelection(state, selection)
	if !selection.editable && (inserted != "" || split || !deletable) {
		state.message = state.local("请完整选择只读块后删除或剪切", "Select the entire read-only block before deleting or cutting")
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	}
	if err := sel.Validate(current.Text()); err != nil {
		state.message = err.Error()
		return gfx.EventResult{Handled: true, Focus: renderedSelectionID}
	}
	var r command.Result
	if split {
		r = command.Split([]byte(current.Text()), sel, current.Newline())
	} else if inserted == "" {
		r = command.DeleteRange([]byte(current.Text()), sel, current.Newline())
	} else {
		r = command.InsertMarkdown([]byte(current.Text()), sel, inserted, current.Newline())
	}
	return applyMarkdownCommandWithSelection(state, sel, r, false)
}

// commandOrdinaryReplacement is used only by the established literal block
// typing path, preserving the input editor's composition/typing history.
func (state *model) commandOrdinaryReplacement(source string, block markdownedit.Block, value string) ([]byte, error) {
	next, _, _, err := state.commandOrdinaryReplacementWithPatch(source, block, value)
	return next, err
}

func (state *model) commandOrdinaryReplacementWithPatch(source string, block markdownedit.Block, value string) ([]byte, session.Patch, bool, error) {
	switch block.Kind {
	case markdownedit.Paragraph, markdownedit.Heading, markdownedit.Quote, markdownedit.ListItem:
	default:
		next, err := markdownedit.Replace([]byte(source), block, value)
		return next, session.Patch{}, false, err
	}
	snapshot := state.rich.commandSnapshot
	if snapshot == nil || !bytesEqualString(snapshot.Source, source) {
		snapshot = markdownedit.ParseSnapshot([]byte(source))
		state.rich.commandSnapshot = snapshot
	}
	if block.Styled() || block.HasLiteralInline() {
		if patch, ok := markdownedit.PlanOrdinaryBlockPatch(snapshot.Source, block, value); ok {
			var nextSnapshot *markdownedit.Snapshot
			var err error
			if len(source) >= localIncrementalThreshold {
				nextSnapshot, err = state.preview.typingBuffer.Reparse(snapshot, patch.Start, patch.End, patch.Text, markdownedit.Span{Start: patch.Start, End: patch.End})
			} else {
				nextSnapshot, err = snapshot.Reparse(patch.Start, patch.End, patch.Text, true)
			}
			if err == nil && nextSnapshot != nil {
				if index, nextBlock, found := snapshotEditedBlock(nextSnapshot, patch); found && index >= 0 && nextBlock.Visible == value {
					state.rich.commandSnapshot = nextSnapshot
					return nextSnapshot.Source, session.Patch{Start: patch.Start, End: patch.End, Text: patch.Text}, true, nil
				}
			}
		}
		next, err := markdownedit.Replace(snapshot.Source, block, value)
		return next, session.Patch{}, false, err
	}
	if !block.Editable || block.Start < 0 || block.End > len(source) || block.Visible != source[block.Start:block.End] {
		next, err := markdownedit.Replace(snapshot.Source, block, value)
		return next, session.Patch{}, false, err
	}
	patches := command.Diff([]byte(block.Visible), []byte(value))
	if len(patches) == 0 {
		return snapshot.Source, session.Patch{}, false, nil
	}
	p := patches[0]
	if strings.ContainsAny(p.Text+block.Visible[p.Start:p.End], "\r\n`~|#>*_-+=![]\\&<$") {
		next, err := markdownedit.Replace(snapshot.Source, block, value)
		return next, session.Patch{}, false, err
	}
	sel := editing.TextSelection(block.Start+p.Start, block.Start+p.End)
	var buffer *markdownedit.TypingBuffer
	if len(source) >= localIncrementalThreshold && state.preview.source == source && state.preview.sourceSnapshot == state.rich.commandSnapshot {
		buffer = &state.preview.typingBuffer
	}
	r := command.InsertTextBuffered(snapshot, sel, p.Text, state.session.Current().Newline(), buffer)
	if r.Err != nil {
		next, err := markdownedit.Replace(snapshot.Source, block, value)
		return next, session.Patch{}, false, err
	}
	state.rich.commandSnapshot = r.Snapshot
	if r.Snapshot != nil && len(r.Patches) == 1 {
		rp := r.Patches[0]
		return r.Snapshot.Source, session.Patch{Start: rp.Start, End: rp.End, Text: rp.Text}, true, nil
	}
	return command.Apply(snapshot.Source, r.Patches), session.Patch{}, false, nil
}

func snapshotEditedBlock(snapshot *markdownedit.Snapshot, patch markdownedit.SourcePatch) (int, markdownedit.Block, bool) {
	if snapshot == nil {
		return -1, markdownedit.Block{}, false
	}
	newEnd := patch.Start + len(patch.Text)
	if snapshot.Local && snapshot.LocalBlockIndex >= 0 && snapshot.LocalBlockIndex < len(snapshot.Blocks) {
		block := snapshot.Blocks[snapshot.LocalBlockIndex]
		if block.Start <= patch.Start && newEnd <= block.End {
			return snapshot.LocalBlockIndex, block, true
		}
	}
	return snapshotBlockAt(snapshot, patch.Start, newEnd)
}

func normalizeRenderedClipboard(value string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n").Replace(value)
}

// Visible editing must not accept marker-looking text that silently changes
// the requested visible value. Marker-reveal editing has its own raw contract.
func (state *renderedEditor) validateRenderedReplacement(r command.Result, want string) command.Result {
	if r.Err != nil {
		return r
	}
	next := command.Apply([]byte(state.source), r.Patches)
	locator := markdownedit.NewLocator(next)
	for _, b := range locator.Blocks {
		if b.Kind == state.block.Kind && b.Start == state.block.Start && b.Visible == want {
			return r
		}
	}
	r.Err = command.ErrInlineBoundary
	return r
}

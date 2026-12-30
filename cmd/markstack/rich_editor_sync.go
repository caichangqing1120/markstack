package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
)

func (state *model) syncRendered(current *session.Document) {
	rich := &state.rich
	if !rich.active || rich.documentID != current.ID || rich.input == nil {
		return
	}
	if current.Text() != rich.source {
		// A repaint can arrive after a conflicting edit. Preserve the raw
		// draft until the user cancels it or the original source is restored.
		if draft := rich.revealState.live; draft != nil && (draft.Dirty || rich.richComposing()) {
			if !draft.WarnUnclosed {
				(activeSurfaceController{state: state}).handleStaleLiveSpan(draft)
			}
			return
		}
		state.rich = renderedEditor{}
		return
	}
	if _, composing := rich.input.Composition(); composing || rich.revealState.active != nil || rich.revealState.live != nil || rich.input.String() == rich.block.Visible && !rich.imeState.pendingCross {
		return
	}
	rich.caretState.inlineExit = 0
	replacement := rich.input.String()
	if rich.virtualBlock.literal {
		state.syncM2Literal(min(rich.input.Caret(), utf8.RuneCountInString(rich.block.Visible)))
		return
	}
	if rich.block.List != nil && rich.block.Visible == "" {
		if r, ok := command.FillBeforeParagraph(rich.source, rich.commandSnapshot, rich.block, replacement, current.Newline()); ok {
			if r.Err != nil {
				state.refuseRenderedInput("", replacement)
				return
			}
			at := rich.block.Start
			applyMarkdownCommandWithSelection(state, editing.TextSelection(at, at), r, false)
			return
		}
	}
	if rich.virtual && rich.block.Kind == markdownedit.Quote {
		sel := editing.TextSelection(rich.virtualBlock.start, rich.virtualBlock.end-len(rich.virtualBlock.suffix))
		applyMarkdownCommandWithSelection(state, sel, command.InsertText([]byte(rich.source), sel, replacement, current.Newline()), false)
		return
	}
	if rich.virtual {
		next, err := virtualBlockSource(rich, replacement)
		if err != nil {
			state.refuseRenderedInput(rich.block.Visible, replacement)
			return
		}
		before := rich.source
		if err := state.applyRenderedTyping(current, before, rich.block, string(next)); err != nil {
			state.message = err.Error()
			return
		}
		if current.Text() != string(next) {
			state.message = state.local("无法同步新段落；原文未改变", "Could not sync the new paragraph; the source is unchanged")
			return
		}
		if before == current.Text() {
			rich.imeState.pendingCross = false
			return
		}

		rich.virtualBlock.end = rich.virtualBlock.start + len(replacement) + len(rich.virtualBlock.suffix)
		rich.typed = true
		rich.source = current.Text()

		rich.refreshVirtualBlock()
		rich.imeState.pendingCross = false
		state.rememberCurrentView(false)
		state.message = ""
		return
	}
	previous := rich.block
	var (
		next           []byte
		directPatch    session.Patch
		hasDirectPatch bool
		err            error
	)
	if rich.linkTail.outside {
		next, err = rich.replaceVisible(replacement)
	} else if rich.imeState.pendingCross {
		end := len(replacement) - (len(previous.Visible) - rich.imeState.crossEnd)
		if end < rich.imeState.crossStart || !strings.HasPrefix(replacement, previous.Visible[:rich.imeState.crossStart]) || !strings.HasSuffix(replacement, previous.Visible[rich.imeState.crossEnd:]) {
			err = markdownedit.ErrReadOnlyBlock
		} else {
			next, err = markdownedit.ReplaceSelection([]byte(rich.source), previous, rich.imeState.crossStart, rich.imeState.crossEnd, replacement[rich.imeState.crossStart:end])
		}
	} else {
		next, directPatch, hasDirectPatch, err = state.commandOrdinaryReplacementWithPatch(rich.source, previous, replacement)
	}
	if err != nil {
		rich.imeState.pendingCross = false
		rich.linkTail.outside = false
		rich.linkTail.continueSourceEnd = 0
		if previous.IsCard() {
			state.message = state.local("无效卡片草稿，尚未保存（Esc 放弃）", "Invalid card draft, not saved (Esc to discard)")
			return
		}
		state.refuseRenderedInput(previous.Visible, replacement)
		return
	}
	if hasDirectPatch {
		err = state.applyRenderedTypingPatch(current, directPatch)
	} else {
		err = state.applyRenderedTyping(current, rich.source, previous, string(next))
	}
	if err != nil {
		state.message = err.Error()
		return
	}

	rich.linkTail.outside = false
	rich.linkTail.continueSourceEnd = 0
	rich.typed = true
	rich.source = current.Text()
	blocks := []markdownedit.Block(nil)
	if rich.commandSnapshot != nil && bytesEqualString(rich.commandSnapshot.Source, rich.source) {
		blocks = rich.commandSnapshot.Blocks
	} else {
		blocks = markdownedit.Parse([]byte(rich.source))
	}
	if rich.sourceIndex >= len(blocks) || blocks[rich.sourceIndex].Visible != replacement || !blocks[rich.sourceIndex].Editable {
		state.rich = renderedEditor{}
		return
	}
	rich.block = blocks[rich.sourceIndex]
	rich.imeState.pendingCross = false
	state.rememberCurrentView(false)
	state.message = ""
}

func (state *model) refuseRenderedInput(previous, replacement string) {
	rich := &state.rich
	oldRunes, newRunes := []rune(previous), []rune(replacement)
	start := 0
	for start < len(oldRunes) && start < len(newRunes) && oldRunes[start] == newRunes[start] {
		start++
	}
	oldEnd, newEnd := len(oldRunes), len(newRunes)
	for oldEnd > start && newEnd > start && oldRunes[oldEnd-1] == newRunes[newEnd-1] {
		oldEnd--
		newEnd--
	}
	caret := rich.input.Caret()
	if caret >= newEnd {
		caret += oldEnd - newEnd
	} else if caret > start {
		caret = start
	}
	rich.input = text.NewEditor(previous)
	rich.input.MoveTo(caret, false)
	rich.imeState.pendingCross = false
	if sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{}); ok {
		from, to := byteOffsetOfRune(previous, start), byteOffsetOfRune(previous, oldEnd)
		locator := rich.readOnlyLocator(rich.documentID, rich.source)
		if i := locator.BlockAt(rich.block.Start); i >= 0 {
			sel = editing.TextSelection(locator.VisibleToSource(i, from), locator.VisibleToSourceUpstream(i, to))
			r := command.InsertText([]byte(rich.source), sel, string(newRunes[start:newEnd]), state.session.Current().Newline())
			r = state.rich.validateRenderedReplacement(r, replacement)
			if r.Err == nil {
				applyMarkdownCommandWithSelection(state, sel, r, false)
				return
			}
			state.message = command.ErrorText(state.effectiveLocale(), r.Err)
		}
	}
	state.focusRequest = richInputID
	state.invalidator.Invalidate()
}

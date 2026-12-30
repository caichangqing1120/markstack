package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

func (state *model) mergeRenderedCommand() (gfx.EventResult, bool) {
	if !renderedCommandMerge || state.rich.block.IsCard() || state.rich.input == nil || state.rich.input.Selection() != (text.Range{}) {
		return gfx.EventResult{}, false
	}
	sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
	if !ok {
		return gfx.EventResult{}, false
	}
	if slot := state.rich.markdownCommandSlot(); slot != nil {
		if state.rich.input.String() != "" || slot.Kind == markdownedit.ListItem {
			if state.rich.index == 0 && slot.Kind == markdownedit.Paragraph {
				return gfx.EventResult{}, false
			}
			r := command.MergeBackwardIn([]byte(state.rich.source), sel, state.session.Current().Newline(), state.rich.commandSnapshot)
			if r.Err == nil && len(r.Patches) == 0 {
				return gfx.EventResult{}, false
			}
			return applyMarkdownCommandWithSelection(state, sel, r, false), true
		}
		if state.rich.index == 0 && slot.Depth == 0 {
			return gfx.EventResult{}, false
		}
		doc := state.session.Current()
		if !state.rich.typed && !slot.AfterListDeletion {
			r := command.MergeBackwardSlot([]byte(state.rich.source), sel, *slot, doc.Newline())
			if !r.UndoSlot {
				return applyMarkdownCommandWithSelection(state, sel, r, false), true
			}
			// Enter can be reversed immediately. A deleted list marker instead
			// leaves an ordinary editable gap, including after Redo.
			target, ok := doc.ViewTarget(false)
			v := target.Virtual
			if !ok || v == nil || target.Index != state.rich.index || v.Start != slot.Start || v.Kind != string(slot.Kind) {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
			}
			if target.BackspaceUndo {
				state.stepSourceHistory(vivaapp.TextUndo, false)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}, true
			}
			slot.AfterListDeletion = v.AfterListDeletion
			if !slot.AfterListDeletion {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
			}
		}
		if slot.Kind != markdownedit.Paragraph {
			return gfx.EventResult{}, false
		}
		r := command.CollapseEmptySlotIn([]byte(state.rich.source), sel, *slot, doc.Newline(), state.rich.commandSnapshot)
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
	}
	if state.rich.block.Kind == markdownedit.Paragraph && state.rich.revealState.active == nil && state.rich.index > 0 {
		if _, atomic := renderedAtomicRange(state, state.rich.index-1); atomic {
			if cardRes, selected := selectRenderedCard(state, state.rich.index-1); selected {
				return cardRes, true
			}
		}
	}
	return applyMarkdownCommandWithSelection(state, sel, command.MergeBackwardIn([]byte(state.rich.source), sel, state.session.Current().Newline(), state.rich.commandSnapshot), false), true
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
	if !state.rich.needsPlaceholder(&state.parsed) {
		nextRow++
	}
	src, nl := []byte(state.rich.source), state.session.Current().Newline()
	var r command.Result
	slot := state.rich.markdownCommandSlot()
	if slot != nil && slot.Kind != markdownedit.ListItem && nextRow < len(state.parsed.Blocks) && state.parsed.Blocks[nextRow].Start < slot.Start {
		nextRow++
	}
	if slot != nil && slot.Kind != markdownedit.ListItem && runes == 0 {
		r = command.CollapseEmptySlotForwardIn(src, sel, *slot, nl, state.rich.commandSnapshot)
	} else {
		r = command.MergeForwardIn(src, sel, nl, state.rich.commandSnapshot)
	}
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

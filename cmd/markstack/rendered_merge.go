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
	if !state.rich.needsPlaceholder(&state.parsed) {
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

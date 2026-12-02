package main

import (
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/workspace"
)

func (state *model) indentRenderedList(outdent bool) gfx.EventResult {
	if !renderedCommandIndent || !state.rich.active || state.rich.block.Kind != markdownedit.ListItem {
		return gfx.EventResult{}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if state.refuseComposingFormat() {
		return result
	}
	sel, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok {
		return result
	}
	dir := 1
	if outdent {
		dir = -1
	}
	return state.applyMarkdownCommand(sel, command.Indent([]byte(state.rich.source), sel, dir, state.session.Current().Newline()))
}

func shiftedSelection(selection text.Range, offset int) text.Range {
	return text.Range{Start: selection.Start + offset, End: selection.End + offset}
}

func (state *model) paintTaskMarkers(canvas *gfx.Canvas, palette colors, clip ui.Rect, x, y float32) {
	for _, task := range state.preview.taskMarkers {
		if state.rich.active && state.rich.index == task.index {
			if v := state.rich.markers; state.rich.markerTaskPrefix() && v != nil && len(v.layout.technical) > 0 {
				// Keep the existing checkbox action over the textual [ ] slot.
				a := v.layout.technicalCaret(canvas, v.projection.viewAt(state.rich.block.TaskStart), false)
				b := v.layout.technicalCaret(canvas, v.projection.viewAt(state.rich.block.TaskStart+3), true)
				canvas.HitWithOptions(taskChecks.At(task.index), ui.Rect{X: a.X, Y: a.Y, Width: max(12, b.X-a.X), Height: a.Height}, task.label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: task.checked})
				continue
			}
			if state.rich.reveal != nil && state.rich.reveal.prefix {
				continue
			}
		}
		layout := state.preview.blocks[task.index]
		indent := float32(state.parsed.Blocks[task.index].Level) * 20
		marker := ui.Rect{X: x + indent, Y: y + layout.top, Width: 24, Height: 26}
		if marker.Y+marker.Height <= clip.Y || marker.Y >= clip.Y+clip.Height {
			continue
		}
		canvas.Fill(marker, palette.background)
		glyph := "☐"
		if task.checked {
			glyph = "☑"
		}
		canvas.LabelCenter(glyph, marker, gfx.TextStyle{Size: 17, Color: palette.ink})
		canvas.HitWithOptions(taskChecks.At(task.index), marker, task.label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: task.checked})
	}
}

func (state *model) toggleTaskAt(index int) gfx.EventResult {
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || state.mode != renderedMode && state.mode != readMode {
		return gfx.EventResult{}
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	source := current.Text()
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: taskChecks.At(index)}
	var block markdownedit.Block
	renderedTasks(&state.parsed, markdownedit.Parse([]byte(source)), func(rendered int, candidate markdownedit.Block) {
		if rendered == index {
			block = candidate
		}
	})
	if !block.Task {
		return gfx.EventResult{}
	}
	next, err := markdownedit.ToggleTask([]byte(source), block)
	if err != nil {
		state.message = err.Error()
		return result
	}
	var selection text.Range
	keepSelection := state.rich.active && !state.rich.virtual && state.rich.index == index && state.rich.source == source
	if keepSelection {
		selection = directedCodeSelection(state.rich.input)
	}
	caret := utf8.RuneCountInString(source[:block.Start])
	target := shiftedSelection(selection, caret)
	position := block.TaskStart + 1
	patch := markdownedit.SourcePatch{Start: position, End: position + 1, Text: string(next[position : position+1])}
	if err := applyMarkdownPatch(current, patch, target, target); err != nil {
		state.message = err.Error()
		return result
	}
	state.message = ""
	if keepSelection {
		state.rich.source = current.Text()
		state.rich.block = markdownedit.Parse(next)[state.rich.sourceIndex]
		state.resetRenderedFormatHistory(source)
		result.Focus = richInputID
	} else {
		state.table, state.codeBlock = tableEditor{}, codeBlockEditor{}
		state.selection = renderedSelection{}
		history, offset := state.rich.renderedHistory, state.rich.appliedEdits+state.rich.sourceHistoryOffset
		if state.rich.documentID != current.ID || state.rich.source != source {
			history, offset = renderedHistory{}, 0
		}
		state.rich = renderedEditor{documentID: current.ID, source: current.Text(), renderedHistory: history, sourceHistoryOffset: offset + 1}
		state.rich.crossRedo, state.rich.structureRedo = nil, nil
		state.rich.trimHistory(current)
	}
	state.focusRequest = result.Focus
	return result
}

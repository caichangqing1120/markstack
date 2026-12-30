package main

import (
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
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
	sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
	if !ok {
		return result
	}
	dir := 1
	if outdent {
		dir = -1
	}
	return applyMarkdownCommandWithSelection(state, sel, command.Indent([]byte(state.rich.source), sel, dir, state.session.Current().Newline()), false)
}
func shiftedSelection(selection text.Range, offset int) text.Range {
	return text.Range{Start: selection.Start + offset, End: selection.End + offset}
}
func (state *model) paintTaskMarkers(canvas *gfx.Canvas, palette colors, clip ui.Rect, x, y float32) {
	for _, task := range state.preview.taskMarkers {
		if state.rich.active && state.rich.index == task.index {
			if v := state.rich.markers; state.rich.markerTaskPrefix() && v != nil && len(v.layout.technical) > 0 {
				// Keep the existing checkbox action over the textual [ ] slot.
				a := v.layout.technicalCaret(canvas, v.Projection.ViewAt(state.rich.block.TaskStart), false)
				b := v.layout.technicalCaret(canvas, v.Projection.ViewAt(state.rich.block.TaskStart+3), true)
				canvas.PushLayer(layerCardAction)
				canvas.HitWithOptions(taskChecks.At(task.index), ui.Rect{X: a.X, Y: a.Y, Width: max(12, b.X-a.X), Height: a.Height}, task.label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: task.checked})
				canvas.PopLayer()
				continue
			}
			if state.rich.revealState.active != nil && state.rich.revealState.active.Prefix {
				continue
			}
		}
		layout := state.preview.blocks[task.index]
		indent := max(float32(0), layout.inset) + float32(state.parsed.Blocks[task.index].Level)*20
		lineH := layout.lineHeight
		if lineH <= 0 {
			lineH = 26
		}
		marker := ui.Rect{X: x + indent, Y: y + layout.top, Width: 24, Height: max(24, lineH)}
		if marker.Y+marker.Height <= clip.Y || marker.Y >= clip.Y+clip.Height {
			continue
		}
		fillBg := palette.background
		if state.preview.appearance.palette.background.Alpha > 0 {
			fillBg = state.preview.appearance.palette.background
		}
		canvas.Fill(marker, fillBg)
		id := taskChecks.At(task.index)
		const boxSize = float32(16)
		box := ui.Rect{
			X:      marker.X + (marker.Width-boxSize)/2,
			Y:      marker.Y + (lineH-boxSize)/2,
			Width:  boxSize,
			Height: boxSize,
		}
		paintTaskCheckboxBadge(canvas, box, task.checked, canvas.Hovered() == id, palette)
		if canvas.FocusVisible() == id {
			canvas.RoundedBorder(box.Inset(gfx.All(-2)), 6.5, 1.5, palette.accent, ui.Color{})
		}
		canvas.HitWithOptions(id, marker, task.label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: task.checked})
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
	markdownview.VisitTasks(&state.parsed, markdownedit.Parse([]byte(source)), func(rendered int, candidate markdownedit.Block) {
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
	if keepSelection {
		if sourceSelection, ok := state.markdownCommandSelection(vivaapp.TextEvent{}); ok {
			target = editing.SourceRuneRange(source, sourceSelection)
		}
	}
	state.rememberCurrentView(true)
	position := block.TaskStart + 1
	patch := markdownedit.SourcePatch{Start: position, End: position + 1, Text: string(next[position : position+1])}
	if err := applyMarkdownPatch(current, patch, target, target); err != nil {
		state.message = err.Error()
		return result
	}
	state.message = ""
	state.parseEditableMarkdown(current.Text())
	state.preview.layoutKey = previewLayoutKey{}
	if keepSelection {
		state.rich.source = current.Text()
		state.rich.block = markdownedit.Parse(next)[state.rich.sourceIndex]
		state.resetRenderedFormatHistory(source, false)
		result.Focus = richInputID
	} else {
		state.table, state.codeBlock = tableEditor{}, codeBlockEditor{}
		state.selection = renderedSelection{}
		state.rich = renderedEditor{documentID: current.ID, source: current.Text()}
	}
	state.focusRequest = result.Focus
	return result
}

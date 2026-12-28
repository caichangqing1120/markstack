package main

import (
	"markstack/internal/desktopintegration"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (r commandRegistry) canSave() bool {
	current := r.state.session.Current()
	return current != nil && !current.ReadOnly()
}

func (r commandRegistry) canExport() bool {
	current := r.state.session.Current()
	return current != nil && !current.ReadOnly() && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind)
}

func (r commandRegistry) canFormat() bool {
	return r.state.canFormatMarkdown()
}

func (r commandRegistry) canColorSelection() bool {
	_, _, ok := selectionColorSourceSelection(r.state)
	return ok
}

func (r commandRegistry) canEditTable() bool {
	if _, ok := r.state.csvBinding(r.state.session.Current()); ok {
		return r.state.table.active && r.state.mode == renderedMode
	}
	if !r.state.canFormatMarkdown() {
		return false
	}
	_, _, ok := r.formatTableCell(r.state.formatContext())
	return ok
}

func (r commandRegistry) canUseViewMode(mode viewMode) bool {
	current := r.state.session.Current()
	return mode == editMode || current != nil && !current.ReadOnly() && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind && mode != splitMode)
}

func (r commandRegistry) toggleSplitMode() {
	if r.state.mode == splitMode {
		if r.canUseViewMode(renderedMode) {
			r.setViewMode(renderedMode)
		} else {
			r.setViewMode(editMode)
		}
		return
	}
	r.setViewMode(splitMode)
}

func (r commandRegistry) setViewMode(mode viewMode) {
	state := r.state
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		state.focusRequest = focus
		return
	}
	if !r.canUseViewMode(mode) || !(activeSurfaceController{state: state}).FlushDraft() {
		return
	}
	if mode == splitMode && state.panels.refPane.open {
		state.panels.refPane.restoreSplit = false
		state.closeReferencePane()
	}
	state.sourceLocation.clearIfClean(&state.sourceLocation)
	if state.mode != mode {
		(activeSurfaceController{state: state}).DeactivateAll()
	}
	if state.mode != mode {
		state.viewport.Stop()
		if state.aux.diag != nil {
			state.aux.diag.IncModeSwitch()
		}
	}
	if mode == editMode {
		if _, ok := state.csvBinding(state.session.Current()); ok {
			state.switchCSVTableBackToRaw()
			return
		}
	}
	if state.mode == editMode && mode != editMode {
		// Leaving source mode any other way ends the Typora round trip.
		state.chrome.view.ForgetSourceReturn(state.session.Current())
	}
	if mode == readMode && state.mode != readMode {
		state.chrome.view.ModeBeforeLock = state.mode
		state.chrome.view.HasModeBeforeLock = true
	}
	state.mode = mode
	if current := state.session.Current(); current != nil && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind) && !current.ReadOnly() {
		state.chrome.view.PreferredMarkdownMode = mode
		state.chrome.view.HasPreferredMarkdownMode = true
		state.chrome.view.ForcedSourceMode = false
	}
	if mode != readMode {
		state.reading.Selection.Clear()
		state.reading.Dragging = false
	}
	state.chrome.view.FontWheelDelta = 0
	if mode == editMode || mode == splitMode {
		state.deferEditingFocus()
	}
}

func (r commandRegistry) toggleReadMode() {
	mode := readMode
	if r.state.mode == readMode {
		mode = renderedMode
		if r.state.chrome.view.HasModeBeforeLock && r.canUseViewMode(r.state.chrome.view.ModeBeforeLock) {
			mode = r.state.chrome.view.ModeBeforeLock
		}
	}
	r.setViewMode(mode)
}

func (r commandRegistry) changeFormatPreference(update func(*session.Preferences)) {
	next := r.state.preferences
	update(&next)
	r.state.changeSettings(next)
}

func (r commandRegistry) setReadingTheme(themeKey string) {
	r.changeFormatPreference(func(next *session.Preferences) { next.ReadingTheme = themeKey })
}

func (r commandRegistry) setRichCopyTheme(styleKey string) {
	r.changeFormatPreference(func(next *session.Preferences) { next.RichCopyTheme = styleKey })
}

func (r commandRegistry) togglePDFTOC() {
	r.changeFormatPreference(func(next *session.Preferences) { next.HidePDFTOC = !next.HidePDFTOC })
}

func (r commandRegistry) disableGhostText() {
	r.changeFormatPreference(func(next *session.Preferences) {
		next.Labs.GhostText = false
		next.AIGhostText = false
	})
	r.state.aiCtrl().clearAIGhost()
}

func (r commandRegistry) registerFileAssociations() {
	if err := desktopintegration.RegisterOSFileAssociations(); err != nil {
		message := r.state.local("文件关联失败：", "Association failed: ") + err.Error()
		r.state.showToast(message, message)
		return
	}
	r.state.showToast("已注册当前用户 .md / .csv 打开方式", "Registered .md / .csv file associations")
}

func (r commandRegistry) formatTableCell(context formatContext) (row, column int, ok bool) {
	state := r.state
	if context.block.Kind != markdownedit.Table || !markdownedit.CanEditTable([]byte(context.source), context.block) {
		return 0, 0, false
	}
	if state.mode == renderedMode && state.table.active {
		return state.table.row, state.table.column, state.table.structured
	}
	start := markdownedit.FormatLineStart(context.source, context.caret)
	for _, cell := range context.block.Cells {
		if cell.Start < start || cell.Start > markdownedit.FormatLineEnd(context.source, start) {
			continue
		}
		if cell.Start > context.caret {
			if cell.Column == 0 {
				return cell.Row, 0, true
			}
			break
		}
		row, column = cell.Row, cell.Column
	}
	return row, column, true
}

func (r commandRegistry) runFormatTableAction(action markdownedit.TableAction) {
	state := r.state
	if _, ok := state.csvBinding(state.session.Current()); ok {
		state.focusRequest = applyTableAction(state, action, false).Focus
		return
	}
	if !state.canFormatMarkdown() || state.refuseComposingFormat() {
		return
	}
	if state.mode == renderedMode && state.table.active {
		state.focusRequest = applyTableAction(state, action, false).Focus
		return
	}
	context := state.formatContext()
	row, column, ok := r.formatTableCell(context)
	if !ok {
		return
	}
	patch, err := markdownedit.PatchTable([]byte(context.source), context.block, row, column, action)
	if err != nil {
		state.message = err.Error()
		return
	}
	caret := patch.Cell.Start
	if patch.Text == "" {
		caret = patch.Start
	}
	state.commitFormat(context, patch.Start, patch.End, patch.Text, caret, patch.Start, "", -1)
}

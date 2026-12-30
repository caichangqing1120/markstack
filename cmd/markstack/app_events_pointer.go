package main

import (
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (state *model) onPointer(event gfx.PointerEvent) (res gfx.EventResult) {
	defer state.runtime.enterUI()()
	if event.Kind == gfx.PointerDown {
		state.selection.drag = nil
		if event.Target == tableInputID {
			state.table.selectionAxis = tableSelectionNone
		}
	}
	if event.Kind == gfx.PointerUp {
		defer func() { state.selection.drag = nil }()
	}
	if p := &state.chrome.formatMenu.list; p.Sheet != nil && event.Kind == gfx.PointerMove {
		i, ok := event.Target.In(listStyleCards)
		if !ok {
			i = -1
		}
		p.Hover(i)
	}
	if state.table.reorder != nil || event.Target == tableRowGripID || event.Target == tableColumnGripID {
		if result := onTableReorderPointer(state, event); result.Handled {
			return result
		}
	}
	// Native caret placement calls SetSelection, which commits marked text.
	// Leave the composing editor's selection to the IME until commit or cancel.
	if (event.Kind == gfx.PointerDown || event.Kind == gfx.PointerUp) && !event.Target.IsZero() && event.Target == state.pendingCompositionFocus() {
		return gfx.EventResult{Handled: true, Focus: event.Target}
	}
	if loc := propertySidebar(state); loc != nil {
		return loc.codeView.Pointer(event)
	}
	if loc := state.sourceLocation; loc != nil && loc.rect.Width > 0 && (event.Target == blockDrawerInputID || event.Target == blockDrawerScrollID) {
		return loc.codeView.Pointer(event)
	}
	if state.panels.publication.open {
		return gfx.EventResult{}
	}
	if result := state.outlinePanel.onDragPointer(state, event); result.Handled {
		return result
	}
	if event.Kind == gfx.PointerUp {
		defer func() { state.table.selectionDrag, state.selection.tableDrag = nil, nil }()
		peek := &state.outlinePanel.peek
		if peek.longPress && !peek.pressing.IsZero() {
			peek.blocked, peek.pressing, peek.longPress = peek.hovered, gfx.ID{}, false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: state}).activeEditorFocus()}
		}
	}
	wokeQuiet := false
	if state.chrome.titleHint.update(event, state.tree.singleDocTitleRect) {
		state.invalidator.Invalidate()
		res.Repaint = true
	}
	if event.Kind == gfx.PointerMove || event.Kind == gfx.PointerDown {
		state.chrome.view.LastChromeWake = time.Now()
		if state.chrome.view.QuietChrome {
			state.chrome.view.QuietChrome = false
			state.invalidator.Invalidate()
			wokeQuiet = true
		}
	}
	defer func() {
		if wokeQuiet && !res.Repaint {
			res.Repaint = true
		}
	}()
	if event.Kind == gfx.PointerDown {
		state.viewport.Stop()
		state.lastPointerModifiers = event.Modifiers
	}
	if result, handled := onSelectionColorPointer(state, event); handled {
		return result
	}
	if onImageToolbarPointer(state, event) {
		defer func() { res.Repaint = true }()
	}
	if _, toolbar := event.Target.In(imageToolbarButtons); toolbar {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary && !modalBlockingFileContext(state) {
		pt := ui.Point{X: event.X, Y: event.Y}
		if !state.showTabBar() && len(state.session.Tabs) > 0 &&
			contains(state.tree.singleDocTitleRect, pt) {
			if focus := state.pendingCompositionFocus(); !focus.IsZero() {
				return gfx.EventResult{Handled: true, Focus: focus}
			}
			dismissOtherPopoversForFileContext(state)
			state.tree.dismissMenu()
			state.chrome.fileMenuScroll = components.MenuScroll{}
			state.chrome.docTitleMenuOpen = true
			if state.chrome.docTitleMenuAnchor.Width <= 0 {
				state.chrome.docTitleMenuAnchor = state.tree.singleDocTitleRect
			}
			state.invalidator.Invalidate()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if state.chrome.docTitleMenuOpen {
			state.chrome.docTitleMenuOpen = false
			state.invalidator.Invalidate()
		}
		if state.chrome.inPaperTOCPopover {
			state.chrome.inPaperTOCPopover = false
			state.invalidator.Invalidate()
		}
	}
	if result, handled := state.panels.onVaultGraphPointer(event); handled {
		return result
	}
	if result, handled := state.onGutterPointer(event); handled {
		return result
	}
	if result := state.onHoverPreviewPointer(event); result.Handled || result.Repaint {
		return result
	}
	if result := state.aiCtrl().onAISwitcherPointer(event); result.Handled {
		return result
	}
	if result := state.aiCtrl().onAIChatTextPointer(event); result.Handled {
		return result
	}
	if state.ai.selectionMenu && event.Kind == gfx.PointerDown && event.Target != selectionFormatButtons.At(len(selectionFormatOptions)) {
		if _, action := event.Target.In(aiSelectionActionIDs); !action {
			state.ai.selectionMenu = false
			state.invalidator.Invalidate()
		}
	}
	if event.Kind == gfx.PointerDown && contains(state.proposals.rect, ui.Point{X: event.X, Y: event.Y}) && state.aiCtrl().proposalCardVisible() {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
	}
	if result := handleFileContextPointer(state, event); result.Handled {
		return result
	}
	if result := state.onRenderedContextPointer(event); result.Handled {
		return result
	}
	if event.Kind == gfx.PointerDown && event.Target != richInputID {
		state.scrollFocus.Cancel()
	}
	if state.palette.query != nil {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown && (event.Target == emptySidebarOpenID || (state.showTabBar() && contains(state.chrome.tabBarRect, ui.Point{X: event.X, Y: event.Y}))) {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
	}
	if state.media.manager.open || state.persistence.diskWatch.confirm != nil {
		return gfx.EventResult{}
	}
	if (event.Target == diskReloadID || event.Target == diskIgnoreID || event.Target == diskSaveAsID) && event.Kind == gfx.PointerDown {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Focus: focus}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonMiddle && !modalBlockingFileContext(state) && !state.chrome.fileMenuOpen && state.chrome.formatMenu.trigger.IsZero() && !state.tree.itemMenu.open {
		tabIdx := -1
		if idx, ok := event.Target.In(tabRows); ok {
			tabIdx = idx
		} else if idx, ok := event.Target.In(tabClose); ok {
			tabIdx = idx
		}
		if tabIdx >= 0 && tabIdx < len(state.session.Tabs) {
			if state.prepareDocumentNavigation() {
				state.session.RequestClose(tabIdx)
				state.resetDocumentView()
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		state.linkPress = ""
		state.chrome.confirmationPress = nil
		switch event.Target {
		case cancelConfirmID, discardConfirmID, saveConfirmID:
			state.chrome.confirmationPress = state.chrome.confirmationShown
			state.chrome.confirmationButton = event.Target
		}
	}
	if state.settingsOpen {
		return state.settings.scrollPointer(event)
	}
	if state.media.imageInspector.open {
		return state.media.imageInspector.onPointer(event)
	}
	if result := onSlashGridPointer(state, event); result.Handled {
		return result
	}
	if state.slash.documentID != 0 && event.Kind == gfx.PointerDown {
		_, item := event.Target.In(slashItems)
		_, size := event.Target.In(slashSize)
		if item || size {
			return gfx.EventResult{Focus: richInputID}
		}
		if event.Target != richInputID {
			state.slash = slashMenu{}
		}
	}
	if focus := state.confirmationCompositionFocus(); focus != (gfx.ID{}) {
		return gfx.EventResult{Focus: focus}
	}
	if result := state.onCodeLanguagePointer(event); result.Handled {
		return result
	}
	if focus := (overlayDispatcher{state: state}).fileMenuCompositionFocus(event.Target); focus != (gfx.ID{}) {
		return gfx.EventResult{Focus: focus}
	}
	if focus := state.formatControlCompositionFocus(event.Target); focus != (gfx.ID{}) {
		return gfx.EventResult{Focus: focus}
	}
	if result := state.onHTMLPointer(event); result.Handled || !result.Focus.IsZero() {
		return result
	}
	if event.Kind == gfx.PointerDown && state.panels.refPane.open && contains(state.panels.refPane.rect, ui.Point{X: event.X, Y: event.Y}) {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
	}
	if result := state.panels.refPane.pointer(state, event); result.Handled {
		return result
	}
	if result := state.onReadingSelectionPointer(event); result.Handled {
		return result
	}
	if result := state.onPanePointer(event); result.Handled {
		return result
	}
	if result := state.onTechnicalViewportPointer(event); result.Handled {
		return result
	}
	if result := onEditorBlankChromePointer(state, event); result.Handled {
		return result
	}
	if result := state.onRenderedTextDrag(event); result.Handled {
		return result
	}
	if result := onTableSelectionPointer(state, event); result.Handled {
		return result
	}
	if event.Target == sourceScrollbarID || event.Target == sourceHorizontalScrollbarID || state.sourceScrollbarDrag {
		result := state.source.Pointer(event)
		if event.Kind == gfx.PointerDown && result.Handled {
			state.sourceScrollbarDrag = true
		} else if event.Kind == gfx.PointerUp {
			state.sourceScrollbarDrag = false
		}
		return result
	}
	if result := state.table.onTableMenuScrollPointer(event); result.Handled {
		return result
	}
	if state.session.Pending() != nil || event.Button != gfx.PointerButtonPrimary {
		return gfx.EventResult{}
	}
	if !state.chrome.fileMenuOpen && !state.persistence.recentOpen && state.tree.fileAction != fileActionTrashConfirm {
		if result := state.onMarkdownLinkPointer(event); result.Handled {
			return result
		}
	}
	if result := onTableControlPointer(state, event); result.Handled || !result.Focus.IsZero() {
		return result
	}
	if event.Kind == gfx.PointerDown && event.Target == richInputID && state.rich.active {
		if state.rich.revealState.live == nil && !state.rich.richComposing() {
			if span, rawCaret, ok := state.rich.liveMarkerHit(ui.Point{X: event.X, Y: event.Y}); ok {
				if (activeSurfaceController{state: state}).enterLiveSpan(span, rawCaret) {
					return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
				}
			}
		}
		state.rich.caretState.dragAnchorX, state.rich.caretState.dragAnchorY, state.rich.caretState.placeDragAnchor = event.X, event.Y, true
		return gfx.EventResult{}
	}
	if event.Kind != gfx.PointerUp {
		return gfx.EventResult{}
	}
	if index, ok := event.Target.In(taskChecks); ok {
		return state.toggleTaskAt(index)
	}
	if isLinkAction(event.Target) {
		runInlineLinkAction(state, event.Target)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if result := state.onCodeControl(event.Target); result.Handled {
		return result
	}
	if index, ok := event.Target.In(technicalPreviewRows); ok {
		return state.activateTechnicalPreview(index)
	}
	closedHeadingMenu := false
	if state.chrome.formatMenu.trigger == formatHeadingTriggerID && event.Target != formatHeadingTriggerID {
		_, level := event.Target.In(headingLevels)
		_, block := event.Target.In(blockFormats)
		if !level && !block && event.Target != paragraphItems.At(7) && event.Target != paragraphItems.At(8) {
			state.chrome.formatMenu = markdownMenu{}
			closedHeadingMenu = true
		}
	}
	if state.chrome.headingMenuOpen && event.Target != headingMenuID {
		_, headingOption := event.Target.In(headingLevels)
		_, blockOption := event.Target.In(blockFormats)
		if !headingOption && !blockOption {
			state.chrome.headingMenuOpen = false
			closedHeadingMenu = true
		}
	}
	if closedHeadingMenu && (event.Target == renderedTrailingID || contains(state.chrome.formatBarRect, ui.Point{X: event.X, Y: event.Y})) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Target == renderedTrailingID {
		if (overlayDispatcher{state: state}).inlineOverlayActive() {
			return gfx.EventResult{}
		}
		return state.activateDocumentEnd()
	}
	if event.Target == richInputID && state.rich.active {
		if index := state.preview.rowAt(event.Y, state.previewRect.Y+previewTopInset-state.previewScroll); index >= 0 && (index != state.rich.index || state.rich.needsPlaceholder(&state.parsed)) {
			state.rich.input.MoveTo(state.rich.caretState.dragAnchor, false)
			return state.selectRenderedAt(index, event.X, event.Y)
		}
	}
	if event.Target == newFileID {
		return state.newDocument()
	}
	if (event.Modifiers|state.lastPointerModifiers)&gfx.ModifierAlt != 0 {
		for _, group := range []gfx.Scope{outlineRows, inPaperTOCRows, inPaperTOCPopRows} {
			if index, ok := event.Target.In(group); ok && index >= 0 && index < len(state.outlines) {
				state.referenceDocument(state.session.Current(), state.outlines[index].Start)
				state.chrome.inPaperTOCPopover = false
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
			}
		}
	}
	if index, ok := event.Target.In(outlineRows); ok && state.navigateOutline(index) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: state}).activeEditorFocus()}
	}
	if index, ok := event.Target.In(inPaperTOCRows); ok && state.navigateOutline(index) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: state}).activeEditorFocus()}
	}
	if index, ok := event.Target.In(inPaperTOCPopRows); ok && state.navigateOutline(index) {
		state.chrome.inPaperTOCPopover = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: state}).activeEditorFocus()}
	}
	// Whitespace belongs to the nearer row, but never extend a hit across
	// cards, over an overlay, or into the separate reference pane.
	if event.Target.IsZero() && event.Button == gfx.PointerButtonPrimary && state.mode == renderedMode && !closedHeadingMenu && !hasBlockingOverlay(state) && !(overlayDispatcher{state: state}).inlineOverlayActive() && contains(state.previewRect, ui.Point{X: event.X, Y: event.Y}) {
		left, width := state.markdownColumn(state.previewRect)
		if event.X >= left && event.X < left+width {
			if at, ok := state.preview.proseGap(event.Y - state.previewRect.Y - previewTopInset + state.previewScroll); ok {
				event.Target = renderedRows.At(at)
			}
		}
	}
	if index, ok := event.Target.In(renderedRows); ok {
		if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		if event.Modifiers&gfx.ModifierShift != 0 && state.rich.active {
			return state.selectRenderedAt(index, event.X, event.Y)
		}
		result := state.activateRendered(index)
		if state.rich.active {
			state.rich.clickX, state.rich.clickY, state.rich.placeCaret = event.X, event.Y, true
		}
		return result
	}
	if index, ok := event.Target.In(renderedTableCells); ok {
		drag := state.table.selectionDrag
		result := activateTableCell(state, index)
		cell := &state.table
		if drag != nil && !drag.active && result.Focus == tableInputID && cell.active && drag.documentID == cell.documentID && drag.source == cell.source && drag.index == cell.renderedIndex && drag.anchor.Row == cell.row && drag.anchor.Column == cell.column {
			if at := drag.anchor.Offset; at >= 0 && at <= len(cell.cell.Visible) {
				cell.input.MoveTo(utf8.RuneCountInString(cell.cell.Visible[:at]), false)
			}
		}
		return result
	}
	if event.Target.IsZero() && state.mode == renderedMode && state.codeBlock.active && !state.codeBlock.codeBlockComposing() &&
		contains(state.previewRect, ui.Point{X: event.X, Y: event.Y}) && !contains(state.codeBlock.cardRect, ui.Point{X: event.X, Y: event.Y}) &&
		!(overlayDispatcher{state: state}).inlineOverlayActive() && !closedHeadingMenu {
		return state.exitCodeBlockToParagraph()
	}
	return gfx.EventResult{Repaint: closedHeadingMenu}
}

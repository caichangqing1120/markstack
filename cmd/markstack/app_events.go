package main

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/richedit"
	"markstack/internal/workspace"
	"strings"
	"time"
	"unicode/utf8"
)

func isDocumentEditorTarget(target gfx.ID) bool {
	return target == sourceID || target == richInputID || target == codeInputID || target == tableInputID || target == htmlInputID
}

func isPlainTypingKeyEvent(event gfx.KeyEvent) bool {
	if event.Release || event.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl|gfx.ModifierAlt) != 0 {
		return false
	}
	switch event.Key {
	case gfx.KeyEscape, gfx.KeyTab, gfx.KeyUp, gfx.KeyDown, gfx.KeyLeft, gfx.KeyRight,
		gfx.KeyHome, gfx.KeyEnd, gfx.KeyPageUp, gfx.KeyPageDown:
		return false
	}
	if event.Key >= gfx.KeyF1 && event.Key <= gfx.KeyF12 {
		return false
	}
	return event.Text != "" || event.Key == gfx.KeyBackspace || event.Key == gfx.KeyDelete ||
		event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace
}

// eventRouter organizes non-overlay document control and editor keyboard
// routing without expanding the *model method surface.
type eventRouter struct {
	state *model
}

func (state *model) onKey(event gfx.KeyEvent) gfx.EventResult {
	defer state.runtime.enterUI()()
	if state.table.reorder != nil && !event.Release {
		state.table.reorder = nil
		if event.Key == gfx.KeyEscape {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
		}
	}
	if state.outlinePanel.drag != nil && !event.Release && event.Key == gfx.KeyEscape {
		if state.outlinePanel.cancelDrag(true) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if !event.Release {
		state.stopPreviewGlide()
	}
	if hasBlockingOverlay(state) {
		state.chrome.quietChrome = false
	} else if !event.Release && event.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl|gfx.ModifierAlt) != 0 {
		state.chrome.quietChrome = false
		state.chrome.lastChromeWake = time.Now()
	} else if state.mode != readMode && isDocumentEditorTarget(event.Target) && isPlainTypingKeyEvent(event) {
		state.chrome.quietChrome = true
	}
	overlays := overlayDispatcher{state: state}
	if result := state.aiCtrl().onAIChatTextKey(event); result.Handled {
		return result
	}
	if result, handled := overlays.dispatchKey(event); handled {
		return result
	}
	if result, handled := overlays.dispatchGlobalShortcut(event); handled {
		return result
	}
	if result, handled := overlays.dispatchInlineControlKey(event); handled {
		return result
	}
	router := eventRouter{state: state}
	if result, handled := router.dispatchDocumentControlKey(event); handled {
		return result
	}
	return router.dispatchEditorKey(event)
}

func (r eventRouter) activeEditorFocus() gfx.ID {
	s := r.state
	switch {
	case s.mode == editMode:
		return sourceID
	case s.rich.active:
		return richInputID
	case s.codeBlock.active:
		return codeInputID
	case s.table.active:
		return tableInputID
	default:
		return gfx.ID{}
	}
}

func (r eventRouter) dispatchDocumentControlKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := r.state
	if result, ok := onSectionKey(s, event); ok {
		return result, true
	}
	activate := !event.Release && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace)
	if isLinkAction(event.Target) && activate {
		runInlineLinkAction(s, event.Target)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: s.focusRequest}, true
	}
	if _, ok := event.Target.In(codeCopyButtons); ok && activate {
		return s.onCodeControl(event.Target), true
	}
	if event.Target == newFileID && activate {
		return s.newDocument(), true
	}
	if index, ok := event.Target.In(outlineRows); ok && activate && s.navigateOutline(index) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: r.activeEditorFocus()}, true
	}
	if index, ok := event.Target.In(inPaperTOCRows); ok && activate && s.navigateOutline(index) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: r.activeEditorFocus()}, true
	}
	if index, ok := event.Target.In(inPaperTOCPopRows); ok && activate && s.navigateOutline(index) {
		s.chrome.inPaperTOCPopover = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: r.activeEditorFocus()}, true
	}
	if index, ok := event.Target.In(renderedRows); ok && activate {
		if event.Key == gfx.KeySpace {
			if result, selected := selectRenderedCard(s, index); selected {
				return result, true
			}
		}
		return s.activateRendered(index), true
	}
	if index, ok := event.Target.In(technicalPreviewRows); ok && activate {
		if event.Key == gfx.KeySpace {
			if result, selected := selectRenderedCard(s, index); selected {
				return result, true
			}
		}
		return s.activateTechnicalPreview(index), true
	}
	if result := onTableControlKey(s, event); result.Handled {
		return result, true
	}
	if index, ok := event.Target.In(taskChecks); ok && activate {
		return s.toggleTaskAt(index), true
	}
	if result := s.onCodeLanguageKey(event); result.Handled {
		return result, true
	}
	if activate {
		if result := s.onCodeControl(event.Target); result.Handled {
			return result, true
		}
	}
	if flat, ok := event.Target.In(htmlImages); ok && activate {
		for _, b := range s.html.parsed.Blocks {
			if flat < len(b.Leaves) {
				l := b.Leaves[flat]
				s.html.selectHTMLCard(l.Start, l.End)
				return s.openHTMLAtomicInterior(), true
			}
			flat -= len(b.Leaves)
		}
	}
	if index, ok := event.Target.In(htmlLeafRows); ok && activate {
		return s.activateHTMLLeaf(index), true
	}
	if index, ok := event.Target.In(htmlBlocks); ok && activate {
		return s.html.selectHTMLBlock(index), true
	}
	return gfx.EventResult{}, false
}

func (r eventRouter) dispatchEditorKey(event gfx.KeyEvent) gfx.EventResult {
	if result, handled := r.dispatchRenderedSelectionKey(event); handled {
		return result
	}
	if result, handled := r.dispatchCodeBlockKey(event); handled {
		return result
	}
	if result, handled := r.dispatchBlockDrawerKey(event); handled {
		return result
	}
	if result, handled := r.dispatchSourceComposingTab(event); handled {
		return result
	}
	if result, handled := r.dispatchRichInputKey(event); handled {
		return result
	}
	if result, handled := r.dispatchTableInputKey(event); handled {
		return result
	}
	if result, handled := r.dispatchHTMLInputKey(event); handled {
		return result
	}
	return r.dispatchSourceInputKey(event)
}

func (r eventRouter) dispatchRenderedSelectionKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := r.state
	if result := onTableTextSelectionKey(s, event); result.Handled {
		return result, true
	}
	if event.Target == renderedSelectionID && s.selection.active && !event.Release {
		if (event.Key == gfx.KeyBackspace || event.Key == gfx.KeyDelete) && (event.Modifiers == 0 || event.Modifiers == primaryModifier()) {
			return s.applyRenderedSelectionCommand("", false), true
		}
		if event.Key == gfx.KeyEnter && event.Modifiers == 0 {
			return s.applyRenderedSelectionCommand("", true), true
		}
	}
	if event.Target == renderedSelectionID && s.selection.active && !event.Release &&
		((event.Modifiers == primaryModifier() && (event.Text == "z" || event.Text == "y")) ||
			(event.Modifiers == primaryModifier()|gfx.ModifierShift && strings.EqualFold(event.Text, "z"))) {
		command := app.TextUndo
		if event.Text == "y" || event.Modifiers&gfx.ModifierShift != 0 {
			command = app.TextRedo
		}
		s.stepSourceHistory(command, false)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: s.focusRequest}, true
	}
	if result := s.moveAtomicSelectionBoundary(event); result.Handled {
		return result, true
	}
	if event.Target == renderedSelectionID && event.Key == gfx.KeyEscape && s.selection.active {
		return s.collapseRenderedSelection(), true
	}
	if event.Target == renderedSelectionID && s.selection.active && event.Modifiers&gfx.ModifierShift != 0 {
		index := s.selection.extentIndex
		switch event.Key {
		case gfx.KeyUp:
			if s.selection.anchorVirtual != nil && index == s.selection.anchorIndex {
				return s.collapseRenderedSelection(), true
			}
			return s.extendRenderedSelection(index - 1), true
		case gfx.KeyDown:
			if s.selection.anchorVirtual != nil && index == s.selection.anchorIndex-1 {
				return s.collapseRenderedSelection(), true
			}
			return s.extendRenderedSelection(index + 1), true
		}
	}
	return gfx.EventResult{}, false
}

func (r eventRouter) dispatchCodeBlockKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := r.state
	if event.Target == codeInputID && s.codeBlock.active && event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && s.codeBlock.codeBlockComposing() {
		return gfx.EventResult{Handled: true, Focus: codeInputID}, true
	}
	if event.Target != codeInputID || !s.codeBlock.active || s.codeBlock.input == nil || s.codeBlock.codeBlockComposing() || event.Release {
		return gfx.EventResult{}, false
	}
	input := s.codeBlock.input
	value := input.String()
	if event.Key == gfx.KeyEscape && s.hasCardDraft() {
		s.discardCardDraft()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}, true
	}
	caret := byteOffsetOfRune(value, input.Caret())
	if (event.Key == gfx.KeyBackspace || event.Key == gfx.KeyDelete) && (event.Modifiers == 0 || event.Modifiers == primaryModifier()) {
		if result := s.deleteCodeBlockOnDelete(); result.Handled {
			return result, true
		}
	}
	if result := s.moveCodeBlockBoundary(event); result.Handled {
		return result, true
	}
	movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
	if movement != components.TextareaMoveNone {
		offset := s.codeBlock.view.Move(value, caret, movement)
		input.MoveTo(utf8.RuneCountInString(value[:offset]), extend)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}, true
	}
	return gfx.EventResult{}, false
}

func isBlockDrawerTarget(target gfx.ID) bool {
	return target == blockDrawerInputID ||
		target == blockDrawerScrollID ||
		target == sourceLocationApplyID ||
		target == sourceLocationOpenID ||
		target == sourceLocationCloseID ||
		target == sourceLocationDiscardID ||
		target == sourceLocationCopyDraftID
}

func (r eventRouter) dispatchBlockDrawerKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := r.state
	loc := s.sourceLocation
	if loc == nil || loc.rect.Width == 0 || !isBlockDrawerTarget(event.Target) {
		return gfx.EventResult{}, false
	}
	if event.Key == gfx.KeyEscape && !event.Release {
		if loc.editor != nil {
			if _, composing := loc.editor.Composition(); composing {
				return gfx.EventResult{}, false
			}
		}
		if loc.dismissDrawer(s) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: s.focusRequest}, true
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: blockDrawerInputID}, true
	}
	if event.Target == blockDrawerInputID && event.Key == gfx.KeyEnter && event.Modifiers&primaryModifier() != 0 && !event.Release {
		if s.applyBlockSourceDrawer() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}, true
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: blockDrawerInputID}, true
	}
	return gfx.EventResult{}, false
}

func (r eventRouter) dispatchSourceComposingTab(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := r.state
	if event.Target != sourceID || event.Key != gfx.KeyTab || event.Modifiers&^gfx.ModifierShift != 0 || !s.canFormatMarkdown() || (s.mode != editMode && s.mode != splitMode) || s.pendingFormatCompositionFocus() != sourceID {
		return gfx.EventResult{}, false
	}
	current := s.session.Current()
	source := current.Text()
	caret := byteOffsetOfRune(source, current.Editor.Caret())
	_, prefix, _ := splitFormatPrefix(source[formatLineStart(source, caret):formatLineEnd(source, caret)])
	if prefix != "" && formatHeadingLevel(prefix) == 0 && prefix[0] != '>' {
		if s.refuseComposingFormat() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: s.focusRequest}, true
		}
	}
	return gfx.EventResult{}, false
}

func (r eventRouter) dispatchRichInputKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := r.state
	if event.Target != richInputID || s.mode != renderedMode {
		return gfx.EventResult{}, false
	}
	if s.rich.revealState.live != nil {
		if !s.rich.richComposing() {
			switch event.Key {
			case gfx.KeyEscape:
				if !event.Release {
					(activeSurfaceController{state: s}).cancelLiveSpan()
					return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
				}
			case gfx.KeyEnter:
				if !event.Release {
					(activeSurfaceController{state: s}).commitLiveSpan(false)
					return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
				}
			}
		}
	} else if event.Key == gfx.KeyEnter && event.Modifiers == gfx.ModifierAlt && !event.Release && !s.rich.richComposing() {
		if (activeSurfaceController{state: s}).enterLiveSpanAtCaret() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
		}
	}
	if event.Key == gfx.KeyEscape && !s.rich.richComposing() && s.hasCardDraft() {
		s.discardCardDraft()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
	}
	if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && s.rich.richComposing() {
		if result := s.indentRenderedList(event.Modifiers&gfx.ModifierShift != 0); result.Handled {
			return result, true
		}
	}
	if event.Key == gfx.KeyEnter {
		if result := s.enterM2Marker(); result.Handled {
			return result, true
		}
		return s.insertRenderedNewline(), true
	}
	if s.rich.moveVisualEdge(event) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
	}
	if s.rich.moveVisualRow(event.Key, event.Modifiers&gfx.ModifierShift != 0) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
	}
	if !event.Release && event.Modifiers == 0 {
		if result, handled := s.moveRichHorizontalBoundary(event.Key); handled {
			return result, true
		}
	}
	index := s.rich.index
	switch event.Key {
	case gfx.KeyUp:
		index--
	case gfx.KeyDown:
		if !s.virtualParagraphNeedsPlaceholder() {
			index++
		}
	default:
		return gfx.EventResult{}, true
	}
	if event.Modifiers&gfx.ModifierShift != 0 {
		return s.selectRendered(index), true
	}
	if !event.Release {
		return s.enterRenderedBlockVertical(index, event.Key == gfx.KeyUp), true
	}
	return gfx.EventResult{}, true
}

func (r eventRouter) dispatchTableInputKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := r.state
	if event.Target != tableInputID || !s.table.active {
		return gfx.EventResult{}, false
	}
	if result := onTableTextSelectionKey(s, event); result.Handled {
		return result, true
	}
	if event.Key == gfx.KeyEscape && !s.table.tableComposing() && s.hasCardDraft() {
		s.discardCardDraft()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}, true
	}
	if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && s.table.tableComposing() {
		return navigateTableCell(s, event.Modifiers&gfx.ModifierShift != 0), true
	}
	if event.Key == gfx.KeyEnter {
		if focus := s.pendingCompositionFocus(); focus != (gfx.ID{}) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
		}
		if event.Modifiers == 0 {
			return applyTableAction(s, markdownedit.RowBelow, true), true
		}
		s.onTableCellTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextInsertLineBreak})
		syncTableCell(s, s.session.Current())
		return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}, true
	}
	if result := s.moveTableBoundary(event); result.Handled {
		return result, true
	}
	if !s.table.tableComposing() {
		movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
		switch movement {
		case components.TextareaMoveLineStart, components.TextareaMoveTextStart:
			s.table.input.MoveTo(0, extend)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case components.TextareaMoveLineEnd, components.TextareaMoveTextEnd:
			s.table.input.MoveTo(s.table.input.RuneCount(), extend)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	return gfx.EventResult{}, false
}

func (r eventRouter) dispatchHTMLInputKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := r.state
	if event.Target != htmlInputID || s.mode != renderedMode {
		return gfx.EventResult{}, false
	}
	if s.html.atomic {
		switch event.Key {
		case gfx.KeyUp:
			return s.html.htmlAtomicGap(editing.GapBeforeBlock), true
		case gfx.KeyDown:
			return s.html.htmlAtomicGap(editing.GapAfterBlock), true
		case gfx.KeyBackspace, gfx.KeyDelete:
			s.onHTMLAtomicText(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteBackward})
			return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}, true
		}
	}
	if event.Key == gfx.KeyEnter {
		return s.insertHTMLParagraph(), true
	}
	if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && s.html.htmlComposing() {
		if result := s.navigateHTMLTable(event.Modifiers&gfx.ModifierShift != 0); result.Handled {
			return result, true
		}
	}
	if s.html.moveKey(event) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}, true
	}
	return gfx.EventResult{}, false
}

func (r eventRouter) dispatchSourceInputKey(event gfx.KeyEvent) gfx.EventResult {
	s := r.state
	if event.Target != sourceID || s.mode == readMode {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && sourceIndentAvailable(s) {
		selection := s.session.Current().Editor.Selection()
		if (selection.Start != selection.End || event.Modifiers&gfx.ModifierShift != 0) && s.pendingFormatCompositionFocus().IsZero() {
			return gfx.EventResult{}
		}
		indentSource(s, event.Modifiers&gfx.ModifierShift != 0)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
	}
	movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
	if movement == components.TextareaMoveNone {
		return gfx.EventResult{}
	}
	current := s.session.Current()
	value := current.Text()
	to := s.source.Move(value, byteOffsetOfRune(value, current.Editor.Caret()), movement)
	current.Editor.MoveTo(utf8.RuneCountInString(value[:to]), extend)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) onPointer(event gfx.PointerEvent) (res gfx.EventResult) {
	defer state.runtime.enterUI()()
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
		state.chrome.lastChromeWake = time.Now()
		if state.chrome.quietChrome {
			state.chrome.quietChrome = false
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
		state.stopPreviewGlide()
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
			dismissFileContextMenu(state)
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
	if result := onFileMenuPointer(state, event); result.Handled || result.Repaint {
		return result
	}
	if event.Kind == gfx.PointerDown && event.Target != richInputID {
		state.richScrollFocus = nil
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
		return state.onImageInspectorPointer(event)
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
		if index := state.renderedRowAt(event.Y); index >= 0 && (index != state.rich.index || state.virtualParagraphNeedsPlaceholder()) {
			state.rich.input.MoveTo(state.rich.caretState.dragAnchor, false)
			return state.selectRenderedAt(index, event.X, event.Y)
		}
	}
	if event.Target == newFileID {
		return state.newDocument()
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
		return activateTableCell(state, index)
	}
	if event.Target.IsZero() && state.mode == renderedMode && state.codeBlock.active && !state.codeBlock.codeBlockComposing() &&
		contains(state.previewRect, ui.Point{X: event.X, Y: event.Y}) && !contains(state.codeBlock.cardRect, ui.Point{X: event.X, Y: event.Y}) &&
		!(overlayDispatcher{state: state}).inlineOverlayActive() && !closedHeadingMenu {
		return state.exitCodeBlockToParagraph()
	}
	return gfx.EventResult{Repaint: closedHeadingMenu}
}

func (state *model) navigateOutline(index int) bool {
	if index < 0 || index >= len(state.outlines) {
		return false
	}
	if state.session.Current().Kind == workspace.RichHTMLKind {
		if state.mode == editMode {
			state.session.Current().Editor.MoveTo(state.outlines[index].Rune, false)
			return true
		}
		heading := 0
		for blockIndex, block := range state.html.parsed.Blocks {
			if block.Kind != richedit.Heading {
				continue
			}
			if heading == index && blockIndex < len(state.html.blockY) {
				state.html.scroll = max(0, min(state.html.blockY[blockIndex]-80, max(0, state.html.height-state.html.rect.Height)))
				state.html.active = false
				return true
			}
			heading++
		}
		return false
	}
	if state.pendingCompositionFocus() != (gfx.ID{}) {
		return true
	}
	if state.mode != editMode {
		target := byteOffsetOfRune(state.session.Current().Text(), state.outlines[index].Rune)
		locator := markdownedit.NewLocator([]byte(state.session.Current().Text()))
		if owner := locator.BlockAt(target); owner >= 0 {
			target = locator.VisibleToSource(owner, len(locator.Blocks[owner].Visible))
		}
		state.focusMarkdownSource(target, target, state.mode == renderedMode)
		return true
	}

	expandSectionRange(state, state.outlines[index].start, state.outlines[index].start)
	state.session.Current().Editor.MoveTo(state.outlines[index].Rune, false)
	return true
}

func (state *model) onScroll(event gfx.ScrollEvent) gfx.EventResult {
	defer state.runtime.enterUI()()
	if state.table.reorder != nil {
		state.table.reorder = nil
		state.invalidator.Invalidate()
	}
	if loc := propertySidebar(state); loc != nil {
		if contains(loc.rect, ui.Point{X: event.X, Y: event.Y}) {
			return loc.codeView.Scroll(event)
		}
		return gfx.EventResult{Handled: true}
	}
	if loc := state.sourceLocation; loc != nil && loc.rect.Width > 0 && contains(loc.rect, ui.Point{X: event.X, Y: event.Y}) {
		return loc.codeView.Scroll(event)
	}
	if result := state.panels.publication.scrollBy(event); result.Handled {
		return result
	}
	if result := state.mcpCoord().scrollPicker(event); result.Handled {
		return result
	}
	if result := state.ai.onAISwitcherScroll(event); result.Handled {
		return result
	}
	if state.renderedContext.open {
		return state.renderedContext.scrollRenderedContext(event)
	}
	if result := state.onUpdatePromptScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onPresentationScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onChangesetScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onVaultHealthScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onVaultGraphScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onManuscriptBinderScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onHoverPreviewScroll(event); result.Handled {
		return result
	}
	if result := state.sync.onSyncConflictScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onReferencePaneScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onLocalHistoryScroll(event); result.Handled {
		return result
	}
	if state.palette.query != nil {
		return state.palette.scrollResults(event)
	}
	if panel := &state.media.manager; panel.open {
		if !panel.confirming && contains(panel.rows, ui.Point{X: event.X, Y: event.Y}) {
			panel.scroll = max(0, min(panel.scroll+event.DeltaY, panel.extent))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.persistence.diskWatch.confirm != nil {
		return gfx.EventResult{Handled: true}
	}
	if state.gutter.menuOpen || state.chrome.appearanceOpen || state.chrome.statsOpen || state.chrome.inPaperTOCPopover {
		return gfx.EventResult{Handled: true}
	}
	if state.chrome.docTitleMenuOpen {
		return gfx.EventResult{Handled: true, Repaint: state.chrome.fileMenuScroll.Wheel(event)}
	}
	if res, ok := slashMenuWheel(state, event); ok {
		return res
	}
	if state.tree.itemMenu.open {
		return gfx.EventResult{Handled: true, Repaint: state.tree.itemMenu.scroll.Wheel(event)}
	}
	if state.chrome.fileMenuOpen {
		if !state.chrome.topExportOpen && state.chrome.fileMenuSub.IsAnyOpen() && isFileSubmenuTarget(event.Target) {
			return gfx.EventResult{Handled: true, Repaint: state.chrome.fileMenuSubScroll.Wheel(event)}
		}
		return gfx.EventResult{Handled: true, Repaint: state.chrome.fileMenuScroll.Wheel(event)}
	}
	if !state.chrome.formatMenu.trigger.IsZero() {
		return gfx.EventResult{Handled: true, Repaint: state.chrome.formatMenu.scroll.Wheel(event)}
	}
	if result := state.table.scrollTableMenu(event); result.Handled {
		return result
	}
	if state.settingsOpen {
		if state.settings.fontPicker.open {
			return state.scrollFontPicker(event)
		}
		if state.ai.form != nil && state.ai.form.openSelect != "" {
			if contains(state.ai.form.selectMenuRect, ui.Point{X: event.X, Y: event.Y}) {
				next := max(0, min(state.ai.form.selectScroll+event.StepY(28), state.ai.form.selectMaxScroll))
				changed := next != state.ai.form.selectScroll
				state.ai.form.selectScroll = next
				return gfx.EventResult{Handled: true, Repaint: changed}
			}
			return gfx.EventResult{Handled: true}
		}
		if state.session.Pending() == nil && contains(state.settings.scrollbar.Bounds, ui.Point{X: event.X, Y: event.Y}) {
			return state.settings.scrollTo(state.settings.scroll + event.StepY(settingsRowHeight))
		}
		return gfx.EventResult{Handled: true}
	}
	if state.media.imageInspector.open {
		return state.onImageInspectorScroll(event)
	}
	if state.persistence.recentOpen && state.session.Pending() == nil {
		if contains(state.persistence.recentList, ui.Point{X: event.X, Y: event.Y}) {
			state.persistence.recentScroll = max(0, state.persistence.recentScroll+event.StepY(40))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.session.Pending() != nil {
		return gfx.EventResult{Handled: true}
	}
	if result := state.aiCtrl().onProposalScroll(event); result.Handled {
		return result
	}
	if result := state.aiCtrl().onAIChatScroll(event); result.Handled {
		return result
	}
	if result := state.codeBlock.scrollCodeLanguage(event); result.Handled {
		return result
	}
	point := ui.Point{X: event.X, Y: event.Y}
	uiZoom := event.Modifiers == primaryModifier()|gfx.ModifierAlt
	if event.Modifiers&primaryModifier() != 0 && state.tree.fileAction != fileActionTrashConfirm && !state.chrome.linkOpen && state.slash.documentID == 0 && !state.chrome.headingMenuOpen && state.codeBlock.languageInput == nil && (uiZoom || contains(state.previewRect, point) || contains(state.sourceRect, point)) {
		return state.scrollFontZoom(event)
	}
	state.chrome.fontWheelDelta = 0
	if result := state.onTechnicalViewportScroll(event); result.Handled {
		return result
	}
	if current := state.session.Current(); current != nil && current.Kind == workspace.RichHTMLKind && state.mode != editMode && contains(state.html.rect, point) {
		state.html.scroll = max(0, min(state.html.scroll+event.DeltaY, max(0, state.html.height-state.html.rect.Height)))
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	switch {
	case state.showTabBar() && contains(state.chrome.tabBarRect, point):
		capTabs := max(1, state.chrome.tabVisibleCap)
		maxStart := max(0, len(state.session.Tabs)-capTabs)
		if maxStart == 0 {
			return gfx.EventResult{Handled: true}
		}
		delta := event.DeltaX
		if delta == 0 {
			delta = event.DeltaY
		}
		prev := state.tabStart
		if delta > 0 {
			state.tabStart = min(maxStart, state.tabStart+1)
		} else if delta < 0 {
			state.tabStart = max(0, state.tabStart-1)
		}
		return gfx.EventResult{Handled: true, Repaint: state.tabStart != prev}
	case contains(state.panels.backlinks.rows, point):
		state.panels.backlinks.scroll += event.DeltaY
	case contains(state.tags.rows, point):
		state.tags.scroll += event.DeltaY
	case contains(state.outlinePanel.rowsRect, point):
		state.outlinePanel.scroll += event.DeltaY
		if drag := state.outlinePanel.drag; drag != nil && drag.active {
			if cur := state.session.Current(); cur != nil {
				drag.updateTarget(&state.outlinePanel, cur.Newline(), drag.current)
			}
		}
	case contains(state.workspaceSearch.resultsRect, point):
		state.workspaceSearch.scroll = max(0, min(state.workspaceSearch.scroll+event.DeltaY, max(0, state.workspaceSearch.resultsHeight-state.workspaceSearch.resultsRect.Height)))
	case contains(state.sourceRect, point):
		if state.sourceShift != 0 {
			halfHeight := state.sourceRect.Height / 2
			state.setSourceWritingScroll(max(-halfHeight, min(state.sourceWritingScroll()+event.DeltaY, state.source.MaxScrollY()+halfHeight)))
		} else {
			state.source.ScrollBy(0, event.DeltaY)
		}
		state.pendingSourceAnchor = -1
		state.writing.tracking = false
		state.outlinePanel.followViewport = true
		state.outlinePanel.followPreview = false
		state.syncSplitScrollFromSource()
	case contains(state.previewRect, point):
		if state.previewRichFocused && state.mode == renderedMode && state.rich.active && state.rich.input != nil {
			state.richScrollFocus = state.rich.input
			state.richScrollDocument = state.rich.documentID
		}
		minimum, maximum := state.previewLimits(state.previewRect)
		if state.wheelGlides(event) {
			state.glidePreviewBy(event.DeltaY, minimum, maximum)
		} else {
			state.stopPreviewGlide()
			state.previewScroll = max(minimum, min(state.previewScroll+event.DeltaY, maximum))
		}
		state.writing.tracking = false
		state.anchor.active = false
		state.outlinePanel.followViewport = true
		state.outlinePanel.followPreview = true
		state.syncSplitScrollFromPreview()
	case contains(state.tree.rect, point):
		_, palette := state.look()
		rowH := palette.scaled(sidebarRowHeight)
		state.tree.scroll = max(0, min(state.tree.scroll+event.DeltaY, max(0, float32(len(state.visible))*rowH-state.tree.rect.Height)))
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

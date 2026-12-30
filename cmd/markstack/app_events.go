package main

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/richedit"
	"markstack/internal/workspace"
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
		state.viewport.Stop()
	}
	if hasBlockingOverlay(state) {
		state.chrome.view.QuietChrome = false
	} else if !event.Release && event.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl|gfx.ModifierAlt) != 0 {
		state.chrome.view.QuietChrome = false
		state.chrome.view.LastChromeWake = time.Now()
	} else if state.mode != readMode && isDocumentEditorTarget(event.Target) && isPlainTypingKeyEvent(event) {
		state.chrome.view.QuietChrome = true
	}
	overlays := overlayDispatcher{state: state}
	if result := state.aiCtrl().onAIChatTextKey(event); result.Handled {
		return result
	}
	if result, handled := overlays.dispatchKey(event); handled {
		return result
	}
	if !event.Release && event.Key == gfx.KeyEscape && event.Modifiers == 0 && event.Target == refPaneBodyID && state.panels.refPane.open {
		return state.panels.refPane.shortcut(state, event)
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
		command := vivaapp.TextUndo
		if event.Text == "y" || event.Modifiers&gfx.ModifierShift != 0 {
			command = vivaapp.TextRedo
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
	_, prefix, _ := markdownedit.SplitFormatPrefix(source[markdownedit.FormatLineStart(source, caret):markdownedit.FormatLineEnd(source, caret)])
	if prefix != "" && markdownedit.FormatHeadingLevel(prefix) == 0 && prefix[0] != '>' {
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
		if event.Modifiers == gfx.ModifierShift {
			if !event.Release {
				s.onRenderedTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextInsertLineBreak})
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
		}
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
		if !s.rich.needsPlaceholder(&s.parsed) {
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
		s.onTableCellTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextInsertLineBreak})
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
			s.onHTMLAtomicText(vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextDeleteBackward})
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
	if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && sourceIndentAvailable(s.mode, s.session.Current()) {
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

	expandSectionRange(state, state.outlines[index].Start, state.outlines[index].Start)
	state.session.Current().Editor.MoveTo(state.outlines[index].Rune, false)
	return true
}

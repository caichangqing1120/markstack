package main

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/editing"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/richedit"
	"markstack/internal/workspace"
	"strings"
	"unicode/utf8"
)

func isFileSubmenuTarget(target gfx.ID) bool {
	if _, ok := target.In(menuWorkspaceTemplates); ok {
		return true
	}
	switch target {
	case menuDailyTemplateID, menuWelcomeID,
		menuManuscriptBinderID, menuImportCSVID,
		menuExportPNGID, menuExportShareCardID,
		menuCopyWeChatID, menuCopyZhihuID, menuCopyRichGenericID, menuCopyRichHTMLID,
		menuRichStyleClassicID, menuRichStyleBlueID, menuRichStyleEditorialID, menuRichStyleDarkID,
		menuPDFTOCID:
		return true
	}
	return false
}

func (state *model) onKey(event gfx.KeyEvent) gfx.EventResult {
	defer state.runtime.enterUI()()
	if state.quickCapture.open {
		if result := state.onQuickCaptureKey(event); result.Handled {
			return result
		}
	}
	if result := state.onAIMentionKey(event); result.Handled {
		return result
	}
	if result := state.onMCPPickerKey(event); result.Handled {
		return result
	}
	if result := state.onAISwitcherKey(event); result.Handled {
		return result
	}
	if result := state.onAIBarKey(event); result.Handled {
		return result
	}
	if event.Target == aiChatInputID && state.aiChatVisible() {
		return state.onAIChatKey(event)
	}
	if state.updates.prompt {
		if event.Key == gfx.KeyEscape {
			state.updates.dismissUpdatePrompt()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Key == gfx.KeyTab || event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if result := state.onProposalKey(event); result.Handled {
		return result
	}
	if result := state.onRenderedContextKey(event); result.Handled {
		return result
	}
	if state.palette.query != nil {
		if event.Key != gfx.KeyUnknown && event.Key != gfx.KeySpace &&
			(state.preferences.Shortcuts.Matches(keybindings.PaletteFiles, event) || state.preferences.Shortcuts.Matches(keybindings.PaletteCommands, event)) {
			return state.onShortcut(event)
		}
		return state.onPaletteKey(event)
	}
	if state.media.manager.open || state.persistence.diskWatch.confirm != nil {
		return gfx.EventResult{}
	}
	if state.chrome.appearanceOpen {
		if event.Key == gfx.KeyEscape {
			state.chrome.appearanceOpen = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: appearancePopoverID}
		}
	}
	if state.chrome.statsOpen {
		if event.Key == gfx.KeyEscape {
			state.chrome.statsOpen = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if state.chrome.fileMenuOpen {
		compositionFocus := state.pendingCompositionFocus()
		if compositionFocus.IsZero() {
			if result := state.topMenuShortcut(event, state.formatFocus()); result.Handled {
				return result
			}
		}
		// Marked text owns the keyboard. Moving menu focus or dismissing the
		// menu here would deactivate the native input before its IME can finish.
		if event.Key == gfx.KeyEscape && compositionFocus == (gfx.ID{}) {
			if !state.chrome.topExportOpen && state.chrome.fileMenuSub.IsAnyOpen() {
				trigger := state.chrome.fileMenuSub.Trigger()
				state.chrome.fileMenuSub = components.SubmenuState{}
				return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger}
			}
			state.chrome.fileMenuOpen = false
			state.chrome.fileMenuSub = components.SubmenuState{}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.chrome.fileMenuTrigger()}
		}
		if compositionFocus == (gfx.ID{}) && event.Modifiers&^gfx.ModifierShift == 0 {
			if !state.chrome.topExportOpen {
				if cmd, ok := components.SubmenuCommandForKey(event.Key); ok {
					switch cmd {
					case components.SubmenuCommandOpen:
						if event.Target == menuTemplatesSubID || event.Target == menuMoreExportSubID {
							state.chrome.fileMenuSub = state.chrome.fileMenuSub.Open(event.Target)
							state.chrome.fileMenuSubScroll = components.MenuScroll{}
							return gfx.EventResult{Handled: true, Repaint: true}
						}
					case components.SubmenuCommandClose:
						if state.chrome.fileMenuSub.IsAnyOpen() {
							trigger := state.chrome.fileMenuSub.Trigger()
							state.chrome.fileMenuSub = components.SubmenuState{}
							return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger}
						}
					}
				}
			}
			scroll := &state.chrome.fileMenuScroll
			if !state.chrome.topExportOpen && state.chrome.fileMenuSub.IsAnyOpen() && isFileSubmenuTarget(event.Target) {
				scroll = &state.chrome.fileMenuSubScroll
			}
			if target, handled := scroll.Navigate(event.Key, event.Target, true); handled {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: target}
			}
		}
		if compositionFocus.IsZero() && event.Modifiers&^gfx.ModifierShift != 0 {
			return gfx.EventResult{Handled: true}
		}
	}
	if result := state.onMarkdownMenuKey(event); result.Handled {
		return result
	}
	if result := handleFileContextKey(state, event); result.Handled {
		return result
	}
	if state.settingsOpen {
		if result := state.onSettingsKey(event); result.Handled {
			return result
		}
		if event.Key == gfx.KeyEscape {
			if event.Target == settingsSearchID && state.settings.search != nil && state.settings.search.String() != "" {
				state.settings.search = text.NewEditor("")
				state.settings.searchInput.Editor = state.settings.search
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			state.dismissSettings()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Target == settingsSearchID {
			return gfx.EventResult{}
		}
		if event.Modifiers == 0 && !state.settings.reset && state.session.Pending() == nil {
			step := max(0, state.settings.scrollbar.Viewport.Height-settingsRowHeight)
			switch event.Key {
			case gfx.KeyPageUp:
				return state.settings.scrollTo(state.settings.scroll - step)
			case gfx.KeyPageDown:
				return state.settings.scrollTo(state.settings.scroll + step)
			}
		}
		return gfx.EventResult{}
	}
	if state.media.imageInspector.open {
		return state.onImageInspectorKey(event)
	}
	if state.slash.documentID != 0 {
		if result := state.onSlashKey(event); result.Handled {
			return result
		}
	}
	if result := state.onAIGhostKey(event); result.Handled {
		return result
	}
	if state.session.Pending() != nil {
		if focus := state.confirmationCompositionFocus(); focus != (gfx.ID{}) && event.Key == gfx.KeyTab {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
		return gfx.EventResult{}
	}
	if result := state.onPaneKey(event); result.Handled {
		return result
	}
	if state.tree.fileAction == fileActionTrashConfirm && event.Key == gfx.KeyEscape {
		state.cancelFileAction()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if result, handled := state.onPresentationKey(event); handled {
		return result
	}
	if result, handled := state.onChangesetKey(event); handled {
		return result
	}
	if result, handled := state.onVaultHealthKey(event); handled {
		return result
	}
	if result, handled := state.onVaultGraphKey(event); handled {
		return result
	}
	if result, handled := state.onManuscriptBinderKey(event); handled {
		return result
	}
	if state.panels.hoverPreview.open && !event.Release && event.Key == gfx.KeyEscape {
		state.closeHoverPreview()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if result, handled := state.onSyncConflictKey(event); handled {
		return result
	}
	if result, handled := state.onLocalHistoryKey(event); handled {
		return result
	}
	if result, ok := state.onWikiLinkKey(event); ok {
		return result
	}
	if !event.Release && event.Key != gfx.KeyUnknown && event.Key != gfx.KeySpace &&
		!state.chrome.fileMenuOpen && !state.tree.itemMenu.open && !state.persistence.recentOpen && !state.panels.localHistory.open && !state.sync.conflictModal.open && !state.panels.presentation.open && !state.panels.vaultHealth.open && !state.panels.vaultGraph.open && !state.panels.manuscriptBinder.open && !state.panels.changeset.open && state.tree.fileAction != fileActionTrashConfirm && state.pendingFormatCompositionFocus().IsZero() {
		if result := state.onShortcut(event); result.Handled {
			return result
		}
		if result, ok := state.handleNavShortcut(event); ok {
			return result
		}
	}
	if event.Target == tagsRenameInputID && state.tags.renaming {
		switch event.Key {
		case gfx.KeyEnter:
			state.applyTagRenameToChangeset(state.tags.activeTag, state.tags.ensureRenameEditor().String())
			return gfx.EventResult{Handled: true, Repaint: true}
		case gfx.KeyEscape:
			state.tags.renaming = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if event.Target == searchID && event.Key == gfx.KeyEscape && !event.Release && state.search != nil {
		if _, composing := state.search.Composition(); composing {
			return gfx.EventResult{}
		}
		if state.search.String() != "" {
			state.search = text.NewEditor("")
			state.searchInput.Editor = state.search
			return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}
		}
	}
	if !event.Release && event.Key == gfx.KeyF2 && event.Modifiers == 0 && !modalBlockingFileContext(state) && !state.tree.itemMenu.open && state.session.Root != "" && state.tree.fileAction == fileActionNone && !state.tree.tabRename.open {
		if node, ok := resolveVisibleTreeNode(state.visible, event.Target); ok && workspace.RenameAvailable() {
			state.tree.selection = node.Path
			state.beginFileAction(fileActionRename)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: treeNameID}
		}
	}
	if event.Target == treeNameID && state.tree.fileAction != fileActionNone {
		if state.tree.name != nil {
			if _, composing := state.tree.name.Composition(); composing {
				return gfx.EventResult{}
			}
		}
		switch event.Key {
		case gfx.KeyEnter:
			state.applyFileAction()
			return gfx.EventResult{Handled: true, Repaint: true}
		case gfx.KeyEscape:
			state.cancelFileAction()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}
		}
	}
	if state.chrome.headingMenuOpen && event.Key == gfx.KeyEscape {
		state.chrome.headingMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	}
	if event.Target == findInputID {
		switch event.Key {
		case gfx.KeyEnter:
			direction := 1
			if event.Modifiers&gfx.ModifierShift != 0 {
				direction = -1
			}
			state.stepDocumentFind(direction)
			return gfx.EventResult{Handled: true, Repaint: true}
		case gfx.KeyEscape:
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.closeDocumentFind()}
		}
	}
	if event.Target == replaceInputID {
		switch event.Key {
		case gfx.KeyEnter:
			state.replaceDocumentMatches(false)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: replaceInputID}
		case gfx.KeyEscape:
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.closeDocumentFind()}
		}
	}
	if event.Target == workspaceQueryID && state.workspaceSearch.open {
		switch event.Key {
		case gfx.KeyEnter:
			state.runWorkspaceSearch()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: workspaceQueryID}
		case gfx.KeyEscape:
			state.closeWorkspaceSearch()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}
		}
	}
	if event.Target == linkInputID && state.chrome.linkOpen {
		focus := state.linkReturnFocus()
		switch event.Key {
		case gfx.KeyEnter:
			state.applyLinkBlock()
			if state.chrome.linkOpen {
				focus = linkInputID
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		case gfx.KeyEscape:
			state.dismissLinkEditor()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
	}
	if _, ok := event.Target.In(codeCopyButtons); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		return state.onCodeControl(event.Target)
	}
	if event.Target == newFileID && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		return state.newDocument()
	}
	if index, ok := event.Target.In(outlineRows); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) && state.navigateOutline(index) {
		focus := gfx.ID{}
		switch {
		case state.mode == editMode:
			focus = sourceID
		case state.rich.active:
			focus = richInputID
		case state.codeBlock.active:
			focus = codeInputID
		case state.table.active:
			focus = tableInputID
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
	}
	if index, ok := event.Target.In(renderedRows); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		if event.Key == gfx.KeySpace {
			if result, selected := state.selectRenderedCard(index); selected {
				return result
			}
		}
		return state.activateRendered(index)
	}
	if index, ok := event.Target.In(technicalPreviewRows); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		if event.Key == gfx.KeySpace {
			if result, selected := state.selectRenderedCard(index); selected {
				return result
			}
		}
		return state.activateTechnicalPreview(index)
	}
	if result := state.onTableControlKey(event); result.Handled {
		return result
	}
	if index, ok := event.Target.In(taskChecks); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		return state.toggleTaskAt(index)
	}
	if result := state.onCodeLanguageKey(event); result.Handled {
		return result
	}
	if event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace {
		if result := state.onCodeControl(event.Target); result.Handled {
			return result
		}
	}
	if flat, ok := event.Target.In(htmlImages); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		for _, b := range state.html.parsed.Blocks {
			if flat < len(b.Leaves) {
				l := b.Leaves[flat]
				state.html.selectHTMLCard(l.Start, l.End)
				return state.openHTMLAtomicInterior()
			}
			flat -= len(b.Leaves)
		}
	}
	if index, ok := event.Target.In(htmlLeafRows); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		return state.activateHTMLLeaf(index)
	}
	if index, ok := event.Target.In(htmlBlocks); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		return state.html.selectHTMLBlock(index)
	}
	if event.Target == renderedSelectionID && state.selection.active && !event.Release {
		if (event.Key == gfx.KeyBackspace || event.Key == gfx.KeyDelete) && (event.Modifiers == 0 || event.Modifiers == primaryModifier()) {
			return state.applyRenderedSelectionCommand("", false)
		}
		if event.Key == gfx.KeyEnter && event.Modifiers == 0 {
			return state.applyRenderedSelectionCommand("", true)
		}
	}
	if event.Target == renderedSelectionID && state.selection.active && !event.Release &&
		((event.Modifiers == primaryModifier() && (event.Text == "z" || event.Text == "y")) ||
			(event.Modifiers == primaryModifier()|gfx.ModifierShift && strings.EqualFold(event.Text, "z"))) {
		command := app.TextUndo
		if event.Text == "y" || event.Modifiers&gfx.ModifierShift != 0 {
			command = app.TextRedo
		}
		state.stepSourceHistory(command, false)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if result := state.moveAtomicSelectionBoundary(event); result.Handled {
		return result
	}
	if event.Target == renderedSelectionID && event.Key == gfx.KeyEscape && state.selection.active {
		return state.collapseRenderedSelection()
	}
	if event.Target == renderedSelectionID && state.selection.active && event.Modifiers&gfx.ModifierShift != 0 {
		index := state.selection.extentIndex
		switch event.Key {
		case gfx.KeyUp:
			if state.selection.anchorVirtual != nil && index == state.selection.anchorIndex {
				return state.collapseRenderedSelection()
			}
			return state.extendRenderedSelection(index - 1)
		case gfx.KeyDown:
			if state.selection.anchorVirtual != nil && index == state.selection.anchorIndex-1 {
				return state.collapseRenderedSelection()
			}
			return state.extendRenderedSelection(index + 1)
		}
	}
	if event.Target == codeInputID && state.codeBlock.active && event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.codeBlock.codeBlockComposing() {
		return gfx.EventResult{Handled: true, Focus: codeInputID}
	}
	if event.Target == codeInputID && state.codeBlock.active && state.codeBlock.input != nil && !state.codeBlock.codeBlockComposing() && !event.Release {
		input := state.codeBlock.input
		value := input.String()
		if event.Key == gfx.KeyEscape && state.hasCardDraft() {
			state.discardCardDraft()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}
		}
		caret := byteOffsetOfRune(value, input.Caret())
		if (event.Key == gfx.KeyBackspace || event.Key == gfx.KeyDelete) && (event.Modifiers == 0 || event.Modifiers == primaryModifier()) {
			if result := state.deleteCodeBlockOnDelete(); result.Handled {
				return result
			}
		}
		if result := state.moveCodeBlockBoundary(event); result.Handled {
			return result
		}
		movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
		if movement != components.TextareaMoveNone {
			offset := state.codeBlock.view.Move(value, caret, movement)
			input.MoveTo(utf8.RuneCountInString(value[:offset]), extend)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}
		}
	}
	if event.Target == blockDrawerInputID && state.sourceLocation != nil {
		if event.Key == gfx.KeyEscape && !event.Release {
			state.sourceLocation = nil
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
		}
		if event.Key == gfx.KeyEnter && event.Modifiers&primaryModifier() != 0 && !event.Release {
			if state.applyBlockSourceDrawer() {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
			}
		}
	}
	if event.Target == sourceID && event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.canFormatMarkdown() && (state.mode == editMode || state.mode == splitMode) && state.pendingFormatCompositionFocus() == sourceID {
		current := state.session.Current()
		source := current.Text()
		caret := byteOffsetOfRune(source, current.Editor.Caret())
		_, prefix, _ := splitFormatPrefix(source[formatLineStart(source, caret):formatLineEnd(source, caret)])
		if prefix != "" && formatHeadingLevel(prefix) == 0 && prefix[0] != '>' {
			if state.refuseComposingFormat() {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
			}
		}
	}
	if event.Target == richInputID && state.mode == renderedMode {
		if event.Key == gfx.KeyEscape && !state.rich.richComposing() && state.hasCardDraft() {
			state.discardCardDraft()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		}
		if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.rich.richComposing() {
			if result := state.indentRenderedList(event.Modifiers&gfx.ModifierShift != 0); result.Handled {
				return result
			}
		}
		if event.Key == gfx.KeyEnter {
			if result := state.enterM2Marker(); result.Handled {
				return result
			}
			return state.insertRenderedNewline()
		}
		if state.rich.moveVisualEdge(event) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		}
		if state.rich.moveVisualRow(event.Key, event.Modifiers&gfx.ModifierShift != 0) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		}
		if !event.Release && event.Modifiers == 0 {
			if result, handled := state.moveRichHorizontalBoundary(event.Key); handled {
				return result
			}
		}
		index := state.rich.index
		switch event.Key {
		case gfx.KeyUp:
			index--
		case gfx.KeyDown:
			if !state.virtualParagraphNeedsPlaceholder() {
				index++
			}
		default:
			return gfx.EventResult{}
		}
		if event.Modifiers&gfx.ModifierShift != 0 {
			return state.selectRendered(index)
		}
		if !event.Release {
			return state.enterRenderedBlockVertical(index, event.Key == gfx.KeyUp)
		}
		return gfx.EventResult{}
	}
	if event.Target == tableInputID && state.table.active {
		if event.Key == gfx.KeyEscape && !state.table.tableComposing() && state.hasCardDraft() {
			state.discardCardDraft()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
		}
		if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.table.tableComposing() {
			return state.navigateTableCell(event.Modifiers&gfx.ModifierShift != 0)
		}
		if event.Key == gfx.KeyEnter {
			if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
			}
			state.onTableCellTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextInsertNewline})
			state.syncTableCell(state.session.Current())
			return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
		}
		if result := state.moveTableBoundary(event); result.Handled {
			return result
		}
		if !state.table.tableComposing() {
			movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
			switch movement {
			case components.TextareaMoveLineStart, components.TextareaMoveTextStart:
				state.table.input.MoveTo(0, extend)
				return gfx.EventResult{Handled: true, Repaint: true}
			case components.TextareaMoveLineEnd, components.TextareaMoveTextEnd:
				state.table.input.MoveTo(state.table.input.RuneCount(), extend)
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
	}
	if event.Target == htmlInputID && state.mode == renderedMode {
		if state.html.atomic {
			switch event.Key {
			case gfx.KeyUp:
				return state.html.htmlAtomicGap(editing.GapBeforeBlock)
			case gfx.KeyDown:
				return state.html.htmlAtomicGap(editing.GapAfterBlock)
			case gfx.KeyBackspace, gfx.KeyDelete:
				state.onHTMLAtomicText(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteBackward})
				return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
			}
		}

		if event.Key == gfx.KeyEnter {
			return state.insertHTMLParagraph()
		}
		if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.html.htmlComposing() {
			if result := state.navigateHTMLTable(event.Modifiers&gfx.ModifierShift != 0); result.Handled {
				return result
			}
		}
		if state.html.moveKey(event) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
		}
	}
	if event.Target != sourceID || state.mode == readMode {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.sourceIndentAvailable() {
		selection := state.session.Current().Editor.Selection()
		if (selection.Start != selection.End || event.Modifiers&gfx.ModifierShift != 0) && state.pendingFormatCompositionFocus().IsZero() {
			return gfx.EventResult{}
		}
		state.indentSource(event.Modifiers&gfx.ModifierShift != 0)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
	}
	movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
	if movement == components.TextareaMoveNone {
		return gfx.EventResult{}
	}
	current := state.session.Current()
	value := current.Text()
	to := state.source.Move(value, byteOffsetOfRune(value, current.Editor.Caret()), movement)
	current.Editor.MoveTo(utf8.RuneCountInString(value[:to]), extend)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) onPointer(event gfx.PointerEvent) gfx.EventResult {
	defer state.runtime.enterUI()()
	if event.Kind == gfx.PointerDown {
		state.lastPointerModifiers = event.Modifiers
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
	if result := state.onAISwitcherPointer(event); result.Handled {
		return result
	}
	if state.ai.selectionMenu && event.Kind == gfx.PointerDown && event.Target != selectionFormatButtons.At(len(selectionFormatOptions)) {
		if _, action := event.Target.In(aiSelectionActionIDs); !action {
			state.ai.selectionMenu = false
			state.invalidator.Invalidate()
		}
	}
	if event.Kind == gfx.PointerDown && contains(state.proposals.rect, ui.Point{X: event.X, Y: event.Y}) && state.proposalCardVisible() {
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
	if focus := state.fileMenuCompositionFocus(event.Target); focus != (gfx.ID{}) {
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
	if result := state.onTableControlPointer(event); result.Handled || !result.Focus.IsZero() {
		return result
	}
	if event.Kind == gfx.PointerDown && event.Target == richInputID && state.rich.active {
		state.rich.caretState.dragAnchorX, state.rich.caretState.dragAnchorY, state.rich.caretState.placeDragAnchor = event.X, event.Y, true
		return gfx.EventResult{}
	}
	if event.Kind != gfx.PointerUp {
		return gfx.EventResult{}
	}
	if index, ok := event.Target.In(taskChecks); ok {
		return state.toggleTaskAt(index)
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
		if state.chrome.fileMenuOpen || !state.chrome.formatMenu.trigger.IsZero() || state.persistence.recentOpen || state.tree.fileAction == fileActionTrashConfirm ||
			state.chrome.headingMenuOpen || state.chrome.linkOpen || state.codeBlock.languageInput != nil || state.slash.documentID != 0 || state.selection.active {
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
		focus := gfx.ID{}
		switch {
		case state.mode == editMode:
			focus = sourceID
		case state.rich.active:
			focus = richInputID
		case state.codeBlock.active:
			focus = codeInputID
		case state.table.active:
			focus = tableInputID
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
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
		return state.activateTableCell(index)
	}
	if event.Target.IsZero() && state.mode == renderedMode && state.codeBlock.active && !state.codeBlock.codeBlockComposing() &&
		contains(state.previewRect, ui.Point{X: event.X, Y: event.Y}) && !contains(state.codeBlock.cardRect, ui.Point{X: event.X, Y: event.Y}) &&
		!state.chrome.fileMenuOpen && state.chrome.formatMenu.trigger.IsZero() && !state.persistence.recentOpen && state.tree.fileAction != fileActionTrashConfirm &&
		!state.chrome.headingMenuOpen && !state.chrome.linkOpen && state.codeBlock.languageInput == nil && state.slash.documentID == 0 && !state.selection.active && !closedHeadingMenu {
		return state.exitCodeBlockToParagraph()
	}
	return gfx.EventResult{Repaint: closedHeadingMenu}
}

// fileMenuCompositionFocus keeps popup pointer focus on the composing input.
func (state *model) fileMenuCompositionFocus(target gfx.ID) gfx.ID {
	focus := state.pendingCompositionFocus()
	if focus == (gfx.ID{}) {
		return gfx.ID{}
	}
	if state.chrome.fileMenuOpen || keepsEditingFocus(target) || target == statusModeID {
		return focus
	}
	return gfx.ID{}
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

	state.session.Current().Editor.MoveTo(state.outlines[index].Rune, false)
	return true
}

func (state *model) onScroll(event gfx.ScrollEvent) gfx.EventResult {
	defer state.runtime.enterUI()()
	if result := state.scrollMCPPicker(event); result.Handled {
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
	if state.chrome.appearanceOpen || state.chrome.statsOpen {
		return gfx.EventResult{Handled: true}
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
	if state.session.Pending() != nil || state.persistence.recentOpen {
		return gfx.EventResult{Handled: true}
	}
	if result := state.onProposalScroll(event); result.Handled {
		return result
	}
	if result := state.onAIChatScroll(event); result.Handled {
		return result
	}
	if result := state.codeBlock.scrollCodeLanguage(event); result.Handled {
		return result
	}
	point := ui.Point{X: event.X, Y: event.Y}
	if event.Modifiers&primaryModifier() != 0 && state.tree.fileAction != fileActionTrashConfirm && !state.chrome.linkOpen && state.slash.documentID == 0 && !state.chrome.headingMenuOpen && state.codeBlock.languageInput == nil && (contains(state.previewRect, point) || contains(state.sourceRect, point)) {
		return state.scrollFontZoom(event)
	}
	state.chrome.fontWheelDelta = 0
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
		state.previewScroll = max(minimum, min(state.previewScroll+event.DeltaY, maximum))
		state.writing.tracking = false
		state.anchor.active = false
		state.outlinePanel.followViewport = true
		state.outlinePanel.followPreview = true
		state.syncSplitScrollFromPreview()
	case contains(state.tree.rect, point):
		_, palette := state.look()
		rowH := palette.scaled(29)
		state.tree.scroll = max(0, min(state.tree.scroll+event.DeltaY, max(0, float32(len(state.visible))*rowH-state.tree.rect.Height)))
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

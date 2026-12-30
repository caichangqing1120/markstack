package main

import (
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func keybindingsEvent(event gfx.KeyEvent) keybindings.KeyEvent {
	return keybindings.KeyEvent{Key: uint16(event.Key), Modifiers: uint8(event.Modifiers), Text: event.Text, Release: event.Release}
}

func (state *model) shortcutContext(target gfx.ID) keybindings.Context {
	context := keybindings.ContextGlobal
	if target == sourceID && sourceIndentAvailable(state.mode, state.session.Current()) {
		context = keybindings.ContextSource
	} else if state.mode == renderedMode && target == htmlInputID && (state.html.active || state.html.atomic) {
		context = keybindings.ContextHTML
	} else if state.mode == renderedMode && target == tableInputID && state.table.active {
		context = keybindings.ContextTable
	} else if state.canFormatMarkdown() {
		context = keybindings.ContextMarkdown
		if target == richInputID && state.rich.active {
			context = keybindings.ContextRich
		} else if target == codeInputID && state.codeBlock.active {
			context = keybindings.ContextCode
		}
	}
	return context
}

func (state *model) topMenuShortcut(event gfx.KeyEvent, target gfx.ID) gfx.EventResult {
	if event.Release || event.Key == gfx.KeyEscape ||
		event.Key == gfx.KeySpace && event.Modifiers&^gfx.ModifierShift == 0 ||
		event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 ||
		event.Modifiers == 0 && (event.Key < gfx.KeyF1 || event.Key > gfx.KeyF12) ||
		!state.pendingFormatCompositionFocus().IsZero() {
		return gfx.EventResult{}
	}
	event.Target = target
	action := state.preferences.Shortcuts.Resolve(keybindingsEvent(event), state.shortcutContext(target))
	if action == keybindings.None {
		return gfx.EventResult{}
	}
	fileOpen, formatMenu := state.chrome.fileMenuOpen, state.chrome.formatMenu
	if action != keybindings.FileSave && action != keybindings.FileSaveAs {
		state.chrome.fileMenuOpen = false
	}
	state.chrome.formatMenu = markdownMenu{}
	result := state.onShortcut(event)
	if !result.Handled {
		state.chrome.fileMenuOpen, state.chrome.formatMenu = fileOpen, formatMenu
		return gfx.EventResult{Handled: true}
	}
	return result
}

func allowsTextInputEditingEvent(event gfx.KeyEvent) bool {
	primary := primaryModifier()
	if event.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl) == 0 {
		if event.Key == gfx.KeySpace && event.Modifiers == (gfx.ModifierAlt|gfx.ModifierShift) {
			return false
		}
		return true
	}
	key := strings.ToLower(event.Text)
	if event.Modifiers == primary {
		switch key {
		case "a", "c", "v", "x", "y", "z":
			return true
		}
	}
	if event.Modifiers == (primary|gfx.ModifierShift) && key == "z" {
		return true
	}
	return false
}

func isFocusedSettingsTextInput(state *model, target gfx.ID) bool {
	if !state.settingsOpen {
		return false
	}
	if state.settings.section == settingsShortcuts && state.settings.capturing != keybindings.None {
		return false
	}
	if target == settingsSearchID || target == shortcutSearchID || target == fontPickerSearchID && state.settings.fontPicker.open {
		return true
	}
	if state.settings.section == settingsExport && state.settings.templates.fields[target] != nil {
		return true
	}
	if state.settings.section == settingsImageHost && state.imageHost.form != nil && state.imageHost.form.fields[target] != nil {
		return true
	}
	if state.settings.section == settingsSync && state.sync.form != nil && state.sync.form.fields[target] != nil {
		return true
	}
	if (state.settings.section == settingsAI || state.settings.section == settingsMCP) && state.ai.form != nil && state.ai.form.fields[target] != nil {
		return true
	}
	return false
}

func isFocusedOverlayTextInput(state *model, target gfx.ID) bool {
	switch target {
	case quickCaptureInputID:
		return state.quickCapture.open
	case fileRenameInputID:
		return state.tree.tabRename.open
	case vaultGraphFilterID:
		return state.panels.vaultGraph.open
	case manuscriptBinderTitleID:
		return state.panels.manuscriptBinder.open
	case imageNameID:
		return state.media.imageInspector.open && state.media.imageInspector.rename != nil
	}
	return false
}

func (state *model) onShortcut(event gfx.KeyEvent) gfx.EventResult {
	defer state.runtime.enterUI()()
	if !event.Release && event.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl|gfx.ModifierAlt) != 0 {
		state.chrome.view.QuietChrome = false
		state.chrome.view.LastChromeWake = time.Now()
	}
	if state.session.Pending() != nil {
		return gfx.EventResult{Handled: true}
	}
	if state.quickCapture.open {
		if event.Key == gfx.KeySpace && event.Modifiers == (gfx.ModifierAlt|gfx.ModifierShift) {
			state.toggleQuickCapture()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Key == gfx.KeyEnter && event.Modifiers == primaryModifier() {
			return state.onQuickCaptureKey(event)
		}
		if isFocusedOverlayTextInput(state, event.Target) && allowsTextInputEditingEvent(event) {
			return gfx.EventResult{}
		}
		if event.Modifiers == 0 {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.updates.Prompt {
		return gfx.EventResult{Handled: true}
	}
	if retargeted, result, handled := state.shortcutFromRenderedContext(event); handled {
		return result
	} else {
		event = retargeted
	}
	if state.media.manager.open || state.persistence.diskWatch.confirm != nil || state.aux.crashModalOpen {
		if event.Modifiers == 0 {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.media.imageInspector.open {
		if isFocusedOverlayTextInput(state, event.Target) && allowsTextInputEditingEvent(event) {
			return gfx.EventResult{}
		}
		if event.Text == " " && event.Modifiers == 0 {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if (overlayDispatcher{state: state}).shortcutsBlockedByOverlay() && !state.chrome.fileMenuOpen {
		if state.panels.localHistory.open {
			if result, handled := state.onLocalHistoryKey(event); handled {
				return result
			}
		}
		if isFocusedOverlayTextInput(state, event.Target) && allowsTextInputEditingEvent(event) {
			return gfx.EventResult{}
		}
		if event.Modifiers == 0 && !state.persistence.recentOpen && state.tree.fileAction != fileActionTrashConfirm && !state.tree.itemMenu.open {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.settingsOpen {
		if result := state.onFontPickerKey(event); result.Handled {
			return result
		}
		if isFocusedSettingsTextInput(state, event.Target) && allowsTextInputEditingEvent(event) {
			return gfx.EventResult{}
		}
		return state.onSettingsShortcut(event)
	}
	if event.Key == gfx.KeySpace && event.Modifiers == (gfx.ModifierAlt|gfx.ModifierShift) {
		state.toggleQuickCapture()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Target == treeNameID && state.tree.fileAction != fileActionNone {
		if allowsTextInputEditingEvent(event) {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.preferences.Shortcuts.Matches(keybindings.PaletteFiles, keybindingsEvent(event)) || state.preferences.Shortcuts.Matches(keybindings.PaletteCommands, keybindingsEvent(event)) {
		if state.palette.query != nil {
			if _, composing := state.palette.query.Composition(); composing {
				return gfx.EventResult{Handled: true}
			}
		}
		return state.paletteCtrl().open(state.preferences.Shortcuts.Matches(keybindings.PaletteFiles, keybindingsEvent(event)), event.Target)
	}
	if state.palette.query != nil {
		if allowsTextInputEditingEvent(event) {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if !event.Release && event.Target == refPaneBodyID && state.panels.refPane.open && state.panels.refPane.chart == nil && state.preferences.Shortcuts.Matches(keybindings.SearchDocument, keybindingsEvent(event)) {
		state.paletteCtrl().openReference()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if result := state.panels.refPane.shortcut(state, event); result.Handled {
		return result
	}
	if result := state.onRenderedDocumentHistoryShortcut(event); result.Handled {
		return result
	}
	modifiers := event.Modifiers
	primary := primaryModifier()
	key := strings.ToLower(event.Text)
	action := state.preferences.Shortcuts.Resolve(keybindingsEvent(event), state.shortcutContext(event.Target))
	if event.Target == aiChatInputID && state.aiCtrl().aiChatVisible() {
		if _, composing := state.aiChat.editor.Composition(); composing {
			return gfx.EventResult{}
		}
	}
	if action == keybindings.AIQuickPrompt || action == keybindings.ViewAIChat {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		state.chrome.fileMenuOpen = false
		if action == keybindings.AIQuickPrompt {
			state.aiCtrl().openAIQuickPromptAt(event.Target)
		} else {
			state.aiCtrl().toggleAIChatPanel()
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if (event.Target == aiChatInputID || event.Target == aiInputID) && modifiers&primary != 0 {
		switch key {
		case "a", "c", "v", "x", "y", "z":
			return gfx.EventResult{}
		}
	}
	_, readingRow := event.Target.In(readingRows)
	_, readingLink := event.Target.In(previewLinks)
	if state.mode == readMode && state.session.Current() != nil && state.session.Current().Kind == workspace.MarkdownKind &&
		(event.Target == readModeID || readingRow || readingLink) {
		if event.Key == gfx.KeyEscape && !state.reading.Selection.Empty() {
			state.reading.Selection.Clear()
			state.reading.Dragging = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: readModeID}
		}
		if modifiers == primary {
			switch key {
			case "c":
				if value := state.preview.readingSelectedText(&state.reading, &state.parsed); value != "" {
					return gfx.EventResult{Handled: true, ClipboardText: value, Focus: readModeID}
				}
			case "a":
				current := state.session.Current()
				state.reading.Source, state.reading.DocumentID = current.Text(), current.ID
				state.reading.Selection.SelectAll(len(state.preview.blocks), state.preview.readingVisibleLength)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: readModeID}
			}
		}
	}
	switch action {
	case keybindings.CopyPlain:
		if !isDocumentEditorTarget(event.Target) && event.Target != renderedSelectionID && !(state.mode == readMode && (event.Target == readModeID || readingRow || readingLink)) {
			return gfx.EventResult{}
		}
		return copyPlain(state, documentPlainText(state))
	case keybindings.PastePlain:
		if !isDocumentEditorTarget(event.Target) && event.Target != renderedSelectionID {
			return gfx.EventResult{}
		}
		return pasteClipboardPlain(state)
	case keybindings.SourceIndentSelection, keybindings.SourceOutdent,
		keybindings.ListIndent, keybindings.ListOutdent,
		keybindings.CodeIndent, keybindings.CodeOutdent,
		keybindings.TableCellNext, keybindings.TableCellPrevious,
		keybindings.HTMLTableCellNext, keybindings.HTMLTableCellPrevious:
		return state.onContextTabShortcut(event, action)
	}
	if event.Target == codeInputID && state.codeBlock.active {
		switch {
		case action == keybindings.CodeExit:
			return state.exitCodeBlockToParagraph()
		case action == keybindings.CodeLanguage:
			return state.openCodeLanguage(state.codeBlock.renderedIndex)
		}
	}
	if action >= keybindings.TabSelect1 && action <= keybindings.TabSelect9 {
		return state.selectDocumentTab(int(action - keybindings.TabSelect1))
	}
	if action == keybindings.TabPrevious || action == keybindings.TabNext {
		return state.stepDocumentTab(action == keybindings.TabPrevious)
	}
	if !state.chrome.fileMenuOpen && !state.chrome.linkOpen {
		switch action {
		case keybindings.FontIncrease:
			state.zoomFont(2)
			return gfx.EventResult{Handled: true, Repaint: true}
		case keybindings.FontDecrease:
			state.zoomFont(-2)
			return gfx.EventResult{Handled: true, Repaint: true}
		case keybindings.FontReset:
			state.zoomFont(0)
			return gfx.EventResult{Handled: true, Repaint: true}
		case keybindings.InterfaceReset:
			state.zoomInterface(0)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if action == keybindings.ViewRendered || action == keybindings.ViewSource || action == keybindings.ViewSplit || action == keybindings.ViewRead || action == keybindings.ViewReference {
		if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		state.chrome.fileMenuOpen = false
		switch action {
		case keybindings.ViewRendered:
			state.cmdReg().setViewMode(renderedMode)
			if state.mode == renderedMode {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
			}
		case keybindings.ViewSource:
			if toggled, result := state.cmdReg().toggleSourceFromShortcut(event); toggled {
				return result
			}
			state.cmdReg().setViewMode(editMode)
			if state.mode == editMode {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
			}
		case keybindings.ViewSplit:
			state.cmdReg().toggleSplitMode()
		case keybindings.ViewReference:
			if !event.Repeat && state.cmdReg().enabled(cmdIDViewPinReference) {
				state.toggleReferencePane()
			}
		case keybindings.ViewRead:
			state.cmdReg().toggleReadMode()
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if action == keybindings.ViewSidebar {
		if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		state.chrome.fileMenuOpen = false
		state.panes.Sidebar = !state.panes.Sidebar
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if action == keybindings.ViewFormatBar {
		if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		state.chrome.fileMenuOpen = false
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) {
			next.HideFormatBar = !next.HideFormatBar
		})
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if action == keybindings.ViewOutline {
		if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		state.chrome.fileMenuOpen = false
		state.aiCtrl().toggleOutlinePane()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if action == keybindings.WritingTypewriter || action == keybindings.WritingFocus {
		state.toggleWritingMode(action == keybindings.WritingTypewriter)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if key == "a" && modifiers == primary && event.Target == codeInputID {
		return state.selectFencedCode()
	}
	if event.Target == tableInputID && action == keybindings.TableMore {
		return toggleTableMore(state)
	}
	if event.Target == tableInputID && action >= keybindings.TableRowAbove && action <= keybindings.TableDelete {
		return applyTableAction(state, markdownedit.TableAction(action-keybindings.TableRowAbove), false)
	}
	if result := state.onFormatShortcut(event, action); result.Handled {
		return result
	}
	if state.preferences.Shortcuts.Matches(keybindings.FormatTaskToggle, keybindingsEvent(event)) {
		if index, ok := event.Target.In(taskChecks); ok {
			return state.toggleTaskAt(index)
		}
		if event.Target == richInputID && state.rich.active && state.rich.block.Task {
			return state.toggleTaskAt(state.rich.index)
		}
	}
	if state.mode == renderedMode && state.html.atomic && state.html.selection.Card >= 0 && modifiers == primary && (key == "c" || key == "x") {
		a, b := state.html.selection.Range()
		value := state.html.source[a:b]
		if key == "x" {
			state.onHTMLAtomicText(vivaapp.TextEvent{Kind: vivaapp.TextCommandEvent, Command: vivaapp.TextDeleteBackward})
		}
		return gfx.EventResult{Handled: true, Repaint: key == "x", ClipboardText: value, Focus: htmlInputID}
	}
	if state.mode == renderedMode && state.html.crossSelection != nil && modifiers == primary {
		selection := state.html.crossSelection
		switch key {
		case "c":
			return gfx.EventResult{Handled: true, ClipboardText: selection.visible}
		case "x":
			if err := state.applyHTMLCrossSelection(""); err != nil {
				state.message = err.Error()
			}
			return gfx.EventResult{Handled: true, Repaint: true, ClipboardText: selection.visible, Focus: htmlInputID}
		case "v":
			value, err := vivaapp.ClipboardText()
			if err == nil && value != "" {
				err = state.applyHTMLCrossSelection(value)
			}
			if err != nil {
				state.message = err.Error()
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
		}
	}
	if action == keybindings.SearchDocument {
		openDocumentFind(state)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: findInputID}
	}
	if action == keybindings.SearchWorkspace {
		state.openWorkspaceSearch()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: workspaceQueryID}
	}
	if state.mode == renderedMode && state.selection.active && event.Target != aiInputID && event.Target != aiChatInputID && modifiers == primary && (key == "c" || key == "x" || key == "v") {
		return renderedSelectionClipboard(state, key)
	}
	if event.Target == richInputID && state.mode == renderedMode && state.rich.active && !state.chrome.linkOpen && !state.find.open && !state.selection.active && action == keybindings.SlashOpen {
		if state.refuseComposingFormat() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
		}
		return state.startSlashMenu(true)
	}
	fromFileMenu := state.chrome.fileMenuOpen
	if action == keybindings.FileSaveAs {
		state.chrome.fileMenuOpen = false
		if fromFileMenu {
			state.saveFromFileMenu(true)
		} else {
			state.saveActive(true)
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	switch action {
	case keybindings.FileNew, keybindings.FileDailyNote, keybindings.FileOpen, keybindings.AppSettings, keybindings.FileSave, keybindings.SearchFilename:
	default:
		return gfx.EventResult{}
	}
	state.chrome.fileMenuOpen = false
	switch action {
	case keybindings.FileNew:
		return state.newDocument()
	case keybindings.FileDailyNote:
		state.openDailyNote()
	case keybindings.FileOpen:
		state.openFiles()
	case keybindings.AppSettings:
		if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
		openSettingsClean(state, settingsGeneral)
	case keybindings.FileSave:
		if fromFileMenu {
			state.saveFromFileMenu(false)
		} else {
			state.saveActive(false)
		}
	case keybindings.SearchFilename:
		state.find.open = false
		state.workspaceSearch.cancelWorkspaceSearch()
		state.workspaceSearch.open = false
		state.workspaceSearch.rect = ui.Rect{}
		state.workspaceSearch.resultsRect = ui.Rect{}
		state.panes.Sidebar = true
		return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) onContextTabShortcut(event gfx.KeyEvent, action keybindings.Action) gfx.EventResult {
	if state.chrome.fileMenuOpen || !state.chrome.formatMenu.trigger.IsZero() || state.chrome.headingMenuOpen || state.chrome.linkOpen || state.slash.documentID != 0 || state.table.moreOpen {
		return gfx.EventResult{}
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	switch action {
	case keybindings.SourceIndentSelection, keybindings.SourceOutdent:
		if event.Target == sourceID && sourceIndentAvailable(state.mode, state.session.Current()) {
			selection := state.session.Current().Editor.Selection()
			if selection.Start != selection.End || action == keybindings.SourceOutdent {
				indentSource(state, action == keybindings.SourceOutdent)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
			}
		}
	case keybindings.ListIndent, keybindings.ListOutdent:
		if !state.canFormatMarkdown() {
			return gfx.EventResult{}
		}
		outdent := action == keybindings.ListOutdent
		if event.Target == richInputID && state.mode == renderedMode && state.rich.active {
			return state.indentRenderedList(outdent)
		}
		if event.Target == sourceID && (state.mode == editMode || state.mode == splitMode) {
			current := state.session.Current()
			source := current.Text()
			caret := byteOffsetOfRune(source, current.Editor.Caret())
			_, prefix, _ := markdownedit.SplitFormatPrefix(source[markdownedit.FormatLineStart(source, caret):markdownedit.FormatLineEnd(source, caret)])
			if prefix != "" && markdownedit.FormatHeadingLevel(prefix) == 0 && prefix[0] != '>' {
				context := state.formatContext()
				if context.block.List != nil {
					state.indentFormatSource(context, outdent)
					return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
				}
			}
		}
	case keybindings.CodeIndent, keybindings.CodeOutdent:
		if event.Target == codeInputID && state.mode == renderedMode && state.codeBlock.active && state.canFormatMarkdown() {
			state.indentFencedCode(action == keybindings.CodeOutdent)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}
		}
	case keybindings.TableCellNext, keybindings.TableCellPrevious:
		if event.Target == tableInputID && state.mode == renderedMode && state.table.active {
			return navigateTableCell(state, action == keybindings.TableCellPrevious)
		}
	case keybindings.HTMLTableCellNext, keybindings.HTMLTableCellPrevious:
		if event.Target == htmlInputID && state.mode == renderedMode && state.html.active {
			return state.navigateHTMLTable(action == keybindings.HTMLTableCellPrevious)
		}
	}
	return gfx.EventResult{}
}

func (state *model) stepDocumentTab(previous bool) gfx.EventResult {
	count := len(state.session.Tabs)
	if count == 0 {
		return gfx.EventResult{Handled: true}
	}
	step := 1
	if previous {
		step = -1
	}
	return state.selectDocumentTab((state.session.Active + step + count) % count)
}

func (state *model) selectDocumentTab(index int) gfx.EventResult {
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	if index >= 0 && index < len(state.session.Tabs) && index != state.session.Active && state.prepareDocumentNavigation() {
		state.session.Active = index
		state.resetDocumentView()
		state.chrome.fileMenuOpen = false
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

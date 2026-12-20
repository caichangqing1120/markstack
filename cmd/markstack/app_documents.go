package main

import (
	"errors"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"path/filepath"
	"slices"
	"strings"
)

func (state *model) openFolder() {
	if !state.prepareDocumentNavigation() {
		return
	}
	root, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: state.local("选择工作区", "Choose workspace")})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	previousRoot := state.session.Root
	changed, err := state.session.RequestWorkspace(root)
	if err != nil {
		state.message = err.Error()
	} else if changed {
		finishWorkspaceSwitch(state, previousRoot, true)
	}
}

func (state *model) openFiles() {
	if !state.prepareDocumentNavigation() {
		return
	}
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: state.local("打开文档", "Open document")})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	state.openDocumentsFrom(paths, openFromApplication)
}

func (state *model) openFile(path string) bool {
	opened, _ := openFileResult(state, path)
	return opened
}

func openFileResult(state *model, path string) (bool, error) {
	return state.openDocumentsFrom([]string{path}, openFromApplication)
}

func (state *model) saveActive(choosePath bool) {
	state.saveActiveWithPicker(choosePath, app.SaveFile)
}

func (state *model) saveActiveWithPicker(choosePath bool, saveFile func(app.SaveFileOptions) (string, error)) {
	current := state.session.Current()
	if current == nil {
		return
	}
	if current.ReadOnly() {
		state.message = largeFilePreviewLabel(state.local)
		return
	}
	if state.documentComposing(current) {
		state.message = session.ErrCompositionPending.Error()
		if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
			state.focusRequest = focus
			state.invalidator.Invalidate()
		}
		return
	}
	if !state.flushCardDraft() {
		return
	}
	if choosePath && current.Path != "" && len(state.media.pendingImageRenames[current.ID]) > 0 {
		state.message = state.local("当前文档包含未保存的图片重命名，请先保存或撤销后再另存为", "Save or undo pending image renames before Save As")
		return
	}
	path := ""
	if choosePath || current.Path == "" {
		var err error
		path, err = saveFile(app.SaveFileOptions{
			Title: state.local("保存文档", "Save document"), SuggestedName: current.Title, DefaultExtension: saveExtension(current),
		})
		if errors.Is(err, app.ErrCanceled) {
			return
		}
		if err != nil {
			state.message = err.Error()
			return
		}
	}
	priorPath, priorLocation := current.Path, current.SavedLocation()
	if err := state.session.Save(state.session.Active, path); err != nil {
		state.message = err.Error()
		state.noteEncodingSaveFailure(current, err)
		if current.Path != "" && errors.Is(err, workspace.ErrConflict) {
			state.observeDisk(current, true)
		}
	} else {
		if state.chrome.encodingFailureID == current.ID {
			state.chrome.encodingFailureID = 0
		}
		state.media.commitPendingImageRenames(state.session.Current().ID)
		state.persistence.recordLocalSnapshot(state.session.Current())
		state.syncCoord().scheduleAutoSync()
		state.message = state.local("已保存 ", "Saved ") + state.session.Current().Title
		state.showToast("已保存", "Saved")
		offerMovedArticleAssets(state, current, priorPath, priorLocation)
		state.recordRecentFile(state.session.Current().Path)
		if daemon := workspace.PeekVaultDaemon(state.session.Root); daemon != nil && state.session.Current().Path != "" {
			daemon.MarkDirty(state.session.Current().Path)
		}
	}
}

func (state *model) resolve(decision session.Decision) {
	state.resolveWithSavePicker(decision, app.SaveFile)
}

func (state *model) resolveWithSavePicker(decision session.Decision, saveFile func(app.SaveFileOptions) (string, error)) {
	confirmation := state.session.Pending()
	if confirmation == nil {
		return
	}
	if decision == session.Discard && state.updates.autoInstall {
		return
	}
	if decision == session.Save && confirmation.Document == state.session.Current() && state.documentComposing(confirmation.Document) {
		state.message = session.ErrCompositionPending.Error()
		return
	}
	if decision == session.Save && confirmation.Document == state.session.Current() && !state.flushCardDraft() {
		return
	}
	path := ""
	if decision == session.Save && confirmation.Document.Path == "" {
		var err error
		path, err = saveFile(app.SaveFileOptions{
			Title: state.local("保存文档", "Save document"), SuggestedName: confirmation.Document.Title, DefaultExtension: saveExtension(confirmation.Document),
		})
		if errors.Is(err, app.ErrCanceled) {
			return
		}
		if err != nil {
			state.message = err.Error()
			return
		}
		if pending := state.session.Pending(); pending == nil || *pending != *confirmation {
			state.message = state.local("待保存文档已变化，请重新确认", "The document changed. Confirm again before saving.")
			return
		}
	}
	previousRoot := state.session.Root
	completed, err := state.session.Resolve(decision, path)
	if err != nil {
		state.message = err.Error()
		return
	}
	if decision == session.Save && confirmation.Document.Path != "" {
		state.media.commitPendingImageRenames(confirmation.Document.ID)
		state.syncCoord().scheduleAutoSync()
		state.recordRecentFile(confirmation.Document.Path)
	}
	if decision == session.Discard {
		state.media.deferredImageRollbacks = append(state.media.deferredImageRollbacks, confirmation.Document)
	}
	if decision == session.Cancel {
		state.media.deferredImageRollbacks = nil
		state.allowClose = nil
		state.persistence.quitDiscarded = false
		state.persistence.sessionWriter.markDirty()
		if state.updates.quitPending {
			state.updates.quitPending = false
			state.updates.autoInstall = false
			state.openSettingsSection(settingsAbout)
		}
		return
	}
	if confirmation.Action == session.Quit && decision == session.Discard {
		state.persistence.quitDiscarded = true
		state.persistence.sessionWriter.markDirty()
	}
	if !completed {
		return
	}
	if len(state.media.deferredImageRollbacks) > 0 {
		for _, doc := range state.media.deferredImageRollbacks {
			state.media.rollbackPendingImageRenames(previousRoot, doc)
		}
		state.media.deferredImageRollbacks = nil
	}
	if confirmation.Action == session.SwitchWorkspace {
		finishWorkspaceSwitch(state, previousRoot, false)
	}
	if confirmation.Action == session.Quit {
		if !state.updates.quitPending {
			state.finishQuitRecovery()
		}
		if state.allowClose != nil {
			state.workspaceSearch.cancelWorkspaceSearch()
			allow := state.allowClose
			state.allowClose = nil
			allow()
		}
	}
}

func (state *model) finishQuitRecovery() {
	state.persistence.recovery.SetDiscarded(state.persistence.quitDiscarded)
	state.scheduleRecovery()
}

func saveExtension(document *session.Document) string {
	switch document.Kind {
	case workspace.RichHTMLKind:
		return "mh"
	case workspace.PlainKind:
		return "txt"
	case workspace.CodeKind:
		if extension := strings.TrimPrefix(filepath.Ext(document.Path), "."); extension != "" {
			return extension
		}
		return "go"
	}
	return "md"
}

func (state *model) prepareDocumentNavigation() bool {
	if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
		state.focusRequest = focus
		return false
	}
	if !state.flushCardDraft() {
		return false
	}
	if current := state.session.Current(); current != nil {
		state.syncRendered(current)
		state.syncCodeBlock(current)
		syncTableCell(state, current)
	}
	return true
}

func (state *model) resetDocumentView() {
	state.syncDocumentGenerations()
	for id := range state.cards.metadata {
		if !slices.ContainsFunc(state.session.Tabs, func(doc *session.Document) bool { return doc.ID == id }) {
			delete(state.cards.metadata, id)
		}
	}
	for id, binding := range state.cards.csvGridTabs {
		if !slices.ContainsFunc(state.session.Tabs, func(doc *session.Document) bool { return doc.ID == id && doc.Path == binding.path }) {
			delete(state.cards.csvGridTabs, id)
		}
	}
	state.storeDocumentView()
	if current := state.session.Current(); current == nil || state.viewDocument == nil || current.Editor != state.viewDocument.Editor {
		state.preview = previewView{}
		state.parsed = markdown.Document{}
		state.compositionPreview = markdown.Document{}
	}
	state.source = components.CodeEditor{}
	state.codeHighlight = codeHighlightCache{}
	state.media.markdownSource = ""
	state.media.markdownPath = ""
	state.media.markdownID = 0
	state.media.markdownBlocks = nil
	state.media.markdownInlineBlocks = nil
	state.media.imageInspector = imageInspectorState{}
	state.rich = renderedEditor{}
	state.table = tableEditor{}
	state.codeBlock = codeBlockEditor{}
	state.html = richHTMLView{}
	state.selection = renderedSelection{}
	state.readingSelection.Clear()
	state.readingDragging = false
	state.readingSource, state.readingDocumentID = "", 0
	state.chrome.headingMenuOpen = false
	state.chrome.formatMenu = markdownMenu{}
	state.chrome.linkOpen, state.sourceLink = false, sourceLinkSelection{}
	state.chrome.quietChrome = false
	state.chrome.docTitleMenuOpen = false
	state.chrome.inPaperTOCPopover = false
	state.slash = slashMenu{}
	state.gutter = gutterState{hoverBlock: -1, menuBlock: -1, dragBlock: -1}
	state.find.open = false
	state.find.matches = nil
	state.find.ends = nil
	state.find.visual = nil
	state.find.document = 0
	state.find.deferred = false
	state.find.positionDeferred = false
	state.previewScroll = 0
	state.stopPreviewGlide()
	state.writing = writingMotion{}
	state.sourceShift = 0
	state.anchor = scrollMotion{}
	if loc := state.sourceLocation; loc != nil {
		tabAlive := slices.ContainsFunc(state.session.Tabs, func(doc *session.Document) bool { return doc.ID == loc.documentID })
		if !loc.hasDraft() || !tabAlive {
			state.sourceLocation = nil
		}
	}
	state.pendingAnchor = -1
	state.pendingSourceAnchor = -1
	state.sourceAnchor = scrollMotion{}
	state.linkPress = ""
	state.previewLinkHits = nil
	state.historyReveal = false
	state.message = ""
	if current := state.session.Current(); current != nil {
		if _, grid := state.csvBinding(current); grid {
			state.mode = renderedMode
		} else if current.ReadOnly() || current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind {
			if state.mode != editMode {
				if !state.chrome.forcedSourceMode {
					state.chrome.preferredMarkdownMode = state.mode
					state.chrome.hasPreferredMarkdownMode = true
				}
				state.chrome.forcedSourceMode = true
				state.mode = editMode
			}
		} else if current.Kind == workspace.MarkdownKind && state.chrome.forcedSourceMode {
			state.chrome.forcedSourceMode = false
			if state.chrome.hasPreferredMarkdownMode && state.cmdReg().canUseViewMode(state.chrome.preferredMarkdownMode) {
				state.mode = state.chrome.preferredMarkdownMode
			}
		} else if current.Kind == workspace.RichHTMLKind {
			if state.mode == splitMode {
				if !state.chrome.forcedSourceMode {
					state.chrome.preferredMarkdownMode = splitMode
					state.chrome.hasPreferredMarkdownMode = true
				}
				state.chrome.forcedSourceMode = true
				state.mode = renderedMode
			} else if state.chrome.forcedSourceMode {
				if state.chrome.hasPreferredMarkdownMode && state.chrome.preferredMarkdownMode == readMode {
					state.mode = readMode
					state.chrome.forcedSourceMode = false
				} else {
					state.mode = renderedMode
				}
			}
		}
	}
	state.restoreDocumentView()
}

func (state *model) newDocument() gfx.EventResult {
	state.chrome.fileMenuOpen = false
	if !state.prepareDocumentNavigation() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	state.session.NewDocument()
	state.retainSingleDocumentTabs()
	if state.mode == readMode {
		state.mode = editMode
	}
	state.resetDocumentView()
	focus := sourceID
	if state.mode == renderedMode && state.openVirtualParagraph(0, 0) {
		focus = richInputID
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
}

func (state *model) newDocumentFromControl() {
	result := state.newDocument()
	state.focusRequest, state.focusReset = result.Focus, true
}

func (state *model) newFromTemplate(kind session.Template) {
	state.chrome.fileMenuOpen = false
	if _, err := state.session.NewFromTemplate(kind); err != nil {
		state.message = err.Error()
		return
	}
	state.retainSingleDocumentTabs()
	if state.mode == readMode {
		state.mode = editMode
	}
	state.resetDocumentView()
	if state.mode != renderedMode {
		state.deferEditingFocus()
	}
}

func (state *model) newRichHTML() {
	state.chrome.fileMenuOpen = false
	document := state.session.NewRichHTML()
	state.retainSingleDocumentTabs()
	state.mode = renderedMode
	state.resetDocumentView()
	state.html.sync(document)
	state.focusRequest = state.activateHTMLLeafAt(0, 0).Focus
	state.invalidator.Invalidate()
}

func (state *model) toggleTheme() {
	mode := "dark"
	if effectiveDarkMode(state) {
		mode = "light"
	}
	next := state.preferences
	applyAppearanceMode(state, &next, mode)
	state.changeSettings(next)
}

func (state *model) deferEditingFocus() {
	state.focusRequest, state.focusReset = sourceID, true
}

func (state *model) refresh() {
	state.chrome.customThemes.Invalidate()
	if state.session.Root == "" {
		return
	}
	nodes, err := workspace.Scan(state.session.Root)
	if err != nil {
		state.message = err.Error()
		return
	}
	state.session.Nodes = mergeLazyExpandedSubtrees(state, nodes)
	state.tree.invalidateTreeCache()
	state.html.clearImages()
	state.media.markdownPath = ""
	state.media.markdownBlocks = nil
	state.media.markdownInlineBlocks = nil
	state.message = state.local("文件树已刷新", "File tree refreshed")
}

func byteOffsetOfRune(value string, index int) int {
	for offset := range value {
		if index == 0 {
			return offset
		}
		index--
	}
	return len(value)
}

func contains(rect ui.Rect, point ui.Point) bool {
	return rect.Width > 0 && point.X >= rect.X && point.X < rect.X+rect.Width && point.Y >= rect.Y && point.Y < rect.Y+rect.Height
}

package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/assetledger"
	"markstack/internal/session"
	"markstack/internal/viewportmotion"
	"markstack/internal/workspace"
)

func (state *model) openFolder() {
	if !state.prepareDocumentNavigation() {
		return
	}
	root, err := vivaapp.OpenDirectory(vivaapp.OpenDirectoryOptions{InitialDirectory: state.session.PickerDirectory(), Title: state.local("选择工作区", "Choose workspace")})
	if errors.Is(err, vivaapp.ErrCanceled) {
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
	paths, err := vivaapp.OpenFiles(vivaapp.OpenFileOptions{InitialDirectory: state.session.PickerDirectory(), AllowMultiple: true, Title: state.local("打开文档", "Open document")})
	if errors.Is(err, vivaapp.ErrCanceled) {
		return
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	state.openDocumentsFrom(paths, openFromApplication)
}

func (state *model) openFile(path string) bool {
	opened, _ := state.openDocumentsFrom([]string{path}, openFromApplication)
	return opened
}

func (state *model) saveActive(choosePath bool) {
	state.saveActiveWithPicker(choosePath, vivaapp.SaveFile)
}

// Native save panels can dispatch edits and tab changes before returning.
// Bind their result to the draft that requested the destination.
func (state *model) pickDocumentSavePath(document *session.Document, pick func(vivaapp.SaveFileOptions) (string, error)) (string, bool) {
	active, pending := state.session.Current(), state.session.Pending()
	editor, revision, previousPath := document.Editor, document.Editor.TrackEdits(), document.Path
	path, err := pick(vivaapp.SaveFileOptions{
		Title: state.local("保存文档", "Save document"), SuggestedName: document.Title, DefaultExtension: saveExtension(document),
	})
	if modelIsClosed(state) || errors.Is(err, vivaapp.ErrCanceled) {
		return "", false
	}
	if err != nil {
		state.message = err.Error()
		return "", false
	}
	if path == "" {
		// Session.Save uses an empty path to mean "save in place".
		state.message = session.ErrPathRequired.Error()
		return "", false
	}
	now := state.session.Pending()
	sameRequest := pending == nil && now == nil || pending != nil && now != nil && *pending == *now
	if !sameRequest || state.session.Current() != active || document.Path != previousPath ||
		document.Editor != editor || editor.TrackEdits() != revision || state.documentComposing(document) || state.hasCommittedProjectionFor(document) {
		state.message = state.local("待保存文档已变化，请重新确认", "The document changed. Confirm again before saving.")
		return "", false
	}
	return path, true
}

func (state *model) saveActiveWithPicker(choosePath bool, saveFile func(vivaapp.SaveFileOptions) (string, error)) {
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
	if choosePath && current.Path != "" && len(state.media.renames.Pending[current.ID]) > 0 {
		state.message = state.local("当前文档包含未保存的图片重命名，请先保存或撤销后再另存为", "Save or undo pending image renames before Save As")
		return
	}
	path := ""
	if choosePath || current.Path == "" {
		var ok bool
		path, ok = state.pickDocumentSavePath(current, saveFile)
		if !ok {
			return
		}
	}
	priorPath, priorLocation := current.Path, current.SavedLocation()
	if err := state.session.Save(state.session.Active, path); err != nil {
		state.message = err.Error()
		state.chrome.noteEncodingSaveFailure(current, err)
		if current.Path != "" && errors.Is(err, workspace.ErrConflict) {
			state.observeDisk(current, true)
		}
	} else {
		if state.chrome.view.EncodingFailureID == current.ID {
			state.chrome.view.EncodingFailureID = 0
		}
		state.media.commitPendingImageRenames(state.session.Current().ID)
		state.persistence.recordLocalSnapshot(state.session.Current())
		state.syncCoord().scheduleAutoSync()
		state.message = state.local("已保存 ", "Saved ") + state.session.Current().Title
		state.chrome.savedStatus = state.message
		state.showToast("已保存", "Saved")
		state.toast.savedDocumentID = current.ID
		state.reportListSaveWarning(current)
		offerMovedArticleAssets(state, current, priorPath, priorLocation)
		state.recordRecentFiles([]string{state.session.Current().Path})
		if daemon := workspace.PeekVaultDaemon(state.session.Root); daemon != nil && state.session.Current().Path != "" {
			daemon.MarkDirty(state.session.Current().Path)
		}
	}
}

func (state *model) resolve(decision session.Decision) {
	state.resolveWithSavePicker(decision, vivaapp.SaveFile)
}

func (state *model) resolveWithSavePicker(decision session.Decision, saveFile func(vivaapp.SaveFileOptions) (string, error)) {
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
		var ok bool
		path, ok = state.pickDocumentSavePath(confirmation.Document, saveFile)
		if !ok {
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
		state.recordRecentFiles([]string{confirmation.Document.Path})
	}
	if decision == session.Discard {
		state.media.renames.DeferredRollbacks = append(state.media.renames.DeferredRollbacks, confirmation.Document)
	}
	if decision == session.Cancel {
		state.media.renames.DeferredRollbacks = nil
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
	if len(state.media.renames.DeferredRollbacks) > 0 {
		for _, item := range state.media.renames.DeferredRollbacks {
			if doc, ok := item.(*session.Document); ok && doc != nil {
				state.media.renames.RollbackPending(previousRoot, assetledger.RollbackDocument{ID: doc.ID, Path: doc.Path, SavedLocation: doc.SavedLocation()})
			}
		}
		state.media.renames.DeferredRollbacks = nil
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
		state.syncCodeBlockEdit(current, nil)
		syncTableCell(state, current)
	}
	return true
}

func (state *model) resetDocumentView() {
	rp := &state.panels.refPane
	if rp.root != state.session.Root || (rp.Document != nil && !slices.Contains(state.session.Tabs, rp.Document)) {
		rp.clear()
	}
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
	// Projection caches belong to the document. Replacing its source editor
	// resets navigation and input below, but retains the preview configuration.
	if current := state.session.Current(); current == nil || current != state.documentView.document {
		state.preview = previewView{}
		state.parsed = markdown.Document{}
	}
	state.source = components.CodeEditor{}
	state.codeHighlight = codeHighlightCache{}
	state.media.markdownSource = ""
	state.media.markdownPath = ""
	state.media.markdownID = 0
	state.media.markdownBlocks = nil
	state.media.markdownInlineBlocks = nil
	state.media.imageInspector = imageInspectorState{}
	(activeSurfaceController{state: state}).DeactivateAll()
	state.html = richHTMLView{}
	state.reading.Selection.Clear()
	state.reading.Dragging = false
	state.reading.Source, state.reading.DocumentID = "", 0
	state.chrome.headingMenuOpen = false
	state.chrome.formatMenu = markdownMenu{}
	state.chrome.linkOpen, state.sourceLink = false, sourceLinkSelection{}
	state.chrome.view.QuietChrome = false
	state.chrome.docTitleMenuOpen = false
	state.chrome.inPaperTOCPopover = false
	state.slash = slashMenu{}
	state.gutter = gutterState{hoverBlock: -1, menuBlock: -1, dragBlock: -1}
	state.find.open = false
	state.find.matches = nil
	state.find.engine.Ends = nil
	state.find.visual = nil
	state.find.engine.Document = 0
	state.find.engine.Deferred = false
	state.find.engine.PositionDeferred = false
	state.previewScroll = 0
	state.viewport.Stop()
	state.writing = writingMotion{}
	state.sourceShift = 0
	state.anchor = scrollMotion{}
	if loc := state.sourceLocation; loc != nil {
		tabAlive := slices.ContainsFunc(state.session.Tabs, func(doc *session.Document) bool { return doc.ID == loc.documentID })
		if !loc.hasDraft() || !tabAlive {
			state.sourceLocation = nil
		}
	}
	state.viewport.PendingAnchor = -1
	state.viewport.PendingSourceAnchor = -1
	state.viewport.SourceAnchor = viewportmotion.Motion{}
	state.linkPress = ""
	state.previewLinkHits = nil
	state.historyReveal = false
	state.message, state.chrome.savedStatus = "", ""
	if current := state.session.Current(); current != nil {
		if _, grid := state.csvBinding(current); grid {
			state.mode = renderedMode
		} else if current.ReadOnly() || current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind {
			if state.mode != editMode {
				if !state.chrome.view.ForcedSourceMode {
					state.chrome.view.PreferredMarkdownMode = state.mode
					state.chrome.view.HasPreferredMarkdownMode = true
				}
				state.chrome.view.ForcedSourceMode = true
				state.mode = editMode
			}
		} else if current.Kind == workspace.MarkdownKind && state.chrome.view.ForcedSourceMode {
			state.chrome.view.ForcedSourceMode = false
			if state.chrome.view.HasPreferredMarkdownMode && state.cmdReg().canUseViewMode(state.chrome.view.PreferredMarkdownMode) {
				state.mode = state.chrome.view.PreferredMarkdownMode
			}
		} else if current.Kind == workspace.RichHTMLKind {
			if state.mode == splitMode {
				if !state.chrome.view.ForcedSourceMode {
					state.chrome.view.PreferredMarkdownMode = splitMode
					state.chrome.view.HasPreferredMarkdownMode = true
				}
				state.chrome.view.ForcedSourceMode = true
				state.mode = renderedMode
			} else if state.chrome.view.ForcedSourceMode {
				if state.chrome.view.HasPreferredMarkdownMode && state.chrome.view.PreferredMarkdownMode == readMode {
					state.mode = readMode
					state.chrome.view.ForcedSourceMode = false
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

func (state *model) toggleTheme() {
	mode := "dark"
	if effectiveDarkMode(state) {
		mode = "light"
	}
	next := state.preferences
	applyAppearanceMode(&next, mode, state.dark)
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

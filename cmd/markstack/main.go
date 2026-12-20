package main

import (
	"context"
	"errors"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/singleinstance"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"log"
	"markstack/assets"
	"markstack/internal/aiclient"
	"markstack/internal/buildinfo"
	"markstack/internal/i18n"
	"markstack/internal/mcpserver"
	"markstack/internal/session"
	"markstack/internal/updater"
	"markstack/internal/workspace"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var (
	controlTree         = gfx.Tree{}
	page                = controlTree.Feature("markstack")
	fileRows            = controlTree.Sub(page, controlTree.Name("files"))
	rootSelectID        = controlTree.ID(page, "workspace-root-select")
	fileNewID           = controlTree.ID(page, "file-tree-new-file")
	folderNewID         = controlTree.ID(page, "file-tree-new-folder")
	treeOpenRootID      = controlTree.ID(page, "file-tree-open-root")
	treeRenameID        = controlTree.ID(page, "file-tree-rename")
	treeTrashID         = controlTree.ID(page, "file-tree-trash")
	treeNameID          = controlTree.ID(page, "file-tree-name")
	treeApplyID         = controlTree.ID(page, "file-tree-apply")
	treeCancelID        = controlTree.ID(page, "file-tree-cancel")
	treeTrashApproveID  = controlTree.ID(page, "file-tree-trash-approve")
	treeTrashCancelID   = controlTree.ID(page, "file-tree-trash-cancel")
	treeTrashScope      = controlTree.ID(page, "file-tree-trash-scope")
	treeTrashBackdropID = controlTree.ID(page, "file-tree-trash-backdrop")
	folderRows          = controlTree.Sub(page, controlTree.Name("folders"))
	workspaceResultRows = controlTree.Sub(page, controlTree.Name("workspace-results"))
	tabRows             = controlTree.Sub(page, controlTree.Name("tabs"))
	tabClose            = controlTree.Sub(page, controlTree.Name("tab-close"))
	outlineRows         = controlTree.Sub(page, controlTree.Name("outline"))
	previewLinks        = controlTree.Sub(page, controlTree.Name("preview-links"))
	previewImages       = controlTree.Sub(page, controlTree.Name("preview-images"))
	previewInlineImages = controlTree.Sub(page, controlTree.Name("preview-inline-images"))
	imageScope          = controlTree.ID(page, "image-scope")
	imageBackdropID     = controlTree.ID(page, "image-backdrop")
	imageCanvasID       = controlTree.ID(page, "image-canvas")
	imageZoomInID       = controlTree.ID(page, "image-zoom-in")
	imageZoomOutID      = controlTree.ID(page, "image-zoom-out")
	imageFitID          = controlTree.ID(page, "image-fit")
	imageCloseID        = controlTree.ID(page, "image-close")
	renderedRows        = controlTree.Sub(page, controlTree.Name("rendered-rows"))
	htmlLeafRows        = controlTree.Sub(page, controlTree.Name("html-leaves"))
	htmlBlocks          = controlTree.Sub(page, controlTree.Name("html-blocks"))
	htmlLinks           = controlTree.Sub(page, controlTree.Name("html-links"))
	htmlImages          = controlTree.Sub(page, controlTree.Name("html-images"))
	htmlInputID         = controlTree.ID(page, "html-input")
	taskChecks          = controlTree.Sub(page, controlTree.Name("task-checks"))
	renderedSelectionID = controlTree.ID(page, "rendered-selection")
	readingRows         = controlTree.Sub(page, controlTree.Name("reading-rows"))
	renderedTrailingID  = controlTree.ID(page, "rendered-trailing")
	headingLevels       = controlTree.Sub(page, controlTree.Name("heading-levels"))
	blockFormats        = controlTree.Sub(page, controlTree.Name("block-formats"))
	headingMenuID       = controlTree.ID(page, "heading-menu")
	boldBlockID         = controlTree.ID(page, "bold-block")
	italicBlockID       = controlTree.ID(page, "italic-block")
	strikeBlockID       = controlTree.ID(page, "strike-block")
	linkBlockID         = controlTree.ID(page, "link-block")
	linkInputID         = controlTree.ID(page, "link-input")
	linkApplyID         = controlTree.ID(page, "link-apply")
	linkCancelID        = controlTree.ID(page, "link-cancel")
	findDocumentID      = controlTree.ID(page, "find-document")
	findInputID         = controlTree.ID(page, "find-input")
	replaceInputID      = controlTree.ID(page, "replace-input")
	findPreviousID      = controlTree.ID(page, "find-previous")
	findNextID          = controlTree.ID(page, "find-next")
	findCloseID         = controlTree.ID(page, "find-close")
	findCaseID          = controlTree.ID(page, "find-case")
	findRegexID         = controlTree.ID(page, "find-regex")
	findScopeID         = controlTree.ID(page, "find-scope")
	replaceOneID        = controlTree.ID(page, "replace-one")
	replaceAllID        = controlTree.ID(page, "replace-all")
	fileMenuScope       = controlTree.ID(page, "file-menu-scope")
	fileMenuID          = controlTree.ID(page, "file-menu")
	fileMenuBackdropID  = controlTree.ID(page, "file-menu-backdrop")
	menuNewID           = controlTree.ID(page, "menu-new")
	recentMenuID        = controlTree.ID(page, "menu-recent")
	recentScope         = controlTree.ID(page, "recent-scope")
	recentBackdropID    = controlTree.ID(page, "recent-backdrop")
	recentWorkspacesID  = controlTree.ID(page, "recent-workspaces")
	recentFilesID       = controlTree.ID(page, "recent-files")
	recentClearID       = controlTree.ID(page, "recent-clear")
	recentPruneID       = controlTree.ID(page, "recent-prune")
	recentCloseID       = controlTree.ID(page, "recent-close")
	recentRows          = controlTree.Sub(page, controlTree.Name("recent-rows"))
	recentRowRemoveIDs  = controlTree.Sub(page, controlTree.Name("recent-row-remove"))
	noteTemplateID      = controlTree.ID(page, "note-template")
	proposalTemplateID  = controlTree.ID(page, "proposal-template")
	newRichHTMLID       = controlTree.ID(page, "new-rich-html")

	openFolderID          = controlTree.ID(page, "open-folder")
	openFileID            = controlTree.ID(page, "open-file")
	newFileID             = controlTree.ID(page, "new")
	topAutoSaveID         = controlTree.ID(page, "top-auto-save")
	topSaveID             = controlTree.ID(page, "top-save")
	topSaveAsID           = controlTree.ID(page, "top-save-as")
	topFontDecreaseID     = controlTree.ID(page, "top-font-decrease")
	topFontResetID        = controlTree.ID(page, "top-font-reset")
	topFontIncreaseID     = controlTree.ID(page, "top-font-increase")
	topExportMenuID       = controlTree.ID(page, "top-export-menu")
	topExportPDFID        = controlTree.ID(page, "top-export-pdf")
	topExportDOCXID       = controlTree.ID(page, "top-export-docx")
	topExportHTMLID       = controlTree.ID(page, "top-export-html")
	topExportTOCID        = controlTree.ID(page, "top-export-toc")
	topExportSettingsID   = controlTree.ID(page, "top-export-settings")
	statusModeID          = controlTree.ID(page, "status-mode")
	saveID                = controlTree.ID(page, "save")
	saveAsID              = controlTree.ID(page, "save-as")
	menuExportHTMLID      = controlTree.ID(page, "menu-export-html")
	menuExportPDFID       = controlTree.ID(page, "menu-export-pdf")
	menuExportDOCXID      = controlTree.ID(page, "menu-export-docx")
	menuSettingsID        = controlTree.ID(page, "menu-settings")
	settingsToggleID      = controlTree.ID(page, "settings-toggle")
	settingsScope         = controlTree.ID(page, "settings-scope")
	settingsBackdropID    = controlTree.ID(page, "settings-backdrop")
	settingsCloseID       = controlTree.ID(page, "settings-close")
	appearanceLightID     = controlTree.ID(page, "appearance-light")
	appearanceDarkID      = controlTree.ID(page, "appearance-dark")
	sourceSizeDecreaseID  = controlTree.ID(page, "source-size-decrease")
	sourceSizeIncreaseID  = controlTree.ID(page, "source-size-increase")
	readingSizeDecreaseID = controlTree.ID(page, "reading-size-decrease")
	readingSizeIncreaseID = controlTree.ID(page, "reading-size-increase")
	readingStandardID     = controlTree.ID(page, "reading-standard")
	readingSoftID         = controlTree.ID(page, "reading-soft")
	autoSaveToggleID      = controlTree.ID(page, "auto-save-toggle")
	editModeID            = controlTree.ID(page, "edit")
	renderedModeID        = controlTree.ID(page, "rendered")
	richInputID           = controlTree.ID(page, "rich-input")
	codeInputID           = controlTree.ID(page, "code-input")
	tableInputID          = controlTree.ID(page, "table-input")
	renderedTableCells    = controlTree.Sub(page, controlTree.Name("rendered-table-cells"))
	splitModeID           = controlTree.ID(page, "split")
	readModeID            = controlTree.ID(page, "read")
	outlineToggleID       = controlTree.ID(page, "outline-toggle")
	sidebarToggleID       = controlTree.ID(page, "sidebar-toggle")
	sidebarResizeID       = controlTree.ID(page, "sidebar-resize")
	outlineResizeID       = controlTree.ID(page, "outline-resize")
	themeToggleID         = controlTree.ID(page, "theme-toggle")
	refreshID             = controlTree.ID(page, "refresh")
	tabPreviousID         = controlTree.ID(page, "previous-tab")
	tabNextID             = controlTree.ID(page, "next-tab")
	searchID              = controlTree.ID(page, "search")
	clearSearchID         = controlTree.ID(page, "clear-search")
	workspaceOpenID       = controlTree.ID(page, "workspace-search-open")
	workspaceBackID       = controlTree.ID(page, "workspace-search-back")
	workspaceQueryID      = controlTree.ID(page, "workspace-search-query")
	workspaceCaseID       = controlTree.ID(page, "workspace-search-case")
	workspaceRegexID      = controlTree.ID(page, "workspace-search-regex")
	workspaceOnlyID       = controlTree.ID(page, "workspace-search-markdown")
	workspaceRunID        = controlTree.ID(page, "workspace-search-run")
	workspaceStopID       = controlTree.ID(page, "workspace-search-stop")
	sourceID              = controlTree.ID(page, "source")
	confirmScope          = controlTree.ID(page, "confirm")
	confirmBackdropID     = controlTree.ID(page, "confirm-backdrop")
	saveConfirmID         = controlTree.ID(page, "confirm-save")
	discardConfirmID      = controlTree.ID(page, "confirm-discard")
	cancelConfirmID       = controlTree.ID(page, "confirm-cancel")
)

var (
	sourceScrollbarID           = controlTree.ID(page, "source-scrollbar")
	sourceHorizontalScrollbarID = controlTree.ID(page, "source-horizontal-scrollbar")
)

type viewMode uint8

const (
	editMode viewMode = iota
	renderedMode
	splitMode
	readMode
)

type outlineEntry struct {
	Title  string
	Level  int
	Rune   int
	start  int
	anchor string
}

type model struct {
	runtime              uiRuntimeState
	proposals            proposalManager
	session              *session.Session
	mode                 viewMode
	dark                 bool
	preferences          session.Preferences
	settingsStore        *session.PreferencesStore
	settingsOpen         bool
	settingsError        string
	settings             settingsPanel
	imageHost            imageHostState
	sync                 syncState
	ai                   aiWorkspaceState
	aiChat               aiChatPanel
	mcp                  mcpWorkspaceState
	tags                 tagsPanel
	systemEnglish        bool
	systemLocale         i18n.Locale
	updates              updatePanel
	sidebar              bool
	outline              bool
	tree                 fileTreeController
	search               *text.Editor
	searchInput          app.TextInput
	find                 findController
	chrome               chromePopoverState
	zen                  zenView
	sourceLink           sourceLinkSelection
	slash                slashMenu
	textMenuLabels       app.TextMenuLabels
	renderedContext      renderedContextMenu
	formatCache          formatBarCache
	sourceInput          app.TextInput
	source               components.CodeEditor
	codeHighlight        codeHighlightCache
	preview              previewView
	media                mediaCacheState
	rich                 renderedEditor
	previewRichFocused   bool
	richScrollFocus      *text.Editor
	richScrollDocument   int
	viewDocument         *session.Document
	viewEditor           *text.Editor
	codeBlock            codeBlockEditor
	clipboardFeedback    copyFeedback
	table                tableEditor
	html                 richHTMLView
	sourceLocation       *sourceLocation
	selection            renderedSelection
	readingSelection     base.TextSelection
	readingDragging      bool
	readingSource        string
	readingDocumentID    int
	parsed               markdown.Document
	compositionPreview   markdown.Document
	previewScroll        float32
	wheel                previewWheel
	historyReveal        bool
	sourceRect           ui.Rect
	previewRect          ui.Rect
	panels               studioPanelsState
	visible              []workspace.Node
	outlines             []outlineEntry
	message              string
	palette              commandPalette
	toast                toastState
	allowClose           func()
	invalidator          app.Invalidator
	tabStart             int
	focusRequest         gfx.ID
	focusReset           bool
	workspaceSearch      workspaceSearchState
	persistence          persistenceState
	outlinePanel         outlinePanel
	stats                documentStats
	selectionStats       documentStats
	writing              writingMotion
	sourceShift          float32
	sourceScrollbarDrag  bool
	focusRuns            []components.CodeEditorRun
	anchor               scrollMotion
	pendingAnchor        int
	sourceAnchor         scrollMotion
	pendingSourceAnchor  int
	localLinks           localMarkdownLinks
	previewLinkHits      []markdownLinkHit
	linkPress            string
	navHistory           navHistoryState
	wikiLink             wikiLinkState
	aux                  studioAux
	cards                cardViewState
	motion               uiMotionEngine
	gutter               gutterState
	quickCapture         quickCaptureState
	lastPointerModifiers gfx.Modifiers
}

func newModel() *model {
	return &model{
		runtime: uiRuntimeState{
			uiQueue: make(chan uiTask, 64),
			uiDone:  make(chan struct{}),
		},
		session:     session.New(),
		sidebar:     true,
		preferences: session.DefaultPreferences(),
		persistence: persistenceState{
			snapshots: session.SnapshotStore{Dir: session.DefaultSnapshotDir()},
		},
		ai:     aiWorkspaceState{config: aiclient.DefaultConfig()},
		aiChat: aiChatPanel{includeDoc: true, autoFollow: true, editor: text.NewEditor("")},
		search: text.NewEditor(""),
		find: findController{
			editor:        text.NewEditor(""),
			replaceEditor: text.NewEditor(""),
			caseSensitive: true,
		},
		chrome: chromePopoverState{
			linkEditor: text.NewEditor(""),
		},
		tree: fileTreeController{
			collapsed: make(map[string]bool),
			name:      text.NewEditor(""),
		},
		focusRequest:        sourceID,
		workspaceSearch:     workspaceSearchState{queryEditor: text.NewEditor("")},
		outlinePanel:        outlinePanel{filter: text.NewEditor("")},
		pendingAnchor:       -1,
		pendingSourceAnchor: -1,
		gutter:              gutterState{hoverBlock: -1, menuBlock: -1, dragBlock: -1},
		renderedContext:     renderedContextMenu{nativeTextMenu: runtime.GOOS == "darwin" || runtime.GOOS == "windows"},
	}
}

func primaryModifier() gfx.Modifiers {
	if runtime.GOOS == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}

func newConfig(state *model) app.Config {
	state.textMenuLabels = app.TextMenuLabels{
		Cut: state.local("剪切", "Cut"), Copy: state.local("复制", "Copy"),
		Paste: state.local("粘贴", "Paste"), SelectAll: state.local("全选", "Select All"),
	}
	config := app.Config{
		Tree: &controlTree, Title: currentWindowDocumentIdentity(state).Title, Class: buildinfo.AppID, Width: 1200, Height: 780,
		MinWidth: 740, MinHeight: 500, Invalidator: &state.invalidator, Delivery: &state.runtime.delivery,
		WindowMode: app.WindowCustomTitlebar, TitlebarHeight: topBarHeight,
		Icon:     assets.WindowIcon(),
		TextMenu: &state.textMenuLabels,
		WindowControls: func() app.WindowControlsStyle {
			_, palette := state.look()
			return app.WindowControlsStyle{Foreground: palette.inkSecondary, Hover: palette.hover, Pressed: palette.pressed}
		},
		WindowBorderColor: func() app.Color {
			_, palette := state.look()
			return app.Color{Red: float64(palette.bar.Red), Green: float64(palette.bar.Green), Blue: float64(palette.bar.Blue), Alpha: float64(palette.bar.Alpha)}
		},
	}
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		defer state.runtime.enterUI()()
		state.paint(canvas, size)
		syncNativeWindowIdentity(state)
	}
	config.OnWake = state.drainAsync
	onReadOnlyText := state.runtime.uiTextHandler(func(event app.TextEvent) (app.TextState, error) {
		return applyReadOnlyTextEvent(state.session.Current().Editor, event), nil
	})
	onMarkdownText := state.runtime.uiTextHandler(state.onMarkdownSourceTextEvent)
	onPlainSourceText := state.runtime.uiTextHandler(func(event app.TextEvent) (app.TextState, error) {
		return handlePlainSourceTextEvent(state, event)
	})
	onRenderedText := state.runtime.uiTextHandler(state.onRenderedTextEvent)
	onCodeText := state.runtime.uiTextHandler(state.onCodeBlockTextEvent)
	onTableText := state.runtime.uiTextHandler(state.onTableCellTextEvent)
	onHTMLText := state.runtime.uiTextHandler(state.onHTMLTextEvent)
	config.TextInput = func(context app.TextInputContext) *app.TextInput {
		if state.settingsOpen {
			if context.ID == fontPickerSearchID && state.settings.fontPicker.open {
				return &state.settings.fontPicker.input
			}
			if context.ID == settingsSearchID {
				state.settings.ensureSearch()
				state.settings.searchInput.Editor = state.settings.search
				return &state.settings.searchInput
			}
			if context.ID == shortcutSearchID && state.settings.section == settingsShortcuts {
				return state.settings.shortcuts.input()
			}
			if state.settings.section == settingsImageHost && state.imageHost.form != nil {
				return state.imageHost.form.fields[context.ID]
			}
			if state.settings.section == settingsSync && state.sync.form != nil {
				return state.sync.form.fields[context.ID]
			}
			if state.settings.section == settingsExport {
				return state.settings.templates.fields[context.ID]
			}
			if (state.settings.section == settingsAI || state.settings.section == settingsMCP) && state.ai.form != nil {
				return state.ai.form.fields[context.ID]
			}
		}
		switch context.ID {
		case recentSearchID:
			if state.persistence.recentOpen {
				state.persistence.recentFilterInput.Editor = state.ensureRecentFilter()
				return &state.persistence.recentFilterInput
			}
		case aiChatInputID:
			if state.aiCtrl().aiChatVisible() && state.ai.aiEnabled() {
				return state.aiCtrl().aiChatTextInput()
			}
		case aiInputID:
			if bar := state.aiCtrl().visibleAIBar(); bar != nil {
				bar.input.State = app.TextStateOf(bar.editor)
				return &bar.input
			}
		case paletteInputID:
			if state.palette.query != nil {
				state.palette.input.Editor = state.palette.query
				return &state.palette.input
			}
		case quickCaptureInputID:
			if state.quickCapture.open && state.quickCapture.rect.Width > 0 {
				state.quickCapture.input.Editor = state.quickCapture.ensureQuickCaptureEditor()
				return &state.quickCapture.input
			}
		case sourceID:
			if current := state.session.Current(); current != nil {
				if current.ReadOnly() {
					state.sourceInput.Editor = nil
					state.sourceInput.State = app.TextStateOf(current.Editor)
					state.sourceInput.OnEvent = onReadOnlyText
					return &state.sourceInput
				}
				if current.Kind == workspace.MarkdownKind {
					state.sourceInput.Editor = nil
					state.sourceInput.State = app.TextStateOf(current.Editor)
					state.sourceInput.OnEvent = onMarkdownText
				} else {
					state.sourceInput.Editor = nil
					state.sourceInput.State = app.TextStateOf(current.Editor)
					state.sourceInput.OnEvent = onPlainSourceText
				}
				return &state.sourceInput
			}
		case renderedSelectionID:
			return tableSelectionTextInput(state)
		case searchID:
			state.searchInput.Editor = state.search
			return &state.searchInput
		case outlineFilterID:
			if state.outline && state.outlinePanel.filterRect.Width > 0 {
				state.outlinePanel.input.Editor = state.outlinePanel.filter
				return &state.outlinePanel.input
			}
		case vaultGraphFilterID:
			if state.panels.vaultGraph.open && state.panels.vaultGraph.filterRect.Width > 0 {
				state.panels.vaultGraph.filterInput.Editor = state.panels.ensureVaultGraphFilter()
				return &state.panels.vaultGraph.filterInput
			}
		case manuscriptBinderTitleID:
			if state.panels.manuscriptBinder.open && state.panels.manuscriptBinder.titleRect.Width > 0 {
				state.panels.manuscriptBinder.titleInput.Editor = state.ensureManuscriptTitle()
				return &state.panels.manuscriptBinder.titleInput
			}
		case tagsRenameInputID:
			if state.outline && state.tags.selected && state.tags.renaming && state.tags.renameRect.Width > 0 {
				state.tags.renameInput.Editor = state.tags.ensureRenameEditor()
				return &state.tags.renameInput
			}
		case workspaceQueryID:
			if state.workspaceSearch.open {
				state.workspaceSearch.input.Editor = state.workspaceSearch.queryEditor
				return &state.workspaceSearch.input
			}
		case treeNameID:
			if state.tree.fileAction == fileActionCreateFile || state.tree.fileAction == fileActionCreateFolder || state.tree.fileAction == fileActionRename {
				state.tree.nameInput.Editor = state.tree.name
				return &state.tree.nameInput
			}
		case fileRenameInputID:
			if state.tree.tabRename.open && state.tree.tabRename.editor != nil {
				state.tree.tabRename.input.Editor = state.tree.tabRename.editor
				return &state.tree.tabRename.input
			}
		case findInputID:
			if state.find.open {
				state.find.input.Editor = state.find.editor
				return &state.find.input
			}
		case replaceInputID:
			if state.find.open && documentReplaceAvailable(state) {
				state.find.replaceInput.Editor = state.find.replaceEditor
				return &state.find.replaceInput
			}
		case blockDrawerInputID:
			if loc := state.sourceLocation; loc != nil && loc.editor != nil && loc.rect.Width > 0 {
				cur := state.session.Current()
				readOnly := loc.properties == nil && (loc.hasConflict(state) || cur == nil || cur.ReadOnly())
				if readOnly {
					loc.input.Editor = nil
					loc.input.State = app.TextStateOf(loc.editor)
					loc.input.OnEvent = state.runtime.uiTextHandler(func(event app.TextEvent) (app.TextState, error) {
						return applyReadOnlyTextEvent(loc.editor, event), nil
					})
					return &loc.input
				}
				loc.input.OnEvent = nil
				loc.input.Editor = loc.editor
				return &loc.input
			}
		case linkLabelID:
			if link := state.sourceLink.inline; state.chrome.linkOpen && link != nil {
				return &link.input
			}
		case linkInputID:
			if state.chrome.linkOpen {
				state.chrome.linkInput.Editor = state.chrome.linkEditor
				return &state.chrome.linkInput
			}
		case selectionColorInputID:
			return selectionColorTextInput(state)
		case imageNameID:
			if state.media.imageInspector.open && state.media.imageInspector.rename != nil {
				state.media.imageInspector.nameInput.Editor = state.media.imageInspector.rename
				return &state.media.imageInspector.nameInput
			}
		case richInputID:
			if state.mode == renderedMode && state.rich.active {
				state.rich.textInput.Editor = nil
				state.rich.textInput.State = app.TextStateOf(state.rich.input)
				state.rich.textInput.OnEvent = onRenderedText
				state.bindRenderedCutPreflight(richInputID)
				state.rich.textInput.HideNativeOverlays = true
				return &state.rich.textInput
			}
		case codeInputID:
			if state.mode == renderedMode && state.codeBlock.active {
				state.codeBlock.textInput.Editor = nil
				state.codeBlock.textInput.State = app.TextStateOf(state.codeBlock.input)
				state.codeBlock.textInput.OnEvent = onCodeText
				state.bindRenderedCutPreflight(codeInputID)
				state.codeBlock.textInput.HideNativeOverlays = true
				return &state.codeBlock.textInput
			}
		case codeLanguageInputID:
			if state.mode == renderedMode && state.codeBlock.active && state.codeBlock.languageInput != nil {
				state.codeBlock.languageText.Editor = state.codeBlock.languageInput
				return &state.codeBlock.languageText
			}
		case tableInputID:
			if state.mode == renderedMode && state.table.active {
				state.table.textInput.Editor = nil
				state.table.textInput.State = app.TextStateOf(state.table.input)
				state.table.textInput.OnEvent = onTableText
				state.bindRenderedCutPreflight(tableInputID)
				return &state.table.textInput
			}
		case htmlInputID:
			if state.mode == renderedMode && (state.html.active || state.html.atomic) && state.html.input != nil {
				if _, composing := state.html.input.Composition(); !composing || state.html.textInput.Bounds == (ui.Rect{}) {
					state.html.textInput.Bounds = state.html.inputRect
				}
				state.html.textInput.Editor = nil
				state.html.textInput.State = state.html.nativeTextState()
				state.html.textInput.OnEvent = onHTMLText
				return &state.html.textInput
			}
		}
		return nil
	}
	config.OnKey = state.onKey
	config.OnPointer = state.onPointer
	config.OnFileDrop = func(event gfx.FileDropEvent) gfx.EventResult {
		defer state.runtime.enterUI()()
		return state.onFileDrop(event)
	}
	config.OnScroll = state.onScroll
	config.OnShortcut = func(event gfx.KeyEvent) gfx.EventResult {
		defer state.runtime.enterUI()()
		if location := propertySidebar(state); location != nil {
			if event.Target == blockDrawerInputID && allowsTextInputEditingEvent(event) {
				return gfx.EventResult{}
			}
			return gfx.EventResult{Handled: event.Modifiers != 0}
		}
		return state.onShortcut(event)
	}
	config.CaptureMenuKeys = func() bool {
		return state.renderedContext.open ||
			(state.tree.itemMenu.open && state.pendingCompositionFocus().IsZero()) ||
			(state.chrome.fileMenuOpen || !state.chrome.formatMenu.trigger.IsZero()) && state.pendingFormatCompositionFocus().IsZero()
	}
	config.OnActivate = func() {
		defer state.runtime.enterUI()()
		activateWindowModel(state)
	}
	config.OnDeactivate = func() gfx.EventResult {
		defer state.runtime.enterUI()()
		state.table.reorder = nil
		state.autosaveOnBlur()
		var res gfx.EventResult
		if state.tree.itemMenu.open {
			ret := state.tree.itemMenu.returnFocus
			dismissFileContextMenu(state)
			res.Repaint = true
			res.Focus = ret
		}
		if state.renderedContext.open {
			focus := state.renderedContext.target
			state.closeRenderedContextMenu()
			return gfx.EventResult{Repaint: true, Focus: focus}
		}
		return res
	}
	config.OnCloseRequest = state.requestWindowClose
	config.OnClosed = state.shutdownBackground
	return config
}

func (state *model) requestClose(allow func()) {
	defer state.runtime.enterUI()()
	if state.updates.installing {
		return
	}
	if loc := state.sourceLocation; loc != nil && !loc.dismissDrawer(state) {
		return
	}
	flushed := state.flushCardDraft()
	state.media.closeMediaManager()
	state.persistence.diskWatch.confirm = nil
	state.media.imageInspector = imageInspectorState{}
	state.imageHost.closeForm()
	state.sync.closeForm()
	state.closeFontPicker()
	state.settingsOpen = false
	state.chrome.fileMenuOpen = false
	state.persistence.recentOpen = false
	state.palette = commandPalette{}
	if state.panels.publication.open {
		state.panels.publication.close(state, false)
	}
	if state.panels.presentation.open {
		state.panels.presentation.open = false
		state.panels.presentation.slides = nil
	}
	if state.panels.vaultHealth.open {
		state.closeVaultHealthModal()
	}
	if state.panels.changeset.open {
		state.rejectAllChangeset()
	}
	if state.panels.vaultGraph.open {
		state.closeVaultGraphModal()
	}
	if state.panels.manuscriptBinder.open {
		state.closeManuscriptBinderModal()
	}
	if state.quickCapture.open {
		state.quickCapture.open = false
		state.quickCapture.rect = ui.Rect{}
	}
	if state.sync.conflictModal.open {
		state.syncCoord().closeConflicts()
	}
	if state.panels.localHistory.open {
		state.closeLocalHistory()
	}
	state.tree.tabRename = tabRenameModalState{}
	if state.tree.fileAction != fileActionNone {
		state.cancelFileAction()
	}
	dismissFileContextMenu(state)
	state.updates.dismissUpdatePrompt()
	state.aux.crashModalOpen = false
	if state.session.Pending() != nil {
		return
	}
	if dirtyChild := detachedWindowHasUnsaved(state.runtime.detachedWindows, map[*model]bool{state: true}); dirtyChild != nil {
		msg := state.local("独立窗口存在未保存更改，请先保存或关闭独立窗口", "Another window has unsaved changes; save or close it before quitting")
		state.message = msg
		state.showToast(msg, msg)
		dirtyChild.invalidator.Invalidate()
		state.invalidator.Invalidate()
		return
	}
	state.persistence.quitDiscarded = false
	state.persistence.sessionWriter.markDirty()
	if state.requestSessionQuit() {
		if !flushed || state.hasCardDraft() || state.hasCommittedProjectionFor(state.session.Current()) {
			state.invalidator.Invalidate()
			return
		}
		state.workspaceSearch.cancelWorkspaceSearch()
		allow()
		return
	}
	state.allowClose = allow
	state.invalidator.Invalidate()
}

func runApp(state *model) error {
	return app.RunApplication(func(application *app.Application) error {
		defer state.runtime.enterUI()()
		state.runtime.uiHandleMu.Lock()
		state.runtime.appHandle = application
		state.runtime.uiHandleMu.Unlock()
		application.OnQuitRequest(func(allow func()) { requestApplicationQuit(state, allow) })
		application.OnOpenFile(func(path string) {
			target := activeWindowModel(state)
			_ = target.dispatchUIAsync(context.Background(), func() {
				openForwardedCLIArgs(target, []string{path})
				target.invalidator.Invalidate()
			})
		})
		application.OnReopen(func() {
			target := activeWindowModel(state)
			_ = target.dispatchUIAsync(context.Background(), func() { reopenNativeWindow(target) })
		})
		state.updates.quit = application.Quit
		var canvas gfx.Canvas
		window, err := application.OpenWindow(newConfig(state), &canvas)
		if err == nil {
			bindNativeWindow(state, window)
			stopAppearanceWatch := app.WatchSystemAppearance(func() {
				_ = state.dispatchUIAsync(context.Background(), func() {
					state.dark = effectiveDarkMode(state)
					state.applyNativeAppearance()
					state.invalidator.Invalidate()
					for _, w := range state.runtime.detachedWindows {
						if w.state != nil {
							w.state.dark = effectiveDarkMode(w.state)
							w.state.invalidator.Invalidate()
						}
					}
				})
			})
			state.runtime.shutdownHooks = append(state.runtime.shutdownHooks, stopAppearanceWatch)
			state.menuCtrl().installNativeMenuBar(application)
			restoreDetachedWindows(state)
			state.installGlobalQuickCapture()
			state.startUpdateCheckOnLaunch()
			if state.runtime.desktop.deferWorkspaceScan {
				state.runtime.desktop.startDeferredWorkspaceScan(state, nil)
			}
			if state.runtime.desktop.deferCredentials {
				state.runtime.desktop.startAsyncCredentials(state, true, nil)
			} else {
				err = state.dispatchUIAsync(context.Background(), state.mcpCoord().startConfiguredServer)
			}
		} else {
			state.shutdownBackground()
		}
		return err
	})
}

func main() {
	if err := runMain(); err != nil {
		log.Fatal(err)
	}
}

func runMain() error {
	processStartupBegin = time.Now()
	cliArgs, measureStartup := filterStartupArgs(os.Args[1:])
	if handled, err := updater.RunPatchHelper(cliArgs); handled {
		return err
	}
	if exe, err := os.Executable(); err == nil {
		if _, _, err := applyPortableEnvironmentIfPresent(exe); err != nil {
			return err
		}
	}
	if len(cliArgs) > 0 && cliArgs[0] == "--mcp-stdio" {
		var path string
		if mcpserver.RuntimeEnabled() {
			path, _ = mcpserver.DefaultRuntimePath()
		}
		return mcpserver.RunStdioBridge(context.Background(), os.Stdin, os.Stdout, os.Stderr, path)
	}
	cleanupPrintPreviews()
	state := newModel()
	state.aux.ensureRuntime().ConfigureStartup(measureStartup, processStartupBegin)
	desktopMode := os.Getenv("VIVA_HEADLESS") != "1"
	state.runtime.desktop.deferWorkspaceScan = desktopMode
	state.runtime.desktop.deferCredentials = desktopMode
	if os.Getenv("VIVA_HEADLESS") != "1" && os.Getenv("MARKSTACK_MULTI_INSTANCE") != "1" {
		absCLIArgs := resolveAbsoluteCLIArgs(cliArgs)
		claim, primary, siErr := singleinstance.SingleInstanceWithOptions("cn.markstack.desktop", absCLIArgs, func(args []string) {
			forwarded := append([]string(nil), args...)
			target := activeWindowModel(state)
			_ = target.dispatchUIAsync(context.Background(), func() {
				openForwardedCLIArgs(target, forwarded)
				target.invalidator.Invalidate()
			})
		}, singleinstance.Options{AllowForeground: true})
		if siErr == nil && !primary {
			return nil
		}
		if claim != nil {
			defer claim.Close()
		}
	}
	if os.Getenv("VIVA_HEADLESS") != "1" {
		unregisterFonts := registerBundledFonts()
		defer unregisterFonts()
		state.wheel.enabled = true
		state.mode = renderedMode
		state.focusRequest = richInputID
	}
	state.systemLocale = i18n.Resolve(i18n.System, app.PreferredLanguages())
	state.systemEnglish = state.systemLocale == i18n.English
	defer func() {
		if err := state.stopSessionManifest(); err != nil {
			log.Printf("session manifest: %v", err)
		}
	}()
	firstRun := false
	if preferencesEnabled() {
		if store, err := defaultPreferencesStore(); err != nil {
			state.message = state.local("设置不可用：", "Settings unavailable: ") + err.Error()
			log.Print(state.message)
		} else {
			if store.Path != "" {
				if _, statErr := os.Stat(store.Path); errors.Is(statErr, os.ErrNotExist) {
					firstRun = true
				}
			}
			if err := state.enablePreferences(store); err != nil {
				state.message = state.settingsErrorText(err)
				log.Print(state.message)
			} else if firstRun && os.Getenv("VIVA_HEADLESS") != "1" {
				next := state.preferences
				applyFirstLaunchDefaults(&next)
				if applyErr := state.applyPreferences(next); applyErr != nil {
					log.Printf("first-run preferences: %v", applyErr)
				}
			}
		}
	}
	if !state.runtime.desktop.deferCredentials {
		state.imageHost.loadImageHost()
		state.sync.loadSyncBackup()
		state.mcpCoord().loadAIConfig()
	}
	state.configureUpdates()
	if recoveryEnabled() {
		store, err := defaultRecoveryStore()
		if err == nil {
			err = state.enableRecovery(store)
		}
		if err != nil {
			state.persistence.recovery.SetLoadErr(err)
			log.Printf("恢复快照不可用：%v", err)
		}
	}
	defer func() {
		if err := state.persistence.stopRecovery(state.session); err != nil {
			log.Printf("recovery journal: %v", err)
		}
	}()
	defer state.persistence.stopAutoSave()
	if recentHistoryEnabled() {
		if store, err := defaultRecentStore(); err != nil {
			state.message = state.local("最近记录不可用：", "Recent items unavailable: ") + err.Error()
			log.Print(state.message)
		} else if err := state.persistence.enableRecents(store); err != nil {
			state.message = state.local("最近记录不可用：", "Recent items unavailable: ") + err.Error()
			log.Print(state.message)
		}
	}
	if sessionManifestEnabled() {
		restoreSession := len(cliArgs) == 0 || !cliArgsHasDirectory(cliArgs) || len(state.session.RecoverySnapshot().Drafts) > 0
		if store, err := defaultSessionStore(); err != nil {
			state.message = state.local("会话快照不可用：", "Session snapshot unavailable: ") + err.Error()
			log.Print(state.message)
		} else if err := state.enableSessionManifest(store, restoreSession); err != nil {
			state.message = state.local("会话快照不可用：", "Session snapshot unavailable: ") + err.Error()
			log.Print(state.message)
		}
	}
	if preferencesEnabled() && os.Getenv("VIVA_HEADLESS") != "1" {
		if store, err := defaultPreferencesStore(); err == nil {
			if cfgDir, dirErr := store.Directory(); dirErr == nil {
				state.aux.initRuntime(cfgDir, len(state.session.RecoverySnapshot().Drafts))
			}
		}
	}
	if len(cliArgs) > 0 {
		if err := openStartupCLIArgs(state, cliArgs); err != nil {
			state.shutdownBackground()
			return err
		}
	} else if firstRun && os.Getenv("VIVA_HEADLESS") != "1" && os.Getenv("MARKSTACK_SKIP_STARTER_WORKSPACE") != "1" &&
		state.session.Root == "" && len(state.session.RecoverySnapshot().Drafts) == 0 {
		if docsDir, dirErr := defaultUserDocumentsDir(); dirErr == nil {
			_, _, _ = initFirstLaunchStarterWorkspace(state, docsDir)
		}
	}
	if os.Getenv("VIVA_HEADLESS") != "1" && state.session.Root == "" {
		state.sidebar = false
		state.outline = false
	}
	err := runApp(state)
	state.shutdownBackground()
	return err
}

func handlePlainSourceTextEvent(state *model, event app.TextEvent) (app.TextState, error) {
	current := state.session.Current()
	if current == nil {
		return app.TextState{}, nil
	}
	current.Editor.EnableTentativeComposition()
	defer func() {
		if err := current.SyncEncoding(); err != nil {
			state.noteEncodingSaveFailure(current, err)
			state.message = err.Error()
		}
	}()
	if !current.Composing() && event.Kind == app.TextCommandEvent && (event.Command == app.TextInsertNewline || event.Command == app.TextInsertLineBreak) {
		current.Editor.Insert(current.Newline())
		return app.TextStateOf(current.Editor), nil
	}
	if (event.Kind == app.TextInsert || event.Kind == app.TextPaste) && strings.ContainsAny(event.Text, "\r\n") {
		event.Text = normalizeMarkdownNewlines(event.Text, current.Newline())
	}
	event.Apply(current.Editor)
	return app.TextStateOf(current.Editor), nil
}

func resolveAbsoluteCLIArgs(args []string) []string {
	paths, newWindow := windowCLIArgs(args)
	resolved := make([]string, 0, len(paths)+1)
	if newWindow {
		resolved = append(resolved, "--new-window")
	}
	for _, arg := range paths {
		if abs, err := filepath.Abs(arg); err == nil {
			resolved = append(resolved, abs)
		} else {
			resolved = append(resolved, arg)
		}
	}
	return resolved
}

func windowCLIArgs(args []string) (paths []string, newWindow bool) {
	pathsOnly := false
	for _, arg := range args {
		if !pathsOnly {
			switch arg {
			case "--":
				pathsOnly = true
				continue
			case "--new-window":
				newWindow = true
				continue
			}
		}
		if strings.HasPrefix(strings.ToLower(arg), "file:") {
			hostname, _ := os.Hostname()
			if uri, err := url.Parse(arg); err == nil && strings.EqualFold(uri.Scheme, "file") && uri.Opaque == "" && uri.User == nil && strings.HasPrefix(uri.Path, "/") && (uri.Host == "" || strings.EqualFold(uri.Host, "localhost") || hostname != "" && strings.EqualFold(uri.Host, hostname)) && uri.RawQuery == "" && uri.Fragment == "" && !strings.Contains(strings.ToLower(uri.EscapedPath()), "%2f") && !strings.Contains(strings.ToLower(uri.EscapedPath()), "%5c") {
				arg = filepath.FromSlash(uri.Path)
				if runtime.GOOS == "windows" && len(arg) > 2 && arg[0] == '\\' && arg[2] == ':' {
					arg = arg[1:]
				}
			}
		}
		paths = append(paths, arg)
	}
	return paths, newWindow
}

func cliArgsHasDirectory(args []string) bool {
	paths, _ := windowCLIArgs(args)
	for _, arg := range paths {
		target, err := filepath.Abs(arg)
		if err != nil {
			continue
		}
		if info, statErr := os.Stat(target); statErr == nil && info.IsDir() {
			return true
		}
	}
	return false
}

func openStartupCLIArgs(state *model, args []string) error {
	paths, newWindow := windowCLIArgs(args)
	var files []string
	var workspaceDir string
	for _, arg := range paths {
		target, err := filepath.Abs(arg)
		if err != nil {
			return err
		}
		info, statErr := os.Stat(target)
		if statErr == nil && info.IsDir() {
			if workspaceDir == "" {
				workspaceDir = target
			}
			continue
		}
		if statErr == nil && !info.IsDir() {
			files = append(files, target)
			continue
		}
		// Preserve historical RequestWorkspace error for missing single target.
		if len(paths) == 1 {
			workspaceDir = target
		} else {
			return statErr
		}
	}
	if workspaceDir != "" {
		changed, err := state.session.RequestWorkspace(workspaceDir)
		if err != nil {
			return err
		}
		if changed {
			resetTreeForWorkspace(state)
			state.recordRecentWorkspace(state.session.Root)
		}
	}
	if len(files) > 0 {
		if _, err := state.openDocumentsFrom(files, openFromExternal); err != nil {
			return err
		}
	}
	if newWindow {
		if current := state.session.Current(); current.Path != "" || current.Dirty() || current.Text() != "" {
			state.session.NewDocument()
			state.resetDocumentView()
		}
	}
	return nil
}

func openForwardedCLIArgs(state *model, args []string) {
	state = activeWindowModel(state)
	paths, newWindow := windowCLIArgs(args)
	var files []string
	for _, arg := range paths {
		target, err := filepath.Abs(arg)
		if err != nil {
			continue
		}
		info, statErr := os.Stat(target)
		if statErr != nil {
			continue
		}
		if info.IsDir() {
			switchWorkspaceRoot(state, target)
		} else {
			files = append(files, target)
		}
	}
	if len(files) > 0 {
		state.openDocumentsFrom(files, openFromExternal)
	}
	if newWindow {
		if err := state.openNewEmptyWindow(); err != nil {
			state.message = err.Error()
		}
	} else {
		reopenNativeWindow(state)
	}
}

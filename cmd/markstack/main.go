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
	"markstack/internal/mcpclient"
	"markstack/internal/mcpserver"
	"markstack/internal/session"
	"markstack/internal/updater"
	"markstack/internal/workspace"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

var (
	controlTree         = gfx.Tree{}
	page                = controlTree.Feature("markstack")
	fileRows            = controlTree.Sub(page, controlTree.Name("files"))
	rootSelectID        = controlTree.ID(page, "workspace-root-select")
	fileNewID           = controlTree.ID(page, "file-tree-new-file")
	folderNewID         = controlTree.ID(page, "file-tree-new-folder")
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
	recentCloseID       = controlTree.ID(page, "recent-close")
	recentRows          = controlTree.Sub(page, controlTree.Name("recent-rows"))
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
	appHandle              *app.Application
	uiHandleMu             sync.Mutex
	uiCallbacks            sync.Mutex
	uiThreadID             atomic.Uint64
	uiQueue                chan func()
	uiDone                 chan struct{}
	docGenerations         map[int]uint64
	docIdentities          map[int]documentIdentity
	proposals              proposalManager
	shutdownHooks          []func()
	session                *session.Session
	confirmationShown      *session.Confirmation
	confirmationPress      *session.Confirmation
	confirmationButton     gfx.ID
	mode                   viewMode
	dark                   bool
	preferences            session.Preferences
	settingsStore          *session.PreferencesStore
	settingsOpen           bool
	settingsError          string
	settings               settingsPanel
	imageHost              imageHostState
	sync                   syncState
	aiConfig               aiclient.Config
	aiStore                *aiclient.Store
	aiLoadErr              error
	aiForm                 *aiMCPForm
	aiBar                  *aiPromptBar
	aiSwitcher             aiModelSwitcher
	aiTicker               aiStreamTicker
	aiChat                 aiChatPanel
	tags                   tagsPanel
	aiChatWidth            float32
	aiSelectionMenu        bool
	aiReplay               map[string]aiRunParams
	aiBackground           context.Context
	cancelAIBackground     context.CancelFunc
	aiWorkers              sync.WaitGroup
	mcpClientManager       *mcpclient.Manager
	mcpPicker              *mcpResourcePicker
	mcpServer              *mcpserver.Server
	mcpServerErr           string
	mcpPortNotice          string
	mcpRuntimePath         string
	mcpStarted             bool
	systemEnglish          bool
	updates                updatePanel
	sidebar                bool
	outline                bool
	sidebarWidth           float32
	outlineWidth           float32
	paneDragging           gfx.ID
	paneViewport           float32
	dropHeight             float32
	collapsed              map[string]bool
	search                 *text.Editor
	searchInput            app.TextInput
	findEditor             *text.Editor
	findInput              app.TextInput
	findOpen               bool
	findMatches            []int
	findEnds               []int
	findVisual             []renderedMatch
	findIndex              int
	findQuery              string
	findSource             string
	findDocument           int
	findDeferred           bool
	findPositionDeferred   bool
	findMode               viewMode
	findRect               ui.Rect
	findRegex              bool
	findCaseSensitive      bool
	findSelectedOnly       bool
	findAppliedRegex       bool
	findAppliedCase        bool
	findAppliedScope       bool
	findScope              text.Span
	findError              string
	replaceEditor          *text.Editor
	replaceInput           app.TextInput
	headingMenuOpen        bool
	formatBarRect          ui.Rect
	formatLinkAnchor       ui.Rect
	formatMenu             markdownMenu
	appearanceOpen         bool
	appearanceAnchor       ui.Rect
	statsOpen              bool
	statsAnchor            ui.Rect
	nativeApp              *app.Application
	nativeMenuActive       bool
	lastNativeMenu         nativeMenuKey
	treeActionNode         string
	zen                    zenView
	linkEditor             *text.Editor
	sourceLink             sourceLinkSelection
	slash                  slashMenu
	linkInput              app.TextInput
	linkOpen               bool
	linkRect               ui.Rect
	textMenuLabels         app.TextMenuLabels
	renderedContext        renderedContextMenu
	formatCache            formatBarCache
	sourceInput            app.TextInput
	source                 components.CodeEditor
	codeHighlight          codeHighlightCache
	preview                previewView
	imageInspector         imageInspectorState
	markdownMediaSource    string
	markdownMediaPath      string
	markdownMediaID        int
	markdownMediaBlocks    map[int]markdownPreviewImage
	decodedImages          map[[32]byte]cachedDecodedImage
	imageRenames           map[int][]imageRenameEdit
	pendingImageRenames    map[int][]imageRenameEdit
	deferredImageRollbacks []*session.Document
	markdownInlineBlocks   map[int][]inlinePreviewPart
	rich                   renderedEditor
	previewRichFocused     bool
	richScrollFocus        *text.Editor
	richScrollDocument     int
	viewDocument           *session.Document
	viewEditor             *text.Editor
	codeBlock              codeBlockEditor
	codeCopy               codeCopyFeedback
	table                  tableEditor
	html                   richHTMLView
	sourceLocation         *sourceLocation
	selection              renderedSelection
	readingSelection       base.TextSelection
	readingDragging        bool
	readingSource          string
	readingDocumentID      int
	parsed                 markdown.Document
	compositionPreview     markdown.Document
	previewScroll          float32
	historyReveal          bool
	treeScroll             float32
	sourceRect             ui.Rect
	previewRect            ui.Rect
	treeRect               ui.Rect
	presentation           presentationState
	vaultHealth            vaultHealthState
	vaultGraph             vaultGraphState
	hoverPreview           hoverPreviewState
	manuscriptBinder       manuscriptBinderState
	focusTimer             focusTimerState
	changeset              changesetModalState
	visible                []workspace.Node
	outlines               []outlineEntry
	message                string
	palette                commandPalette
	toast                  toastState
	allowClose             func()
	invalidator            app.Invalidator
	tabStart               int
	focusRequest           gfx.ID
	focusReset             bool
	fileMenuOpen           bool
	fileMenuReturnFocus    fileMenuEditingFocus
	fileMenuScroll         components.MenuScroll
	topExportOpen          bool
	fileMenuAnchor         ui.Rect
	fontWheelDelta         float32
	fontWheelLast          time.Time
	fontWheelStep          time.Time
	chromeTooltip          components.HoverTooltip
	fileAction             fileActionKind
	fileActionTarget       string
	treeSelection          string
	treeName               *text.Editor
	treeNameInput          app.TextInput
	treeNameRect           ui.Rect
	fileTrashResult        workspace.TrashResult
	workspaceSearch        workspaceSearchState
	backlinks              backlinksPanel
	mediaManager           mediaManager
	diskWatch              diskWatch
	recoveryWriter         *recoveryWriter
	recoveryLoadErr        error
	recoveryWriteErr       error
	sessionWriter          *sessionWriter
	autoSave               autoSaveState
	recoveryLast           session.RecoverySnapshot
	recoveryCheck          recoveryCheckState
	recoveryThrottledUntil time.Time
	sessionLast            session.SessionManifest
	recoveryDiscarded      bool
	quitDiscarded          bool
	recentStore            *session.RecentStore
	recents                session.RecentState
	recentOpen             bool
	recentShowFiles        bool

	outlinePanel          outlinePanel
	stats, selectionStats documentStats
	writing               writingMotion
	sourceShift           float32
	sourceScrollbarDrag   bool
	focusRuns             []components.CodeEditorRun
	anchor                scrollMotion
	pendingAnchor         int
	sourceAnchor          scrollMotion
	pendingSourceAnchor   int
	localLinks            localMarkdownLinks
	previewLinkHits       []markdownLinkHit
	linkPress             string
	navHistory            navHistoryState
	localHistory          localHistoryModal
	wikiLink              wikiLinkState
	snapshots             session.SnapshotStore
	aux                   studioAux
	refPane               referencePaneState
	detailsOpenState      map[string]bool
	csvGridTabs           map[int]csvGridBinding
	isDetachedWindow      bool
	detachedWindows       []detachedWindowEntry
	motion                uiMotionEngine
	gutter                gutterState
	aiMention             aiMentionState
	aiGhost               aiGhostState
	quickCapture          quickCaptureState
	lastPointerModifiers  gfx.Modifiers
	spawnWindowProcess    func(exe string, args []string) error
}

func newModel() *model {
	return &model{
		uiQueue: make(chan func(), 64), uiDone: make(chan struct{}),
		session: session.New(), sidebar: true, collapsed: make(map[string]bool), preferences: session.DefaultPreferences(),
		snapshots: session.SnapshotStore{Dir: session.DefaultSnapshotDir()},
		aiConfig:  aiclient.DefaultConfig(),
		aiChat:    aiChatPanel{includeDoc: true, autoFollow: true, editor: text.NewEditor("")},
		search:    text.NewEditor(""), findEditor: text.NewEditor(""), replaceEditor: text.NewEditor(""), linkEditor: text.NewEditor(""), findCaseSensitive: true, focusRequest: sourceID,
		treeName:            text.NewEditor(""),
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
		Tree: &controlTree, Title: "墨栈 MarkStack", Width: 1200, Height: 780,
		MinWidth: 740, MinHeight: 500, Invalidator: &state.invalidator,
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
	config.Paint = state.paint
	config.OnWake = state.drainAsync
	onReadOnlyText := state.uiTextHandler(state.onReadOnlyTextEvent)
	onMarkdownText := state.uiTextHandler(state.onMarkdownSourceTextEvent)
	onRenderedText := state.uiTextHandler(state.onRenderedTextEvent)
	onCodeText := state.uiTextHandler(state.onCodeBlockTextEvent)
	onTableText := state.uiTextHandler(state.onTableCellTextEvent)
	onHTMLText := state.uiTextHandler(state.onHTMLTextEvent)
	config.TextInput = func(context app.TextInputContext) *app.TextInput {
		if state.settingsOpen {
			if context.ID == settingsSearchID {
				state.settings.ensureSearch()
				state.settings.searchInput.Editor = state.settings.search
				return &state.settings.searchInput
			}
			if state.settings.section == settingsImageHost && state.imageHost.form != nil {
				return state.imageHost.form.fields[context.ID]
			}
			if state.settings.section == settingsSync && state.sync.form != nil {
				return state.sync.form.fields[context.ID]
			}
			if (state.settings.section == settingsAI || state.settings.section == settingsMCP) && state.aiForm != nil {
				return state.aiForm.fields[context.ID]
			}
		}
		switch context.ID {
		case aiChatInputID:
			if state.aiChatVisible() && state.aiEnabled() {
				return state.aiChatTextInput()
			}
		case aiInputID:
			if bar := state.visibleAIBar(); bar != nil {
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
				state.quickCapture.input.Editor = state.ensureQuickCaptureEditor()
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
					state.sourceInput.Editor = current.Editor
					state.sourceInput.OnEvent = nil
				}
				return &state.sourceInput
			}
		case searchID:
			state.searchInput.Editor = state.search
			return &state.searchInput
		case outlineFilterID:
			if state.outline && state.outlinePanel.filterRect.Width > 0 {
				state.outlinePanel.input.Editor = state.outlinePanel.filter
				return &state.outlinePanel.input
			}
		case vaultGraphFilterID:
			if state.vaultGraph.open && state.vaultGraph.filterRect.Width > 0 {
				state.vaultGraph.filterInput.Editor = state.ensureVaultGraphFilter()
				return &state.vaultGraph.filterInput
			}
		case manuscriptBinderTitleID:
			if state.manuscriptBinder.open && state.manuscriptBinder.titleRect.Width > 0 {
				state.manuscriptBinder.titleInput.Editor = state.ensureManuscriptTitle()
				return &state.manuscriptBinder.titleInput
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
			if state.fileAction == fileActionCreateFile || state.fileAction == fileActionCreateFolder || state.fileAction == fileActionRename {
				state.treeNameInput.Editor = state.treeName
				return &state.treeNameInput
			}
		case findInputID:
			if state.findOpen {
				state.findInput.Editor = state.findEditor
				return &state.findInput
			}
		case replaceInputID:
			if state.findOpen && state.documentReplaceAvailable() {
				state.replaceInput.Editor = state.replaceEditor
				return &state.replaceInput
			}
		case blockDrawerInputID:
			if state.sourceLocation != nil && state.sourceLocation.editor != nil && state.sourceLocation.rect.Width > 0 {
				state.sourceLocation.input.Editor = state.sourceLocation.editor
				return &state.sourceLocation.input
			}
		case linkInputID:
			if state.linkOpen {
				state.linkInput.Editor = state.linkEditor
				return &state.linkInput
			}
		case imageNameID:
			if state.imageInspector.open && state.imageInspector.rename != nil {
				state.imageInspector.nameInput.Editor = state.imageInspector.rename
				return &state.imageInspector.nameInput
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
		defer state.enterUI()()
		return state.onFileDrop(event)
	}
	config.OnScroll = state.onScroll
	config.OnShortcut = state.onShortcut
	config.CaptureMenuKeys = func() bool {
		return state.renderedContext.open ||
			(state.fileMenuOpen || !state.formatMenu.trigger.IsZero()) && state.pendingFormatCompositionFocus().IsZero()
	}
	config.OnDeactivate = func() gfx.EventResult {
		defer state.enterUI()()
		if !state.renderedContext.open {
			return gfx.EventResult{}
		}
		focus := state.renderedContext.target
		state.closeRenderedContextMenu()
		return gfx.EventResult{Repaint: true, Focus: focus}
	}
	config.OnCloseRequest = state.requestClose
	config.OnClosed = state.shutdownBackground
	return config
}

func (state *model) requestClose(allow func()) {
	defer state.enterUI()()
	if state.updates.installing || !state.flushCardDraft() {
		return
	}
	state.closeMediaManager()
	state.diskWatch.confirm = nil
	state.imageInspector = imageInspectorState{}
	state.imageHost.closeForm()
	state.sync.closeForm()
	state.settingsOpen = false
	state.fileMenuOpen = false
	state.recentOpen = false
	state.palette = commandPalette{}
	if state.session.Pending() != nil {
		return
	}
	state.quitDiscarded = false
	if state.requestSessionQuit() {
		state.cancelWorkspaceSearch()
		allow()
		return
	}
	state.allowClose = allow
	state.invalidator.Invalidate()
}

func runApp(state *model) error {
	return app.RunApplication(func(application *app.Application) error {
		defer state.enterUI()()
		state.uiHandleMu.Lock()
		state.appHandle = application
		state.uiHandleMu.Unlock()
		application.OnQuitRequest(state.requestClose)
		application.OnOpenFile(func(path string) {
			_ = state.dispatchUIAsync(context.Background(), func() {
				if info, statErr := os.Stat(path); statErr == nil {
					if info.IsDir() {
						if changed, wErr := state.session.RequestWorkspace(path); wErr == nil && changed {
							state.recordRecentWorkspace(state.session.Root)
						}
					} else {
						state.openFile(path)
					}
					state.invalidator.Invalidate()
				}
			})
		})
		state.updates.quit = application.Quit
		var canvas gfx.Canvas
		_, err := application.OpenWindow(newConfig(state), &canvas)
		if err == nil {
			state.installNativeMenuBar(application)
			state.installGlobalQuickCapture()
			state.startUpdateCheckOnLaunch()
			application.Post(state.startConfiguredMCPServer)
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
	if len(cliArgs) > 0 && cliArgs[0] == "--mcp-stdio" {
		var path string
		if mcpserver.RuntimeEnabled() {
			path, _ = mcpserver.DefaultRuntimePath()
		}
		return mcpserver.RunStdioBridge(context.Background(), os.Stdin, os.Stdout, os.Stderr, path)
	}
	if exe, err := os.Executable(); err == nil {
		applyPortableEnvironmentIfPresent(exe)
	}
	state := newModel()
	state.aux.measureStartup = measureStartup
	state.aux.startupBegin = processStartupBegin
	if os.Getenv("VIVA_HEADLESS") != "1" && os.Getenv("MARKSTACK_MULTI_INSTANCE") != "1" {
		claim, primary, siErr := singleinstance.SingleInstance("cn.markstack.desktop", cliArgs, func(args []string) {
			if len(args) == 0 {
				return
			}
			target, absErr := filepath.Abs(args[0])
			if absErr != nil {
				return
			}
			_ = state.dispatchUIAsync(context.Background(), func() {
				if info, statErr := os.Stat(target); statErr == nil {
					if info.IsDir() {
						if changed, wErr := state.session.RequestWorkspace(target); wErr == nil && changed {
							state.recordRecentWorkspace(state.session.Root)
						}
					} else {
						state.openFile(target)
					}
					state.invalidator.Invalidate()
				}
			})
		})
		if siErr == nil && !primary {
			return nil
		}
		if claim != nil {
			defer claim.Close()
		}
	}
	if os.Getenv("VIVA_HEADLESS") != "1" {
		state.mode = renderedMode
		state.focusRequest = richInputID
	}
	state.systemEnglish = prefersEnglish(app.PreferredLanguages())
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
	state.loadImageHost()
	state.loadSyncBackup()
	state.loadAIConfig()
	state.configureUpdates()
	if recoveryEnabled() {
		store, err := defaultRecoveryStore()
		if err == nil {
			err = state.enableRecovery(store)
		}
		if err != nil {
			state.recoveryLoadErr = err
			log.Printf("恢复快照不可用：%v", err)
		}
	}
	defer func() {
		if err := state.stopRecovery(); err != nil {
			log.Printf("recovery journal: %v", err)
		}
	}()
	defer state.stopAutoSave()
	if recentHistoryEnabled() {
		if store, err := defaultRecentStore(); err != nil {
			state.message = state.local("最近记录不可用：", "Recent items unavailable: ") + err.Error()
			log.Print(state.message)
		} else if err := state.enableRecents(store); err != nil {
			state.message = state.local("最近记录不可用：", "Recent items unavailable: ") + err.Error()
			log.Print(state.message)
		}
	}
	if sessionManifestEnabled() {
		if store, err := defaultSessionStore(); err != nil {
			state.message = state.local("会话快照不可用：", "Session snapshot unavailable: ") + err.Error()
			log.Print(state.message)
		} else if err := state.enableSessionManifest(store, len(cliArgs) == 0 || len(state.session.RecoverySnapshot().Drafts) > 0); err != nil {
			state.message = state.local("会话快照不可用：", "Session snapshot unavailable: ") + err.Error()
			log.Print(state.message)
		}
	}
	if preferencesEnabled() && os.Getenv("VIVA_HEADLESS") != "1" {
		if store, err := defaultPreferencesStore(); err == nil {
			if cfgDir, dirErr := store.Directory(); dirErr == nil {
				initRuntimeServices(state, cfgDir, len(state.session.RecoverySnapshot().Drafts))
			}
		}
	}
	if len(cliArgs) > 0 {
		target, err := filepath.Abs(cliArgs[0])
		if err == nil {
			if info, statErr := os.Stat(target); statErr == nil && !info.IsDir() {
				if openErr := state.session.OpenMany([]string{target}); openErr != nil {
					err = openErr
				} else {
					state.recordRecentFiles([]string{target})
				}
			} else {
				var changed bool
				changed, err = state.session.RequestWorkspace(target)
				if changed {
					state.recordRecentWorkspace(state.session.Root)
				}
			}
		}
		if err != nil {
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

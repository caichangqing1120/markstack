package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/assets"
	"markstack/internal/aiclient"
	"markstack/internal/editing"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/mcpclient"
	"markstack/internal/mcpserver"
	"markstack/internal/richedit"
	"markstack/internal/session"
	"markstack/internal/updater"
	"markstack/internal/workspace"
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
	appliedBodyFont       string
	dailyNoteClock        time.Time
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

func (state *model) onKey(event gfx.KeyEvent) gfx.EventResult {
	defer state.enterUI()()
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
			state.dismissUpdatePrompt()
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
	if state.mediaManager.open || state.diskWatch.confirm != nil {
		return gfx.EventResult{}
	}
	if state.appearanceOpen {
		if event.Key == gfx.KeyEscape {
			state.appearanceOpen = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: appearancePopoverID}
		}
	}
	if state.statsOpen {
		if event.Key == gfx.KeyEscape {
			state.statsOpen = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if state.fileMenuOpen {
		compositionFocus := state.pendingCompositionFocus()
		if compositionFocus.IsZero() {
			if result := state.topMenuShortcut(event, state.formatFocus()); result.Handled {
				return result
			}
		}
		// Marked text owns the keyboard. Moving menu focus or dismissing the
		// menu here would deactivate the native input before its IME can finish.
		if event.Key == gfx.KeyEscape && compositionFocus == (gfx.ID{}) {
			state.fileMenuOpen = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.fileMenuTrigger()}
		}
		if compositionFocus == (gfx.ID{}) && event.Modifiers&^gfx.ModifierShift == 0 {
			if target, handled := state.fileMenuScroll.Navigate(event.Key, event.Target, true); handled {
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
	if state.imageInspector.open {
		return state.onImageInspectorKey(event)
	}
	if state.slash.documentID != 0 {
		if result := state.onSlashKey(event); result.Handled {
			return result
		}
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
	if state.fileAction == fileActionTrashConfirm && event.Key == gfx.KeyEscape {
		state.cancelFileAction()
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
		!state.fileMenuOpen && !state.recentOpen && !state.localHistory.open && !state.sync.conflictModal.open && state.fileAction != fileActionTrashConfirm && state.pendingFormatCompositionFocus().IsZero() {
		if result := state.onShortcut(event); result.Handled {
			return result
		}
		if result, ok := state.handleNavShortcut(event); ok {
			return result
		}
	}
	if event.Target == treeNameID && state.fileAction != fileActionNone {
		switch event.Key {
		case gfx.KeyEnter:
			state.applyFileAction()
			return gfx.EventResult{Handled: true, Repaint: true}
		case gfx.KeyEscape:
			state.cancelFileAction()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}
		}
	}
	if state.headingMenuOpen && event.Key == gfx.KeyEscape {
		state.headingMenuOpen = false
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
	if event.Target == linkInputID && state.linkOpen {
		focus := state.linkReturnFocus()
		switch event.Key {
		case gfx.KeyEnter:
			state.applyLinkBlock()
			if state.linkOpen {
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
				state.selectHTMLCard(l.Start, l.End)
				return state.openHTMLAtomicInterior()
			}
			flat -= len(b.Leaves)
		}
	}
	if index, ok := event.Target.In(htmlLeafRows); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		return state.activateHTMLLeaf(index)
	}
	if index, ok := event.Target.In(htmlBlocks); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		return state.selectHTMLBlock(index)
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
	if event.Target == codeInputID && state.codeBlock.active && event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.codeBlockComposing() {
		return gfx.EventResult{Handled: true, Focus: codeInputID}
	}
	if event.Target == codeInputID && state.codeBlock.active && state.codeBlock.input != nil && !state.codeBlockComposing() && !event.Release {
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
		if event.Key == gfx.KeyEscape && !state.richComposing() && state.hasCardDraft() {
			state.discardCardDraft()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		}
		if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.richComposing() {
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
		if event.Key == gfx.KeyEscape && !state.tableComposing() && state.hasCardDraft() {
			state.discardCardDraft()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
		}
		if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.tableComposing() {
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
		if !state.tableComposing() {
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
				return state.htmlAtomicGap(editing.GapBeforeBlock)
			case gfx.KeyDown:
				return state.htmlAtomicGap(editing.GapAfterBlock)
			case gfx.KeyBackspace, gfx.KeyDelete:
				state.onHTMLAtomicText(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteBackward})
				return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
			}
		}

		if event.Key == gfx.KeyEnter {
			return state.insertHTMLParagraph()
		}
		if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 && state.htmlComposing() {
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
	defer state.enterUI()()
	if result := state.onAISwitcherPointer(event); result.Handled {
		return result
	}
	if state.aiSelectionMenu && event.Kind == gfx.PointerDown && event.Target != selectionFormatButtons.At(len(selectionFormatOptions)) {
		if _, action := event.Target.In(aiSelectionActionIDs); !action {
			state.aiSelectionMenu = false
			state.invalidator.Invalidate()
		}
	}
	if event.Kind == gfx.PointerDown && contains(state.proposals.rect, ui.Point{X: event.X, Y: event.Y}) && state.proposalCardVisible() {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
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
	if event.Target == emptySidebarOpenID && event.Kind == gfx.PointerDown {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
	}
	if state.mediaManager.open || state.diskWatch.confirm != nil {
		return gfx.EventResult{}
	}
	if (event.Target == diskReloadID || event.Target == diskIgnoreID || event.Target == diskSaveAsID) && event.Kind == gfx.PointerDown {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Focus: focus}
		}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
		state.linkPress = ""
		state.confirmationPress = nil
		switch event.Target {
		case cancelConfirmID, discardConfirmID, saveConfirmID:
			state.confirmationPress = state.confirmationShown
			state.confirmationButton = event.Target
		}
	}
	if state.settingsOpen {
		return state.settings.scrollPointer(event)
	}
	if state.imageInspector.open {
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
	if result := state.onTableMenuScrollPointer(event); result.Handled {
		return result
	}
	if state.session.Pending() != nil || event.Button != gfx.PointerButtonPrimary {
		return gfx.EventResult{}
	}
	if !state.fileMenuOpen && !state.recentOpen && state.fileAction != fileActionTrashConfirm {
		if result := state.onMarkdownLinkPointer(event); result.Handled {
			return result
		}
	}
	if result := state.onTableControlPointer(event); result.Handled || !result.Focus.IsZero() {
		return result
	}
	if event.Kind == gfx.PointerDown && event.Target == richInputID && state.rich.active {
		state.rich.dragAnchorX, state.rich.dragAnchorY, state.rich.placeDragAnchor = event.X, event.Y, true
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
	if state.formatMenu.trigger == formatHeadingTriggerID && event.Target != formatHeadingTriggerID {
		_, level := event.Target.In(headingLevels)
		_, block := event.Target.In(blockFormats)
		if !level && !block && event.Target != paragraphItems.At(7) && event.Target != paragraphItems.At(8) {
			state.formatMenu = markdownMenu{}
			closedHeadingMenu = true
		}
	}
	if state.headingMenuOpen && event.Target != headingMenuID {
		_, headingOption := event.Target.In(headingLevels)
		_, blockOption := event.Target.In(blockFormats)
		if !headingOption && !blockOption {
			state.headingMenuOpen = false
			closedHeadingMenu = true
		}
	}
	if closedHeadingMenu && (event.Target == renderedTrailingID || contains(state.formatBarRect, ui.Point{X: event.X, Y: event.Y})) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Target == renderedTrailingID {
		if state.fileMenuOpen || !state.formatMenu.trigger.IsZero() || state.recentOpen || state.fileAction == fileActionTrashConfirm ||
			state.headingMenuOpen || state.linkOpen || state.codeBlock.languageInput != nil || state.slash.documentID != 0 || state.selection.active {
			return gfx.EventResult{}
		}
		return state.activateDocumentEnd()
	}
	if event.Target == richInputID && state.rich.active {
		if index := state.renderedRowAt(event.Y); index >= 0 && (index != state.rich.index || state.virtualParagraphNeedsPlaceholder()) {
			state.rich.input.MoveTo(state.rich.dragAnchor, false)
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
	if event.Target.IsZero() && state.mode == renderedMode && state.codeBlock.active && !state.codeBlockComposing() &&
		contains(state.previewRect, ui.Point{X: event.X, Y: event.Y}) && !contains(state.codeBlock.cardRect, ui.Point{X: event.X, Y: event.Y}) &&
		!state.fileMenuOpen && state.formatMenu.trigger.IsZero() && !state.recentOpen && state.fileAction != fileActionTrashConfirm &&
		!state.headingMenuOpen && !state.linkOpen && state.codeBlock.languageInput == nil && state.slash.documentID == 0 && !state.selection.active && !closedHeadingMenu {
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
	if state.fileMenuOpen || keepsEditingFocus(target) || target == statusModeID {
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
	defer state.enterUI()()
	if result := state.scrollMCPPicker(event); result.Handled {
		return result
	}
	if result := state.onAISwitcherScroll(event); result.Handled {
		return result
	}
	if state.renderedContext.open {
		return state.scrollRenderedContext(event)
	}
	if result := state.onSyncConflictScroll(event); result.Handled {
		return result
	}
	if result := state.onLocalHistoryScroll(event); result.Handled {
		return result
	}
	if state.palette.query != nil {
		return state.palette.scrollResults(event)
	}
	if panel := &state.mediaManager; panel.open {
		if !panel.confirming && contains(panel.rows, ui.Point{X: event.X, Y: event.Y}) {
			panel.scroll = max(0, min(panel.scroll+event.DeltaY, panel.extent))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.diskWatch.confirm != nil {
		return gfx.EventResult{Handled: true}
	}
	if state.appearanceOpen || state.statsOpen {
		return gfx.EventResult{Handled: true}
	}
	if state.fileMenuOpen {
		return gfx.EventResult{Handled: true, Repaint: state.fileMenuScroll.Wheel(event)}
	}
	if !state.formatMenu.trigger.IsZero() {
		return gfx.EventResult{Handled: true, Repaint: state.formatMenu.scroll.Wheel(event)}
	}
	if result := state.scrollTableMenu(event); result.Handled {
		return result
	}
	if state.settingsOpen {
		if state.aiForm != nil && state.aiForm.openSelect != "" {
			if contains(state.aiForm.selectMenuRect, ui.Point{X: event.X, Y: event.Y}) {
				next := max(0, min(state.aiForm.selectScroll+event.StepY(28), state.aiForm.selectMaxScroll))
				changed := next != state.aiForm.selectScroll
				state.aiForm.selectScroll = next
				return gfx.EventResult{Handled: true, Repaint: changed}
			}
			return gfx.EventResult{Handled: true}
		}
		if state.session.Pending() == nil && contains(state.settings.scrollbar.Bounds, ui.Point{X: event.X, Y: event.Y}) {
			return state.settings.scrollTo(state.settings.scroll + event.StepY(settingsRowHeight))
		}
		return gfx.EventResult{Handled: true}
	}
	if state.imageInspector.open {
		return state.onImageInspectorScroll(event)
	}
	if state.session.Pending() != nil || state.recentOpen {
		return gfx.EventResult{Handled: true}
	}
	if result := state.onProposalScroll(event); result.Handled {
		return result
	}
	if result := state.onAIChatScroll(event); result.Handled {
		return result
	}
	if result := state.scrollCodeLanguage(event); result.Handled {
		return result
	}
	point := ui.Point{X: event.X, Y: event.Y}
	if event.Modifiers&primaryModifier() != 0 && state.fileAction != fileActionTrashConfirm && !state.linkOpen && state.slash.documentID == 0 && !state.headingMenuOpen && state.codeBlock.languageInput == nil && (contains(state.previewRect, point) || contains(state.sourceRect, point)) {
		return state.scrollFontZoom(event)
	}
	state.fontWheelDelta = 0
	if current := state.session.Current(); current != nil && current.Kind == workspace.RichHTMLKind && state.mode != editMode && contains(state.html.rect, point) {
		state.html.scroll = max(0, min(state.html.scroll+event.DeltaY, max(0, state.html.height-state.html.rect.Height)))
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	switch {
	case contains(state.backlinks.rows, point):
		state.backlinks.scroll += event.DeltaY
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
	case contains(state.treeRect, point):
		state.treeScroll = max(0, min(state.treeScroll+event.DeltaY, max(0, float32(len(state.visible))*27-state.treeRect.Height)))
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) shortcutContext(target gfx.ID) keybindings.Context {
	context := keybindings.ContextGlobal
	if target == sourceID && state.sourceIndentAvailable() {
		context = keybindings.ContextSource
	} else if state.mode == renderedMode && target == htmlInputID && (state.html.active || state.html.atomic) {
		context = keybindings.ContextHTML
	} else if state.canFormatMarkdown() {
		context = keybindings.ContextMarkdown
		if target == richInputID && state.rich.active {
			context = keybindings.ContextRich
		} else if target == tableInputID && state.table.active {
			context = keybindings.ContextTable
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
	action := state.preferences.Shortcuts.Resolve(event, state.shortcutContext(target))
	if action == keybindings.None {
		return gfx.EventResult{}
	}
	fileOpen, formatMenu := state.fileMenuOpen, state.formatMenu
	if action != keybindings.FileSave && action != keybindings.FileSaveAs {
		state.fileMenuOpen = false
	}
	state.formatMenu = markdownMenu{}
	result := state.onShortcut(event)
	if !result.Handled {
		state.fileMenuOpen, state.formatMenu = fileOpen, formatMenu
		return gfx.EventResult{Handled: true}
	}
	return result
}

func (state *model) onShortcut(event gfx.KeyEvent) gfx.EventResult {
	defer state.enterUI()()
	if state.updates.prompt {
		return gfx.EventResult{Handled: true}
	}
	if retargeted, result, handled := state.shortcutFromRenderedContext(event); handled {
		return result
	} else {
		event = retargeted
	}
	if state.mediaManager.open || state.diskWatch.confirm != nil {
		if event.Modifiers == 0 {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.settingsOpen {
		if event.Target == settingsSearchID && event.Modifiers == 0 {
			return gfx.EventResult{}
		}
		return state.onSettingsShortcut(event)
	}
	if state.imageInspector.open {
		if event.Target == imageNameID {
			return gfx.EventResult{}
		}
		if event.Text == " " && event.Modifiers == 0 {
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.session.Pending() != nil || state.recentOpen {
		return gfx.EventResult{Handled: true}
	}
	if state.fileAction == fileActionTrashConfirm {
		return gfx.EventResult{Handled: true}
	}
	if event.Target == treeNameID && state.fileAction != fileActionNone {
		return gfx.EventResult{}
	}
	if state.preferences.Shortcuts.Matches(keybindings.PaletteFiles, event) || state.preferences.Shortcuts.Matches(keybindings.PaletteCommands, event) {
		if state.palette.query != nil {
			if _, composing := state.palette.query.Composition(); composing {
				return gfx.EventResult{Handled: true}
			}
		}
		return state.openPalette(state.preferences.Shortcuts.Matches(keybindings.PaletteFiles, event), event.Target)
	}
	if state.palette.query != nil {
		return gfx.EventResult{}
	}
	if result := state.onRenderedDocumentHistoryShortcut(event); result.Handled {
		return result
	}
	modifiers := event.Modifiers
	primary := primaryModifier()
	key := strings.ToLower(event.Text)
	action := state.preferences.Shortcuts.Resolve(event, state.shortcutContext(event.Target))
	if event.Target == aiChatInputID && state.aiChatVisible() {
		if _, composing := state.aiChat.editor.Composition(); composing {
			return gfx.EventResult{}
		}
	}
	if action == keybindings.AIQuickPrompt || action == keybindings.ViewAIChat {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		state.fileMenuOpen = false
		if action == keybindings.AIQuickPrompt {
			state.openAIQuickPromptAt(event.Target)
		} else {
			state.toggleAIChatPanel()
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
		if event.Key == gfx.KeyEscape && !state.readingSelection.Empty() {
			state.readingSelection.Clear()
			state.readingDragging = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: readModeID}
		}
		if modifiers == primary {
			switch key {
			case "c":
				if value := state.readingSelectedText(); value != "" {
					return gfx.EventResult{Handled: true, ClipboardText: value, Focus: readModeID}
				}
			case "a":
				current := state.session.Current()
				state.readingSource, state.readingDocumentID = current.Text(), current.ID
				state.readingSelection.SelectAll(len(state.preview.blocks), state.readingVisibleLength)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: readModeID}
			}
		}
	}
	switch action {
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
	if !state.fileMenuOpen && !state.linkOpen {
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
		}
	}
	if action == keybindings.ViewRendered || action == keybindings.ViewSource || action == keybindings.ViewSplit || action == keybindings.ViewRead {
		if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		state.fileMenuOpen = false
		current := state.session.Current()
		switch action {
		case keybindings.ViewRendered:
			state.setViewMode(renderedMode)
			if state.mode == renderedMode {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
			}
		case keybindings.ViewSource:
			state.mode = editMode
			return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
		case keybindings.ViewSplit:
			if current.Kind == workspace.MarkdownKind && !current.ReadOnly() {
				state.mode = splitMode
			}
		case keybindings.ViewRead:
			if !current.ReadOnly() && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind) {
				state.mode = readMode
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if action == keybindings.ViewSidebar {
		if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		state.fileMenuOpen = false
		state.sidebar = !state.sidebar
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if action == keybindings.ViewOutline {
		if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		state.fileMenuOpen = false
		state.toggleOutlinePane()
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
		return state.toggleTableMore()
	}
	if event.Target == tableInputID && action >= keybindings.TableRowAbove && action <= keybindings.TableDelete {
		return state.applyTableAction(markdownedit.TableAction(action-keybindings.TableRowAbove), false)
	}
	if result := state.onFormatShortcut(event, action); result.Handled {
		return result
	}
	if state.preferences.Shortcuts.Matches(keybindings.FormatTaskToggle, event) {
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
			state.onHTMLAtomicText(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteBackward})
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
			value, err := app.ClipboardText()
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
		state.openDocumentFind()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: findInputID}
	}
	if action == keybindings.SearchWorkspace {
		state.openWorkspaceSearch()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: workspaceQueryID}
	}
	if state.mode == renderedMode && state.selection.active && event.Target != aiInputID && event.Target != aiChatInputID && modifiers == primary && (key == "c" || key == "x" || key == "v") {
		return state.renderedSelectionClipboard(key)
	}
	if event.Target == richInputID && state.mode == renderedMode && state.rich.active && !state.linkOpen && !state.findOpen && !state.selection.active && action == keybindings.SlashOpen {
		if state.refuseComposingFormat() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
		}
		return state.startSlashMenu(true)
	}
	fromFileMenu := state.fileMenuOpen
	if action == keybindings.FileSaveAs {
		state.fileMenuOpen = false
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
	state.fileMenuOpen = false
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
		state.openSettings()
	case keybindings.FileSave:
		if fromFileMenu {
			state.saveFromFileMenu(false)
		} else {
			state.saveActive(false)
		}
	case keybindings.SearchFilename:
		state.findOpen = false
		state.sidebar = true
		return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) onContextTabShortcut(event gfx.KeyEvent, action keybindings.Action) gfx.EventResult {
	if state.fileMenuOpen || !state.formatMenu.trigger.IsZero() || state.headingMenuOpen || state.linkOpen || state.slash.documentID != 0 || state.table.moreOpen {
		return gfx.EventResult{}
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	switch action {
	case keybindings.SourceIndentSelection, keybindings.SourceOutdent:
		if event.Target == sourceID && state.sourceIndentAvailable() {
			selection := state.session.Current().Editor.Selection()
			if selection.Start != selection.End || action == keybindings.SourceOutdent {
				state.indentSource(action == keybindings.SourceOutdent)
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
			_, prefix, _ := splitFormatPrefix(source[formatLineStart(source, caret):formatLineEnd(source, caret)])
			if prefix != "" && formatHeadingLevel(prefix) == 0 && prefix[0] != '>' {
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
		if event.Target == tableInputID && state.mode == renderedMode && state.table.active && state.canFormatMarkdown() {
			return state.navigateTableCell(action == keybindings.TableCellPrevious)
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
		state.fileMenuOpen = false
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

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
	changed, err := state.session.RequestWorkspace(root)
	if err != nil {
		state.message = err.Error()
	} else if changed {
		state.sidebar = true
		state.cancelWorkspaceSearch()
		state.collapsed = make(map[string]bool)
		state.resetDocumentView()
		state.recordRecentWorkspace(state.session.Root)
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
	if err := state.session.OpenMany(paths); err != nil {
		state.message = err.Error()
		return
	}
	state.resetDocumentView()
	if state.session.Current().Kind == workspace.RichHTMLKind {
		state.mode = renderedMode
	}
	state.recordRecentFiles(paths)
}

func (state *model) openFile(path string) bool {
	if !state.prepareDocumentNavigation() {
		return false
	}
	if _, err := state.session.Open(path); err != nil {
		state.message = err.Error()
		return false
	}
	state.resetDocumentView()
	if state.session.Current().Kind == workspace.RichHTMLKind {
		state.mode = renderedMode
	}
	state.recordRecentFile(state.session.Current().Path)
	return true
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
		state.message = largePreviewText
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
	if choosePath && current.Path != "" && len(state.pendingImageRenames[current.ID]) > 0 {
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
	if err := state.session.Save(state.session.Active, path); err != nil {
		state.message = err.Error()
		if current.Path != "" && errors.Is(err, workspace.ErrConflict) {
			state.observeDisk(current, true)
		}
	} else {
		state.commitPendingImageRenames(state.session.Current().ID)
		state.recordLocalSnapshot(state.session.Current())
		state.scheduleAutoSync()
		state.message = state.local("已保存 ", "Saved ") + state.session.Current().Title
		state.showToast("已保存", "Saved")
		state.recordRecentFile(state.session.Current().Path)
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
		state.commitPendingImageRenames(confirmation.Document.ID)
		state.scheduleAutoSync()
		state.recordRecentFile(confirmation.Document.Path)
	}
	if decision == session.Discard {
		state.deferredImageRollbacks = append(state.deferredImageRollbacks, confirmation.Document)
	}
	if decision == session.Cancel {
		state.deferredImageRollbacks = nil
		state.allowClose = nil
		state.quitDiscarded = false
		if state.updates.quitPending {
			state.updates.quitPending = false
			state.updates.autoInstall = false
			state.openSettingsSection(settingsAbout)
		}
		return
	}
	if confirmation.Action == session.Quit && decision == session.Discard {
		state.quitDiscarded = true
	}
	if !completed {
		return
	}
	if len(state.deferredImageRollbacks) > 0 {
		for _, doc := range state.deferredImageRollbacks {
			state.rollbackPendingImageRenames(previousRoot, doc)
		}
		state.deferredImageRollbacks = nil
	}
	if confirmation.Action == session.SwitchWorkspace {
		state.cancelWorkspaceSearch()
		state.collapsed = make(map[string]bool)
		state.resetDocumentView()
		state.recordRecentWorkspace(state.session.Root)
	}
	if confirmation.Action == session.Quit {
		if !state.updates.quitPending {
			state.finishQuitRecovery()
		}
		if state.allowClose != nil {
			state.cancelWorkspaceSearch()
			allow := state.allowClose
			state.allowClose = nil
			allow()
		}
	}
}

func (state *model) finishQuitRecovery() {
	state.recoveryDiscarded = state.quitDiscarded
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
		state.syncTableCell(current)
	}
	return true
}

func (state *model) resetDocumentView() {
	state.syncDocumentGenerations()
	state.storeDocumentView()
	if current := state.session.Current(); current == nil || state.viewDocument == nil || current.Editor != state.viewDocument.Editor {
		state.preview = previewView{}
		state.parsed = markdown.Document{}
		state.compositionPreview = markdown.Document{}
	}
	state.source = components.CodeEditor{}
	state.codeHighlight = codeHighlightCache{}
	state.markdownMediaSource = ""
	state.markdownMediaPath = ""
	state.markdownMediaID = 0
	state.markdownMediaBlocks = nil
	state.markdownInlineBlocks = nil
	state.imageInspector = imageInspectorState{}
	state.rich = renderedEditor{}
	state.table = tableEditor{}
	state.codeBlock = codeBlockEditor{}
	state.html = richHTMLView{}
	state.selection = renderedSelection{}
	state.readingSelection.Clear()
	state.readingDragging = false
	state.readingSource, state.readingDocumentID = "", 0
	state.headingMenuOpen = false
	state.formatMenu = markdownMenu{}
	state.linkOpen, state.sourceLink = false, sourceLinkSelection{}
	state.findOpen = false
	state.findMatches = nil
	state.findEnds = nil
	state.findVisual = nil
	state.findDocument = 0
	state.findDeferred = false
	state.findPositionDeferred = false
	state.previewScroll = 0
	state.writing = writingMotion{}
	state.sourceShift = 0
	state.anchor = scrollMotion{}
	state.sourceLocation = nil
	state.pendingAnchor = -1
	state.pendingSourceAnchor = -1
	state.sourceAnchor = scrollMotion{}
	state.linkPress = ""
	state.previewLinkHits = nil
	state.historyReveal = false
	state.message = ""
	if current := state.session.Current(); current != nil && (current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind) {
		state.mode = editMode
	}
	state.restoreDocumentView()
}

func (state *model) newDocument() gfx.EventResult {
	state.fileMenuOpen = false
	if !state.prepareDocumentNavigation() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	state.session.NewDocument()
	if state.mode != renderedMode {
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
	state.fileMenuOpen = false
	if _, err := state.session.NewFromTemplate(kind); err != nil {
		state.message = err.Error()
		return
	}
	if state.mode != renderedMode {
		state.mode = editMode
	}
	state.resetDocumentView()
	if state.mode != renderedMode {
		state.deferEditingFocus()
	}
}

func (state *model) newRichHTML() {
	state.fileMenuOpen = false
	document := state.session.NewRichHTML()
	state.mode = renderedMode
	state.resetDocumentView()
	state.html.sync(document)
	state.focusRequest = state.activateHTMLLeafAt(0, 0).Focus
	state.invalidator.Invalidate()
}

func (state *model) toggleTheme() {
	next := state.preferences
	next.Dark = !state.dark
	state.changeSettings(next)
}

func (state *model) deferEditingFocus() {
	state.focusRequest, state.focusReset = sourceID, true
}

func (state *model) refresh() {
	if state.session.Root == "" {
		return
	}
	nodes, err := workspace.Scan(state.session.Root)
	if err != nil {
		state.message = err.Error()
		return
	}
	state.session.Nodes = nodes
	state.html.clearImages()
	state.markdownMediaPath = ""
	state.markdownMediaBlocks = nil
	state.markdownInlineBlocks = nil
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

func runApp(state *model) error {
	return app.RunApplication(func(application *app.Application) error {
		defer state.enterUI()()
		state.uiHandleMu.Lock()
		state.appHandle = application
		state.uiHandleMu.Unlock()
		application.OnQuitRequest(state.requestClose)
		state.updates.quit = application.Quit
		var canvas gfx.Canvas
		_, err := application.OpenWindow(newConfig(state), &canvas)
		if err == nil {
			state.installNativeMenuBar(application)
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
	if handled, err := updater.RunPatchHelper(os.Args[1:]); handled {
		return err
	}
	if len(os.Args) > 1 && os.Args[1] == "--mcp-stdio" {
		var path string
		if mcpserver.RuntimeEnabled() {
			path, _ = mcpserver.DefaultRuntimePath()
		}
		return mcpserver.RunStdioBridge(context.Background(), os.Stdin, os.Stdout, os.Stderr, path)
	}
	state := newModel()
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
	if preferencesEnabled() {
		if store, err := defaultPreferencesStore(); err != nil {
			state.message = state.local("设置不可用：", "Settings unavailable: ") + err.Error()
			log.Print(state.message)
		} else {
			firstRun := false
			if store.Path != "" {
				if _, statErr := os.Stat(store.Path); errors.Is(statErr, os.ErrNotExist) {
					firstRun = true
				}
			}
			if err := state.enablePreferences(store); err != nil {
				state.message = state.settingsErrorText(err)
				log.Print(state.message)
			} else if firstRun && os.Getenv("VIVA_HEADLESS") != "1" {
				state.preferences.AutoSave = true
				state.preferences.HideFormatBar = true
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
		} else if err := state.enableSessionManifest(store, len(os.Args) == 1 || len(state.session.RecoverySnapshot().Drafts) > 0); err != nil {
			state.message = state.local("会话快照不可用：", "Session snapshot unavailable: ") + err.Error()
			log.Print(state.message)
		}
	}
	if len(os.Args) > 1 {
		target, err := filepath.Abs(os.Args[1])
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
	}
	if os.Getenv("VIVA_HEADLESS") != "1" && state.session.Root == "" {
		state.sidebar = false
		state.outline = false
	}
	err := runApp(state)
	state.shutdownBackground()
	return err
}

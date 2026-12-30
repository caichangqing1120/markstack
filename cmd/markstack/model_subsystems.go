package main

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/structureview"
	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/aiclient"
	"markstack/internal/assetledger"
	"markstack/internal/chromestate"
	"markstack/internal/docfind"
	"markstack/internal/editing"
	"markstack/internal/i18n"
	"markstack/internal/markdownedit"
	"markstack/internal/mcpbridge"
	"markstack/internal/recoverycoord"
	"markstack/internal/session"
	"markstack/internal/themepack"
	"markstack/internal/workspace"
	"markstack/internal/workspace/treeindex"
)

// uiRuntimeState encapsulates UI thread dispatch, document generation tracking, and multi-window process hooks.
type uiRuntimeState struct {
	appHandle          *vivaapp.Application
	delivery           vivaapp.Delivery
	uiHandleMu         sync.Mutex
	uiCallbacks        sync.Mutex
	uiThreadID         atomic.Uint64
	windowGen          atomic.Uint64
	uiQueue            chan uiTask
	uiDone             chan struct{}
	docGenerations     map[int]uint64
	docIdentities      map[int]documentIdentity
	shutdownHooks      []func()
	isDetachedWindow   bool
	detachedWindows    []detachedWindowEntry
	spawnWindowProcess func(exe string, args []string) error
	windowGroup        *nativeMenuWindowGroup
	desktop            desktopWindowState
}

// aiWorkspaceState encapsulates AI provider configuration, prompt bar, switcher, ghost text, and background workers.
type aiWorkspaceState struct {
	config           aiclient.Config
	store            *aiclient.Store
	loadErr          error
	recovery         aiErrorRecovery
	form             *aiMCPForm
	bar              *aiPromptBar
	switcher         aiModelSwitcher
	ticker           aiStreamTicker
	selectionMenu    bool
	replay           map[string]aiRunParams
	background       context.Context
	cancelBackground context.CancelFunc
	workers          sync.WaitGroup
	mention          aiMentionState
	ghost            aiGhostState
}

// mcpWorkspaceState encapsulates local MCP HTTP/stdio server runtime and external MCP client picker state.
type mcpWorkspaceState struct {
	runtime mcpbridge.Runtime
	picker  *mcpResourcePicker
}

// findController owns in-document find & replace editors, regex/scope flags, and visual match ranges.
type findController struct {
	origin          chromestate.ReferenceAnchor
	originSelection text.Range
	originScroll    float32
	input           vivaapp.TextInput
	open            bool
	matches         []int
	visual          []renderedMatch
	index           int
	engine          docfind.Engine
	mode            viewMode
	rect            ui.Rect
	regex           bool
	caseSensitive   bool
	selectedOnly    bool
	scope           text.Span
	err             string
	replaceInput    vivaapp.TextInput
}

// fileTreeController owns workspace sidebar tree expansion, inline rename, and trash confirmation state.
type fileTreeController struct {
	dropActive         bool
	expanded           map[string]bool
	history            *session.TreeHistory
	actionNode         string
	scroll             float32
	rect               ui.Rect
	singleDocTitleRect ui.Rect
	fileAction         fileActionKind
	fileActionTarget   string
	selection          string
	nameInput          vivaapp.TextInput
	nameRect           ui.Rect
	trashResult        workspace.TrashResult
	itemMenu           fileContextMenuState
	tabRename          tabRenameModalState
	index              treeindex.Index
}

// mediaCacheState owns decoded bitmap caches, Markdown image rename tracking, and image inspector state.
type mediaCacheState struct {
	remote               *remoteImageState
	imageInspector       imageInspectorState
	toolbar              imageToolbarState
	manager              mediaManager
	markdownSource       string
	markdownPath         string
	markdownID           int
	markdownBlocks       map[int]markdownPreviewImage
	decodedImages        map[[32]byte]cachedDecodedImage
	renames              assetledger.Ledger
	markdownInlineBlocks map[int][]inlinePreviewPart
}

// persistenceState owns disk watcher, crash recovery journal, session manifest, auto-save, recents, and local snapshots.
type persistenceState struct {
	diskWatch         diskWatch
	drafts            sessionDraftProvider
	recovery          recoverycoord.Coordinator[session.RecoverySnapshot, session.HistoryCursor]
	sessionWriter     *sessionWriter
	autoSave          autoSaveState
	sessionLast       session.SessionManifest
	quitDiscarded     bool
	recentStore       *session.RecentStore
	recents           session.RecentState
	recentOpen        bool
	recentShowFiles   bool
	recentFilterInput vivaapp.TextInput
	recentLastFilter  string
	recentScroll      float32
	recentList        ui.Rect
	recentPreviews    map[string]*recentPreview
	snapshots         session.SnapshotStore
}

// chromePopoverState owns window split widths, menus, popovers, native menubar sync, and wheel zoom state.
type chromePopoverState struct {
	savedStatus         string // exact save acknowledgement, independent of toast expiry and language changes
	view                chromestate.State[viewMode, commandID]
	locale              i18n.LocaleResolver
	titleHint           titleHover
	confirmationShown   *session.Confirmation
	confirmationPress   *session.Confirmation
	confirmationButton  gfx.ID
	paneDragging        gfx.ID
	viewport            ui.Size
	headingMenuOpen     bool
	formatBarRect       ui.Rect
	formatLinkAnchor    ui.Rect
	formatMenu          markdownMenu
	selectionColor      selectionColorPopup
	appearanceOpen      bool
	appearanceAnchor    ui.Rect
	statsOpen           bool
	statsAnchor         ui.Rect
	nativeApp           *vivaapp.Application
	nativeMenuActive    bool
	lastNativeMenu      nativeMenuKey
	linkInput           vivaapp.TextInput
	linkOpen            bool
	linkRect            ui.Rect
	fileMenuOpen        bool
	fileMenuReturnFocus fileMenuEditingFocus
	fileMenuScroll      components.MenuScroll
	fileMenuRect        ui.Rect
	fileMenuSub         components.SubmenuState
	fileMenuSubRect     ui.Rect
	fileMenuSubScroll   components.MenuScroll
	topExportOpen       bool
	fileMenuAnchor      ui.Rect
	tooltip             components.HoverTooltip
	tabBarRect          ui.Rect
	inPaperTOCPopover   bool
	docTitleMenuOpen    bool
	docTitleMenuAnchor  ui.Rect
	customThemes        themepack.Cache
}

// cardViewState owns interactive view-only card states (collapsible details, code-group tabs, CSV grids).
type cardViewState struct {
	metadata      map[int]propertyDisplay
	detailsOpen   map[string]bool
	codeGroupTabs map[string]int
	csvGridTabs   map[int]csvGridBinding
}

// studioPanelsState groups secondary drawers, Labs modals, and reference panes.
type studioPanelsState struct {
	publication      publicationPanel
	presentation     presentationState
	vaultHealth      vaultHealthState
	vaultGraph       vaultGraphState
	hoverPreview     hoverPreviewState
	manuscriptBinder manuscriptBinderState
	focusTimer       focusTimerState
	changeset        changesetModalState
	backlinks        backlinksPanel
	localHistory     localHistoryModal
	refPane          referencePaneState
}

// Sub-structs decomposing renderedEditor by single responsibility:

type renderedMarkerCache struct {
	locator *markdownedit.Locator
	source  string
	inlines []markdownedit.InlineSpan
}

type renderedRevealState struct {
	active      *markdownedit.InlineReveal
	live        *markdownedit.InlineDraft
	muted       ui.Color
	source      string
	inlines     []markdownedit.InlineSpan
	since       time.Time
	anchor      bool
	anchorY     float32
	composition editing.Selection
}

type renderedVirtualBlock struct {
	afterListDeletion bool
	literal           bool
	start             int
	end               int
	suffix            string
	insert            string
	depth             int
	emptyTarget       *renderedEmptyTarget
}

type renderedWrapCache struct {
	mixed            bool
	inlineSpans      []markdown.Span
	rows             []gfx.TextRow
	offsets          []float32
	x                float32
	y                float32
	weight           float32
	lineHeight       float32
	goalX            float32
	goalCaret        int
	goalActive       bool
	selectionPaintX  float32
	selectionPaintY  float32
	selectionPainted bool
}

type renderedCaretState struct {
	// Two source positions can share a visual caret at a closing delimiter.
	inlineExit      int  // source byte after the delimiter, or zero when inside
	exitCaret       int  // native rune offset when Right crossed the delimiter
	exitByEnd       bool // Left after End still moves one visible grapheme
	dragAnchor      int
	dragAnchorX     float32
	dragAnchorY     float32
	placeDragAnchor bool
	upstream        bool
	fromPointer     bool
}

type renderedLinkTail struct {
	outside           bool
	continuePending   bool
	continueCaret     int
	continueSourceEnd int
}

type renderedIMEState struct {
	preview              markdown.Document
	compositionEdit      bool
	compositionSelection *editing.Selection
	pendingView          *session.ViewTarget
	pendingCommand       vivaapp.TextCommand
	pendingCross         bool
	crossStart           int
	crossEnd             int
}

// A press becomes a list selection only after crossing a row boundary.
// Keep source identity so a tab switch or a new revision cancels the gesture.
type mapPanel struct {
	structureview.Panel
	prior  chromestate.ReferenceLayout
	resume bool
	owner  int
}

type renderedTextDrag struct {
	first, last      int
	documentID       int
	source           string
	index, offset    int
	x, y             float32
	marker, extended bool
}

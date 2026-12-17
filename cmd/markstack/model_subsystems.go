package main

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/aiclient"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/mcpclient"
	"markstack/internal/mcpserver"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// uiRuntimeState encapsulates UI thread dispatch, document generation tracking, and multi-window process hooks.
type uiRuntimeState struct {
	appHandle          *app.Application
	delivery           app.Delivery
	uiHandleMu         sync.Mutex
	uiCallbacks        sync.Mutex
	uiThreadID         atomic.Uint64
	uiQueue            chan func()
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
	chatWidth        float32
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
	clientManager *mcpclient.Manager
	picker        *mcpResourcePicker
	server        *mcpserver.Server
	serverErr     string
	portNotice    string
	runtimePath   string
	started       bool
}

// findController owns in-document find & replace editors, regex/scope flags, and visual match ranges.
type findController struct {
	editor           *text.Editor
	input            app.TextInput
	open             bool
	matches          []int
	ends             []int
	visual           []renderedMatch
	index            int
	query            string
	source           string
	document         int
	deferred         bool
	positionDeferred bool
	mode             viewMode
	rect             ui.Rect
	regex            bool
	caseSensitive    bool
	selectedOnly     bool
	wholeWord        bool
	appliedRegex     bool
	appliedCase      bool
	appliedScope     bool
	appliedWord      bool
	scope            text.Span
	scopeValid       bool
	scopeDocument    int
	err              string
	replaceEditor    *text.Editor
	replaceInput     app.TextInput
}

// fileTreeController owns workspace sidebar tree expansion, inline rename, and trash confirmation state.
type fileTreeController struct {
	dropActive         bool
	collapsed          map[string]bool
	lazyExpanded       map[string]bool
	actionNode         string
	scroll             float32
	rect               ui.Rect
	singleDocTitleRect ui.Rect
	fileAction         fileActionKind
	fileActionTarget   string
	selection          string
	name               *text.Editor
	nameInput          app.TextInput
	nameRect           ui.Rect
	trashResult        workspace.TrashResult
	itemMenu           fileContextMenuState
	tabRename          tabRenameModalState
	cachedVisible      []workspace.Node
	cacheValid         bool
	cachePruneEmpty    bool
	documentCounts     map[string]treeDocumentCount
	cacheRoot          string
	cacheQuery         string
	cacheNodesPtr      *workspace.Node
	cacheNodesLen      int
	cacheFirstPath     string
	cacheLastPath      string
}

// mediaCacheState owns decoded bitmap caches, Markdown image rename tracking, and image inspector state.
type mediaCacheState struct {
	remote                 *remoteImageState
	imageInspector         imageInspectorState
	toolbar                imageToolbarState
	manager                mediaManager
	markdownSource         string
	markdownPath           string
	markdownID             int
	markdownBlocks         map[int]markdownPreviewImage
	decodedImages          map[[32]byte]cachedDecodedImage
	imageRenames           map[int][]imageRenameEdit
	pendingImageRenames    map[int][]imageRenameEdit
	deferredImageRollbacks []*session.Document
	markdownInlineBlocks   map[int][]inlinePreviewPart
}

// persistenceState owns disk watcher, crash recovery journal, session manifest, auto-save, recents, and local snapshots.
type persistenceState struct {
	diskWatch              diskWatch
	recoveryWriter         *recoveryWriter
	recoveryBasePath       string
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
	recentFilter           *text.Editor
	recentFilterInput      app.TextInput
	recentLastFilter       string
	recentScroll           float32
	recentList             ui.Rect
	recentPreviews         map[string]*recentPreview
	snapshots              session.SnapshotStore
}

// chromePopoverState owns window split widths, menus, popovers, native menubar sync, and wheel zoom state.
type chromePopoverState struct {
	commandUses              map[commandID]int
	titleHint                titleHover
	confirmationShown        *session.Confirmation
	confirmationPress        *session.Confirmation
	confirmationButton       gfx.ID
	sidebarWidth             float32
	outlineWidth             float32
	paneDragging             gfx.ID
	paneViewport             float32
	dropHeight               float32
	headingMenuOpen          bool
	formatBarRect            ui.Rect
	formatLinkAnchor         ui.Rect
	formatMenu               markdownMenu
	selectionColor           selectionColorPopup
	appearanceOpen           bool
	appearanceAnchor         ui.Rect
	statsOpen                bool
	statsAnchor              ui.Rect
	encodingFailureID        int
	nativeApp                *app.Application
	nativeMenuActive         bool
	lastNativeMenu           nativeMenuKey
	linkEditor               *text.Editor
	linkInput                app.TextInput
	linkOpen                 bool
	linkRect                 ui.Rect
	fileMenuOpen             bool
	fileMenuReturnFocus      fileMenuEditingFocus
	fileMenuScroll           components.MenuScroll
	fileMenuRect             ui.Rect
	fileMenuSub              components.SubmenuState
	fileMenuSubY             float32
	fileMenuSubTriggerRect   ui.Rect
	fileMenuSubRect          ui.Rect
	fileMenuPointer          gfx.Point
	hasFileMenuPointer       bool
	fileMenuSubScroll        components.MenuScroll
	topExportOpen            bool
	fileMenuAnchor           ui.Rect
	fontWheelDelta           float32
	fontWheelUI              bool
	fontWheelLast            time.Time
	fontWheelStep            time.Time
	fontWheelClock           func() time.Time
	tooltip                  components.HoverTooltip
	preferredMarkdownMode    viewMode
	sourceReturn             sourceReturnModes
	modeBeforeLock           viewMode
	hasModeBeforeLock        bool
	hasPreferredMarkdownMode bool
	forcedSourceMode         bool
	tabBarRect               ui.Rect
	tabVisibleCap            int
	tabLastActive            int
	quietChrome              bool
	lastChromeWake           time.Time
	scrollTopY               float32
	inPaperTOCHidden         bool
	inPaperTOCPopover        bool
	docTitleMenuOpen         bool
	docTitleMenuAnchor       ui.Rect
	customThemesRoot         string
	customThemesDirExists    bool
	customThemesMtimeNano    int64
	customThemesLoaded       bool
	customThemesCache        []CustomThemePack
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
	active      *inlineReveal
	muted       ui.Color
	source      string
	inlines     []markdownedit.InlineSpan
	since       time.Time
	anchor      bool
	anchorY     float32
	composition editing.Selection
}

type renderedVirtualBlock struct {
	literal     bool
	start       int
	end         int
	suffix      string
	insert      string
	depth       int
	emptyTarget *renderedEmptyTarget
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
	compositionEdit      bool
	compositionSelection *editing.Selection
	pendingView          *session.ViewTarget
	pendingCommand       app.TextCommand
	pendingCross         bool
	crossStart           int
	crossEnd             int
}

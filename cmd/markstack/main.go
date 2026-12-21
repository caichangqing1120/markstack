package main

import (
	"context"
	"errors"
	"log"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/app/singleinstance"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/assets"
	"markstack/cmd/markstack/editoradapter"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/aiclient"
	"markstack/internal/buildinfo"
	"markstack/internal/chromestate"
	"markstack/internal/editorcore"
	"markstack/internal/i18n"
	"markstack/internal/mcpserver"
	"markstack/internal/onboarding"
	"markstack/internal/portablemode"
	"markstack/internal/session"
	"markstack/internal/updater"
	"markstack/internal/viewportmotion"
	"markstack/internal/workspace"
)

type viewMode = chromestate.ViewMode

const (
	editMode     viewMode = chromestate.ViewEdit
	renderedMode viewMode = chromestate.ViewRendered
	splitMode    viewMode = chromestate.ViewSplit
	readMode     viewMode = chromestate.ViewRead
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
	updates              updatePanel
	sidebar              bool
	outline              bool
	tree                 fileTreeController
	search               *text.Editor
	searchInput          vivaapp.TextInput
	find                 findController
	chrome               chromePopoverState
	zen                  zenView
	sourceLink           sourceLinkSelection
	slash                slashMenu
	textMenuLabels       vivaapp.TextMenuLabels
	renderedContext      renderedContextMenu
	formatCache          formatBarCache
	sourceInput          vivaapp.TextInput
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
	reading              chromestate.ReadingSelection
	parsed               markdown.Document
	compositionPreview   markdown.Document
	previewScroll        float32
	viewport             viewportmotion.Controller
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
	invalidator          vivaapp.Invalidator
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
	localLinks           localMarkdownLinks
	previewLinkHits      []markdownLinkHit
	linkPress            string
	navHistory           navHistoryState
	wikiLink             wikiLinkState
	aux                  studioAux
	cards                cardViewState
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
		mode:   editMode,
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
		focusRequest:    sourceID,
		workspaceSearch: workspaceSearchState{queryEditor: text.NewEditor("")},
		outlinePanel:    outlinePanel{filter: text.NewEditor("")},
		viewport:        viewportmotion.Controller{PendingAnchor: -1, PendingSourceAnchor: -1},
		gutter:          gutterState{hoverBlock: -1, menuBlock: -1, dragBlock: -1},
		renderedContext: renderedContextMenu{nativeTextMenu: runtime.GOOS == "darwin" || runtime.GOOS == "windows"},
	}
}

func primaryModifier() gfx.Modifiers {
	if runtime.GOOS == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}

func newConfig(state *model) vivaapp.Config {
	state.textMenuLabels = vivaapp.TextMenuLabels{
		Cut: state.local("剪切", "Cut"), Copy: state.local("复制", "Copy"),
		Paste: state.local("粘贴", "Paste"), SelectAll: state.local("全选", "Select All"),
	}
	config := vivaapp.Config{
		Tree: &controlTree, Title: currentWindowDocumentIdentity(state).Title, Class: buildinfo.AppID, Width: 1200, Height: 780,
		MinWidth: 740, MinHeight: 500, Invalidator: &state.invalidator, Delivery: &state.runtime.delivery,
		WindowMode: vivaapp.WindowCustomTitlebar, TitlebarHeight: topBarHeight,
		Icon:     assets.WindowIcon(),
		TextMenu: &state.textMenuLabels,
		WindowControls: func() vivaapp.WindowControlsStyle {
			_, palette := state.look()
			return vivaapp.WindowControlsStyle{Foreground: palette.inkSecondary, Hover: palette.hover, Pressed: palette.pressed}
		},
		WindowBorderColor: func() vivaapp.Color {
			_, palette := state.look()
			return vivaapp.Color{Red: float64(palette.bar.Red), Green: float64(palette.bar.Green), Blue: float64(palette.bar.Blue), Alpha: float64(palette.bar.Alpha)}
		},
	}
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		defer state.runtime.enterUI()()
		state.paint(canvas, size)
		syncNativeWindowIdentity(state)
	}
	config.OnWake = state.drainAsync
	onReadOnlyText := state.runtime.uiTextHandler(func(event vivaapp.TextEvent) (vivaapp.TextState, error) {
		return applyReadOnlyTextEvent(editoradapter.Native(state.session.Current().Editor), event), nil
	})
	onMarkdownText := state.runtime.uiTextHandler(state.onMarkdownSourceTextEvent)
	onPlainSourceText := state.runtime.uiTextHandler(func(event vivaapp.TextEvent) (vivaapp.TextState, error) {
		return handlePlainSourceTextEvent(state, event)
	})
	onRenderedText := state.runtime.uiTextHandler(state.onRenderedTextEvent)
	onCodeText := state.runtime.uiTextHandler(state.onCodeBlockTextEvent)
	onTableText := state.runtime.uiTextHandler(state.onTableCellTextEvent)
	onHTMLText := state.runtime.uiTextHandler(state.onHTMLTextEvent)
	config.TextInput = func(context vivaapp.TextInputContext) *vivaapp.TextInput {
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
				bar.input.State = vivaapp.TextStateOf(bar.editor)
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
					state.sourceInput.State = vivaapp.TextStateOf(editoradapter.Native(current.Editor))
					state.sourceInput.OnEvent = onReadOnlyText
					return &state.sourceInput
				}
				if current.Kind == workspace.MarkdownKind {
					state.sourceInput.Editor = nil
					state.sourceInput.State = vivaapp.TextStateOf(editoradapter.Native(current.Editor))
					state.sourceInput.OnEvent = onMarkdownText
				} else {
					state.sourceInput.Editor = nil
					state.sourceInput.State = vivaapp.TextStateOf(editoradapter.Native(current.Editor))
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
			if state.find.open && documentReplaceAvailable(state.mode, state.session.Current()) {
				state.find.replaceInput.Editor = state.find.replaceEditor
				return &state.find.replaceInput
			}
		case blockDrawerInputID:
			if loc := state.sourceLocation; loc != nil && loc.editor != nil && loc.rect.Width > 0 {
				cur := state.session.Current()
				readOnly := loc.properties == nil && (loc.hasConflict(state) || cur == nil || cur.ReadOnly())
				if readOnly {
					loc.input.Editor = nil
					loc.input.State = vivaapp.TextStateOf(loc.editor)
					loc.input.OnEvent = state.runtime.uiTextHandler(func(event vivaapp.TextEvent) (vivaapp.TextState, error) {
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
			return state.chrome.selectionColor.textInput()
		case imageNameID:
			if state.media.imageInspector.open && state.media.imageInspector.rename != nil {
				state.media.imageInspector.nameInput.Editor = state.media.imageInspector.rename
				return &state.media.imageInspector.nameInput
			}
		case richInputID:
			if state.mode == renderedMode && state.rich.active {
				state.rich.textInput.Editor = nil
				state.rich.textInput.State = vivaapp.TextStateOf(state.rich.input)
				state.rich.textInput.OnEvent = onRenderedText
				state.bindRenderedCutPreflight(richInputID)
				state.rich.textInput.HideNativeOverlays = true
				return &state.rich.textInput
			}
		case codeInputID:
			if state.mode == renderedMode && state.codeBlock.active {
				state.codeBlock.textInput.Editor = nil
				state.codeBlock.textInput.State = vivaapp.TextStateOf(state.codeBlock.input)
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
				state.table.textInput.State = vivaapp.TextStateOf(state.table.input)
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
	return vivaapp.RunApplication(func(application *vivaapp.Application) error {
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
			stopAppearanceWatch := vivaapp.WatchSystemAppearance(func() {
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
		if _, _, err := portablemode.ApplyEnvironmentIfPresent(exe); err != nil {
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
		state.viewport.Enabled = true
		state.mode = renderedMode
		state.focusRequest = richInputID
	}
	state.chrome.locale.SetSystem(i18n.Resolve(i18n.System, vivaapp.PreferredLanguages()))
	state.chrome.locale.SetSystemEnglish(state.chrome.locale.System() == i18n.English)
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
				onboarding.ApplyFirstLaunchDefaults(&next)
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
	configureUpdatePanel(&state.updates, state.settingsStore, &state.preferences, !state.chineseUI())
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
		if docsDir, dirErr := onboarding.DefaultUserDocumentsDir(); dirErr == nil {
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

func handlePlainSourceTextEvent(state *model, event vivaapp.TextEvent) (vivaapp.TextState, error) {
	current := state.session.Current()
	if current == nil {
		return vivaapp.TextState{}, nil
	}
	current.Editor.EnableTentativeComposition()
	defer func() {
		if err := current.SyncEncoding(); err != nil {
			state.noteEncodingSaveFailure(current, err)
			state.message = err.Error()
		}
	}()
	if !current.Composing() && event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextInsertNewline || event.Command == vivaapp.TextInsertLineBreak) {
		current.Editor.Insert(current.Newline())
		return vivaapp.TextStateOf(editoradapter.Native(current.Editor)), nil
	}
	if (event.Kind == vivaapp.TextInsert || event.Kind == vivaapp.TextPaste) && strings.ContainsAny(event.Text, "\r\n") {
		event.Text = editorcore.NormalizeMarkdownNewlines(event.Text, current.Newline())
	}
	event.Apply(editoradapter.Native(current.Editor))
	return vivaapp.TextStateOf(editoradapter.Native(current.Editor)), nil
}

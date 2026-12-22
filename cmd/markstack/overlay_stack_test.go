package main

import (
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func newOverlayTestModel(t *testing.T) *model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(dir, "recovery"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(dir, "session.json"))
	state := newModel()
	state.session.Current().Replace("# Title\n\nhello world\n")
	return state
}

func TestOverlayLayerOrdering(t *testing.T) {
	tiers := []struct {
		name  string
		value int
		want  int
	}{
		{"layerChromeSurface", layerChromeSurface, 1},
		{"layerStatusBar", layerStatusBar, 2},
		{"layerFindBar", layerFindBar, 7},
		{"layerInlinePopover", layerInlinePopover, 8},
		{"layerDropdownMenu", layerDropdownMenu, 9},
		{"layerOverlayPanel", layerOverlayPanel, 10},
		{"layerContextMenu", layerContextMenu, 11},
		{"layerModal", layerModal, 12},
		{"layerContextSubmenu", layerContextSubmenu, 13},
		{"layerChangesetModal", layerChangesetModal, 14},
		{"layerSourceDrawer", layerSourceDrawer, 15},
		{"layerSettingsBanner", layerSettingsBanner, 16},
		{"layerPresentation", layerPresentation, 18},
		{"layerTooltip", layerTooltip, 20},
		{"layerCommandPalette", layerCommandPalette, 21},
		{"layerGutterMenu", layerGutterMenu, 22},
		{"layerHoverPreview", layerHoverPreview, 28},
		{"layerVaultGraph", layerVaultGraph, 31},
		{"layerManuscriptBinder", layerManuscriptBinder, 32},
		{"layerQuickCapture", layerQuickCapture, 34},
		{"layerConfirmModal", layerConfirmModal, 36},
		{"layerToast", layerToast, 40},
	}

	for i, tier := range tiers {
		if tier.value != tier.want {
			t.Errorf("%s = %d, want exact Wave-1 layer %d", tier.name, tier.value, tier.want)
		}
		if i > 0 && !(tiers[i-1].value < tier.value) {
			t.Errorf("layer ordering not strictly monotonic: %s (%d) must be < %s (%d)",
				tiers[i-1].name, tiers[i-1].value, tier.name, tier.value)
		}
	}

	aliases := []struct {
		name  string
		value int
		want  int
	}{
		{"layerCardAction", layerCardAction, 2},
		{"layerSelectionToolbar", layerSelectionToolbar, 7},
		{"layerDropdownSubmenu", layerDropdownSubmenu, 10},
		{"layerAIPromptBar", layerAIPromptBar, 10},
		{"layerTreeConfirm", layerTreeConfirm, 11},
		{"layerSettingsModal", layerSettingsModal, 11},
		{"layerWikiLinkPopup", layerWikiLinkPopup, 11},
		{"layerAISwitcher", layerAISwitcher, 11},
		{"layerRenderedContext", layerRenderedContext, 12},
		{"layerSettingsPopover", layerSettingsPopover, 12},
		{"layerVaultHealthModal", layerVaultHealthModal, 13},
		{"layerMCPPicker", layerMCPPicker, 13},
		{"layerAIGhostOverlay", layerAIGhostOverlay, 14},
		{"layerAIMentionPopup", layerAIMentionPopup, 18},
		{"layerUpdatePrompt", layerUpdatePrompt, 21},
	}
	for _, alias := range aliases {
		if alias.value != alias.want {
			t.Errorf("alias %s = %d, want %d", alias.name, alias.value, alias.want)
		}
	}

	if !(layerStatusBar < layerContextMenu && layerContextMenu < layerModal && layerModal < layerCommandPalette && layerCommandPalette < layerToast) {
		t.Fatalf("core stacking invariant violated: status=%d context=%d modal=%d palette=%d toast=%d",
			layerStatusBar, layerContextMenu, layerModal, layerCommandPalette, layerToast)
	}
	if !(layerDropdownMenu < layerDropdownSubmenu) {
		t.Fatalf("dropdown submenu (%d) must sit above dropdown menu (%d)", layerDropdownSubmenu, layerDropdownMenu)
	}
	if !(layerRenderedContext < layerContextSubmenu) {
		t.Fatalf("rendered context submenu (%d) must sit above rendered context menu (%d)", layerContextSubmenu, layerRenderedContext)
	}
	if !(layerSettingsModal < layerSettingsBanner) {
		t.Fatalf("settings feedback banner (%d) must sit above settings modal (%d)", layerSettingsBanner, layerSettingsModal)
	}
}

func TestOverlayPrecedenceTableIntegrity(t *testing.T) {
	if len(overlayKeyPrecedence) != 39 {
		t.Fatalf("overlayKeyPrecedence has %d entries, want exact 39", len(overlayKeyPrecedence))
	}
	indexByName := make(map[string]int, len(overlayKeyPrecedence))
	for i, entry := range overlayKeyPrecedence {
		if entry.name == "" {
			t.Fatalf("overlayKeyPrecedence[%d] has empty name", i)
		}
		if entry.handle == nil {
			t.Fatalf("overlayKeyPrecedence[%d] (%s) has nil handler", i, entry.name)
		}
		if prev, dup := indexByName[entry.name]; dup {
			t.Fatalf("duplicate overlayKeyPrecedence entry %q at indices %d and %d", entry.name, prev, i)
		}
		indexByName[entry.name] = i
	}

	ordered := []string{
		"pendingConfirmation",
		"quickCapture",
		"manuscriptBinder",
		"vaultGraph",
		"hoverPreview",
		"updatePrompt",
		"commandPalette",
		"presentation",
		"aiMention",
		"aiGhost",
		"changeset",
		"vaultHealth",
		"mcpPicker",
		"proposal",
		"renderedContext",
		"mediaOrDiskWatch",
		"imageInspector",
		"syncConflict",
		"fileContext",
		"aiSwitcher",
		"treeTrashConfirm",
		"settings",
		"wikiLink",
		"localHistory",
		"recentPanel",
		"aiBar",
		"appearancePopover",
		"statsPopover",
		"fileMenu",
		"markdownMenu",
		"slashMenu",
		"paneResize",
		"aiChatInput",
	}
	for i := 1; i < len(ordered); i++ {
		prevIdx, okPrev := indexByName[ordered[i-1]]
		curIdx, okCur := indexByName[ordered[i]]
		if !okPrev || !okCur {
			t.Fatalf("missing required entry in overlayKeyPrecedence: %q (%v) / %q (%v)", ordered[i-1], okPrev, ordered[i], okCur)
		}
		if !(prevIdx < curIdx) {
			t.Errorf("precedence order broken: %s (%d) must precede %s (%d)", ordered[i-1], prevIdx, ordered[i], curIdx)
		}
	}
}

func TestOverlayEscapePriorityCoreStack(t *testing.T) {
	state := newOverlayTestModel(t)
	state.mode = editMode

	// Open tabRename, itemMenu, settings (with active search query), recent, and find together.
	openDocumentFind(state)
	if !state.find.open {
		t.Fatal("expected document find bar to be open")
	}
	state.persistence.recentOpen = true
	state.settingsOpen = true
	state.settings.search = text.NewEditor("font")
	state.settings.searchInput.Editor = state.settings.search
	returnFocus := searchID
	state.tree.itemMenu = fileContextMenuState{
		open:        true,
		kind:        fileContextTreeNode,
		returnFocus: returnFocus,
	}
	state.tree.tabRename = tabRenameModalState{
		open:   true,
		editor: text.NewEditor("renamed.md"),
	}

	// 1. tabRename beats itemMenu, settings, recent, and find.
	res := state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: findInputID})
	if !res.Handled || state.tree.tabRename.open {
		t.Fatalf("step 1: expected tabRename to close on Escape, res=%+v open=%v", res, state.tree.tabRename.open)
	}
	if !state.tree.itemMenu.open || !state.settingsOpen || !state.persistence.recentOpen || !state.find.open {
		t.Fatalf("step 1: lower overlays should remain open (itemMenu=%v settings=%v recent=%v find=%v)",
			state.tree.itemMenu.open, state.settingsOpen, state.persistence.recentOpen, state.find.open)
	}

	// 2. itemMenu beats settings, recent, and find, and restores returnFocus.
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: findInputID})
	if !res.Handled || state.tree.itemMenu.open || res.Focus != returnFocus {
		t.Fatalf("step 2: expected itemMenu to close with returnFocus=%v, res=%+v open=%v", returnFocus, res, state.tree.itemMenu.open)
	}
	if !state.settingsOpen || !state.persistence.recentOpen || !state.find.open {
		t.Fatalf("step 2: lower overlays should remain open (settings=%v recent=%v find=%v)",
			state.settingsOpen, state.persistence.recentOpen, state.find.open)
	}

	// 3a. settings search clears first when settingsSearchID is targeted with non-empty query.
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: settingsSearchID})
	if !res.Handled || !state.settingsOpen || state.settings.search.String() != "" {
		t.Fatalf("step 3a: expected settings search clear before closing modal, res=%+v open=%v query=%q",
			res, state.settingsOpen, state.settings.search.String())
	}

	// 3b. settings closes next, ahead of recent and find.
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: findInputID})
	if !res.Handled || state.settingsOpen {
		t.Fatalf("step 3b: expected settings to close on Escape, res=%+v open=%v", res, state.settingsOpen)
	}
	if !state.persistence.recentOpen || !state.find.open {
		t.Fatalf("step 3b: recent and find should remain open (recent=%v find=%v)", state.persistence.recentOpen, state.find.open)
	}

	// 4. recent panel closes ahead of find.
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: findInputID})
	if !res.Handled || state.persistence.recentOpen {
		t.Fatalf("step 4: expected recent panel to close on Escape, res=%+v open=%v", res, state.persistence.recentOpen)
	}
	if !state.find.open {
		t.Fatal("step 4: find should remain open after closing recent panel")
	}

	// 5. find bar closes last when Escape targets findInputID.
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: findInputID})
	if !res.Handled || state.find.open {
		t.Fatalf("step 5: expected find bar to close on Escape, res=%+v open=%v", res, state.find.open)
	}
}

func TestOverlayEscapePriorityHighTierPopovers(t *testing.T) {
	state := newOverlayTestModel(t)
	state.quickCapture.open = true
	state.quickCapture.returnFocus = sourceID
	state.updates.Prompt = true
	state.chrome.appearanceOpen = true
	state.chrome.statsOpen = true
	state.chrome.fileMenuOpen = true
	state.chrome.fileMenuSub = state.chrome.fileMenuSub.Open(menuTemplatesSubID)
	state.tree.fileAction = fileActionTrashConfirm
	state.panels.hoverPreview.open = true
	state.chrome.headingMenuOpen = true

	// quickCapture (34) -> hoverPreview (28) -> updatePrompt (21) -> treeTrashConfirm (11) -> appearancePopover (9) -> statsPopover (9) -> fileMenu submenu (10) -> fileMenu (9) -> headingMenu (8).
	res := state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || state.quickCapture.open || res.Focus != sourceID {
		t.Fatalf("expected quickCapture closed with sourceID focus, res=%+v open=%v", res, state.quickCapture.open)
	}
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || state.panels.hoverPreview.open {
		t.Fatalf("expected hoverPreview (layer 28) closed ahead of lower overlays, res=%+v open=%v", res, state.panels.hoverPreview.open)
	}
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || state.updates.Prompt {
		t.Fatalf("expected updatePrompt dismissed, res=%+v prompt=%v", res, state.updates.Prompt)
	}
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || state.tree.fileAction != fileActionNone {
		t.Fatalf("expected treeTrashConfirm (layer 11) canceled ahead of layer-9 menus, res=%+v action=%v", res, state.tree.fileAction)
	}
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || state.chrome.appearanceOpen || res.Focus != appearancePopoverID {
		t.Fatalf("expected appearancePopover closed restoring trigger focus, res=%+v open=%v", res, state.chrome.appearanceOpen)
	}
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || state.chrome.statsOpen {
		t.Fatalf("expected statsPopover closed, res=%+v open=%v", res, state.chrome.statsOpen)
	}
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || !state.chrome.fileMenuOpen || state.chrome.fileMenuSub.IsAnyOpen() || res.Focus != menuTemplatesSubID {
		t.Fatalf("expected fileMenu submenu closed first, res=%+v menuOpen=%v subOpen=%v",
			res, state.chrome.fileMenuOpen, state.chrome.fileMenuSub.IsAnyOpen())
	}
	wantTrigger := state.chrome.fileMenuTrigger()
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || state.chrome.fileMenuOpen || res.Focus != wantTrigger {
		t.Fatalf("expected fileMenu closed restoring trigger focus=%v, res=%+v open=%v", wantTrigger, res, state.chrome.fileMenuOpen)
	}
	res = state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || state.chrome.headingMenuOpen || res.Focus != richInputID {
		t.Fatalf("expected headingMenu closed restoring richInputID focus, res=%+v open=%v", res, state.chrome.headingMenuOpen)
	}
}

func TestOverlayEscapeReleaseIgnoredAndModalBlocking(t *testing.T) {
	state := newOverlayTestModel(t)
	state.persistence.recentOpen = true
	state.panels.hoverPreview.open = true

	if res := state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape, Release: true}); res.Handled {
		t.Fatalf("expected Escape release not to close overlays, res=%+v", res)
	}
	if !state.persistence.recentOpen || !state.panels.hoverPreview.open {
		t.Fatal("Escape release unexpectedly closed recent or hoverPreview")
	}
	state.panels.hoverPreview.open = false

	// updatePrompt yields Tab/Enter/Space to Viva focus scope and swallows other keys.
	state.updates.Prompt = true
	for _, key := range []gfx.Key{gfx.KeyTab, gfx.KeyEnter, gfx.KeySpace} {
		if res := state.onKey(gfx.KeyEvent{Key: key}); res.Handled {
			t.Fatalf("expected updatePrompt to yield %v to Viva focus scope, got %+v", key, res)
		}
	}
	if res := state.onKey(gfx.KeyEvent{Key: gfx.KeyDown}); !res.Handled {
		t.Fatalf("expected updatePrompt to swallow other keys, got %+v", res)
	}
	state.updates.Prompt = false

	// media.manager.open blocks fallthrough without dismissing lower settings/recent modals.
	state.media.manager.open = true
	state.settingsOpen = true
	if res := state.onKey(gfx.KeyEvent{Key: gfx.KeyEscape}); res.Handled {
		t.Fatalf("expected media manager modal to yield Escape to Viva scope, got %+v", res)
	}
	if !state.settingsOpen || !state.persistence.recentOpen {
		t.Fatal("media manager modal allowed Escape to fall through to lower overlays")
	}
	state.media.manager.open = false

	// shortcutsBlockedByOverlay reflects all blocking flags accurately.
	clean := newOverlayTestModel(t)
	disp := overlayDispatcher{state: clean}
	if disp.shortcutsBlockedByOverlay() {
		t.Fatal("expected clean model not to block shortcuts")
	}
	clean.persistence.recentOpen = true
	if !disp.shortcutsBlockedByOverlay() {
		t.Fatal("expected recentOpen to block shortcuts")
	}
	clean.persistence.recentOpen = false
	clean.tree.fileAction = fileActionTrashConfirm
	if !disp.shortcutsBlockedByOverlay() {
		t.Fatal("expected fileActionTrashConfirm to block shortcuts")
	}
}

func TestH87OverlayDeclarativeTableAndFileContextBlocking(t *testing.T) {
	if len(overlayKeyPrecedence) != 39 {
		t.Fatalf("overlayKeyPrecedence has %d entries, want exact 39", len(overlayKeyPrecedence))
	}
	settingsFound := false
	for i, entry := range overlayKeyPrecedence {
		if entry.name == "" || entry.handle == nil || entry.active == nil {
			t.Fatalf("overlayKeyPrecedence[%d] (%q) missing name/handle/active", i, entry.name)
		}
		if entry.name == "settings" {
			settingsFound = true
			if !entry.blocksCanvas || !entry.blocksFileContext || entry.blocksGlobalShortcuts {
				t.Fatalf("settings flags = canvas:%v file:%v global:%v, want true/true/false",
					entry.blocksCanvas, entry.blocksFileContext, entry.blocksGlobalShortcuts)
			}
		}
	}
	if !settingsFound {
		t.Fatal("settings entry missing from overlayKeyPrecedence")
	}

	state := newOverlayTestModel(t)
	if modalBlockingFileContext(state) {
		t.Fatal("clean model reported modalBlockingFileContext == true")
	}
	state.sourceLocation = &sourceLocation{properties: &propertyEditor{}}
	if !modalBlockingFileContext(state) {
		t.Fatal("propertySidebar did not block file context menu")
	}
	if !hasBlockingOverlay(state) || !(overlayDispatcher{state: state}).shortcutsBlockedByOverlay() {
		t.Fatal("propertySidebar did not block canvas/shortcuts")
	}
	state.sourceLocation = nil

	state.aux.crashModalOpen = true
	if !modalBlockingFileContext(state) {
		t.Fatal("crashModalOpen did not block file context menu")
	}
	if !hasBlockingOverlay(state) {
		t.Fatal("crashModalOpen did not block canvas")
	}
	state.aux.crashModalOpen = false
	if modalBlockingFileContext(state) {
		t.Fatal("crashModalOpen cleanup did not clear file context block")
	}
}

func TestH87SettingsClosesWithEscapeAndSettingsShortcut(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	state.cmdReg().execute(cmdIDAppSettings)
	if !state.settingsOpen {
		t.Fatal("settings did not open")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.settingsOpen {
		t.Fatal("Escape did not close settings")
	}
	state.cmdReg().execute(cmdIDAppSettings)
	if !state.settingsOpen {
		t.Fatal("settings did not reopen")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), ','); err != nil {
		t.Fatal(err)
	}
	if state.settingsOpen {
		t.Fatal("Cmd/Ctrl+, did not close settings")
	}
}

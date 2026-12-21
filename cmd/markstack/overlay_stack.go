package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/keybindings"
	"markstack/internal/workspace"
)

// overlayDispatcher centralizes ordered keyboard dispatch, Escape dismissal
// precedence, focus restoration, and active-overlay guards across modals,
// menus, and inline popovers.
type overlayDispatcher struct {
	state *model
}

type overlayKeyEntry struct {
	name                  string
	handle                func(overlayDispatcher, gfx.KeyEvent) (gfx.EventResult, bool)
	active                func(*model) bool
	blocksCanvas          bool
	blocksGlobalShortcuts bool
	blocksFileContext     bool
	blocksGhost           bool
}

// overlayKeyPrecedence defines the exact top-to-bottom keyboard dispatch order
// for overlays, modals, and floating menus. Entries return stop=true either
// when they consumed the key (Handled=true) or when a modal intentionally
// yields the key directly to Viva's focus scope without falling through.
// Initialized in init to break the static reference cycle through newConfig.
var overlayKeyPrecedence []overlayKeyEntry

func init() {
	// Strictly ordered top-down by canvas z-layer (see layers.go) so higher-tier
	// modals always receive Escape/navigation keys ahead of occluded surfaces.
	overlayKeyPrecedence = []overlayKeyEntry{
		{name: "pendingConfirmation", handle: overlayDispatcher.handlePendingConfirmationKey, active: func(s *model) bool { return s.session.Pending() != nil }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true}, // layerConfirmModal (36)
		{name: "quickCapture", handle: overlayDispatcher.handleQuickCaptureKey, active: func(s *model) bool { return s.quickCapture.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},                      // layerQuickCapture (34)
		{name: "properties", handle: overlayDispatcher.handlePropertyKey, active: func(s *model) bool { return propertySidebar(s) != nil }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},                      // layerManuscriptBinder (32)
		{name: "publication", handle: overlayDispatcher.handlePublicationKey, active: func(s *model) bool { return s.panels.publication.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},                  // layerManuscriptBinder (32)
		{name: "manuscriptBinder", handle: overlayDispatcher.handleManuscriptBinderKey, active: func(s *model) bool { return s.panels.manuscriptBinder.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},   // layerManuscriptBinder (32)
		{name: "vaultGraph", handle: overlayDispatcher.handleVaultGraphKey, active: func(s *model) bool { return s.panels.vaultGraph.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},                     // layerVaultGraph (31)
		{name: "hoverPreview", handle: overlayDispatcher.handleHoverPreviewKey, active: func(s *model) bool { return s.panels.hoverPreview.open }, blocksCanvas: true},                                                                                        // layerHoverPreview (28)
		{name: "gutterMenu", handle: overlayDispatcher.handleGutterMenuKey, active: func(s *model) bool { return s.gutter.menuOpen }, blocksCanvas: true},                                                                                                     // layerGutterMenu (22)
		{name: "updatePrompt", handle: overlayDispatcher.handleUpdatePromptKey, active: func(s *model) bool { return s.updates.prompt }, blocksCanvas: true},                                                                                                  // layerUpdatePrompt (21)
		{name: "commandPalette", handle: overlayDispatcher.handleCommandPaletteKey, active: func(s *model) bool { return s.palette.query != nil }, blocksCanvas: true, blocksFileContext: true},                                                               // layerCommandPalette (21)
		{name: "presentation", handle: overlayDispatcher.handlePresentationKey, active: func(s *model) bool { return s.panels.presentation.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},               // layerPresentation (18)
		{name: "aiMention", handle: overlayDispatcher.handleAIMentionKey, active: func(s *model) bool { return s.ai.mention.open }, blocksCanvas: true},                                                                                                       // layerAIMentionPopup (18)
		{name: "aiGhost", handle: overlayDispatcher.handleAIGhostKey, active: func(s *model) bool { return s.aiCtrl().ghostSuggestionValid() }},                                                                                                               // layerAIGhostOverlay (14)
		{name: "changeset", handle: overlayDispatcher.handleChangesetKey, active: func(s *model) bool { return s.panels.changeset.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},                        // layerChangesetModal (14)
		{name: "vaultHealth", handle: overlayDispatcher.handleVaultHealthKey, active: func(s *model) bool { return s.panels.vaultHealth.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},                  // layerVaultHealthModal (13)
		{name: "mcpPicker", handle: overlayDispatcher.handleMCPPickerKey, active: func(s *model) bool { return s.mcpCoord().visiblePicker() != nil }, blocksCanvas: true, blocksGhost: true},                                                                  // layerMCPPicker (13)
		{name: "proposal", handle: overlayDispatcher.handleProposalKey, active: func(s *model) bool { return s.aiCtrl().proposalCardVisible() }},                                                                                                              // focused proposalButtons guard
		{name: "renderedContext", handle: overlayDispatcher.handleRenderedContextKey, active: func(s *model) bool { return s.renderedContext.open }, blocksCanvas: true, blocksGhost: true},                                                                   // layerRenderedContext (12/13)
		{name: "mediaOrDiskWatch", handle: overlayDispatcher.handleBlockingMediaOrDiskWatch, active: func(s *model) bool {
			return s.aux.crashModalOpen || s.media.manager.open || s.persistence.diskWatch.confirm != nil
		}, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true}, // layerModal (12)
		{name: "imageInspector", handle: overlayDispatcher.handleImageInspectorKey, active: func(s *model) bool { return s.media.imageInspector.open }, blocksCanvas: true, blocksFileContext: true, blocksGhost: true},                                                  // layerModal (12)
		{name: "syncConflict", handle: overlayDispatcher.handleSyncConflictKey, active: func(s *model) bool { return s.sync.conflictModal.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},                           // layerModal (12)
		{name: "fileContext", handle: overlayDispatcher.handleFileContextMenuKey, active: func(s *model) bool { return s.tree.itemMenu.open || s.tree.tabRename.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksGhost: true},                              // tabRename (12) / itemMenu (11)
		{name: "docTitleMenu", handle: overlayDispatcher.handleDocTitleMenuKey, active: func(s *model) bool { return s.chrome.docTitleMenuOpen }, blocksCanvas: true},                                                                                                    // layerContextMenu (11)
		{name: "aiSwitcher", handle: overlayDispatcher.handleAISwitcherKey, active: func(s *model) bool { return s.ai.switcher.open }, blocksCanvas: true, blocksGhost: true},                                                                                            // layerAISwitcher (11)
		{name: "treeTrashConfirm", handle: overlayDispatcher.handleTreeTrashConfirmKey, active: func(s *model) bool { return s.tree.fileAction == fileActionTrashConfirm }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true}, // layerTreeConfirm (11)
		{name: "settings", handle: overlayDispatcher.handleSettingsKey, active: func(s *model) bool { return s.settingsOpen }, blocksCanvas: true, blocksFileContext: true, blocksGhost: true},                                                                           // layerSettingsModal (11/12)
		{name: "wikiLink", handle: overlayDispatcher.handleWikiLinkKey, active: func(s *model) bool { return s.wikiLink.open }, blocksGhost: true},                                                                                                                       // layerWikiLinkPopup (11)
		{name: "localHistory", handle: overlayDispatcher.handleLocalHistoryKey, active: func(s *model) bool { return s.panels.localHistory.open }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},                          // layerOverlayPanel (10)
		{name: "recentPanel", handle: overlayDispatcher.handleRecentPanelKey, active: func(s *model) bool { return s.persistence.recentOpen }, blocksCanvas: true, blocksGlobalShortcuts: true, blocksFileContext: true, blocksGhost: true},                              // layerOverlayPanel (10)
		{name: "aiBar", handle: overlayDispatcher.handleAIBarKey, active: func(s *model) bool { return s.aiCtrl().visibleAIBar() != nil }, blocksGhost: true},                                                                                                            // layerAIPromptBar (10)
		{name: "appearancePopover", handle: overlayDispatcher.handleAppearancePopoverKey, active: func(s *model) bool { return s.chrome.appearanceOpen }, blocksCanvas: true, blocksGhost: true},                                                                         // layerDropdownMenu (9)
		{name: "statsPopover", handle: overlayDispatcher.handleStatsPopoverKey, active: func(s *model) bool { return s.chrome.statsOpen }, blocksCanvas: true, blocksGhost: true},                                                                                        // layerDropdownMenu (9)
		{name: "inPaperTOCPopover", handle: overlayDispatcher.handleInPaperTOCPopoverKey, active: func(s *model) bool { return s.chrome.inPaperTOCPopover }, blocksCanvas: true},                                                                                         // layerDropdownMenu (9)
		{name: "fileMenu", handle: overlayDispatcher.handleFileMenuKey, active: func(s *model) bool { return s.chrome.fileMenuOpen }, blocksCanvas: true, blocksGhost: true},                                                                                             // layerDropdownMenu (9/10)
		{name: "markdownMenu", handle: overlayDispatcher.handleMarkdownMenuKey, active: func(s *model) bool { return !s.chrome.formatMenu.trigger.IsZero() }, blocksCanvas: true, blocksGhost: true},                                                                     // layerDropdownMenu (9)
		{name: "selectionColor", handle: overlayDispatcher.handleSelectionColorKey, active: func(s *model) bool { return s.chrome.selectionColor.open }, blocksCanvas: true},                                                                                             // layerInlinePopover (8)
		{name: "slashMenu", handle: overlayDispatcher.handleSlashMenuKey, active: func(s *model) bool { return s.slash.documentID != 0 }, blocksGhost: true},                                                                                                             // layerInlinePopover (8)
		{name: "paneResize", handle: overlayDispatcher.handlePaneResizeKey, active: func(s *model) bool { return !s.chrome.paneDragging.IsZero() }},                                                                                                                      // split divider drag
		{name: "aiChatInput", handle: overlayDispatcher.handleAIChatInputKey, active: func(s *model) bool { return s.aiCtrl().aiChatVisible() }},                                                                                                                         // right-pane AI chat
	}
}

func (d overlayDispatcher) dispatchKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if result, handled := onReadingBubbleKey(d.state, event); handled {
		return result, true
	}
	for _, entry := range overlayKeyPrecedence {
		if result, stop := entry.handle(d, event); stop {
			return result, true
		}
	}
	return gfx.EventResult{}, false
}

func (d overlayDispatcher) handleSelectionColorKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	return onSelectionColorKey(d.state, event)
}

func (d overlayDispatcher) handleQuickCaptureKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !d.state.quickCapture.open {
		return gfx.EventResult{}, false
	}
	result := d.state.onQuickCaptureKey(event)
	return result, true
}

func (d overlayDispatcher) handleAIMentionKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	result := d.state.aiCtrl().onAIMentionKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handleMCPPickerKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	result := d.state.mcpCoord().onPickerKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handleAISwitcherKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	result := d.state.aiCtrl().onAISwitcherKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handleAIBarKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	result := d.state.aiCtrl().onAIBarKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handleAIChatInputKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Target == aiChatInputID && d.state.aiCtrl().aiChatVisible() {
		return d.state.aiCtrl().onAIChatKey(event), true
	}
	return gfx.EventResult{}, false
}

func (d overlayDispatcher) handleUpdatePromptKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !d.state.updates.prompt {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if event.Key == gfx.KeyEscape {
		d.state.updates.dismissUpdatePrompt()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if event.Key == gfx.KeyTab || event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace {
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}

func (d overlayDispatcher) handleProposalKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if d.state.aiCtrl().visibleAIBar() != nil {
		return gfx.EventResult{}, false
	}
	result := d.state.aiCtrl().onProposalKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handleRenderedContextKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	result := d.state.onRenderedContextKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handleCommandPaletteKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	if s.palette.query == nil {
		return gfx.EventResult{}, false
	}
	if !event.Release && event.Key != gfx.KeyUnknown && event.Key != gfx.KeySpace &&
		(s.preferences.Shortcuts.Matches(keybindings.PaletteFiles, keybindingsEvent(event)) || s.preferences.Shortcuts.Matches(keybindings.PaletteCommands, keybindingsEvent(event))) {
		return s.onShortcut(event), true
	}
	return s.paletteCtrl().onKey(event), true
}

func (d overlayDispatcher) handleBlockingMediaOrDiskWatch(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if d.state.aux.crashModalOpen {
		if !event.Release && event.Key == gfx.KeyEscape {
			d.state.aux.crashModalOpen = false
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		return gfx.EventResult{}, true
	}
	if d.state.media.manager.open || d.state.persistence.diskWatch.confirm != nil {
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{}, false
}

func (d overlayDispatcher) handleGutterMenuKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	if s.gutter.dragging {
		if !event.Release && event.Key == gfx.KeyEscape {
			s.gutter.cancelGutterDrag()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: s}).activeEditorFocus()}, true
		}
		return gfx.EventResult{Handled: true}, true
	}
	if !s.gutter.menuOpen {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if event.Key == gfx.KeyEscape {
		s.gutter.closeGutterMenu()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: s}).activeEditorFocus()}, true
	}
	if event.Key == gfx.KeyTab || event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace {
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}

func (d overlayDispatcher) handleDocTitleMenuKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	if !s.chrome.docTitleMenuOpen {
		return gfx.EventResult{}, false
	}
	compositionFocus := s.pendingCompositionFocus()
	if event.Release {
		if compositionFocus.IsZero() {
			return gfx.EventResult{Handled: true}, true
		}
		return gfx.EventResult{}, false
	}
	if compositionFocus.IsZero() {
		if result := s.topMenuShortcut(event, s.formatFocus()); result.Handled {
			s.chrome.docTitleMenuOpen = false
			return result, true
		}
	}
	if event.Key == gfx.KeyEscape && compositionFocus.IsZero() {
		s.chrome.docTitleMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: s}).activeEditorFocus()}, true
	}
	if compositionFocus.IsZero() && event.Modifiers&^gfx.ModifierShift == 0 {
		if target, handled := s.chrome.fileMenuScroll.Navigate(event.Key, event.Target, true); handled {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: target}, true
		}
		if event.Key == gfx.KeyTab || event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace {
			return gfx.EventResult{}, true
		}
	}
	return gfx.EventResult{Handled: true}, true
}

func (d overlayDispatcher) handleInPaperTOCPopoverKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	if !s.chrome.inPaperTOCPopover {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if event.Key == gfx.KeyEscape {
		s.chrome.inPaperTOCPopover = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: statusTOCToggleID}, true
	}
	if index, ok := event.Target.In(inPaperTOCPopRows); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		if s.navigateOutline(index) {
			s.chrome.inPaperTOCPopover = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: s}).activeEditorFocus()}, true
		}
	}
	if event.Key == gfx.KeyTab || event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace {
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}

func (d overlayDispatcher) handleAppearancePopoverKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !d.state.chrome.appearanceOpen {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if event.Key == gfx.KeyEscape {
		d.state.chrome.appearanceOpen = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: appearancePopoverID}, true
	}
	if event.Key == gfx.KeyTab || event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace {
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}

func (d overlayDispatcher) handleStatsPopoverKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !d.state.chrome.statsOpen {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if event.Key == gfx.KeyEscape {
		d.state.chrome.statsOpen = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: statusStatsID}, true
	}
	if event.Key == gfx.KeyTab || event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace {
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}

func (d overlayDispatcher) handleFileMenuKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	if !s.chrome.fileMenuOpen {
		return gfx.EventResult{}, false
	}
	compositionFocus := s.pendingCompositionFocus()
	if event.Release {
		if compositionFocus.IsZero() {
			return gfx.EventResult{Handled: true}, true
		}
		return gfx.EventResult{}, false
	}
	if compositionFocus.IsZero() {
		if result := s.topMenuShortcut(event, s.formatFocus()); result.Handled {
			return result, true
		}
	}
	// Marked text owns the keyboard. Moving menu focus or dismissing the
	// menu here would deactivate the native input before its IME can finish.
	if event.Key == gfx.KeyEscape && compositionFocus == (gfx.ID{}) {
		if !s.chrome.topExportOpen && s.chrome.fileMenuSub.IsAnyOpen() {
			trigger := s.chrome.fileMenuSub.Trigger()
			s.chrome.clearFileSubmenu()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger}, true
		}
		s.chrome.fileMenuOpen = false
		s.chrome.clearFileSubmenu()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: s.chrome.fileMenuTrigger()}, true
	}
	if compositionFocus == (gfx.ID{}) && event.Modifiers&^gfx.ModifierShift == 0 {
		if !s.chrome.topExportOpen {
			if cmd, ok := components.SubmenuCommandForKey(event.Key); ok {
				switch cmd {
				case components.SubmenuCommandOpen:
					if event.Target == menuTemplatesSubID || event.Target == menuMoreExportSubID {
						s.chrome.fileMenuSub = s.chrome.fileMenuSub.Open(event.Target)
						s.chrome.fileMenuSubScroll = components.MenuScroll{}
						s.chrome.fileMenuSubRect = ui.Rect{}
						focus := s.menuCtrl().firstFileSubmenuItemID(event.Target)
						return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
					}
				case components.SubmenuCommandClose:
					if s.chrome.fileMenuSub.IsAnyOpen() {
						trigger := s.chrome.fileMenuSub.Trigger()
						s.chrome.clearFileSubmenu()
						return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger}, true
					}
				}
			}
		}
		scroll := &s.chrome.fileMenuScroll
		if !s.chrome.topExportOpen && s.chrome.fileMenuSub.IsAnyOpen() && isFileSubmenuTarget(event.Target) {
			scroll = &s.chrome.fileMenuSubScroll
		}
		if target, handled := scroll.Navigate(event.Key, event.Target, true); handled {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: target}, true
		}
	}
	if compositionFocus.IsZero() && event.Modifiers&^gfx.ModifierShift != 0 {
		return gfx.EventResult{Handled: true}, true
	}
	return gfx.EventResult{}, false
}

func (d overlayDispatcher) handleMarkdownMenuKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	result := d.state.menuCtrl().onMarkdownMenuKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handleFileContextMenuKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if d.state.tree.tabRename.open {
		return handleFileContextKey(d.state, event), true
	}
	result := handleFileContextKey(d.state, event)
	return result, result.Handled
}

func (d overlayDispatcher) handleSettingsKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	if !s.settingsOpen {
		return gfx.EventResult{}, false
	}
	if result := s.onSettingsKey(event); result.Handled {
		return result, true
	}
	if !event.Release && s.settings.capturing == keybindings.None && !s.confirmingShortcuts() &&
		s.preferences.Shortcuts.Matches(keybindings.AppSettings, keybindingsEvent(event)) && s.pendingFormatCompositionFocus().IsZero() {
		s.dismissSettings()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if event.Key == gfx.KeyEscape {
		if event.Release {
			return gfx.EventResult{}, true
		}
		if event.Target == settingsSearchID && s.settings.search != nil && s.settings.search.String() != "" {
			s.settings.search = text.NewEditor("")
			s.settings.searchInput.Editor = s.settings.search
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		s.dismissSettings()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if event.Target == settingsSearchID {
		return gfx.EventResult{}, true
	}
	if event.Modifiers == 0 && !s.settings.reset && s.session.Pending() == nil && (s.sync.form == nil || s.sync.form.generatedPassphrase == "") {
		step := max(0, s.settings.scrollbar.Viewport.Height-settingsRowHeight)
		switch event.Key {
		case gfx.KeyPageUp:
			return s.settings.scrollTo(s.settings.scroll - step), true
		case gfx.KeyPageDown:
			return s.settings.scrollTo(s.settings.scroll + step), true
		}
	}
	return gfx.EventResult{}, true
}

func (d overlayDispatcher) handleImageInspectorKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !d.state.media.imageInspector.open {
		return gfx.EventResult{}, false
	}
	return d.state.onImageInspectorKey(event), true
}

func (d overlayDispatcher) handleSlashMenuKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if d.state.slash.documentID == 0 {
		return gfx.EventResult{}, false
	}
	result := d.state.onSlashKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handleAIGhostKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	if d.blocksGhost() {
		return gfx.EventResult{}, false
	}
	result := s.aiCtrl().onAIGhostKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handlePendingConfirmationKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if d.state.session.Pending() == nil {
		return gfx.EventResult{}, false
	}
	if focus := d.state.confirmationCompositionFocus(); focus != (gfx.ID{}) && event.Key == gfx.KeyTab {
		return gfx.EventResult{Handled: true, Focus: focus}, true
	}
	return gfx.EventResult{}, true
}

func (d overlayDispatcher) handlePaneResizeKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	result := d.state.onPaneKey(event)
	return result, result.Handled
}

func (d overlayDispatcher) handleTreeTrashConfirmKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if d.state.tree.fileAction != fileActionTrashConfirm {
		return gfx.EventResult{}, false
	}
	if !event.Release && event.Key == gfx.KeyEscape {
		d.state.cancelFileAction()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, true
}

func (d overlayDispatcher) handlePresentationKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	result, handled, closed := d.state.panels.presentation.onKey(event)
	if closed {
		d.state.deferEditingFocus()
	}
	if result.Repaint || closed {
		d.state.invalidator.Invalidate()
	}
	return result, handled
}

func (d overlayDispatcher) handleChangesetKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !d.state.panels.changeset.open {
		return gfx.EventResult{}, false
	}
	result, _ := d.state.onChangesetKey(event)
	return result, true
}

func (d overlayDispatcher) handleVaultHealthKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !d.state.panels.vaultHealth.open {
		return gfx.EventResult{}, false
	}
	result, _ := d.state.onVaultHealthKey(event)
	return result, true
}

func (d overlayDispatcher) handleVaultGraphKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	return d.state.onVaultGraphKey(event)
}

func (d overlayDispatcher) handleManuscriptBinderKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	return d.state.onManuscriptBinderKey(event)
}

func (d overlayDispatcher) handleHoverPreviewKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if d.state.panels.hoverPreview.open && !event.Release && event.Key == gfx.KeyEscape {
		d.state.closeHoverPreview()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (d overlayDispatcher) handleSyncConflictKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !d.state.sync.conflictModal.open {
		return gfx.EventResult{}, false
	}
	result, _ := d.state.syncCoord().onConflictKey(event)
	return result, true
}

func (d overlayDispatcher) handleLocalHistoryKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !d.state.panels.localHistory.open {
		return gfx.EventResult{}, false
	}
	result, _ := d.state.onLocalHistoryKey(event)
	return result, true
}

func (d overlayDispatcher) handleRecentPanelKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if d.state.persistence.recentOpen && d.state.persistence.recentFilter != nil && d.state.persistence.recentFilter.CompositionActive() {
		return gfx.EventResult{}, true
	}
	if d.state.persistence.recentOpen && !event.Release && event.Key == gfx.KeyEscape {
		d.state.persistence.recentOpen = false
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (d overlayDispatcher) handleWikiLinkKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	return d.state.onWikiLinkKey(event)
}

func (d overlayDispatcher) modalBlocksGlobalShortcuts() bool {
	return d.blockingActive(func(entry overlayKeyEntry) bool { return entry.blocksGlobalShortcuts })
}

func (d overlayDispatcher) shortcutsBlockedByOverlay() bool {
	return d.state.chrome.fileMenuOpen || d.modalBlocksGlobalShortcuts()
}

func (d overlayDispatcher) inlineOverlayActive() bool {
	s := d.state
	return s.chrome.fileMenuOpen ||
		!s.chrome.formatMenu.trigger.IsZero() ||
		s.persistence.recentOpen ||
		s.tree.fileAction == fileActionTrashConfirm ||
		s.chrome.headingMenuOpen ||
		s.chrome.linkOpen ||
		s.codeBlock.languageInput != nil ||
		s.slash.documentID != 0 ||
		s.selection.active
}

// fileMenuCompositionFocus keeps popup pointer focus on the composing input.
func (d overlayDispatcher) fileMenuCompositionFocus(target gfx.ID) gfx.ID {
	focus := d.state.pendingCompositionFocus()
	if focus == (gfx.ID{}) {
		return gfx.ID{}
	}
	if d.state.chrome.fileMenuOpen || keepsEditingFocus(target) || target == statusModeID {
		return focus
	}
	return gfx.ID{}
}

func (d overlayDispatcher) dispatchGlobalShortcut(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	if event.Release || event.Key == gfx.KeyUnknown || event.Key == gfx.KeySpace ||
		d.shortcutsBlockedByOverlay() || !s.pendingFormatCompositionFocus().IsZero() {
		return gfx.EventResult{}, false
	}
	if result := s.onShortcut(event); result.Handled {
		return result, true
	}
	if result, ok := s.handleNavShortcut(event); ok {
		return result, true
	}
	return gfx.EventResult{}, false
}

func (d overlayDispatcher) dispatchInlineControlKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Release {
		return gfx.EventResult{}, false
	}
	s := d.state
	if result, handled := onImageToolbarKey(s, event); handled {
		return result, true
	}
	if event.Target == tagsRenameInputID && s.tags.renaming {
		switch event.Key {
		case gfx.KeyEnter:
			s.applyTagRenameToChangeset(s.tags.activeTag, s.tags.ensureRenameEditor().String())
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case gfx.KeyEscape:
			s.tags.renaming = false
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	if event.Target == searchID && event.Key == gfx.KeyEscape && !event.Release && s.search != nil {
		if _, composing := s.search.Composition(); composing {
			return gfx.EventResult{}, true
		}
		if s.search.String() != "" {
			s.search = text.NewEditor("")
			s.searchInput.Editor = s.search
			return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}, true
		}
	}
	if !event.Release && event.Key == gfx.KeyF2 && event.Modifiers == 0 && !modalBlockingFileContext(s) && !s.tree.itemMenu.open && s.session.Root != "" && s.tree.fileAction == fileActionNone && !s.tree.tabRename.open {
		if node, ok := resolveVisibleTreeNode(s.visible, event.Target); ok && workspace.RenameAvailable() {
			s.tree.selection = node.Path
			s.beginFileAction(fileActionRename)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: treeNameID}, true
		}
	}
	if event.Target == treeNameID && s.tree.fileAction != fileActionNone {
		if s.tree.name != nil {
			if _, composing := s.tree.name.Composition(); composing {
				return gfx.EventResult{}, true
			}
		}
		switch event.Key {
		case gfx.KeyEnter:
			s.applyFileAction()
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case gfx.KeyEscape:
			s.cancelFileAction()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}, true
		}
	}
	if s.chrome.headingMenuOpen && event.Key == gfx.KeyEscape {
		s.chrome.headingMenuOpen = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
	}
	if event.Target == findInputID {
		if _, composing := s.find.editor.Composition(); composing {
			return gfx.EventResult{}, true
		}
		switch event.Key {
		case gfx.KeyEnter:
			direction := 1
			if event.Modifiers&gfx.ModifierShift != 0 {
				direction = -1
			}
			if focus, moved := s.find.step(direction); !focus.IsZero() {
				s.focusRequest = focus
			} else if moved {
				selectDocumentMatch(s)
			}
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case gfx.KeyEscape:
			return gfx.EventResult{Handled: true, Repaint: true, Focus: closeDocumentFind(s)}, true
		}
	}
	if event.Target == replaceInputID {
		if _, composing := s.find.replaceEditor.Composition(); composing {
			return gfx.EventResult{}, true
		}
		switch event.Key {
		case gfx.KeyEnter:
			replaceDocumentMatches(s, false)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: replaceInputID}, true
		case gfx.KeyEscape:
			return gfx.EventResult{Handled: true, Repaint: true, Focus: closeDocumentFind(s)}, true
		}
	}
	if event.Target == workspaceQueryID && s.workspaceSearch.open {
		switch event.Key {
		case gfx.KeyEnter:
			s.runWorkspaceSearch()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: workspaceQueryID}, true
		case gfx.KeyEscape:
			s.closeWorkspaceSearch()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: searchID}, true
		}
	}
	if (event.Target == linkInputID || event.Target == linkLabelID) && s.chrome.linkOpen {
		if focus := s.pendingFormatCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{}, false
		}
		focus := s.linkReturnFocus()
		switch event.Key {
		case gfx.KeyTab:
			if s.sourceLink.inline != nil {
				if event.Target == linkInputID {
					focus = linkLabelID
				} else {
					focus = linkInputID
				}
				return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
			}
		case gfx.KeyEnter:
			s.applyLinkBlock()
			if s.chrome.linkOpen {
				focus = linkInputID
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
		case gfx.KeyEscape:
			s.dismissLinkEditor()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}, true
		}
	}
	return gfx.EventResult{}, false
}

func isFileSubmenuTarget(target gfx.ID) bool {
	if _, ok := target.In(menuWorkspaceTemplates); ok {
		return true
	}
	switch target {
	case menuDailyTemplateID, menuWelcomeID,
		menuManuscriptBinderID, menuImportCSVID,
		menuExportPNGID, menuExportShareCardID,
		menuCopyWeChatID, menuCopyZhihuID, menuCopyRichGenericID, menuCopyRichHTMLID,
		menuRichStyleClassicID, menuRichStyleBlueID, menuRichStyleEditorialID, menuRichStyleDarkID,
		menuPDFTOCID:
		return true
	}
	return false
}

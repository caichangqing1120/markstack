package main

// Canvas z-order layer constants passed to gfx.Canvas.PushLayer and
// components.*Options.Layer. Numeric values strictly preserve the exact
// historical stacking order across chrome, inline popovers, dropdown menus,
// modals, full-canvas overlays, and transient notifications.
const (
	// Document surface chrome and inline interactive card controls.
	layerChromeSurface = 1 // tab bar, formatting toolbar, frontmatter bool toggles, extended card tabs
	layerStatusBar     = 2 // status bar, recovery warning pill, autosave pill, card source-edit button

	// Floating editor bars and inline completion/format popovers.
	layerFindBar       = 7 // in-document find/replace bar, selection format toolbar, floating AI pill
	layerInlinePopover = 8 // slash menu, heading/link toolbar, code language popover, AI selection menu, proposal card

	// Primary menus and workspace/document overlays.
	layerDropdownMenu   = 9  // file/export/markdown dropdowns, appearance & stats popovers, table menu, insert/table-grid popovers
	layerOverlayPanel   = 10 // file submenu, recent panel, local history modal, AI prompt bar
	layerContextMenu    = 11 // file/tab context menu, tree trash confirmation, settings modal, wikilink popup, AI switcher
	layerModal          = 12 // tab rename modal, disk reload modal, image inspector, media manager, crash modal, rendered context menu, settings sub-popovers, sync conflict modal
	layerContextSubmenu = 13 // rendered context submenus, vault health modal, MCP resource picker
	layerChangesetModal = 14 // changeset diff modal, AI ghost-text overlay
	layerSourceDrawer   = 15 // in-place block source drawer
	layerSettingsBanner = 16 // floating feedback banner above settings modal
	layerSettingsDialog = 17 // passphrase confirmation above settings feedback

	// High-priority full-canvas overlays and command surfaces.
	layerPresentation   = 18 // presentation mode overlay, AI @-mention popup
	layerTooltip        = 20 // global chrome hover/focus tooltips
	layerCommandPalette = 21 // command palette, update prompt modal
	layerGutterMenu     = 22 // rendered block gutter action menu
	layerHoverPreview   = 28 // wikilink hover page preview card

	// Workspace-wide modal workspaces and transient notifications.
	layerVaultGraph       = 31 // interactive vault graph modal
	layerManuscriptBinder = 32 // manuscript binder / compile modal
	layerQuickCapture     = 34 // quick capture floating modal
	layerConfirmModal     = 36 // dirty-document close/quit confirmation modal
	layerToast            = 40 // top-most transient toast notifications
)

// Semantic aliases for surfaces that intentionally share a z-order tier above.
const (
	layerCardAction       = layerStatusBar      // 2: inline HTML/extended card edit-source button
	layerSelectionToolbar = layerFindBar        // 7: floating text-selection format / AI pill
	layerDropdownSubmenu  = layerOverlayPanel   // 10: nested submenu anchored to layerDropdownMenu
	layerAIPromptBar      = layerOverlayPanel   // 10: inline AI prompt bar
	layerTreeConfirm      = layerContextMenu    // 11: sidebar tree trash confirmation modal
	layerSettingsModal    = layerContextMenu    // 11: preferences/settings modal
	layerWikiLinkPopup    = layerContextMenu    // 11: wikilink autocomplete popup
	layerAISwitcher       = layerContextMenu    // 11: AI model/provider switcher popover
	layerRenderedContext  = layerModal          // 12: rendered editor right-click context menu
	layerSettingsPopover  = layerModal          // 12: sub-popovers nested over settings modal
	layerVaultHealthModal = layerContextSubmenu // 13: vault health diagnostics modal
	layerMCPPicker        = layerContextSubmenu // 13: MCP resource picker popover
	layerAIGhostOverlay   = layerChangesetModal // 14: AI inline ghost-text overlay
	layerAIMentionPopup   = layerPresentation   // 18: AI @-mention autocomplete popup
	layerUpdatePrompt     = layerCommandPalette // 21: application update confirmation modal
)

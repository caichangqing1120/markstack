package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/workspace"
)

func (state *model) onScroll(event gfx.ScrollEvent) gfx.EventResult {
	defer state.runtime.enterUI()()
	if state.table.reorder != nil {
		state.table.reorder = nil
		state.invalidator.Invalidate()
	}
	if loc := propertySidebar(state); loc != nil {
		if contains(loc.rect, ui.Point{X: event.X, Y: event.Y}) {
			return loc.codeView.Scroll(event)
		}
		return gfx.EventResult{Handled: true}
	}
	if loc := state.sourceLocation; loc != nil && loc.rect.Width > 0 && contains(loc.rect, ui.Point{X: event.X, Y: event.Y}) {
		return loc.codeView.Scroll(event)
	}
	if result := state.panels.publication.scrollBy(event); result.Handled {
		return result
	}
	if result := state.mcpCoord().scrollPicker(event); result.Handled {
		return result
	}
	if result := state.ai.onAISwitcherScroll(event); result.Handled {
		return result
	}
	if state.renderedContext.open {
		return state.renderedContext.scrollRenderedContext(event)
	}
	if result := state.updates.onScroll(state.session.Pending() != nil, event); result.Handled {
		return result
	}
	if result := state.panels.onPresentationScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onChangesetScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onVaultHealthScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onVaultGraphScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onManuscriptBinderScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onHoverPreviewScroll(event); result.Handled {
		return result
	}
	if result := state.sync.onSyncConflictScroll(event); result.Handled {
		return result
	}
	if result := state.panels.onLocalHistoryScroll(event); result.Handled {
		return result
	}
	if state.palette.query != nil {
		return state.palette.scrollResults(event)
	}
	if panel := &state.media.manager; panel.open {
		if !panel.confirming && contains(panel.rows, ui.Point{X: event.X, Y: event.Y}) {
			panel.scroll = max(0, min(panel.scroll+event.DeltaY, panel.extent))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.persistence.diskWatch.confirm != nil {
		return gfx.EventResult{Handled: true}
	}
	if state.gutter.menuOpen || state.chrome.appearanceOpen || state.chrome.statsOpen || state.chrome.inPaperTOCPopover {
		return gfx.EventResult{Handled: true}
	}
	if state.chrome.docTitleMenuOpen {
		return gfx.EventResult{Handled: true, Repaint: state.chrome.fileMenuScroll.Wheel(event)}
	}
	if res, ok := slashMenuWheel(state, event); ok {
		return res
	}
	if state.tree.itemMenu.open {
		return gfx.EventResult{Handled: true, Repaint: state.tree.itemMenu.scroll.Wheel(event)}
	}
	if state.chrome.fileMenuOpen {
		if !state.chrome.topExportOpen && state.chrome.fileMenuSub.IsAnyOpen() && isFileSubmenuTarget(event.Target) {
			return gfx.EventResult{Handled: true, Repaint: state.chrome.fileMenuSubScroll.Wheel(event)}
		}
		return gfx.EventResult{Handled: true, Repaint: state.chrome.fileMenuScroll.Wheel(event)}
	}
	if !state.chrome.formatMenu.trigger.IsZero() {
		return gfx.EventResult{Handled: true, Repaint: state.chrome.formatMenu.scroll.Wheel(event)}
	}
	if result := state.table.scrollTableMenu(event); result.Handled {
		return result
	}
	if state.settingsOpen {
		if state.settings.fontPicker.open {
			return state.settings.fontPicker.onScroll(event)
		}
		if state.ai.form != nil && state.ai.form.openSelect != "" {
			if contains(state.ai.form.selectMenuRect, ui.Point{X: event.X, Y: event.Y}) {
				next := max(0, min(state.ai.form.selectScroll+event.StepY(28), state.ai.form.selectMaxScroll))
				changed := next != state.ai.form.selectScroll
				state.ai.form.selectScroll = next
				return gfx.EventResult{Handled: true, Repaint: changed}
			}
			return gfx.EventResult{Handled: true}
		}
		if state.session.Pending() == nil && contains(state.settings.scrollbar.Bounds, ui.Point{X: event.X, Y: event.Y}) {
			return state.settings.scrollTo(state.settings.scroll + event.StepY(settingsRowHeight))
		}
		return gfx.EventResult{Handled: true}
	}
	if state.media.imageInspector.open {
		result := state.media.imageInspector.onScroll(event)
		state.invalidator.Invalidate()
		return result
	}
	if state.persistence.recentOpen && state.session.Pending() == nil {
		if contains(state.persistence.recentList, ui.Point{X: event.X, Y: event.Y}) {
			state.persistence.recentScroll = max(0, state.persistence.recentScroll+event.StepY(40))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{Handled: true}
	}
	if state.session.Pending() != nil {
		return gfx.EventResult{Handled: true}
	}
	if result := state.aiCtrl().onProposalScroll(event); result.Handled {
		return result
	}
	if result := state.aiCtrl().onAIChatScroll(event); result.Handled {
		return result
	}
	if result := state.codeBlock.scrollCodeLanguage(event); result.Handled {
		return result
	}
	point := ui.Point{X: event.X, Y: event.Y}
	if chart := state.panels.refPane.chart; chart != nil && chart.Scroll(event, primaryModifier()) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	uiZoom := event.Modifiers == primaryModifier()|gfx.ModifierAlt
	if event.Modifiers&primaryModifier() != 0 && state.tree.fileAction != fileActionTrashConfirm && !state.chrome.linkOpen && state.slash.documentID == 0 && !state.chrome.headingMenuOpen && state.codeBlock.languageInput == nil && (uiZoom || contains(state.previewRect, point) || contains(state.sourceRect, point) || state.panels.refPane.open && contains(state.panels.refPane.bodyRect, point)) {
		return state.chrome.scrollFontZoom(state, event)
	}
	state.chrome.view.FontWheelDelta = 0
	if result := state.panels.refPane.onScroll(event); result.Handled {
		return result
	}
	if result := state.onTechnicalViewportScroll(event); result.Handled {
		return result
	}
	if current := state.session.Current(); current != nil && current.Kind == workspace.RichHTMLKind && state.mode != editMode && contains(state.html.rect, point) {
		state.html.scroll = max(0, min(state.html.scroll+event.DeltaY, max(0, state.html.height-state.html.rect.Height)))
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	switch {
	case state.showTabBar() && contains(state.chrome.tabBarRect, point):
		delta := event.DeltaX
		if delta == 0 {
			delta = event.DeltaY
		}
		return gfx.EventResult{Handled: true, Repaint: state.chrome.view.PanTabs(len(state.session.Tabs), delta)}
	case contains(state.panels.backlinks.rows, point):
		state.panels.backlinks.scroll += event.DeltaY
	case contains(state.tags.rows, point):
		state.tags.scroll += event.DeltaY
	case contains(state.outlinePanel.rowsRect, point):
		state.outlinePanel.scroll += event.DeltaY
		if drag := state.outlinePanel.drag; drag != nil && drag.active {
			if cur := state.session.Current(); cur != nil {
				drag.updateTarget(&state.outlinePanel, cur.Newline(), drag.current)
			}
		}
	case contains(state.workspaceSearch.resultsRect, point):
		state.workspaceSearch.scroll = max(0, min(state.workspaceSearch.scroll+event.DeltaY, max(0, state.workspaceSearch.resultsHeight-state.workspaceSearch.resultsRect.Height)))
	case contains(state.sourceRect, point):
		delta := event.StepYIn(1, state.sourceRect.Height)
		if state.sourceShift != 0 {
			halfHeight := state.sourceRect.Height / 2
			state.setSourceWritingScroll(max(-halfHeight, min(state.sourceWritingScroll()+delta, state.source.MaxScrollY()+halfHeight)))
		} else {
			state.source.ScrollBy(0, delta)
		}
		state.viewport.PendingSourceAnchor = -1
		state.writing.tracking = false
		state.outlinePanel.followViewport = true
		state.outlinePanel.followPreview = false
		state.syncSplitScrollFromSource()
	case contains(state.previewRect, point):
		if state.mode == renderedMode && state.rich.active && state.rich.input != nil {
			state.scrollFocus.Begin(state.rich.input, state.rich.documentID)
		}
		minimum, maximum := state.preview.scrollLimits(state.mode == renderedMode && state.preferences.TypewriterMode, state.previewRect)
		if state.viewport.WheelGlides(event.Precise, event.Pages, state.mode) {
			docID := 0
			if current := state.session.Current(); current != nil {
				docID = current.ID
			}
			state.viewport.GlideBy(event.DeltaY, minimum, maximum, state.previewScroll, docID, state.mode)
		} else {
			state.viewport.Stop()
			state.previewScroll = max(minimum, min(state.previewScroll+event.StepYIn(1, state.previewRect.Height), maximum))
		}
		state.writing.tracking = false
		state.anchor.Active = false
		state.outlinePanel.followViewport = true
		state.outlinePanel.followPreview = true
		state.syncSplitScrollFromPreview()
	case contains(state.tree.rect, point):
		_, palette := state.look()
		rowH := palette.scaled(sidebarRowHeight)
		state.tree.scroll = max(0, min(state.tree.scroll+event.StepYIn(rowH, state.tree.rect.Height), max(0, float32(len(state.visible))*rowH-state.tree.rect.Height)))
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

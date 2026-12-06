package main

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/aiclient"
	"markstack/internal/icons"
)

var (
	aiChatSwitcherID      = controlTree.ID(page, "ai-chat-switcher")
	aiBarSwitcherID       = controlTree.ID(page, "ai-bar-switcher")
	aiSwitcherBackdropID  = controlTree.ID(page, "ai-switcher-backdrop")
	aiSwitcherRefreshID   = controlTree.ID(page, "ai-switcher-refresh")
	aiSwitcherManageID    = controlTree.ID(page, "ai-switcher-manage")
	aiSwitcherProviderIDs = controlTree.Sub(page, controlTree.Name("ai-switcher-providers"))
	aiSwitcherModelIDs    = controlTree.Sub(page, controlTree.Name("ai-switcher-models"))
)

const (
	aiSwitcherMaxCachedProviders = 24
	aiSwitcherProviderRowH       = float32(30)
	aiSwitcherModelRowH          = float32(28)
	aiSwitcherHeaderRowH         = float32(24)
	aiSwitcherFooterH            = float32(34)
)

type aiModelSwitcher struct {
	open        bool
	anchor      ui.Rect
	trigger     gfx.ID
	returnFocus gfx.ID
	rect        ui.Rect
	listRect    ui.Rect
	scroll      float32
	maxScroll   float32
	cache       map[string][]aiclient.ModelInfo
	fetchingKey string
	fetchErr    string
	fetchCancel context.CancelFunc
	fetchSeq    int
}

func aiProviderCacheKey(cfg aiclient.Config) string {
	return cfg.ActiveProviderID + "\x00" + cfg.Provider + "\x00" + cfg.EffectiveAPIProtocol() + "\x00" + cfg.BaseURL + "\x00" + cfg.CLIPath
}

func (state *aiWorkspaceState) cacheAIModels(cfg aiclient.Config, models []aiclient.ModelInfo) {
	if cfg.Provider == "" || cfg.Provider == "disabled" {
		return
	}
	if state.switcher.cache == nil {
		state.switcher.cache = make(map[string][]aiclient.ModelInfo)
	} else if len(state.switcher.cache) >= aiSwitcherMaxCachedProviders {
		clear(state.switcher.cache)
	}
	state.switcher.cache[aiProviderCacheKey(cfg)] = slices.Clone(models)
}

func (state *aiWorkspaceState) cachedAIModels(cfg aiclient.Config) ([]aiclient.ModelInfo, bool) {
	if state.switcher.cache == nil {
		return nil, false
	}
	models, ok := state.switcher.cache[aiProviderCacheKey(cfg)]
	return models, ok
}

func (state *aiWorkspaceState) cancelAISwitcherFetch() {
	sw := &state.switcher
	if sw.fetchCancel != nil {
		sw.fetchCancel()
		sw.fetchCancel = nil
	}
	sw.fetchingKey = ""
	sw.fetchSeq++
}

func (state *model) closeAISwitcher(restoreFocus bool) {
	sw := &state.ai.switcher
	if !sw.open {
		return
	}
	focus := sw.returnFocus
	sw.open = false
	sw.anchor, sw.rect, sw.listRect = ui.Rect{}, ui.Rect{}, ui.Rect{}
	sw.trigger, sw.returnFocus = gfx.ID{}, gfx.ID{}
	sw.scroll, sw.maxScroll = 0, 0
	if restoreFocus && !focus.IsZero() {
		state.focusRequest = focus
	}
	state.invalidator.Invalidate()
}

func (state *model) toggleAISwitcher(trigger, returnFocus gfx.ID, anchor ui.Rect) {
	sw := &state.ai.switcher
	if sw.open && sw.trigger == trigger {
		state.closeAISwitcher(true)
		return
	}
	sw.open = true
	sw.trigger = trigger
	sw.returnFocus = returnFocus
	sw.anchor = anchor
	sw.scroll, sw.maxScroll = 0, 0
	sw.fetchErr = ""
	if state.ai.aiEnabled() {
		if _, ok := state.ai.cachedAIModels(state.ai.config); !ok {
			state.fetchAISwitcherModels(true)
		}
	}
	state.invalidator.Invalidate()
}

func (state *model) fetchAISwitcherModels(auto bool) {
	sw := &state.ai.switcher
	if !state.ai.aiEnabled() {
		return
	}
	cfg := state.ai.config
	key := aiProviderCacheKey(cfg)
	if sw.fetchCancel != nil {
		if sw.fetchingKey == key && auto {
			return
		}
		sw.fetchCancel()
		sw.fetchCancel = nil
		sw.fetchingKey = ""
		sw.fetchSeq++
		if !auto {
			sw.fetchErr = ""
			state.invalidator.Invalidate()
			return
		}
	}
	sw.fetchSeq++
	seq := sw.fetchSeq
	sw.fetchingKey = key
	sw.fetchErr = ""
	ctx, cancel := context.WithCancel(context.Background())
	sw.fetchCancel = cancel
	secrets := cfg.Secrets()
	if !state.startAIMCPWork(func(lifetime context.Context) {
		stop := context.AfterFunc(lifetime, cancel)
		defer stop()
		defer cancel()
		catalog, err := aiclient.DiscoverModels(ctx, cfg)
		_ = state.dispatchUIAsync(lifetime, func() {
			if sw.fetchSeq != seq {
				return
			}
			sw.fetchCancel = nil
			sw.fetchingKey = ""
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					sw.fetchErr = boundedProposalLabel(aiclient.RedactError(err, secrets...))
				}
				state.invalidator.Invalidate()
				return
			}
			state.ai.cacheAIModels(cfg, catalog.Models)
			sw.fetchErr = ""
			state.invalidator.Invalidate()
		})
	}) {
		cancel()
		sw.fetchCancel = nil
		sw.fetchingKey = ""
	}
}

func (state *model) selectAISwitcherProvider(profile aiclient.AIProviderProfile) {
	if profile.ID == "" {
		return
	}
	if profile.ID != aiLegacyProfile {
		state.useAIProfile(profile.ID)
	}
	state.ai.switcher.scroll = 0
	state.ai.switcher.fetchErr = ""
	if state.ai.aiEnabled() {
		if _, cached := state.ai.cachedAIModels(state.ai.config); !cached {
			state.fetchAISwitcherModels(true)
		}
	}
	state.invalidator.Invalidate()
}

func (state *model) selectAISwitcherModel(modelID string) {
	if aiclient.IsCLIProvider(state.ai.config.Provider) && modelID == "default" {
		modelID = ""
	}
	state.applyActiveModel(modelID)
	state.closeAISwitcher(true)
}

func (state *model) aiSwitcherModels() []aiclient.ModelInfo {
	if !state.ai.aiEnabled() {
		return nil
	}
	isCLI := aiclient.IsCLIProvider(state.ai.config.Provider)
	cached, _ := state.ai.cachedAIModels(state.ai.config)
	var out []aiclient.ModelInfo
	seen := make(map[string]bool)
	if isCLI {
		out = append(out, aiclient.ModelInfo{ID: "default", DisplayName: state.local("默认", "Default")})
		seen["default"] = true
	}
	for _, item := range cached {
		if item.ID == "" || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		out = append(out, item)
	}
	current := strings.TrimSpace(state.ai.config.Model)
	if current != "" && !seen[current] {
		out = append(out, aiclient.ModelInfo{ID: current, DisplayName: current})
	}
	return out
}

func aiSwitcherProviderTag(profile aiclient.AIProviderProfile) string {
	if aiclient.IsCLIProvider(profile.Provider) {
		return "CLI"
	}
	cfg := aiclient.Config{Provider: profile.Provider, APIProtocol: profile.APIProtocol}
	return aiProtocolShortLabel(cfg.EffectiveAPIProtocol())
}

func (state *model) paintAISwitcherTrigger(canvas *gfx.Canvas, palette colors, id, returnFocus gfx.ID, bounds ui.Rect) {
	if bounds.Width < 40 || bounds.Height < 18 {
		return
	}
	label := state.local("未配置服务商", "No provider")
	if state.ai.aiEnabled() {
		label = state.activeAIStatusLabel()
	} else if len(state.aiDisplayProviders()) > 0 {
		label = state.local("选择服务商", "Select provider")
	}
	open := state.ai.switcher.open && state.ai.switcher.trigger == id
	hovered := canvas.Hovered() == id
	fill, border, ink := ui.Color{}, ui.Color{}, palette.inkSecondary
	if open {
		fill, border, ink = palette.selected, palette.accent.WithAlpha(0.35), palette.accent
	} else if hovered {
		fill, border, ink = palette.hover, palette.borderControl, palette.ink
	} else {
		fill, border = palette.elevated, palette.border
	}
	size := palette.textSize(12)
	textW := canvas.TextWidth(label, size)
	maxW := min(bounds.Width, textW+26)
	pill := ui.Rect{X: bounds.X, Y: bounds.Y, Width: max(48, maxW), Height: bounds.Height}
	if state.ai.switcher.open && state.ai.switcher.trigger == id {
		state.ai.switcher.anchor = pill
	}
	canvas.Rounded(pill, radiusSM, fill)
	canvas.RoundedBorder(pill, radiusSM, 1, border, ui.Color{})
	textRect := ui.Rect{X: pill.X + 7, Y: pill.Y, Width: max(0, pill.Width-22), Height: pill.Height}
	canvas.Label(ellipsize(canvas, label, textRect.Width, size), textRect, gfx.TextStyle{Size: size, Color: ink})
	chevRect := ui.Rect{X: pill.X + pill.Width - 15, Y: pill.Y + (pill.Height-11)/2, Width: 11, Height: 11}
	rotate := float32(0)
	if open {
		rotate = 3.14159265
	}
	canvas.DrawIconTransformed(icons.ChevronDown, chevRect, palette.muted, gfx.IconTransform{Rotate: rotate})
	hint := state.local("切换服务商或可用模型：", "Switch provider or model: ") + label
	canvas.HitWithOptions(id, pill, hint, gfx.HitOptions{
		Role:       gfx.RoleButton,
		Hint:       hint,
		Expandable: true,
		Expanded:   open,
		SkipFocus:  true,
	})
	if canvas.Clicked(id) {
		canvas.AfterPaint(func() {
			state.toggleAISwitcher(id, returnFocus, pill)
		})
	}
}

func (state *model) onAISwitcherKey(event gfx.KeyEvent) gfx.EventResult {
	if !state.ai.switcher.open || event.Release {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		state.closeAISwitcher(true)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	return gfx.EventResult{}
}

func (state *model) onAISwitcherPointer(event gfx.PointerEvent) gfx.EventResult {
	if !state.ai.switcher.open {
		return gfx.EventResult{}
	}
	if event.Target == aiSwitcherBackdropID && event.Kind == gfx.PointerDown {
		state.closeAISwitcher(true)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	return gfx.EventResult{}
}

func (state *aiWorkspaceState) onAISwitcherScroll(event gfx.ScrollEvent) gfx.EventResult {
	sw := &state.switcher
	if !sw.open || sw.listRect.Height <= 0 || !contains(sw.listRect, ui.Point{X: event.X, Y: event.Y}) {
		return gfx.EventResult{}
	}
	next := max(0, min(sw.scroll+event.StepY(28), sw.maxScroll))
	changed := next != sw.scroll
	sw.scroll = next
	return gfx.EventResult{Handled: true, Repaint: changed}
}

func (state *model) paintAISwitcher(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	sw := &state.ai.switcher
	if !sw.open {
		return
	}
	if state.settingsOpen || state.palette.query != nil || state.session.Pending() != nil ||
		(sw.trigger == aiChatSwitcherID && !state.aiChatVisible()) ||
		(sw.trigger == aiBarSwitcherID && state.visibleAIBar() == nil) {
		state.closeAISwitcher(false)
		return
	}
	if viewport.Width < 160 || viewport.Height < 140 {
		return
	}

	providers := state.aiDisplayProviders()
	models := state.aiSwitcherModels()
	key := aiProviderCacheKey(state.ai.config)
	fetching := state.ai.aiEnabled() && sw.fetchingKey == key

	// Compute total scrollable content height
	contentH := aiSwitcherHeaderRowH
	if len(providers) == 0 {
		contentH += aiSwitcherModelRowH
	} else {
		contentH += float32(len(providers)) * aiSwitcherProviderRowH
	}
	if state.ai.aiEnabled() {
		contentH += 9 + aiSwitcherHeaderRowH
		if fetching {
			contentH += aiSwitcherModelRowH
		} else if sw.fetchErr != "" {
			contentH += aiSwitcherModelRowH
		}
		if len(models) == 0 {
			contentH += aiSwitcherModelRowH
		} else {
			contentH += float32(len(models)) * aiSwitcherModelRowH
		}
	}

	const pad = float32(6)
	width := min(float32(304), viewport.Width-16)
	maxH := min(float32(388), viewport.Height-24)
	wantH := min(maxH, contentH+aiSwitcherFooterH+pad*2)

	anchor := sw.anchor
	boxY := anchor.Y + anchor.Height + 4
	if boxY+wantH > viewport.Y+viewport.Height-8 {
		if above := anchor.Y - 4 - wantH; above >= viewport.Y+8 {
			boxY = above
		} else {
			boxY = max(viewport.Y+8, viewport.Y+viewport.Height-8-wantH)
		}
	}
	boxX := min(max(viewport.X+8, anchor.X), viewport.X+viewport.Width-width-8)
	box := ui.Rect{X: boxX, Y: boxY, Width: width, Height: wantH}
	sw.rect = box

	canvas.PushLayer(11)
	defer canvas.PopLayer()
	canvas.HitWithOptions(aiSwitcherBackdropID, viewport, "", gfx.HitOptions{SkipFocus: true})
	canvas.Block(box)
	paintPopoverSurface(canvas, palette, box)

	innerW := box.Width - pad*2
	listRect := ui.Rect{X: box.X + pad, Y: box.Y + pad, Width: innerW, Height: max(0, box.Height-pad*2-aiSwitcherFooterH)}
	sw.listRect = listRect
	sw.maxScroll = max(0, contentH-listRect.Height)
	sw.scroll = min(sw.scroll, sw.maxScroll)

	canvas.Clip(listRect)
	y := listRect.Y - sw.scroll
	headerSize := palette.textSize(11)
	itemSize := palette.textSize(12)

	// Section 1: Saved Providers
	canvas.Label(state.local("已保存服务商", "Saved providers"), ui.Rect{X: listRect.X + 6, Y: y, Width: innerW - 12, Height: aiSwitcherHeaderRowH}, gfx.TextStyle{Size: headerSize, Weight: gfx.WeightMedium, Color: palette.muted})
	y += aiSwitcherHeaderRowH
	if len(providers) == 0 {
		canvas.Label(state.local("暂无已保存服务商", "No saved providers"), ui.Rect{X: listRect.X + 6, Y: y, Width: innerW - 12, Height: aiSwitcherModelRowH}, gfx.TextStyle{Size: itemSize, Color: palette.muted})
		y += aiSwitcherModelRowH
	} else {
		for index, profile := range providers {
			row := ui.Rect{X: listRect.X, Y: y, Width: innerW - 4, Height: aiSwitcherProviderRowH}
			y += aiSwitcherProviderRowH
			if row.Y+row.Height <= listRect.Y || row.Y >= listRect.Y+listRect.Height {
				continue
			}
			active := state.ai.aiEnabled() && (profile.ID == state.ai.config.ActiveProviderID || (profile.ID == aiLegacyProfile && state.ai.config.ActiveProviderID == ""))
			id := aiSwitcherProviderIDs.At(index)
			if active {
				canvas.Rounded(row, radiusSM, palette.selected)
			} else if canvas.Hovered() == id {
				canvas.Rounded(row, radiusSM, palette.hover)
			}
			title := profile.Name
			if title == "" {
				title = defaultProfileDisplayName(state.local, profile)
			}
			tag := aiSwitcherProviderTag(profile)
			tagSize := palette.textSize(10.5)
			tagW := canvas.TextWidth(tag, tagSize)
			rightReserve := float32(24) + tagW + 10
			ink := palette.ink
			if active {
				ink = palette.accent
			}
			canvas.Label(ellipsize(canvas, title, max(20, row.Width-rightReserve-8), itemSize), ui.Rect{X: row.X + 8, Y: row.Y, Width: max(20, row.Width-rightReserve-8), Height: row.Height}, gfx.TextStyle{Size: itemSize, Weight: gfx.WeightMedium, Color: ink})
			canvas.Label(tag, ui.Rect{X: row.X + row.Width - 22 - tagW - 4, Y: row.Y, Width: tagW + 4, Height: row.Height}, gfx.TextStyle{Size: tagSize, Color: palette.muted})
			if active {
				canvas.DrawIcon(icons.Check, ui.Rect{X: row.X + row.Width - 19, Y: row.Y + (row.Height-13)/2, Width: 13, Height: 13}, palette.accent)
			}
			p := profile
			canvas.HitWithOptions(id, row, title, gfx.HitOptions{Role: gfx.RoleOption, Selected: active, SkipFocus: true})
			if canvas.Clicked(id) {
				canvas.AfterPaint(func() { state.selectAISwitcherProvider(p) })
			}
		}
	}

	// Section 2: Available Models for active provider
	if state.ai.aiEnabled() {
		canvas.Fill(ui.Rect{X: listRect.X + 4, Y: y + 4, Width: innerW - 8, Height: 1}, palette.border)
		y += 9
		refreshLabel := state.local("刷新", "Refresh")
		if fetching {
			refreshLabel = state.local("取消", "Cancel")
		}
		refreshW := max(42, canvas.TextWidth(refreshLabel, headerSize)+14)
		canvas.Label(state.local("可用模型", "Available models"), ui.Rect{X: listRect.X + 6, Y: y, Width: max(0, innerW-refreshW-12), Height: aiSwitcherHeaderRowH}, gfx.TextStyle{Size: headerSize, Weight: gfx.WeightMedium, Color: palette.muted})
		refreshRect := ui.Rect{X: listRect.X + innerW - refreshW - 4, Y: y + 2, Width: refreshW, Height: aiSwitcherHeaderRowH - 4}
		if canvas.Hovered() == aiSwitcherRefreshID {
			canvas.Rounded(refreshRect, radiusSM, palette.hover)
		}
		canvas.LabelCenter(refreshLabel, refreshRect, gfx.TextStyle{Size: headerSize, Color: palette.accent})
		canvas.HitWithOptions(aiSwitcherRefreshID, refreshRect, refreshLabel, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
		if canvas.Clicked(aiSwitcherRefreshID) {
			canvas.AfterPaint(func() { state.fetchAISwitcherModels(false) })
		}
		y += aiSwitcherHeaderRowH

		if fetching {
			canvas.Label(state.local("正在探测可用模型…", "Discovering models…"), ui.Rect{X: listRect.X + 8, Y: y, Width: innerW - 16, Height: aiSwitcherModelRowH}, gfx.TextStyle{Size: headerSize, Color: palette.muted})
			y += aiSwitcherModelRowH
		} else if sw.fetchErr != "" {
			canvas.Label(ellipsize(canvas, sw.fetchErr, innerW-16, headerSize), ui.Rect{X: listRect.X + 8, Y: y, Width: innerW - 16, Height: aiSwitcherModelRowH}, gfx.TextStyle{Size: headerSize, Color: palette.muted})
			y += aiSwitcherModelRowH
		}

		isCLI := aiclient.IsCLIProvider(state.ai.config.Provider)
		activeModel := strings.TrimSpace(state.ai.config.Model)
		if len(models) == 0 {
			canvas.Label(state.local("暂无模型，点击刷新探测", "No models; click Refresh"), ui.Rect{X: listRect.X + 8, Y: y, Width: innerW - 16, Height: aiSwitcherModelRowH}, gfx.TextStyle{Size: itemSize, Color: palette.muted})
			y += aiSwitcherModelRowH
		} else {
			for index, item := range models {
				row := ui.Rect{X: listRect.X, Y: y, Width: innerW - 4, Height: aiSwitcherModelRowH}
				y += aiSwitcherModelRowH
				if row.Y+row.Height <= listRect.Y || row.Y >= listRect.Y+listRect.Height {
					continue
				}
				selected := activeModel == item.ID || (isCLI && item.ID == "default" && activeModel == "")
				id := aiSwitcherModelIDs.At(index)
				if selected {
					canvas.Rounded(row, radiusSM, palette.selected)
				} else if canvas.Hovered() == id {
					canvas.Rounded(row, radiusSM, palette.hover)
				}
				label := item.DisplayName
				if label == "" || (item.ID != "default" && label != item.ID) {
					if label == "" {
						label = item.ID
					} else {
						label += " (" + item.ID + ")"
					}
				}
				ink := palette.ink
				if selected {
					ink = palette.accent
				}
				canvas.Label(ellipsize(canvas, label, max(20, row.Width-30), itemSize), ui.Rect{X: row.X + 8, Y: row.Y, Width: max(20, row.Width-30), Height: row.Height}, gfx.TextStyle{Size: itemSize, Color: ink})
				if selected {
					canvas.DrawIcon(icons.Check, ui.Rect{X: row.X + row.Width - 19, Y: row.Y + (row.Height-13)/2, Width: 13, Height: 13}, palette.accent)
				}
				modelID := item.ID
				canvas.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleOption, Selected: selected, SkipFocus: true})
				if canvas.Clicked(id) {
					canvas.AfterPaint(func() { state.selectAISwitcherModel(modelID) })
				}
			}
		}
	}
	canvas.Unclip()

	if sw.maxScroll > 0 {
		thumb := max(14, listRect.Height*listRect.Height/contentH)
		top := listRect.Y + (listRect.Height-thumb)*sw.scroll/sw.maxScroll
		canvas.Rounded(ui.Rect{X: listRect.X + listRect.Width - 3, Y: top, Width: 3, Height: thumb}, 1.5, palette.scrollbar)
	}

	// Fixed Footer
	footerY := box.Y + box.Height - aiSwitcherFooterH
	canvas.Fill(ui.Rect{X: box.X + pad, Y: footerY, Width: innerW, Height: 1}, palette.border)
	manageRect := ui.Rect{X: box.X + pad, Y: footerY + 4, Width: innerW, Height: aiSwitcherFooterH - 8}
	if canvas.Hovered() == aiSwitcherManageID {
		canvas.Rounded(manageRect, radiusSM, palette.hover)
	}
	canvas.Label(state.local("管理服务商与模型…", "Manage providers & models…"), ui.Rect{X: manageRect.X + 8, Y: manageRect.Y, Width: manageRect.Width - 16, Height: manageRect.Height}, gfx.TextStyle{Size: itemSize, Color: palette.accent})
	canvas.HitWithOptions(aiSwitcherManageID, manageRect, state.local("前往设置管理服务商与模型", "Open Settings to manage providers and models"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if canvas.Clicked(aiSwitcherManageID) {
		canvas.AfterPaint(func() {
			state.closeAISwitcher(false)
			state.openSettingsSection(settingsAI)
		})
	}
}

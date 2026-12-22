package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/icons"
	"markstack/internal/updater"
)

var (
	updateHistoryID    = controlTree.ID(page, "update-history")
	updateHistoryLinks = controlTree.Sub(page, controlTree.Name("release-history-links"))
)

type releaseHistoryService interface {
	History(context.Context, int) ([]updater.ReleaseSummary, error)
}

type releaseHistoryState struct {
	items      []updater.ReleaseSummary
	err        error
	loaded     bool
	cancel     context.CancelFunc
	generation uint64
}

func resetUpdateHistory(panel *updatePanel) {
	history := &panel.history
	if history.cancel != nil {
		history.cancel()
	}
	*history = releaseHistoryState{generation: history.generation + 1}
}

func startUpdateHistory(state *model) {
	panel := &state.updates
	history := &panel.history
	service, ok := panel.service.(releaseHistoryService)
	if !ok || history.cancel != nil || panel.closed {
		return
	}
	history.generation++
	generation := history.generation
	ctx, cancel := context.WithCancel(context.Background())
	history.cancel, history.err = cancel, nil
	go func() {
		items, err := service.History(ctx, 12)
		state.runtime.delivery.Post(func() {
			defer state.invalidator.Invalidate()
			defer cancel()
			if panel.closed || history.generation != generation || ctx.Err() != nil {
				return
			}
			history.cancel, history.err = nil, err
			history.loaded = err == nil
			if err == nil {
				history.items = items[:min(len(items), 12)]
			}
		})
	}()
}

func releaseHistoryHeight(view settingsView) float32 {
	history := &view.state.updates.history
	return view.headingH() + view.subRowH() + float32(len(history.items))*view.palette.scaled(86)
}

func paintReleaseHistory(view settingsView, bounds ui.Rect) {
	state := view.state
	local := state.local
	history := &state.updates.history
	card := view.groupSized(bounds, local("最近版本", "Recent releases"), releaseHistoryHeight(view)-view.headingH())
	row := view.cardRowAt(card, card.Y, view.subRowH(), false)
	label := local("加载版本历史", "Load release history")
	if history.cancel != nil {
		label = local("正在加载…", "Loading…")
	} else if history.err != nil {
		label = local("重试", "Retry")
	} else if history.loaded {
		label = local("刷新", "Refresh")
	}
	_, available := state.updates.service.(releaseHistoryService)
	button := ui.Rect{X: row.Right() - 130, Y: row.Y + (row.Height-view.btnH())/2, Width: 130, Height: view.btnH()}
	view.buttonVariant(updateHistoryID, label, icons.RefreshCw, button, btnSecondary, available && history.cancel == nil, func() { startUpdateHistory(state) })
	caption := local("最近 12 版 · 版本说明", "Last 12 releases · changelogs")
	color := view.palette.muted
	if history.err != nil {
		caption, color = local("无法加载版本历史，请重试", "Could not load release history; retry"), view.palette.danger
	} else if history.loaded && len(history.items) == 0 {
		caption = local("此通道暂无公开版本", "No public releases in this channel")
	}
	captionRect := row
	captionRect.Width = max(0, button.X-row.X-12)
	view.label(ellipsize(view.canvas, caption, captionRect.Width, state.preferences.UISize(11.5)), captionRect, 11.5, gfx.WeightRegular, color)
	y := card.Y + view.subRowH()
	for index, item := range history.items {
		row := view.cardRowAt(card, y, view.palette.scaled(86), true)
		heading := "v" + strings.TrimPrefix(item.Version, "v")
		if item.Date != "" {
			heading += " · " + item.Date
		}
		if item.Prerelease {
			heading += " · Beta"
		}
		link := ui.Rect{X: row.Right() - 90, Y: row.Y + 10, Width: 90, Height: view.btnH()}
		if item.URL != "" {
			view.buttonVariant(updateHistoryLinks.At(index), local("完整说明", "Full notes"), icons.ExternalLink, link, btnGhost, true, func() { _ = vivaapp.OpenURL(item.URL) })
		}
		view.label(ellipsize(view.canvas, heading, max(0, row.Width-104), state.preferences.UISize(12)), ui.Rect{X: row.X, Y: row.Y + 8, Width: max(0, row.Width-104), Height: view.palette.scaled(24)}, 12, gfx.WeightSemibold, view.palette.ink)
		notes := strings.Join(updater.ExtractReleaseHighlights(item.Notes, !state.effectiveLocale().Chinese(), 2), " · ")
		if notes == "" {
			notes = local("暂无版本说明", "No release notes")
		}
		style := gfx.TextStyle{Size: state.preferences.UISize(11.5), Color: view.palette.inkSecondary}
		lines := view.canvas.WrapLinesStyle(nil, notes, style, row.Width, 2, nil)
		for line, text := range lines {
			view.canvas.Label(text, ui.Rect{X: row.X, Y: row.Y + 37 + float32(line)*view.palette.scaled(17), Width: row.Width, Height: view.palette.scaled(17)}, style)
		}
		textRect := row
		textRect.Width = max(0, textRect.Width-104)
		view.canvas.HitWithOptions(updateHistoryLinks.At(index+12), textRect, fmt.Sprintf(local("版本 %s：%s", "Release %s: %s"), item.Version, item.Notes), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
		y += row.Height
	}
}

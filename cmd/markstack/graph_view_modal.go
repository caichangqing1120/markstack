package main

import (
	"fmt"
	"math"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
)

const graphGridCellSize = float32(48)

type graphRectGrid struct {
	cells map[int64][]ui.Rect
}

func graphGridKey(cx, cy int) int64 {
	return int64(cx)<<32 | int64(uint32(cy))
}
func (g *graphRectGrid) bounds(r ui.Rect) (x0, y0, x1, y1 int) {
	x0 = int(math.Floor(float64(r.X / graphGridCellSize)))
	y0 = int(math.Floor(float64(r.Y / graphGridCellSize)))
	x1 = int(math.Floor(float64(r.Right() / graphGridCellSize)))
	y1 = int(math.Floor(float64(r.Bottom() / graphGridCellSize)))
	return x0, y0, x1, y1
}
func (g *graphRectGrid) overlaps(r ui.Rect) bool {
	if len(g.cells) == 0 {
		return false
	}
	x0, y0, x1, y1 := g.bounds(r)
	for cy := y0; cy <= y1; cy++ {
		for cx := x0; cx <= x1; cx++ {
			for _, prev := range g.cells[graphGridKey(cx, cy)] {
				if graphRectsOverlap(r, prev) {
					return true
				}
			}
		}
	}
	return false
}
func (g *graphRectGrid) add(r ui.Rect) {
	if g.cells == nil {
		g.cells = make(map[int64][]ui.Rect, 64)
	}
	x0, y0, x1, y1 := g.bounds(r)
	for cy := y0; cy <= y1; cy++ {
		for cx := x0; cx <= x1; cx++ {
			k := graphGridKey(cx, cy)
			g.cells[k] = append(g.cells[k], r)
		}
	}
}
func (state *model) paintLocalGraphPane(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	state.panels.vaultGraph.drain()
	state.syncLocalGraph()
	vg := &state.panels.vaultGraph
	vg.localRect = bounds
	canvas.RoundedBorder(bounds.Inset(gfx.All(2)), radiusMD, 1, palette.border, palette.background)
	stage := bounds.Inset(gfx.All(4))
	if vg.localZoom <= 0 {
		vg.localZoom = 1
	}
	if vg.localAutoFit {
		vg.localZoom, vg.localPanX, vg.localPanY = fitVaultGraphCamera(vg.localGraph, stage)
		vg.localAutoFit = false
	}
	state.paintGraphSurface(canvas, palette, stage, vg.localGraph, localGraphNodeIDs.At, vg.localZoom, vg.localPanX, vg.localPanY, "", false)
}
func (state *model) paintVaultGraphModal(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	vg := &state.panels.vaultGraph
	vg.drain()
	if !vg.open {
		vg.canvasRect = ui.Rect{}
		vg.filterRect = ui.Rect{}
		return
	}
	if vg.globalRoot != state.session.Root {
		state.rebuildGlobalGraph()
	}
	local := state.local
	filterEd := state.panels.ensureVaultGraphFilter()
	if vg.zoom <= 0 {
		vg.zoom = 1.0
	}

	canvas.PushLayer(layerVaultGraph)
	defer canvas.PopLayer()
	canvas.PushFocusScope(vaultGraphScope)
	defer func() {
		canvas.SetEscapeTarget(vaultGraphCloseID)
		canvas.TrapFocus(vaultGraphScope)
		canvas.PopFocusScope()
	}()

	w := min(float32(940), max(float32(520), viewport.Width-48))
	h := min(float32(640), max(float32(380), viewport.Height-48))
	dialog, clickedBackdrop := paintModalSurface(canvas, palette, viewport, vaultGraphBackdropID, local("关闭知识图谱", "Close knowledge graph"), true, w, h, palette.elevated)
	if clickedBackdrop {
		state.closeVaultGraphModal()
		return
	}

	// Header
	header := ui.Rect{X: dialog.X, Y: dialog.Y, Width: dialog.Width, Height: 48}
	closeRect := ui.Rect{X: dialog.Right() - 40, Y: dialog.Y + 10, Width: 28, Height: 28}
	iconButton(canvas, vaultGraphCloseID, icons.X, "", local("关闭", "Close"), closeRect, false, false, palette, state.closeVaultGraphModal)

	summary := fmt.Sprintf(local("全库知识图谱 · %d 节点 · %d 连接 · %d 孤立", "Vault Graph · %d nodes · %d links · %d orphans"),
		len(vg.globalGraph.Nodes), len(vg.globalGraph.Edges), vg.globalGraph.OrphanCount)
	titleW := max(120, closeRect.X-(header.X+18)-8)
	canvas.Label(ellipsizeWeight(canvas, summary, titleW, 14, gfx.WeightSemibold), ui.Rect{
		X: header.X + 18, Y: header.Y + 13, Width: titleW, Height: 22,
	}, gfx.TextStyle{Size: 14, Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Fill(ui.Rect{X: dialog.X, Y: header.Bottom(), Width: dialog.Width, Height: 1}, palette.border)

	// Toolbar row
	barY := header.Bottom() + 8
	rightX := dialog.Right() - 16
	zoomInRect := ui.Rect{X: rightX - 28, Y: barY, Width: 28, Height: 26}
	zoomResetRect := ui.Rect{X: zoomInRect.X - 54, Y: barY, Width: 50, Height: 26}
	zoomOutRect := ui.Rect{X: zoomResetRect.X - 32, Y: barY, Width: 28, Height: 26}
	tagsBtnW := float32(78)
	tagsRect := ui.Rect{X: zoomOutRect.X - tagsBtnW - 8, Y: barY, Width: tagsBtnW, Height: 26}

	button(canvas, vaultGraphZoomInID, "+", zoomInRect, false, palette, func() {
		vg.zoom = float32(math.Min(3.0, float64(vg.zoom+0.25)))
	})
	button(canvas, vaultGraphZoomResetID, fmt.Sprintf("%d%%", int(vg.zoom*100+0.5)), zoomResetRect, false, palette, func() {
		vg.zoom, vg.panX, vg.panY = 1.0, 0, 0
	})
	button(canvas, vaultGraphZoomOutID, "−", zoomOutRect, false, palette, func() {
		vg.zoom = float32(math.Max(0.5, float64(vg.zoom-0.25)))
	})
	button(canvas, vaultGraphTagsToggleID, local("#标签", "#Tags"), tagsRect, vg.includeTags, palette, func() {
		vg.includeTags = !vg.includeTags
		state.rebuildGlobalGraph()
	})

	filterW := max(100, min(float32(260), tagsRect.X-(dialog.X+16)-10))
	vg.filterRect = ui.Rect{X: dialog.X + 16, Y: barY, Width: filterW, Height: 26}
	q := filterEd.String()
	focused := canvas.Focused() == vaultGraphFilterID
	inTheme := theme
	inTheme.Metrics.FontSizeM = 12
	components.PaintInput(canvas, inTheme, vg.filterRect, components.InputSnapshot{
		ID:              vaultGraphFilterID,
		Label:           local("聚光灯搜索节点", "Spotlight filter nodes"),
		Value:           q,
		Placeholder:     local("搜索笔记或目录聚光…", "Filter notes…"),
		Focused:         focused,
		PlatformEditing: focused && q != "",
		ShowCaret:       focused && q == "",
	})

	// Graph stage
	stage := ui.Rect{
		X:      dialog.X + 14,
		Y:      barY + 34,
		Width:  dialog.Width - 28,
		Height: max(80, dialog.Bottom()-(barY+34)-32),
	}
	vg.canvasRect = stage
	if vg.globalAutoFit {
		vg.zoom, vg.panX, vg.panY = fitVaultGraphCamera(vg.globalGraph, stage)
		vg.globalAutoFit = false
	}
	canvas.RoundedBorder(stage, radiusMD, 1, palette.border, palette.background)
	state.paintGraphSurface(canvas, palette, stage.Inset(gfx.All(2)), vg.globalGraph, vaultGraphNodeIDs.At, vg.zoom, vg.panX, vg.panY, q, true)

	// Footer hint
	footer := ui.Rect{X: dialog.X + 16, Y: stage.Bottom() + 6, Width: dialog.Width - 32, Height: 20}
	hint := local("点击节点打开笔记 · Alt+点击固定到左侧对照栏 · 滚轮缩放 · 空白处拖拽平移", "Click node to open · Alt+Click to open in Reference Split · Wheel to zoom · Drag canvas to pan")
	canvas.Label(ellipsize(canvas, hint, footer.Width, 11), footer, gfx.TextStyle{Size: 11, Color: palette.muted})
}
func (state *model) onVaultGraphKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.panels.vaultGraph.open {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if event.Key == gfx.KeyEscape {
		if event.Target == vaultGraphFilterID && state.panels.vaultGraph.filter != nil && state.panels.vaultGraph.filter.String() != "" {
			state.panels.vaultGraph.filter = text.NewEditor("")
			state.panels.vaultGraph.filterInput.Editor = state.panels.vaultGraph.filter
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		state.closeVaultGraphModal()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if event.Target == vaultGraphFilterID {
		return gfx.EventResult{}, true
	}
	switch event.Key {
	case gfx.KeyTab, gfx.KeyEnter, gfx.KeySpace:
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}
func (state *studioPanelsState) onVaultGraphScroll(event gfx.ScrollEvent) gfx.EventResult {
	vg := &state.vaultGraph
	if !vg.open {
		return gfx.EventResult{}
	}
	if contains(vg.canvasRect, ui.Point{X: event.X, Y: event.Y}) {
		delta := float32(-0.12)
		if event.DeltaY < 0 {
			delta = 0.12
		}
		next := max(0.5, min(3.0, vg.zoom+delta))
		changed := next != vg.zoom
		vg.zoom = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}
func (state *studioPanelsState) onVaultGraphPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	vg := &state.vaultGraph
	if !vg.open {
		return gfx.EventResult{}, false
	}
	pt := ui.Point{X: event.X, Y: event.Y}
	switch event.Kind {
	case gfx.PointerDown:
		vg.suppressNextClick = false
		if event.Button == gfx.PointerButtonPrimary {
			if idx, ok := event.Target.In(vaultGraphNodeIDs); ok && idx >= 0 && idx < len(vg.globalGraph.Nodes) {
				vg.dragCandidateIdx = idx
				vg.dragNodeIdx = -1
				vg.dragMoved = false
				vg.dragStartX, vg.dragStartY = event.X, event.Y
				return gfx.EventResult{}, false
			}
			if event.Target.IsZero() && contains(vg.canvasRect, pt) {
				vg.dragging = true
				vg.dragStartX, vg.dragStartY = event.X, event.Y
				vg.dragOriginX, vg.dragOriginY = vg.panX, vg.panY
				return gfx.EventResult{Handled: true}, true
			}
		}
	case gfx.PointerMove:
		if vg.dragCandidateIdx >= 0 && vg.dragCandidateIdx < len(vg.globalGraph.Nodes) {
			dx := event.X - vg.dragStartX
			dy := event.Y - vg.dragStartY
			if vg.dragNodeIdx < 0 && (dx*dx+dy*dy) > 16 {
				vg.dragNodeIdx = vg.dragCandidateIdx
				vg.dragMoved = true
			}
			if vg.dragNodeIdx >= 0 && vg.canvasRect.Width > 60 && vg.canvasRect.Height > 60 {
				stage := vg.canvasRect.Inset(gfx.All(2))
				pad := float32(28)
				halfW := max(20, (stage.Width-2*pad)*0.5*vg.zoom)
				halfH := max(20, (stage.Height-2*pad)*0.5*vg.zoom)
				cx := stage.X + stage.Width*0.5 + vg.panX
				cy := stage.Y + stage.Height*0.5 + vg.panY
				oldX := vg.globalGraph.Nodes[vg.dragNodeIdx].X
				oldY := vg.globalGraph.Nodes[vg.dragNodeIdx].Y
				nx := max(-0.98, min(0.98, (event.X-cx)/halfW))
				ny := max(-0.98, min(0.98, (event.Y-cy)/halfH))
				vg.globalGraph.Nodes[vg.dragNodeIdx].X = nx
				vg.globalGraph.Nodes[vg.dragNodeIdx].Y = ny
				stepX, stepY := (nx-oldX)*0.32, (ny-oldY)*0.32
				for _, e := range vg.globalGraph.Edges {
					peer := -1
					if e.Source == vg.dragNodeIdx {
						peer = e.Target
					} else if e.Target == vg.dragNodeIdx {
						peer = e.Source
					}
					if peer >= 0 && peer < len(vg.globalGraph.Nodes) {
						vg.globalGraph.Nodes[peer].X = max(-0.98, min(0.98, vg.globalGraph.Nodes[peer].X+stepX))
						vg.globalGraph.Nodes[peer].Y = max(-0.98, min(0.98, vg.globalGraph.Nodes[peer].Y+stepY))
					}
				}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
		}
		if vg.dragging {
			vg.panX = vg.dragOriginX + (event.X - vg.dragStartX)
			vg.panY = vg.dragOriginY + (event.Y - vg.dragStartY)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	case gfx.PointerUp:
		if vg.dragCandidateIdx >= 0 {
			wasDragged := vg.dragMoved
			vg.dragCandidateIdx = -1
			vg.dragNodeIdx = -1
			vg.dragMoved = false
			if wasDragged {
				vg.suppressNextClick = true
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
		}
		if vg.dragging {
			vg.dragging = false
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	return gfx.EventResult{}, false
}

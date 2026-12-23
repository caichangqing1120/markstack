package main

import (
	"context"
	"hash/fnv"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/workspace"
)

var (
	backlinksListModeID    = controlTree.ID(page, "backlinks-mode-list")
	backlinksGraphModeID   = controlTree.ID(page, "backlinks-mode-graph")
	backlinksGlobalGraphID = controlTree.ID(page, "backlinks-open-global-graph")
	localGraphNodeIDs      = controlTree.Sub(page, controlTree.Name("local-graph-nodes"))

	vaultGraphScope        = controlTree.ID(page, "vault-graph-scope")
	vaultGraphBackdropID   = controlTree.ID(page, "vault-graph-backdrop")
	vaultGraphCloseID      = controlTree.ID(page, "vault-graph-close")
	vaultGraphTagsToggleID = controlTree.ID(page, "vault-graph-tags-toggle")
	vaultGraphZoomOutID    = controlTree.ID(page, "vault-graph-zoom-out")
	vaultGraphZoomResetID  = controlTree.ID(page, "vault-graph-zoom-reset")
	vaultGraphZoomInID     = controlTree.ID(page, "vault-graph-zoom-in")
	vaultGraphFilterID     = controlTree.ID(page, "vault-graph-filter")
	vaultGraphCanvasID     = controlTree.ID(page, "vault-graph-canvas")
	vaultGraphNodeIDs      = controlTree.Sub(page, controlTree.Name("vault-graph-nodes"))
)

type vaultGraphState struct {
	open                 bool
	localMode            bool
	rebuildCount         int
	includeTags          bool
	zoom                 float32
	panX, panY           float32
	localZoom            float32
	localPanX, localPanY float32
	globalAutoFit        bool
	localAutoFit         bool
	dragging             bool
	dragNodeIdx          int
	dragCandidateIdx     int
	dragMoved            bool
	suppressNextClick    bool
	dragStartX           float32
	dragStartY           float32
	dragOriginX          float32
	dragOriginY          float32
	filter               *text.Editor
	filterInput          vivaapp.TextInput
	filterRect           ui.Rect
	canvasRect           ui.Rect
	localRect            ui.Rect
	globalGraph          workspace.VaultGraph
	localGraph           workspace.VaultGraph
	globalScan           panelScan[workspace.VaultGraph]
	localScan            panelScan[workspace.VaultGraph]
	globalLoading        bool
	localLoading         bool
	globalRoot           string
	localRoot            string
	localTarget          string
	localTags            bool
	localAttempted       bool
	shutdownBound        bool
}

var graphDegreeRadius = [17]float32{
	5.2,
	5.2 + 1.75,
	5.2 + 2.4748738,
	5.2 + 3.0310888,
	5.2 + 3.5,
	5.2 + 3.913119,
	5.2 + 4.286607,
	5.2 + 4.6300645,
	5.2 + 4.9497476,
	5.2 + 5.25,
	5.2 + 5.533986,
	5.2 + 5.8040934,
	5.2 + 6.0621777,
	5.2 + 6.3097148,
	5.2 + 6.5479007,
	5.2 + 6.777721,
	5.2 + 6.8,
}

func graphNodeRadius(degree int) float32 {
	if degree <= 0 {
		return graphDegreeRadius[0]
	}
	if degree >= len(graphDegreeRadius)-1 {
		return graphDegreeRadius[len(graphDegreeRadius)-1]
	}
	return graphDegreeRadius[degree]
}

func (vg *vaultGraphState) stop() {
	vg.globalScan.stop()
	vg.localScan.stop()
	vg.globalLoading = false
	vg.localLoading = false
}

func (vg *vaultGraphState) drain() bool {
	updated := false
	if res, ok := vg.globalScan.receive(); ok {
		vg.globalLoading = false
		if res.err == nil {
			vg.globalGraph = res.data
			vg.globalAutoFit = true
		}
		updated = true
	}
	if res, ok := vg.localScan.receive(); ok {
		vg.localLoading = false
		if res.err == nil {
			vg.localGraph = res.data
			vg.localAutoFit = true
		} else {
			vg.localGraph = workspace.VaultGraph{}
		}
		updated = true
	}
	return updated
}

func (state *studioPanelsState) drainVaultGraph() {
	state.vaultGraph.drain()
}

func (state *studioPanelsState) stopVaultGraph() {
	state.vaultGraph.stop()
}

func (state *studioPanelsState) ensureVaultGraphFilter() *text.Editor {
	if state.vaultGraph.filter == nil {
		state.vaultGraph.filter = text.NewEditor("")
	}
	return state.vaultGraph.filter
}

func (state *model) openVaultGraphModal() {
	if !state.labEnabled(labGraph) {
		return
	}
	if state.session.Root == "" {
		msg := state.local("请先打开工作区文件夹再查看知识图谱", "Open a workspace folder before viewing the knowledge graph")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	state.settingsOpen = false
	state.panels.ensureVaultGraphFilter()
	if state.panels.vaultGraph.zoom <= 0 {
		state.panels.vaultGraph.zoom = 1.0
	}
	state.rebuildGlobalGraph()
	state.panels.vaultGraph.open = true
	state.panels.vaultGraph.dragNodeIdx = -1
	state.panels.vaultGraph.dragCandidateIdx = -1
	state.focusRequest = vaultGraphCloseID
	state.invalidator.Invalidate()
}

func (state *model) closeVaultGraphModal() {
	state.panels.vaultGraph.open = false
	state.panels.vaultGraph.dragging = false
	state.panels.vaultGraph.globalScan.stop()
	state.panels.vaultGraph.globalLoading = false
	state.panels.vaultGraph.canvasRect = ui.Rect{}
	state.panels.vaultGraph.filterRect = ui.Rect{}
	state.invalidator.Invalidate()
}

func (state *model) rebuildGlobalGraph() {
	vg := &state.panels.vaultGraph
	if !state.labEnabled(labGraph) || state.session.Root == "" {
		vg.globalScan.stop()
		vg.globalLoading = false
		vg.globalRoot = ""
		vg.globalGraph = workspace.VaultGraph{}
		return
	}
	vg.rebuildCount++
	vg.localAttempted = false
	root := state.session.Root
	if vg.globalRoot != root {
		vg.globalGraph = workspace.VaultGraph{}
	}
	vg.globalRoot = root
	focusPath := ""
	if cur := state.session.Current(); cur != nil && cur.Kind == workspace.MarkdownKind {
		focusPath = cur.SavedLocation()
	}
	includeTags := vg.includeTags
	vg.globalLoading = true
	if !vg.shutdownBound {
		vg.shutdownBound = true
		state.runtime.shutdownHooks = append(state.runtime.shutdownHooks, vg.stop)
	}
	vg.globalScan.start(state.invalidator.Invalidate, func(ctx context.Context) (workspace.VaultGraph, error) {
		return workspace.BuildVaultGraphContext(ctx, root, focusPath, 0, includeTags)
	})
}

func (state *model) syncLocalGraph() {
	vg := &state.panels.vaultGraph
	vg.drain()
	if !state.labEnabled(labGraph) {
		vg.localScan.stop()
		vg.localLoading = false
		vg.localGraph = workspace.VaultGraph{}
		vg.localAttempted = false
		vg.localRoot = ""
		vg.localTarget = ""
		return
	}
	cur := state.session.Current()
	focus := ""
	if state.session.Root != "" && cur != nil && cur.Kind == workspace.MarkdownKind && cur.Path != "" {
		focus = cur.SavedLocation()
	}
	if vg.localAttempted && vg.localRoot == state.session.Root && vg.localTarget == focus && vg.localTags == vg.includeTags {
		return
	}
	vg.localScan.stop()
	vg.localRoot = state.session.Root
	vg.localTarget = focus
	vg.localTags = vg.includeTags
	vg.localAttempted = true
	if state.session.Root == "" || focus == "" {
		vg.localLoading = false
		vg.localGraph = workspace.VaultGraph{}
		return
	}
	root := state.session.Root
	vg.localLoading = true
	if !vg.shutdownBound {
		vg.shutdownBound = true
		state.runtime.shutdownHooks = append(state.runtime.shutdownHooks, vg.stop)
	}
	vg.localScan.start(state.invalidator.Invalidate, func(ctx context.Context) (workspace.VaultGraph, error) {
		return workspace.BuildVaultGraphContext(ctx, root, focus, 2, true)
	})
}

func (state *model) activateGraphNode(node workspace.GraphNode, fromModal bool) {
	if node.Kind == "tag" {
		tagName := strings.TrimPrefix(node.Label, "#")
		if fromModal {
			state.closeVaultGraphModal()
		}
		state.panes.Outline = true
		state.aiCtrl().selectRightPane("tags")
		state.tags.activeTag = tagName
		state.invalidator.Invalidate()
		return
	}
	if node.AbsPath == "" {
		return
	}
	if state.lastPointerModifiers&gfx.ModifierAlt != 0 {
		if fromModal {
			state.closeVaultGraphModal()
		}
		state.openPathInReferencePane(node.AbsPath)
		return
	}
	if fromModal {
		state.closeVaultGraphModal()
	}
	if state.prepareDocumentNavigation() && state.openFile(node.AbsPath) {
		state.panels.vaultGraph.localTarget = ""
		state.deferEditingFocus()
	}
}

func graphFolderColor(folder string, dark bool, accent ui.Color) ui.Color {
	if folder == "" {
		return accent
	}
	paletteLight := []ui.Color{
		ui.RGB(37, 99, 235),
		ui.RGB(13, 148, 136),
		ui.RGB(124, 58, 237),
		ui.RGB(217, 119, 6),
		ui.RGB(225, 29, 72),
		ui.RGB(5, 150, 105),
	}
	paletteDark := []ui.Color{
		ui.RGB(96, 165, 250),
		ui.RGB(45, 212, 191),
		ui.RGB(167, 139, 250),
		ui.RGB(251, 191, 36),
		ui.RGB(251, 113, 133),
		ui.RGB(52, 211, 153),
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(filepath.ToSlash(folder))))
	idx := int(h.Sum32()) % len(paletteLight)
	if dark {
		return paletteDark[idx]
	}
	return paletteLight[idx]
}

func graphRectsOverlap(a, b ui.Rect) bool {
	return a.X < b.Right() && a.Right() > b.X && a.Y < b.Bottom() && a.Bottom() > b.Y
}

func (state *model) paintGraphSurface(
	canvas *gfx.Canvas,
	palette colors,
	stage ui.Rect,
	graph workspace.VaultGraph,
	nodeID func(int) gfx.ID,
	zoom, panX, panY float32,
	spotlight string,
	fromModal bool,
) {
	if stage.Width < 40 || stage.Height < 40 {
		return
	}
	if len(graph.Nodes) == 0 {
		loading := state.panels.vaultGraph.localLoading
		if fromModal {
			loading = state.panels.vaultGraph.globalLoading
		}
		empty := state.local("暂无可展示的双链关系节点（在笔记中加入 [[双链]] 或 #标签 即可连线）", "No linked notes yet (add [[wikilinks]] or #tags to connect notes)")
		if loading {
			empty = state.local("正在加载…", "Loading…")
		}
		canvas.LabelCenter(ellipsize(canvas, empty, stage.Width-20, 12), stage, gfx.TextStyle{Size: 12, Color: palette.muted})
		return
	}
	canvas.Clip(stage)
	defer canvas.Unclip()

	pad := float32(28)
	halfW := max(20, (stage.Width-2*pad)*0.5*zoom)
	halfH := max(20, (stage.Height-2*pad)*0.5*zoom)
	cx := stage.X + stage.Width*0.5 + panX
	cy := stage.Y + stage.Height*0.5 + panY

	pts := make([]ui.Point, len(graph.Nodes))
	matched := make([]bool, len(graph.Nodes))
	q := strings.ToLower(strings.TrimSpace(spotlight))
	hoveredID := canvas.Hovered()
	focusNode := -1
	if fromModal && state.panels.vaultGraph.dragNodeIdx >= 0 && state.panels.vaultGraph.dragNodeIdx < len(graph.Nodes) {
		focusNode = state.panels.vaultGraph.dragNodeIdx
	}
	for i, n := range graph.Nodes {
		pts[i] = ui.Point{
			X: cx + n.X*halfW,
			Y: cy + n.Y*halfH,
		}
		matched[i] = q == "" || strings.Contains(strings.ToLower(n.Label), q) || strings.Contains(strings.ToLower(n.RelSlash), q)
		if focusNode < 0 && hoveredID == nodeID(i) {
			focusNode = i
		}
	}
	neighbor := make([]bool, len(graph.Nodes))
	if focusNode >= 0 {
		neighbor[focusNode] = true
		for _, e := range graph.Edges {
			if e.Source == focusNode && e.Target >= 0 && e.Target < len(neighbor) {
				neighbor[e.Target] = true
			} else if e.Target == focusNode && e.Source >= 0 && e.Source < len(neighbor) {
				neighbor[e.Source] = true
			}
		}
	}

	edgeColor := palette.border
	if state.dark {
		edgeColor = ui.RGBA(148, 163, 184, 92)
	} else {
		edgeColor = ui.RGBA(100, 116, 139, 86)
	}
	dimEdge := edgeColor.WithAlpha(0.14)
	const maxPaintedGraphEdges = 2500
	drawnEdges := 0
	for _, e := range graph.Edges {
		if drawnEdges >= maxPaintedGraphEdges {
			break
		}
		if e.Source < 0 || e.Source >= len(pts) || e.Target < 0 || e.Target >= len(pts) {
			continue
		}
		isPriorityEdge := (focusNode >= 0 && (e.Source == focusNode || e.Target == focusNode)) || (q != "" && matched[e.Source] && matched[e.Target])
		if len(graph.Edges) > maxPaintedGraphEdges && !isPriorityEdge && drawnEdges >= maxPaintedGraphEdges/2 {
			continue
		}
		p1, p2 := pts[e.Source], pts[e.Target]
		minX, maxX := min(p1.X, p2.X), max(p1.X, p2.X)
		minY, maxY := min(p1.Y, p2.Y), max(p1.Y, p2.Y)
		padLine := float32(4)
		w := max(2, maxX-minX+2*padLine)
		h := max(2, maxY-minY+2*padLine)
		pb := ui.Rect{X: minX - padLine, Y: minY - padLine, Width: w, Height: h}
		if !graphRectsOverlap(pb, stage) {
			continue
		}
		col := edgeColor
		strokeW := float32(1.25)
		if focusNode >= 0 {
			if e.Source == focusNode || e.Target == focusNode {
				col = palette.accent.WithAlpha(0.88)
				strokeW = 1.9
			} else {
				col = dimEdge
			}
		} else if q != "" && (!matched[e.Source] || !matched[e.Target]) {
			col = dimEdge
		}
		builder := canvas.PathBuilder()
		builder.MoveTo(p1.X-pb.X, p1.Y-pb.Y)
		builder.LineTo(p2.X-pb.X, p2.Y-pb.Y)
		canvas.DrawPath(builder.Path(w, h), pb, gfx.PathStyle{
			Stroke:      col,
			StrokeWidth: strokeW,
			Dashed:      e.Kind == "tag",
		})
		drawnEdges++
	}

	const maxPaintedGraphLabels = 240
	var placedLabels graphRectGrid
	var placedHits graphRectGrid
	fontSize := float32(11)
	labelsDrawn := 0

	for i, n := range graph.Nodes {
		pt := pts[i]
		r := graphNodeRadius(n.Degree)
		if n.Active || i == focusNode {
			r += 2.0
		}
		nodeRect := ui.Rect{X: pt.X - r, Y: pt.Y - r, Width: 2 * r, Height: 2 * r}
		if !graphRectsOverlap(nodeRect.Inset(gfx.All(-24)), stage) {
			continue
		}
		fill := graphFolderColor(n.Folder, state.dark, palette.accent)
		if n.Kind == "tag" {
			if state.dark {
				fill = ui.RGB(245, 158, 11)
			} else {
				fill = ui.RGB(217, 119, 6)
			}
		} else if n.Orphan {
			fill = palette.muted
		}
		if focusNode >= 0 && !neighbor[i] {
			fill = fill.WithAlpha(0.18)
		} else if q != "" && !matched[i] {
			fill = fill.WithAlpha(0.24)
		}
		if n.Active || i == focusNode {
			halo := nodeRect.Inset(gfx.All(-4))
			canvas.Rounded(halo, halo.Height/2, palette.accent.WithAlpha(0.24))
		}
		canvas.Rounded(nodeRect, r, fill)
		canvas.RoundedBorder(nodeRect, r, 1.2, palette.elevated, ui.Color{})

		hitRect := ui.Rect{X: pt.X - max(10, r+2), Y: pt.Y - max(10, r+2), Width: 2 * max(10, r+2), Height: 2 * max(10, r+2)}
		// Clamp hit inside stage and prevent hit overlap for strict layout checker cleanliness
		hitRect.X = max(stage.X+2, min(hitRect.X, stage.Right()-hitRect.Width-2))
		hitRect.Y = max(stage.Y+2, min(hitRect.Y, stage.Bottom()-hitRect.Height-2))
		hitOverlap := placedHits.overlaps(hitRect)
		id := nodeID(i)
		if !hitOverlap && hitRect.Width >= 8 && hitRect.Height >= 8 {
			placedHits.add(hitRect)
			nCopy := n
			hint := n.Label
			if n.RelSlash != "" {
				hint = n.RelSlash
			}
			canvas.HitWithOptions(id, hitRect, n.Label, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint})
			if canvas.Clicked(id) {
				if fromModal && state.panels.vaultGraph.suppressNextClick {
					state.panels.vaultGraph.suppressNextClick = false
				} else {
					state.activateGraphNode(nCopy, fromModal)
					return
				}
			}
		}

		if (q != "" && !matched[i]) || (focusNode >= 0 && !neighbor[i]) {
			continue
		}
		if labelsDrawn >= maxPaintedGraphLabels && !n.Active && i != focusNode {
			continue
		}
		maxLblW := min(float32(132), stage.Width-16)
		txt := ellipsize(canvas, n.Label, maxLblW, fontSize)
		tw := min(maxLblW, canvas.TextWidth(txt, fontSize)+6)
		lblRect := ui.Rect{
			X:      max(stage.X+4, min(pt.X-tw*0.5, stage.Right()-tw-4)),
			Y:      max(pt.Y+r+3, hitRect.Bottom()+2),
			Width:  tw,
			Height: 15,
		}
		if lblRect.Bottom() > stage.Bottom()-3 {
			lblRect.Y = min(pt.Y-r-17, hitRect.Y-17)
		}
		if lblRect.Y < stage.Y+3 || lblRect.Bottom() > stage.Bottom()-3 {
			continue
		}
		padded := lblRect.Inset(gfx.All(-2))
		if !placedLabels.overlaps(padded) && !placedHits.overlaps(lblRect) {
			placedLabels.add(lblRect)
			labelsDrawn++
			ink := palette.ink
			weight := gfx.WeightRegular
			if n.Active {
				ink = palette.accent
				weight = gfx.WeightSemibold
			} else if n.Orphan {
				ink = palette.muted
			}
			canvas.LabelCenter(txt, lblRect, gfx.TextStyle{Size: fontSize, Weight: weight, Color: ink})
		}
	}
}

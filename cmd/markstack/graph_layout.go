package main

import (
	"math"

	"github.com/vivaui/viva/ui"
	"markstack/internal/workspace"
)

const (
	graphFitPadding = float32(28)
	graphMinZoom    = float32(0.72)
	graphMaxZoom    = float32(1.15)
)

// fitVaultGraphCamera chooses a readable initial camera for a graph surface.
// Graph coordinates are normalized around the origin, while pan is measured in
// screen pixels. The camera keeps the whole graph visible and centers graphs
// whose layout has drifted to one side after a filtered or local scan.
func fitVaultGraphCamera(graph workspace.VaultGraph, stage ui.Rect) (zoom, panX, panY float32) {
	if len(graph.Nodes) == 0 {
		return 1, 0, 0
	}
	minX, maxX := float32(math.Inf(1)), float32(math.Inf(-1))
	minY, maxY := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, node := range graph.Nodes {
		minX, maxX = min(minX, node.X), max(maxX, node.X)
		minY, maxY = min(minY, node.Y), max(maxY, node.Y)
	}
	spanX := max(0.2, maxX-minX)
	spanY := max(0.2, maxY-minY)
	zoom = min(graphMaxZoom, min(2/spanX, 2/spanY))
	zoom = max(graphMinZoom, zoom)

	availableW := max(0, stage.Width-2*graphFitPadding)
	availableH := max(0, stage.Height-2*graphFitPadding)
	halfW := max(20, availableW*0.5*zoom)
	halfH := max(20, availableH*0.5*zoom)
	panX = -((minX + maxX) * 0.5) * halfW
	panY = -((minY + maxY) * 0.5) * halfH
	return zoom, panX, panY
}

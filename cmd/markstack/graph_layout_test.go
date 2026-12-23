package main

import (
	"math"
	"testing"

	"github.com/vivaui/viva/ui"
	"markstack/internal/workspace"
)

func TestFitVaultGraphCameraFitsWideGraphAndRecentersContent(t *testing.T) {
	graph := workspace.VaultGraph{Nodes: []workspace.GraphNode{
		{X: -0.9, Y: -0.6},
		{X: 0.9, Y: 0.6},
	}}
	zoom, panX, panY := fitVaultGraphCamera(graph, ui.Rect{Width: 240, Height: 120})
	if zoom > graphMaxZoom {
		t.Fatalf("wide graph kept an overly large initial zoom: %v", zoom)
	}
	if math.Abs(float64(panX)) > 0.01 || math.Abs(float64(panY)) > 0.01 {
		t.Fatalf("centered graph received unexpected pan: zoom=%v pan=(%v,%v)", zoom, panX, panY)
	}

	offset := workspace.VaultGraph{Nodes: []workspace.GraphNode{
		{X: 0.2, Y: -0.2},
		{X: 0.8, Y: 0.4},
	}}
	_, panX, panY = fitVaultGraphCamera(offset, ui.Rect{Width: 240, Height: 120})
	if panX >= 0 || panY >= 0 {
		t.Fatalf("off-center graph was not recentered: pan=(%v,%v)", panX, panY)
	}
}

func TestFitVaultGraphCameraUsesNeutralDefaultsForEmptyGraph(t *testing.T) {
	zoom, panX, panY := fitVaultGraphCamera(workspace.VaultGraph{}, ui.Rect{Width: 240, Height: 120})
	if zoom != 1 || panX != 0 || panY != 0 {
		t.Fatalf("empty graph camera=%v,%v,%v, want 1,0,0", zoom, panX, panY)
	}
}

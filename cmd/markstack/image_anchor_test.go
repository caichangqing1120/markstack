package main

import (
	"math"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestImageWheelAnchorsAndClamps(t *testing.T) {
	i := imageInspectorState{
		bounds: ui.Rect{X: 20, Y: 70, Width: 500, Height: 300}, deviceScale: 2, zoom: 2, fitZoom: 1,
		offset: ui.Point{X: 90, Y: -15}, geometry: components.ImageViewGeometry{Image: ui.Rect{X: -140, Y: -95, Width: 1000, Height: 600}, Scale: 1},
	}
	i.onScroll(gfx.ScrollEvent{X: 180, Y: 180, DeltaY: -60})
	if i.zoom != 3 || math.Abs(float64(i.offset.X-180)) > .001 || math.Abs(float64(i.offset.Y+2.5)) > .001 {
		t.Fatalf("zoom=%g pan=%+v", i.zoom, i.offset)
	}
	i.onScroll(gfx.ScrollEvent{X: 0, Y: 0, DeltaY: -60})
	if i.zoom != 3 {
		t.Fatal("wheel outside image changed zoom")
	}
}

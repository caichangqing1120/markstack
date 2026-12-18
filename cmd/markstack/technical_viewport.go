package main

import (
	"crypto/sha256"
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"markstack/internal/vectorrender"
)

const technicalBarHeight = float32(12)

var technicalScrollbars = controlTree.Sub(page, controlTree.Name("technical-horizontal-scrollbars"))

type technicalViewportKey struct {
	documentID, start, end int
	digest                 [32]byte
}

type technicalViewport struct {
	offsetX     float32
	frameBounds ui.Rect
	geometry    components.ScrollAreaGeometry
	dragging    bool
	grab        float32
}

// The same scene can be drawn directly or inside a callout/details/code group.
// Traverse those existing preview views rather than inventing separate scroll
// state or approximate card offsets. Painting supplies each scene's exact frame.
func walkTechnicalViewports(view *previewView, visit func(int, *previewBlock, *technicalViewport) bool) {
	index := 0
	var walk func(*previewView) bool
	walk = func(view *previewView) bool {
		for _, i := range view.viewportBlocks {
			block := &view.blocks[i]
			if block.vector.Width > 0 && block.technicalViewport != nil {
				id := index
				index++
				if !visit(id, block, block.technicalViewport) {
					return false
				}
			}
			if block.card.content != nil && !walk(block.card.content) {
				return false
			}
		}
		return true
	}
	walk(view)
}

func resetTechnicalViewportFrames(view *previewView) {
	walkTechnicalViewports(view, func(_ int, _ *previewBlock, viewport *technicalViewport) bool {
		viewport.frameBounds = ui.Rect{}
		return true
	})
}

func fitTechnicalScene(scene vectorrender.Scene, width float32) (scale, contentWidth float32) {
	// Slightly wide scenes can fit; below this scale their native 14 px labels
	// become hard to read. Keep readable text and expose the remaining width.
	scale = max(float32(.85), vectorFit(scene, width))
	return scale, max(width, float32(scene.Width)*scale)
}

func (view *previewView) technicalViewportFor(block *markdown.Block) *technicalViewport {
	key := technicalViewportKey{documentID: view.documentID, start: block.Start, end: block.End, digest: sha256.Sum256([]byte(block.Info + "\x00" + block.Text))}
	if state := view.technicalViewports[key]; state != nil {
		return state
	}
	if view.technicalViewports == nil {
		view.technicalViewports = make(map[technicalViewportKey]*technicalViewport)
	} else if len(view.technicalViewports) >= 128 {
		clear(view.technicalViewports)
	}
	state := &technicalViewport{}
	view.technicalViewports[key] = state
	return state
}

func (block *previewBlock) technicalMaxOffset() float32 {
	return max(0, float32(block.vector.Width)*block.vectorScale-max(0, block.width-20))
}

func (block *previewBlock) technicalLeft(column float32) float32 {
	left := column + max(10, (block.width-float32(block.vector.Width)*block.vectorScale)/2)
	if block.technicalViewport != nil {
		left -= block.technicalViewport.offsetX
	}
	return left
}

func paintTechnicalVector(canvas *gfx.Canvas, block *previewBlock, column, top float32, outer ui.Rect, appearance markdownAppearance, color, selection ui.Color) {
	clip := ui.Rect{X: column + 10, Y: top, Width: max(0, block.width-20), Height: float32(block.vector.Height) * block.vectorScale}
	if block.technicalViewport != nil {
		block.technicalViewport.frameBounds = clip
		block.technicalViewport.frameBounds.Height += technicalBarHeight
	}
	if outer != (ui.Rect{}) {
		left, right, upper, lower := max(clip.X, outer.X), min(clip.Right(), outer.Right()), max(clip.Y, outer.Y), min(clip.Bottom(), outer.Bottom())
		clip = ui.Rect{X: left, Y: upper, Width: max(0, right-left), Height: max(0, lower-upper)}
	}
	if clip.Width == 0 || clip.Height == 0 {
		return
	}
	canvas.Clip(clip)
	paintVector(canvas, block.vector, block.technicalLeft(column), top, block.vectorScale, clip, appearance, color, selection)
	canvas.Unclip()
}

func (state *model) paintTechnicalViewportControls(canvas *gfx.Canvas, theme ui.Theme, palette colors, clip ui.Rect) {
	walkTechnicalViewports(&state.preview, func(index int, block *previewBlock, viewport *technicalViewport) bool {
		bounds := viewport.frameBounds
		if block.technicalMaxOffset() <= 0 || bounds.Width <= 0 || !vectorVisible(bounds, clip) {
			if block.technicalMaxOffset() <= 0 {
				viewport.offsetX = 0
			}
			viewport.dragging = false
			viewport.geometry = components.ScrollAreaGeometry{}
			return true
		}
		scrollTheme := theme
		scrollTheme.Border, scrollTheme.MutedForeground = palette.borderControl, palette.muted
		area := components.BeginScrollArea(canvas, scrollTheme, bounds, ui.Size{Width: float32(block.vector.Width) * block.vectorScale, Height: bounds.Height}).
			Offset(viewport.offsetX, 0).ScrollbarSize(technicalBarHeight).
			HorizontalScrollbar(technicalScrollbars.At(index), state.local("横向滚动公式或图表", "Scroll formula or diagram horizontally"), fmt.Sprintf("%.0f / %.0f", viewport.offsetX, block.technicalMaxOffset()))
		viewport.geometry = area.EndContent()
		return true
	})
}

func (state *model) onTechnicalViewportScroll(event gfx.ScrollEvent) gfx.EventResult {
	if state.mode == editMode || !state.pendingCompositionFocus().IsZero() {
		return gfx.EventResult{}
	}
	delta := event.StepX(32)
	shift := event.Modifiers&gfx.ModifierShift != 0
	if delta == 0 && shift {
		delta = event.StepY(32)
	}
	if delta == 0 {
		return gfx.EventResult{}
	}
	point := ui.Point{X: event.X, Y: event.Y}
	result := gfx.EventResult{}
	walkTechnicalViewports(&state.preview, func(_ int, block *previewBlock, viewport *technicalViewport) bool {
		if block.technicalMaxOffset() <= 0 || !contains(viewport.geometry.Bounds, point) || !contains(state.previewRect, point) {
			return true
		}
		previous := viewport.offsetX
		viewport.offsetX = max(0, min(previous+delta, block.technicalMaxOffset()))
		// A diagonal trackpad event keeps its ordinary vertical component in the
		// document's existing scroll handler. Shift+wheel is explicitly sideways.
		result = gfx.EventResult{Handled: shift || event.DeltaY == 0, Repaint: viewport.offsetX != previous}
		return false
	})
	return result
}

func (state *model) onTechnicalViewportPointer(event gfx.PointerEvent) gfx.EventResult {
	if !state.pendingCompositionFocus().IsZero() {
		return gfx.EventResult{}
	}
	target, targeted := event.Target.In(technicalScrollbars)
	var viewport *technicalViewport
	walkTechnicalViewports(&state.preview, func(_ int, _ *previewBlock, candidate *technicalViewport) bool {
		if candidate.dragging {
			viewport = candidate
			return false
		}
		return true
	})
	if viewport == nil && targeted {
		walkTechnicalViewports(&state.preview, func(index int, _ *previewBlock, candidate *technicalViewport) bool {
			if index == target {
				viewport = candidate
				return false
			}
			return true
		})
	}
	if viewport == nil {
		return gfx.EventResult{}
	}
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary || viewport.geometry.MaxOffsetX <= 0 {
			return gfx.EventResult{}
		}
		thumb := viewport.geometry.HorizontalThumb
		viewport.dragging = true
		viewport.grab = event.X - thumb.X
		if event.X < thumb.X || event.X > thumb.Right() {
			viewport.grab = thumb.Width / 2
		}
	case gfx.PointerMove, gfx.PointerUp:
		if !viewport.dragging {
			return gfx.EventResult{}
		}
		if event.Kind == gfx.PointerUp {
			viewport.dragging = false
		}
	default:
		return gfx.EventResult{}
	}
	previous := viewport.offsetX
	viewport.offsetX = viewport.geometry.HorizontalOffsetForThumb(event.X - viewport.grab)
	return gfx.EventResult{Handled: true, Repaint: previous != viewport.offsetX}
}

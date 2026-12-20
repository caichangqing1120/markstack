package main

import (
	"crypto/sha256"
	"encoding/binary"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/imagecodec"
)

var errRichImageTooLarge = imagecodec.ErrTooLarge

type htmlImagePress struct {
	target       gfx.ID
	documentID   int
	path, source string
	mode         viewMode
	point        ui.Point
}

func (view *richHTMLView) clearImages() {
	view.images = nil
	view.imagePress = htmlImagePress{}
}

func (state *model) onHTMLImagePointer(event gfx.PointerEvent) gfx.EventResult {
	view := &state.html
	_, imageTarget := event.Target.In(htmlImages)
	press := view.imagePress
	deltaX, deltaY := event.X-press.point.X, event.Y-press.point.Y
	const clickSlop = 6
	moved := deltaX*deltaX+deltaY*deltaY > clickSlop*clickSlop
	switch event.Kind {
	case gfx.PointerDown:
		view.imagePress = htmlImagePress{}
		if !imageTarget || event.Button != gfx.PointerButtonPrimary {
			break
		}
		if current := state.session.Current(); current != nil && !state.documentComposing(current) {
			view.imagePress = htmlImagePress{
				target: event.Target, documentID: current.ID, path: current.Path,
				source: current.Text(), mode: state.mode, point: ui.Point{X: event.X, Y: event.Y},
			}
		}
		if state.mode == renderedMode && view.active && view.inputFocused {
			return gfx.EventResult{Focus: htmlInputID}
		}
	case gfx.PointerMove:
		if moved {
			view.imagePress = htmlImagePress{}
		}
	case gfx.PointerExit:
		view.imagePress = htmlImagePress{}
	case gfx.PointerUp:
		view.imagePress = htmlImagePress{}
		if imageTarget && event.Button == gfx.PointerButtonPrimary {
			current := state.session.Current()
			if moved || event.Target != press.target || current == nil || current.ID != press.documentID || current.Path != press.path || current.Text() != press.source || state.mode != press.mode {
				return gfx.EventResult{Handled: true}
			}
		}
		if imageTarget && event.Button == gfx.PointerButtonPrimary && state.mode == renderedMode {
			flat, _ := event.Target.In(htmlImages)
			for _, block := range view.parsed.Blocks {
				if flat < len(block.Leaves) {
					leaf := block.Leaves[flat]
					if leaf.ImageSource != "" {
						state.html.selectHTMLCard(leaf.Start, leaf.End)
						if event.ClickCount == 2 {
							return state.openHTMLAtomicInterior()
						}
						return gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
					}
					break
				}
				flat -= len(block.Leaves)
			}
		}

	}
	return gfx.EventResult{}
}

func decodeRichImage(data []byte) (gfx.Bitmap, error) {
	pixels, _, err := imagecodec.DecodePixels(data)
	if err != nil {
		return gfx.Bitmap{}, err
	}
	return imageBitmap(data, pixels), nil
}

func imageBitmap(data []byte, pixels imagecodec.Pixels) gfx.Bitmap {
	digest := sha256.Sum256(data)
	id := binary.LittleEndian.Uint64(digest[:8])
	if id == 0 {
		id = 1
	}
	return gfx.Bitmap{Pix: pixels.Pix, Width: pixels.Width, Height: pixels.Height, Stride: pixels.Stride, ID: id}
}

func (state *model) richHTMLBitmap(relative string) (gfx.Bitmap, bool) {
	current := state.session.Current()
	if current == nil || current.Path == "" {
		return gfx.Bitmap{}, false
	}
	key := current.Path + "\x00" + relative
	if bitmap, ok := state.html.images[key]; ok && !state.preview.asyncImages() {
		return bitmap, true
	}
	bitmap, ok := previewImageBitmap(state, current, relative)
	if !ok {
		return gfx.Bitmap{}, false
	}
	if state.html.images == nil {
		state.html.images = make(map[string]gfx.Bitmap)
	}
	state.html.images[key] = bitmap
	return bitmap, true
}

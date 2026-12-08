package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/workspace"
)

var errRichImageTooLarge = errors.New("HTML image dimensions are too large")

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
	configuration, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}, err
	}
	if configuration.Width <= 0 || configuration.Height <= 0 || configuration.Width > 8192 || configuration.Height > 8192 || configuration.Width > (24<<20)/configuration.Height {
		return gfx.Bitmap{}, errRichImageTooLarge
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}, err
	}
	width, height := configuration.Width, configuration.Height
	pixels := make([]byte, width*height*4)
	bounds := decoded.Bounds()
	for row := range height {
		for column := range width {
			red, green, blue, alpha := decoded.At(bounds.Min.X+column, bounds.Min.Y+row).RGBA()
			offset := row*width*4 + column*4
			pixels[offset] = uint8(blue >> 8)
			pixels[offset+1] = uint8(green >> 8)
			pixels[offset+2] = uint8(red >> 8)
			pixels[offset+3] = uint8(alpha >> 8)
		}
	}
	digest := sha256.Sum256(data)
	id := binary.LittleEndian.Uint64(digest[:8])
	if id == 0 {
		id = 1
	}
	return gfx.Bitmap{Pix: pixels, Width: width, Height: height, Stride: width * 4, ID: id}, nil
}

func (state *model) richHTMLBitmap(relative string) (gfx.Bitmap, bool) {
	current := state.session.Current()
	if current == nil || current.Path == "" {
		return gfx.Bitmap{}, false
	}
	key := current.Path + "\x00" + relative
	if bitmap, ok := state.html.images[key]; ok {
		return bitmap, true
	}
	data, err := workspace.ReadAsset(state.session.Root, current.Path, current.SavedLocation(), relative)
	if err != nil {
		return gfx.Bitmap{}, false
	}
	bitmap, err := decodeRichImage(data)
	if err != nil {
		return gfx.Bitmap{}, false
	}
	if state.html.images == nil {
		state.html.images = make(map[string]gfx.Bitmap)
	}
	state.html.images[key] = bitmap
	return bitmap, true
}

package main

import (
	"slices"
	"strings"

	"markstack/internal/editorhost/protocol"
)

// The host only sends decoded workspace files on read. A caption change
// updates the markup, but the cached image still belongs to the same target.
func pictureMatches(pic protocol.Picture, text string, targets []string) bool {
	if pic.Markup == "" || len(pic.Data) == 0 {
		return false
	}
	if len(targets) > 0 && pic.TargetOffset > 0 && pic.TargetOffset < len(pic.Markup) {
		return slices.Contains(targets, pic.Markup[pic.TargetOffset:]) || slices.Contains(targets, pic.Markup)
	}
	return strings.Contains(text, pic.Markup)
}

func (p *panel) pictureHeight(b protocol.Block) int {
	if _, ok := p.flowPicture(b, b.Text); ok {
		return 0
	}
	return p.stackedPictureHeight(b)
}

func (p *panel) stackedPictureHeight(b protocol.Block) int {
	height := 0
	for _, pic := range p.doc.Pictures {
		if pictureMatches(pic, b.Preview, b.ImageTargets) {
			height += pic.Height + 3 // block column spacing
		}
	}
	return height
}

// An inline image occupies space before its visible alt text, but never
// contributes bytes to the host's text, selection or undo history.
type inlinePicture struct {
	index, at, w, h int
	handle          uint64
}

// Keep standalone pictures at their original preview size. A mixed paragraph
// can have one inline picture. Multiple pictures or multiline input keep the
// full-width previews and the same editable text as before.
func (p *panel) flowPicture(b protocol.Block, text string) (inlinePicture, bool) {
	if !b.Image || !b.Editable || p.adding || len(b.ImageTargets) != 1 || text == "" || len(text) > 8192 || strings.ContainsAny(text, "\r\n") {
		return inlinePicture{}, false
	}
	at := -1
	for _, s := range b.Styles {
		if s.Kind != "image" {
			continue
		}
		if at >= 0 || s.Start < 0 || s.End <= s.Start || s.End > len(b.Text) || s.Start == 0 && s.End == len(b.Text) {
			return inlinePicture{}, false
		}
		at = s.Start
	}
	if at < 0 {
		return inlinePicture{}, false
	}
	// During IME or an outstanding write, a change before the picture shifts
	// the visible offset. The untouched suffix is still byte-for-byte equal.
	if !strings.HasPrefix(text, b.Text[:at]) {
		if !strings.HasSuffix(text, b.Text[at:]) {
			return inlinePicture{}, false
		}
		at = len(text) - (len(b.Text) - at)
	}
	for i, pic := range p.doc.Pictures {
		if !pictureMatches(pic, b.Preview, b.ImageTargets) || pic.Width < 1 || pic.Height < 1 || pic.Width > 440 || pic.Height > 260 {
			continue
		}
		w, h := pic.Width, pic.Height
		if w > 224 {
			h = max(1, h*224/w)
			w = 224
		}
		if h > 112 {
			w = max(1, w*112/h)
			h = 112
		}
		return inlinePicture{index: i, at: at, w: w, h: h}, true
	}
	return inlinePicture{}, false
}

package main

import (
	"sort"
)

// syncSplitScrollFromSource maps the active split-mode source scroll ratio / byte
// position onto state.previewScroll using the rendered block offsets when available.
func (state *model) syncSplitScrollFromSource() {
	if state.mode != splitMode {
		return
	}
	current := state.session.Current()
	if current == nil || state.previewRect.Height <= 0 {
		return
	}
	maxSource := state.source.MaxScrollY()
	if maxSource <= 0 {
		return
	}
	minimum, maximum := state.previewLimits(state.previewRect)
	if maximum <= minimum {
		return
	}
	ratio := max(0, min(1, float64(state.source.ScrollY())/float64(maxSource)))
	targetPreview := minimum + float32(ratio)*(maximum-minimum)
	sourceLen := len(current.Text())
	if sourceLen > 0 && len(state.parsed.Blocks) > 0 && len(state.preview.blocks) == len(state.parsed.Blocks) {
		lastBottom := state.preview.blocks[len(state.preview.blocks)-1].top + state.preview.blocks[len(state.preview.blocks)-1].height
		if lastBottom > maximum && lastBottom > 0 {
			// Map sourceRatio proportionally to the visible top offset of the preview viewport.
			targetByte := int(ratio * float64(sourceLen) * float64(maximum/lastBottom))
			idx := sort.Search(len(state.parsed.Blocks), func(i int) bool {
				return state.parsed.Blocks[i].End >= targetByte
			})
			if idx >= len(state.parsed.Blocks) {
				idx = len(state.parsed.Blocks) - 1
			}
			b := state.parsed.Blocks[idx]
			pb := state.preview.blocks[idx]
			blockPos := float32(0)
			if b.End > b.Start {
				frac := max(0, min(1, float32(targetByte-b.Start)/float32(b.End-b.Start)))
				blockPos = frac * max(0, pb.height)
			}
			targetPreview = pb.top + blockPos
		}
	}
	state.previewScroll = max(minimum, min(maximum, targetPreview))
}

// syncSplitScrollFromPreview maps the active split-mode preview scroll position
// back onto the source editor's vertical scroll offset without feedback loops.
func (state *model) syncSplitScrollFromPreview() {
	if state.mode != splitMode {
		return
	}
	current := state.session.Current()
	if current == nil || state.sourceRect.Height <= 0 {
		return
	}
	maxSource := state.source.MaxScrollY()
	if maxSource <= 0 {
		return
	}
	minimum, maximum := state.previewLimits(state.previewRect)
	if maximum <= minimum {
		return
	}
	targetRatio := max(0, min(1, float64(state.previewScroll-minimum)/float64(maximum-minimum)))
	sourceLen := len(current.Text())
	if sourceLen > 0 && len(state.parsed.Blocks) > 0 && len(state.preview.blocks) == len(state.parsed.Blocks) {
		lastBottom := state.preview.blocks[len(state.preview.blocks)-1].top + state.preview.blocks[len(state.preview.blocks)-1].height
		if lastBottom > maximum && lastBottom > 0 {
			idx := sort.Search(len(state.preview.blocks), func(i int) bool {
				return state.preview.blocks[i].top+state.preview.blocks[i].height >= state.previewScroll
			})
			if idx >= len(state.preview.blocks) {
				idx = len(state.preview.blocks) - 1
			}
			b := state.parsed.Blocks[idx]
			pb := state.preview.blocks[idx]
			spanY := pb.height
			frac := 0.0
			if spanY > 0 {
				frac = max(0, min(1, float64(state.previewScroll-pb.top)/float64(spanY)))
			}
			targetByte := float64(b.Start) + frac*float64(max(0, b.End-b.Start))
			targetRatio = max(0, min(1, (targetByte/float64(sourceLen))*float64(lastBottom/maximum)))
		}
	}
	targetY := float32(targetRatio) * maxSource
	delta := targetY - state.source.ScrollY()
	if delta != 0 {
		state.source.ScrollBy(0, delta)
	}
}

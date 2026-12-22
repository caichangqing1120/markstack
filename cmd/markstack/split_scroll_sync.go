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
	minimum, maximum := state.preview.scrollLimits(state.mode == renderedMode && state.preferences.TypewriterMode, state.previewRect)
	if maximum <= minimum {
		return
	}
	scrollY := state.source.ScrollY()
	if scrollY <= 0 {
		state.previewScroll = minimum
		return
	}
	if scrollY >= maxSource {
		state.previewScroll = maximum
		return
	}
	ratio := max(0, min(1, float64(scrollY)/float64(maxSource)))
	targetPreview := minimum + float32(ratio)*(maximum-minimum)
	rawSource := current.Text()
	expanded := state.preview.source != "" && state.preview.source != rawSource
	if !expanded && len(rawSource) > 0 && len(state.parsed.Blocks) > 0 && len(state.preview.blocks) == len(state.parsed.Blocks) {
		if topByte, ok := state.source.OffsetAtY(scrollY); ok {
			targetPreview = previewYForSourceByte(state, topByte)
		} else {
			lastBottom := state.preview.blocks[len(state.preview.blocks)-1].top + state.preview.blocks[len(state.preview.blocks)-1].height
			if lastBottom > maximum && lastBottom > 0 {
				targetByte := int(ratio * float64(len(rawSource)) * float64(maximum/lastBottom))
				targetPreview = previewYForSourceByte(state, targetByte)
			}
		}
	}
	state.previewScroll = max(minimum, min(maximum, targetPreview))
}

func previewYForSourceByte(state *model, targetByte int) float32 {
	blocks := state.parsed.Blocks
	pblocks := state.preview.blocks
	idx := sort.Search(len(blocks), func(i int) bool {
		return blocks[i].End >= targetByte
	})
	if idx >= len(blocks) {
		last := pblocks[len(pblocks)-1]
		return last.top + last.height
	}
	b := blocks[idx]
	pb := pblocks[idx]
	if targetByte < b.Start {
		if idx == 0 {
			return pb.top
		}
		prevB := blocks[idx-1]
		prevPB := pblocks[idx-1]
		gapBytes := b.Start - prevB.End
		if gapBytes > 0 {
			frac := max(0, min(1, float32(targetByte-prevB.End)/float32(gapBytes)))
			prevBottom := prevPB.top + prevPB.height
			return prevBottom + frac*max(0, pb.top-prevBottom)
		}
		return pb.top
	}
	blockPos := float32(0)
	if b.End > b.Start {
		frac := max(0, min(1, float32(targetByte-b.Start)/float32(b.End-b.Start)))
		blockPos = frac * max(0, pb.height)
	}
	return pb.top + blockPos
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
	minimum, maximum := state.preview.scrollLimits(state.mode == renderedMode && state.preferences.TypewriterMode, state.previewRect)
	if maximum <= minimum {
		return
	}
	if state.previewScroll <= minimum {
		state.source.SetScrollY(0)
		return
	}
	if state.previewScroll >= maximum {
		state.source.SetScrollY(maxSource)
		return
	}
	targetRatio := max(0, min(1, float64(state.previewScroll-minimum)/float64(maximum-minimum)))
	targetY := float32(targetRatio) * maxSource
	rawSource := current.Text()
	expanded := state.preview.source != "" && state.preview.source != rawSource
	if !expanded && len(rawSource) > 0 && len(state.parsed.Blocks) > 0 && len(state.preview.blocks) == len(state.parsed.Blocks) {
		idx := sort.Search(len(state.preview.blocks), func(i int) bool {
			return state.preview.blocks[i].top+state.preview.blocks[i].height >= state.previewScroll
		})
		if idx >= len(state.preview.blocks) {
			idx = len(state.preview.blocks) - 1
		}
		b := state.parsed.Blocks[idx]
		pb := state.preview.blocks[idx]
		var targetByte int
		if state.previewScroll < pb.top && idx > 0 {
			prevB := state.parsed.Blocks[idx-1]
			prevPB := state.preview.blocks[idx-1]
			prevBottom := prevPB.top + prevPB.height
			gapY := pb.top - prevBottom
			frac := 0.0
			if gapY > 0 {
				frac = max(0, min(1, float64(state.previewScroll-prevBottom)/float64(gapY)))
			}
			targetByte = prevB.End + int(frac*float64(max(0, b.Start-prevB.End)))
		} else {
			frac := 0.0
			if pb.height > 0 {
				frac = max(0, min(1, float64(state.previewScroll-pb.top)/float64(pb.height)))
			}
			targetByte = b.Start + int(frac*float64(max(0, b.End-b.Start)))
		}
		targetByte = max(0, min(len(rawSource), targetByte))
		if y, ok := state.source.YAtOffset(targetByte); ok {
			targetY = max(0, min(maxSource, y))
		}
	}
	delta := targetY - state.source.ScrollY()
	if delta != 0 {
		state.source.ScrollBy(0, delta)
	}
}

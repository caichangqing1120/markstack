package main

import (
	"math"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/workspace"
)

var (
	gutterHandleIDs     = controlTree.Sub(page, controlTree.Name("gutter-block-handles"))
	gutterMenuScope     = controlTree.ID(page, "gutter-block-menu-scope")
	gutterMenuBackdrop  = controlTree.ID(page, "gutter-block-menu-backdrop")
	gutterMenuActionIDs = controlTree.Sub(page, controlTree.Name("gutter-block-menu-actions"))
)

type gutterState struct {
	hoverBlock int
	menuOpen   bool
	menuBlock  int
	menuAnchor ui.Rect
	dragging   bool
	dragMoved  bool
	dragBlock  int
	dragTarget int
	dragStartY float32
}

func (state *gutterState) closeGutterMenu() {
	state.menuOpen = false
	state.menuBlock = -1
}

func (state *model) fullLineBlockBounds(source string, blockIdx int) (int, int, bool) {
	if blockIdx < 0 || blockIdx >= len(state.parsed.Blocks) || len(source) == 0 {
		return 0, 0, false
	}
	blk := state.parsed.Blocks[blockIdx]
	if blk.Start < 0 || blk.End < blk.Start || blk.End > len(source) {
		return 0, 0, false
	}
	start := strings.LastIndexByte(source[:blk.Start], '\n') + 1
	if start == 0 && strings.HasPrefix(source, "\ufeff") {
		start = 3
	}
	end := blk.End
	if nl := strings.IndexByte(source[end:], '\n'); nl >= 0 {
		end += nl + 1
	} else {
		end = len(source)
	}
	return start, end, end > start
}

func (state *model) moveRenderedBlockBy(blockIdx, delta int) bool {
	return state.reorderRenderedBlockTo(blockIdx, blockIdx+delta)
}

func (state *model) reorderRenderedBlockTo(fromIdx, toIdx int) bool {
	cur := state.session.Current()
	if cur == nil || cur.ReadOnly() || cur.Kind != workspace.MarkdownKind || !state.flushCardDraft() {
		return false
	}
	src := cur.Text()
	count := len(state.parsed.Blocks)
	if fromIdx < 0 || fromIdx >= count || toIdx < 0 || toIdx >= count || fromIdx == toIdx {
		return false
	}
	nl := cur.Newline()
	type seg struct{ raw string }
	var blocks []seg
	var starts, ends []int
	for i := range count {
		s, e, ok := state.fullLineBlockBounds(src, i)
		if !ok {
			return false
		}
		starts = append(starts, s)
		ends = append(ends, e)
		blocks = append(blocks, seg{raw: strings.TrimRight(src[s:e], "\r\n")})
	}
	spanStart := starts[0]
	spanEnd := ends[count-1]
	moved := blocks[fromIdx]
	rest := make([]seg, 0, count-1)
	for i, item := range blocks {
		if i != fromIdx {
			rest = append(rest, item)
		}
	}
	insertAt := min(max(0, toIdx), len(rest))
	rebuilt := make([]string, 0, count)
	for i := 0; i <= len(rest); i++ {
		if i == insertAt {
			rebuilt = append(rebuilt, moved.raw)
		}
		if i < len(rest) {
			rebuilt = append(rebuilt, rest[i].raw)
		}
	}
	joined := strings.Join(rebuilt, nl+nl)
	if strings.HasSuffix(src[spanStart:spanEnd], nl) {
		joined += nl
	}
	state.deactivateRenderedView(cur)
	if err := cur.EditRange(spanStart, spanEnd, joined); err != nil {
		state.message = err.Error()
		return false
	}
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
	return true
}

func (state *model) convertRenderedBlockKind(blockIdx int, kind markdownedit.Kind, level int) {
	cur := state.session.Current()
	if cur == nil || cur.ReadOnly() || blockIdx < 0 || blockIdx >= len(state.parsed.Blocks) || !state.flushCardDraft() {
		return
	}
	blk := state.parsed.Blocks[blockIdx]
	sel := editing.TextSelection(blk.Start, blk.End)
	state.deactivateRenderedView(cur)
	res := command.SetBlockKind([]byte(cur.Text()), sel, kind, level, cur.Newline())
	state.applyMarkdownCommand(sel, res, true)
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
}

func (state *model) deleteRenderedBlockAt(blockIdx int) {
	cur := state.session.Current()
	if cur == nil || cur.ReadOnly() || !state.flushCardDraft() {
		return
	}
	src := cur.Text()
	s, e, ok := state.fullLineBlockBounds(src, blockIdx)
	if !ok {
		return
	}
	for e < len(src) && (src[e] == '\r' || src[e] == '\n') {
		e++
	}
	state.deactivateRenderedView(cur)
	_ = cur.EditRange(s, e, "")
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
}

func (state *model) paintGutterBlockHandle(canvas *gfx.Canvas, palette colors, clip ui.Rect, colX, colWidth, originY float32) {
	cur := state.session.Current()
	if state.mode != renderedMode || cur == nil || cur.ReadOnly() || cur.Kind != workspace.MarkdownKind {
		state.gutter.hoverBlock = -1
		return
	}
	if colX-clip.X < 26 || len(state.preview.blocks) == 0 {
		return
	}
	targetIdx := state.gutter.hoverBlock
	if state.gutter.menuOpen && state.gutter.menuBlock >= 0 {
		targetIdx = state.gutter.menuBlock
	}
	if state.gutter.dragging && state.gutter.dragBlock >= 0 {
		targetIdx = state.gutter.dragBlock
	}
	if targetIdx < 0 || targetIdx >= len(state.preview.blocks) {
		return
	}

	block := &state.preview.blocks[targetIdx]
	top := originY + block.top
	if top+block.height < clip.Y || top > clip.Bottom() {
		return
	}
	handleRect := ui.Rect{
		X:      colX - 24,
		Y:      top + min(4, max(0, (block.height-22)*0.5)),
		Width:  18,
		Height: 22,
	}
	if handleRect.Y < clip.Y+2 || handleRect.Bottom() > clip.Bottom()-2 {
		return
	}

	alpha := state.motion.pulseAlpha(canvas, "gutter-handle", true, 0.35, 110*time.Millisecond)
	id := gutterHandleIDs.At(targetIdx)
	hovered := canvas.Hovered() == id || (state.gutter.menuOpen && state.gutter.menuBlock == targetIdx)
	if hovered {
		canvas.Rounded(handleRect, radiusSM, palette.hover)
	}
	dotCol := palette.muted.WithAlpha(0.65 * alpha)
	if hovered {
		dotCol = palette.ink
	}
	for r := range 3 {
		dy := handleRect.Y + 5 + float32(r)*5
		canvas.Rounded(ui.Rect{X: handleRect.X + 5, Y: dy, Width: 2.2, Height: 2.2}, 1.1, dotCol)
		canvas.Rounded(ui.Rect{X: handleRect.X + 10.5, Y: dy, Width: 2.2, Height: 2.2}, 1.1, dotCol)
	}
	canvas.HitWithOptions(id, handleRect, state.local("块操作与拖拽排序", "Block actions & drag to reorder"), gfx.HitOptions{
		Role:      gfx.RoleButton,
		SkipFocus: true,
	})
	if canvas.Clicked(id) && !state.gutter.dragMoved {
		state.gutter.menuOpen = !state.gutter.menuOpen || state.gutter.menuBlock != targetIdx
		state.gutter.menuBlock = targetIdx
		state.gutter.menuAnchor = handleRect
	}

	if state.gutter.dragging && state.gutter.dragMoved && state.gutter.dragTarget >= 0 && state.gutter.dragTarget < len(state.preview.blocks) {
		dropBlk := &state.preview.blocks[state.gutter.dragTarget]
		dropY := originY + dropBlk.top - 4
		if state.gutter.dragTarget > state.gutter.dragBlock {
			dropY = originY + dropBlk.top + dropBlk.height + 3
		}
		if dropY >= clip.Y && dropY <= clip.Bottom() {
			canvas.Rounded(ui.Rect{X: colX, Y: dropY, Width: colWidth, Height: 2.5}, 1.25, palette.accent)
		}
	}
}

func (state *model) paintGutterBlockMenu(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	if !state.gutter.menuOpen || state.mode != renderedMode || state.gutter.menuBlock < 0 || state.gutter.menuBlock >= len(state.parsed.Blocks) {
		return
	}
	idx := state.gutter.menuBlock
	local := state.local
	actions := []struct {
		zh, en string
		run    func()
	}{
		{"↑ 上移此块", "Move Block Up", func() { state.moveRenderedBlockBy(idx, -1) }},
		{"↓ 下移此块", "Move Block Down", func() { state.moveRenderedBlockBy(idx, 1) }},
		{"H1 一级标题", "Turn into Heading 1", func() { state.convertRenderedBlockKind(idx, markdownedit.Heading, 1) }},
		{"H2 二级标题", "Turn into Heading 2", func() { state.convertRenderedBlockKind(idx, markdownedit.Heading, 2) }},
		{"¶ 普通段落", "Turn into Paragraph", func() { state.convertRenderedBlockKind(idx, markdownedit.Paragraph, 0) }},
		{"❝ 引用块", "Turn into Quote", func() { state.convertRenderedBlockKind(idx, markdownedit.Quote, 0) }},
		{"☑ 待办事项", "Turn into Task Item", func() { state.convertRenderedBlockKind(idx, markdownedit.ListItem, 2) }},
		{"{ } 原位局部源码", "Edit Block Source In-Place", func() {
			blk := state.parsed.Blocks[idx]
			state.revealSourceLocation(blk.Start, blk.End, local("块级局部源码编辑", "Block source editor"))
			state.focusRequest = blockDrawerInputID
		}},
		{"⌫ 删除此块", "Delete Block", func() { state.deleteRenderedBlockAt(idx) }},
	}

	const rowH = float32(28)
	const pad = float32(6)
	boxW := float32(176)
	boxH := float32(len(actions))*rowH + 2*pad
	x := max(viewport.X+8, min(state.gutter.menuAnchor.Right()+6, viewport.Right()-boxW-8))
	y := max(viewport.Y+topBarHeight+6, min(state.gutter.menuAnchor.Y, viewport.Bottom()-boxH-12))
	box := ui.Rect{X: x, Y: y, Width: boxW, Height: boxH}

	canvas.PushLayer(layerGutterMenu)
	canvas.PushFocusScope(gutterMenuScope)
	defer func() {
		canvas.PopFocusScope()
		canvas.PopLayer()
	}()
	canvas.HitWithOptions(gutterMenuBackdrop, viewport, local("关闭块菜单", "Close block menu"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})
	if canvas.Clicked(gutterMenuBackdrop) {
		state.gutter.closeGutterMenu()
		return
	}
	paintPopoverSurface(canvas, palette, box)
	for i, act := range actions {
		row := ui.Rect{X: box.X + pad, Y: box.Y + pad + float32(i)*rowH, Width: box.Width - 2*pad, Height: rowH - 2}
		id := gutterMenuActionIDs.At(i)
		fg := palette.ink
		if i == len(actions)-1 {
			fg = palette.danger
		}
		if canvas.Hovered() == id {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		lbl := local(act.zh, act.en)
		canvas.Label(ellipsize(canvas, lbl, row.Width-16, 12), ui.Rect{X: row.X + 8, Y: row.Y, Width: row.Width - 16, Height: row.Height}, gfx.TextStyle{Size: 12, Color: fg})
		canvas.HitWithOptions(id, row, lbl, gfx.HitOptions{Role: gfx.RoleButton})
		if canvas.Clicked(id) {
			fn := act.run
			state.gutter.closeGutterMenu()
			fn()
			return
		}
	}
}

func (state *model) onGutterPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	if state.mode != renderedMode || state.previewRect.Width <= 0 || len(state.preview.blocks) == 0 {
		if state.gutter.hoverBlock >= 0 {
			state.gutter.hoverBlock = -1
		}
		return gfx.EventResult{}, false
	}
	pt := ui.Point{X: event.X, Y: event.Y}
	originY := state.previewRect.Y + previewTopInset - state.previewScroll + state.preview.topOffset

	switch event.Kind {
	case gfx.PointerDown:
		if idx, ok := event.Target.In(gutterHandleIDs); ok && event.Button == gfx.PointerButtonPrimary {
			state.gutter.dragging = true
			state.gutter.dragMoved = false
			state.gutter.dragBlock = idx
			state.gutter.dragTarget = idx
			state.gutter.dragStartY = event.Y
			return gfx.EventResult{}, false
		}
	case gfx.PointerMove:
		if state.gutter.dragging {
			if math.Abs(float64(event.Y-state.gutter.dragStartY)) > 5 {
				state.gutter.dragMoved = true
				state.gutter.menuOpen = false
			}
			if state.gutter.dragMoved {
				best := state.gutter.dragBlock
				bestDist := float32(1e9)
				for i := range state.preview.blocks {
					midY := originY + state.preview.blocks[i].top + state.preview.blocks[i].height*0.5
					d := float32(math.Abs(float64(event.Y - midY)))
					if d < bestDist {
						bestDist = d
						best = i
					}
				}
				state.gutter.dragTarget = best
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
		}
		prevHover := state.gutter.hoverBlock
		nextHover := -1
		if contains(state.previewRect, pt) {
			for i := state.preview.firstVisible(state.previewRect.Y - originY); i < len(state.preview.blocks); i++ {
				b := &state.preview.blocks[i]
				top := originY + b.top
				if top > state.previewRect.Bottom() {
					break
				}
				if event.Y >= top-2 && event.Y <= top+b.height+4 {
					nextHover = i
					break
				}
			}
		}
		state.gutter.hoverBlock = nextHover
		if nextHover != prevHover && !state.gutter.menuOpen {
			state.invalidator.Invalidate()
		}
	case gfx.PointerUp:
		if state.gutter.dragging {
			wasMoved := state.gutter.dragMoved
			fromIdx, toIdx := state.gutter.dragBlock, state.gutter.dragTarget
			state.gutter.dragging = false
			state.gutter.dragBlock = -1
			if wasMoved {
				state.reorderRenderedBlockTo(fromIdx, toIdx)
				state.gutter.dragMoved = false
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
		}
	}
	return gfx.EventResult{}, false
}

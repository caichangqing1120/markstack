package main

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editing"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	gutterAddHandleIDs  = controlTree.Sub(page, controlTree.Name("gutter-add-handles"))
	gutterHandleIDs     = controlTree.Sub(page, controlTree.Name("gutter-block-handles"))
	gutterMenuScope     = controlTree.ID(page, "gutter-block-menu-scope")
	gutterMenuBackdrop  = controlTree.ID(page, "gutter-block-menu-backdrop")
	gutterMenuActionIDs = controlTree.Sub(page, controlTree.Name("gutter-block-menu-actions"))
)

type gutterState struct {
	hoverBlock     int
	menuOpen       bool
	menuBlock      int
	menuAnchor     ui.Rect
	dragging       bool
	dragMoved      bool
	dragBlock      int
	dragTarget     int
	dragStartY     float32
	dragAfter      bool
	dragPoint      ui.Point
	dragLabel      string
	dragSource     string
	dragDocumentID int
	dragFromByte   int
	dragSnapshot   *markdownedit.Snapshot
}

func (state *gutterState) closeGutterMenu() {
	state.menuOpen = false
	state.menuBlock = -1
}
func contentLineBlockBounds(state *model, source string, blockIdx int) (int, int, bool) {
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
	if end > start && source[end-1] == '\n' {
		for end > start && (source[end-1] == '\n' || source[end-1] == '\r') {
			end--
		}
	} else {
		for end < len(source) && source[end] != '\r' && source[end] != '\n' {
			end++
		}
	}
	return start, end, end >= start
}

func syncActiveRenderedEditorsForGutter(state *model, cur *session.Document) {
	if state.rich.active && state.rich.documentID == cur.ID {
		state.syncRendered(cur)
	}
	if state.codeBlock.active && state.codeBlock.documentID == cur.ID {
		state.syncCodeBlockEdit(cur, nil)
	}
	if state.table.active && state.table.documentID == cur.ID {
		syncTableCell(state, cur)
	}
	src := cur.Text()
	if len(state.parsed.Blocks) == 0 && strings.TrimSpace(src) != "" {
		state.parseEditableMarkdown(src)
	}
}

func convertRenderedBlockKind(state *model, blockIdx int, kind markdownedit.Kind, level int) {
	cur := state.session.Current()
	if cur == nil || cur.ReadOnly() || state.refuseComposingFormat() || !state.flushCardDraft() {
		return
	}
	syncActiveRenderedEditorsForGutter(state, cur)
	src := cur.Text()
	state.parseEditableMarkdown(src)
	if blockIdx < 0 || blockIdx >= len(state.parsed.Blocks) {
		return
	}
	blk := state.parsed.Blocks[blockIdx]
	sel := editing.TextSelection(blk.Start, blk.End)
	state.deactivateRenderedView(cur)
	state.codeBlock = codeBlockEditor{}
	state.table = tableEditor{}
	res := command.SetBlockKind([]byte(src), sel, kind, level, cur.Newline())
	applyMarkdownCommandWithSelection(state, sel, res, false)
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
}

func deleteRenderedBlockAt(state *model, blockIdx int) {
	cur := state.session.Current()
	if cur == nil || cur.ReadOnly() || state.refuseComposingFormat() || !state.flushCardDraft() {
		return
	}
	syncActiveRenderedEditorsForGutter(state, cur)
	src := cur.Text()
	state.parseEditableMarkdown(src)
	s, cEnd, ok := contentLineBlockBounds(state, src, blockIdx)
	if !ok {
		return
	}
	minStart := 0
	if strings.HasPrefix(src, "\ufeff") {
		minStart = 3
	}
	hadTrailingNL := cEnd < len(src) && (src[cEnd] == '\r' || src[cEnd] == '\n')
	e := cEnd
	for e < len(src) && (src[e] == '\r' || src[e] == '\n') {
		e++
	}
	rep := ""
	if e == len(src) && s > minStart {
		// Deleting the final block: trim preceding blank separator so no dangling "\n\n" remains at EOF.
		prevEnd := s
		for prevEnd > minStart && (src[prevEnd-1] == '\n' || src[prevEnd-1] == '\r') {
			prevEnd--
		}
		// If the separator was a blockquote blank ">" line, preserve outside blocks cleanly.
		s = prevEnd
		if s > minStart && hadTrailingNL {
			rep = cur.Newline()
		}
	}
	pos := utf8.RuneCountInString(src[:s])
	afterPos := pos + utf8.RuneCountInString(rep)
	state.deactivateRenderedView(cur)
	state.codeBlock = codeBlockEditor{}
	state.table = tableEditor{}
	if err := cur.EditRange(s, e, rep, session.RangeEditSelection{
		Before: text.Range{Start: pos, End: pos},
		After:  text.Range{Start: afterPos, End: afterPos},
	}); err != nil {
		state.message = err.Error()
		return
	}
	state.parseEditableMarkdown(cur.Text())
	state.focusRequest = renderedModeID
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
}

func insertBlockFromGutterPlus(state *model, blockIdx int) {
	cur := state.session.Current()
	if cur == nil || cur.ReadOnly() || cur.Kind != workspace.MarkdownKind || blockIdx < 0 || blockIdx >= len(state.parsed.Blocks) {
		return
	}
	if state.refuseComposingFormat() || !state.flushCardDraft() {
		return
	}
	src := cur.Text()
	blk := state.parsed.Blocks[blockIdx]
	if blk.Start < 0 || blk.End < blk.Start || blk.End > len(src) {
		return
	}
	end := markdownedit.FormatLineEnd(src, blk.End)
	state.deactivateRenderedView(cur)
	ctx := state.formatContext()
	ctx.document = cur
	ctx.source = src
	ctx.start = markdownedit.FormatLineStart(src, blk.Start)
	ctx.end = end
	ctx.caret = end
	res := state.openParagraphAfter(ctx, end, blockIdx+1)
	if res.Focus == richInputID && state.rich.active {
		_ = state.startSlashMenu(true)
	}
	state.invalidator.Invalidate()
}

func (state *model) paintGutterBlockHandle(canvas *gfx.Canvas, palette colors, clip ui.Rect, colX, colWidth, originY float32) {
	cur := state.session.Current()
	if state.mode != renderedMode || cur == nil || cur.ReadOnly() || cur.Kind != workspace.MarkdownKind {
		state.gutter.hoverBlock = -1
		return
	}
	marginAvail := colX - clip.X
	if marginAvail < 26 || len(state.preview.blocks) == 0 {
		return
	}
	paintGutterDragFeedback(state, canvas, palette, clip, colX, colWidth, originY)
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
	if block.folded {
		return
	}
	top := originY + block.top
	if top+block.height < clip.Y || top > clip.Bottom() {
		return
	}
	const handleSize = float32(22)
	handleY := top + min(4, max(0, (block.height-handleSize)*0.5))
	gripRect := ui.Rect{
		X:      colX - 26,
		Y:      handleY,
		Width:  handleSize,
		Height: handleSize,
	}
	if gripRect.Y < clip.Y+2 || gripRect.Bottom() > clip.Bottom()-2 {
		return
	}

	alpha := state.viewport.Motion.PulseAlpha(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "gutter-handle", true, 0.35, 110*time.Millisecond)

	hidePlus := state.rich.active && state.rich.virtual && state.rich.index == targetIdx && state.rich.documentID == cur.ID
	if marginAvail >= 52 && !state.gutter.dragging && !hidePlus {
		plusRect := ui.Rect{
			X:      gripRect.X - handleSize - 2,
			Y:      handleY,
			Width:  handleSize,
			Height: handleSize,
		}
		plusID := gutterAddHandleIDs.At(targetIdx)
		plusHovered := canvas.Hovered() == plusID
		plusPressed := canvas.Pressed() == plusID
		plusInk := palette.muted.WithAlpha(0.75 * alpha)
		if plusPressed {
			canvas.Rounded(plusRect, radiusSM, palette.pressed)
			plusInk = palette.ink
		} else if plusHovered {
			canvas.Rounded(plusRect, radiusSM, palette.hover)
			plusInk = palette.ink
		}
		const plusIconSize = float32(13.5)
		canvas.DrawIcon(icons.Plus, ui.Rect{
			X:      plusRect.X + (handleSize-plusIconSize)/2,
			Y:      plusRect.Y + (handleSize-plusIconSize)/2,
			Width:  plusIconSize,
			Height: plusIconSize,
		}, plusInk)
		canvas.HitWithOptions(plusID, plusRect, state.local("在下方插入块", "Insert block below"), gfx.HitOptions{
			Role:      gfx.RoleButton,
			SkipFocus: true,
		})
		if canvas.Clicked(plusID) {
			idx := targetIdx
			canvas.AfterPaint(func() { insertBlockFromGutterPlus(state, idx) })
		}
	}

	id := gutterHandleIDs.At(targetIdx)
	hovered := canvas.Hovered() == id || (state.gutter.menuOpen && state.gutter.menuBlock == targetIdx)
	pressed := canvas.Pressed() == id
	gripInk := palette.muted.WithAlpha(0.75 * alpha)
	if pressed {
		canvas.Rounded(gripRect, radiusSM, palette.pressed)
		gripInk = palette.ink
	} else if hovered {
		canvas.Rounded(gripRect, radiusSM, palette.hover)
		gripInk = palette.ink
	}
	const gripIconSize = float32(15)
	canvas.DrawIcon(icons.GripVertical, ui.Rect{
		X:      gripRect.X + (handleSize-gripIconSize)/2,
		Y:      gripRect.Y + (handleSize-gripIconSize)/2,
		Width:  gripIconSize,
		Height: gripIconSize,
	}, gripInk)
	canvas.HitWithOptions(id, gripRect, state.local("块操作与拖拽排序", "Block actions & drag to reorder"), gfx.HitOptions{
		Role:      gfx.RoleButton,
		SkipFocus: true,
		Selected:  state.gutter.menuOpen && state.gutter.menuBlock == targetIdx,
	})
	if canvas.Clicked(id) && !state.gutter.dragMoved {
		if state.refuseComposingFormat() {
			return
		}
		openNext := !state.gutter.menuOpen || state.gutter.menuBlock != targetIdx
		dismissOtherPopoversForFileContext(state)
		if openNext {
			state.gutter.menuOpen = true
			state.gutter.menuBlock = targetIdx
			state.gutter.menuAnchor = gripRect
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
		zh, en     string
		icon       gfx.Icon
		dividerTop bool
		danger     bool
		run        func()
	}{
		{"上移此块", "Move Block Up", icons.ArrowUp, false, false, func() { moveRenderedBlockBy(state, idx, -1) }},
		{"下移此块", "Move Block Down", icons.ArrowDown, false, false, func() { moveRenderedBlockBy(state, idx, 1) }},
		{"转为一级标题", "Turn into Heading 1", icons.Heading1, true, false, func() { convertRenderedBlockKind(state, idx, markdownedit.Heading, 1) }},
		{"转为二级标题", "Turn into Heading 2", icons.Heading2, false, false, func() { convertRenderedBlockKind(state, idx, markdownedit.Heading, 2) }},
		{"转为普通段落", "Turn into Paragraph", icons.Pilcrow, false, false, func() { convertRenderedBlockKind(state, idx, markdownedit.Paragraph, 0) }},
		{"转为引用块", "Turn into Quote", icons.Quote, false, false, func() { convertRenderedBlockKind(state, idx, markdownedit.Quote, 0) }},
		{"转为任务列表", "Turn into Task Item", icons.ListTodo, false, false, func() { convertRenderedBlockKind(state, idx, markdownedit.ListItem, 2) }},
		{"局部源码编辑", "Edit Block Source", icons.CodeXml, true, false, func() {
			if idx < 0 || idx >= len(state.parsed.Blocks) {
				return
			}
			blk := state.parsed.Blocks[idx]
			state.revealSourceLocation(blk.Start, blk.End, local("块级局部源码编辑", "Block source editor"))
			state.focusRequest = blockDrawerInputID
		}},
		{"删除此块", "Delete Block", icons.Trash2, false, true, func() { deleteRenderedBlockAt(state, idx) }},
	}

	const rowH = float32(30)
	const sepH = float32(7)
	const pad = float32(6)
	divCount := 0
	for _, act := range actions {
		if act.dividerTop {
			divCount++
		}
	}
	boxW := float32(196)
	boxH := float32(len(actions))*rowH + float32(divCount)*sepH + 2*pad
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
		state.focusRequest = (eventRouter{state: state}).activeEditorFocus()
		return
	}
	paintPopoverSurface(canvas, palette, box)
	curY := box.Y + pad
	for i, act := range actions {
		if act.dividerTop {
			canvas.Fill(ui.Rect{X: box.X + pad + 4, Y: curY + 3, Width: box.Width - 2*(pad+4), Height: 1}, palette.border)
			curY += sepH
		}
		row := ui.Rect{X: box.X + pad, Y: curY, Width: box.Width - 2*pad, Height: rowH - 2}
		curY += rowH
		id := gutterMenuActionIDs.At(i)
		hovered := canvas.Hovered() == id
		fg := palette.ink
		iconCol := palette.inkSecondary
		if act.danger {
			fg, iconCol = palette.danger, palette.danger
		}
		if hovered {
			hoverFill := palette.hover
			if act.danger {
				hoverFill = palette.dangerBg
			}
			canvas.Rounded(row, radiusSM, hoverFill)
			if !act.danger {
				iconCol = palette.ink
			}
		}
		const iconSize = float32(14.5)
		canvas.DrawIcon(act.icon, ui.Rect{
			X:      row.X + 8,
			Y:      row.Y + (row.Height-iconSize)/2,
			Width:  iconSize,
			Height: iconSize,
		}, iconCol)
		lbl := local(act.zh, act.en)
		textX := row.X + 30
		textW := max(0, row.Right()-8-textX)
		fontSize := palette.textSize(12.5)
		canvas.Label(ellipsize(canvas, lbl, textW, fontSize), ui.Rect{X: textX, Y: row.Y, Width: textW, Height: row.Height}, gfx.TextStyle{Size: fontSize, Weight: gfx.WeightRegular, Color: fg})
		canvas.HitWithOptions(id, row, lbl, gfx.HitOptions{Role: gfx.RoleButton})
		if canvas.Clicked(id) {
			fn := act.run
			state.gutter.closeGutterMenu()
			canvas.AfterPaint(func() { fn() })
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
			current, snapshot, ready := prepareGutterMove(state)
			if !ready || idx < 0 || idx >= len(state.parsed.Blocks) {
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			from := state.parsed.Blocks[idx].Start
			if _, valid := command.GutterUnitAt(snapshot, from); !valid {
				return gfx.EventResult{Handled: true}, true
			}
			state.gutter.dragging = true
			state.gutter.dragMoved = false
			state.gutter.dragBlock = idx
			state.gutter.dragTarget = idx
			state.gutter.dragStartY = event.Y
			state.gutter.dragAfter = false
			state.gutter.dragPoint = pt
			state.gutter.dragDocumentID = current.ID
			state.gutter.dragFromByte = from
			state.gutter.dragSnapshot = snapshot
			state.gutter.dragSource = current.Text()
			state.gutter.dragLabel = markdownview.Plain(&state.parsed, idx)
			return gfx.EventResult{}, false
		}
	case gfx.PointerMove:
		if state.gutter.dragging {
			current := state.session.Current()
			if current == nil || current.ID != state.gutter.dragDocumentID || current.Text() != state.gutter.dragSource {
				state.gutter.cancelGutterDrag()
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			state.gutter.dragPoint = pt
			if math.Abs(float64(event.Y-state.gutter.dragStartY)) > 5 {
				state.gutter.dragMoved = true
				state.gutter.menuOpen = false
			}
			if state.gutter.dragMoved {
				best := state.gutter.dragBlock
				bestDist := float32(1e9)
				for i := range state.preview.blocks {
					if state.preview.blocks[i].folded {
						continue
					}
					midY := originY + state.preview.blocks[i].top + state.preview.blocks[i].height*0.5
					d := float32(math.Abs(float64(event.Y - midY)))
					if d < bestDist {
						bestDist = d
						best = i
					}
				}
				state.gutter.dragTarget = best
				midY := originY + state.preview.blocks[best].top + state.preview.blocks[best].height*0.5
				state.gutter.dragAfter = event.Y >= midY
				source, sourceOK := command.GutterUnitAt(state.gutter.dragSnapshot, state.gutter.dragFromByte)
				target, targetOK := command.GutterUnitAt(state.gutter.dragSnapshot, state.parsed.Blocks[best].Start)
				if !sourceOK || !targetOK || target.Node.Span.Start > source.Node.Span.Start && target.Node.Span.End <= source.Node.Span.End {
					state.gutter.dragTarget = -1
				}
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
		}
		prevHover := state.gutter.hoverBlock
		nextHover := -1
		if contains(state.previewRect, pt) {
			for i := state.preview.firstVisible(state.previewRect.Y - originY); i < len(state.preview.blocks); i++ {
				b := &state.preview.blocks[i]
				if b.folded {
					continue
				}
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
			toIdx := state.gutter.dragTarget
			from, source, documentID := state.gutter.dragFromByte, state.gutter.dragSource, state.gutter.dragDocumentID
			snapshot, after := state.gutter.dragSnapshot, state.gutter.dragAfter
			state.gutter.dragging = false
			state.gutter.dragBlock = -1
			if wasMoved {
				state.gutter.cancelGutterDrag()
				current := state.session.Current()
				if current != nil && current.ID == documentID && current.Text() == source && toIdx >= 0 && toIdx < len(state.parsed.Blocks) {
					unit, unitOK := command.GutterUnitAt(snapshot, from)
					target, targetOK := command.GutterUnitAt(snapshot, state.parsed.Blocks[toIdx].Start)
					if unitOK && targetOK {
						drop, valid := command.GutterDropTarget(snapshot, unit, target, after)
						if valid {
							// A code/table draft can be committed after pointer-down
							// without changing Document.Text yet. Flush it first, then
							// reject the stale drag baseline instead of losing that text.
							readyCurrent, _, ready := prepareGutterMove(state)
							if ready && readyCurrent.ID == documentID && readyCurrent.Text() == source {
								applyGutterMove(state, readyCurrent, source, from, drop)
							}
						}
					}
				}
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}, true
			}
			state.gutter.dragSource, state.gutter.dragSnapshot = "", nil
		}
	}
	return gfx.EventResult{}, false
}

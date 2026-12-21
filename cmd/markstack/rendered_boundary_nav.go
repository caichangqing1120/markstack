package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/markdownedit"
)

// enterRenderedBlock activates rendered block index from a keyboard boundary
// transition, positioning the caret at its end when entering from below or at
// its start when entering from above, and selecting atomic cards as a unit.
func (state *model) enterRenderedBlock(index int, atEnd bool) gfx.EventResult {
	current := state.session.Current()
	if current == nil || state.mode != renderedMode || index < 0 || index >= len(state.parsed.Blocks) {
		return gfx.EventResult{}
	}
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	block := state.parsed.Blocks[index]
	switch block.Kind {
	case markdown.Code:
		result := state.activateCodeBlock(index)
		if state.codeBlock.active && state.codeBlock.input != nil {
			pos := 0
			if atEnd {
				pos = state.codeBlock.input.RuneCount()
			}
			state.codeBlock.input.MoveTo(pos, false)
			state.historyReveal = true
			return result
		}
		if cardResult, selected := selectRenderedCard(state, index); selected {
			return cardResult
		}
		return result
	case markdown.Table:
		if cellBase, cellCount := state.renderedTableRange(index); cellCount > 0 {
			offset := 0
			if atEnd {
				offset = cellCount - 1
			}
			result := activateTableCell(state, cellBase+offset)
			if state.table.active && state.table.input != nil {
				pos := 0
				if atEnd {
					pos = state.table.input.RuneCount()
				}
				state.table.input.MoveTo(pos, false)
				return result
			}
		}
		if cardResult, selected := selectRenderedCard(state, index); selected {
			return cardResult
		}
		return gfx.EventResult{}
	}
	if _, atomic := renderedAtomicRange(state, index); atomic {
		if cardResult, selected := selectRenderedCard(state, index); selected {
			return cardResult
		}
	}
	result := state.activateRendered(index)
	if state.rich.active && state.rich.input != nil {
		pos := 0
		if atEnd {
			pos = state.rich.input.RuneCount()
		}
		state.rich.input.MoveTo(pos, false)
		value := state.rich.input.String()
		state.rich.caretByte = byteOffsetOfRune(value, pos)
		state.rich.caretState.upstream = false
		state.rich.linkTail.outside = false
		state.rich.wrapCache.goalActive = false
		state.historyReveal = true
	}
	return result
}

func (state *model) enterRenderedBlockVertical(index int, fromUp bool) gfx.EventResult {
	col := -1
	if state.rich.active && state.rich.input != nil {
		if !(fromUp && state.rich.virtual && state.rich.input.RuneCount() == 0) {
			value := state.rich.input.String()
			caret := byteOffsetOfRune(value, state.rich.input.Caret())
			lineStart := strings.LastIndexByte(value[:caret], '\n') + 1
			col = utf8.RuneCountInString(value[lineStart:caret])
		}
	}
	res := state.enterRenderedBlock(index, fromUp)
	if state.rich.active && state.rich.input != nil && col >= 0 {
		targetVal := state.rich.input.String()
		targetRunes := state.rich.input.RuneCount()
		targetPos := min(col, targetRunes)
		if fromUp {
			if lastNL := strings.LastIndexByte(targetVal, '\n'); lastNL >= 0 {
				lineBase := utf8.RuneCountInString(targetVal[:lastNL+1])
				lineLen := targetRunes - lineBase
				targetPos = lineBase + min(col, lineLen)
			}
		}
		state.rich.input.MoveTo(targetPos, false)
		state.rich.caretByte = byteOffsetOfRune(targetVal, targetPos)
		state.rich.caretState.upstream = false
	}
	return res
}

func (state *model) renderedTableRange(renderedIndex int) (cellBase, cellCount int) {
	if renderedIndex < 0 || renderedIndex >= len(state.parsed.Blocks) || state.parsed.Blocks[renderedIndex].Kind != markdown.Table {
		return 0, 0
	}
	for i := 0; i < renderedIndex; i++ {
		if state.parsed.Blocks[i].Kind == markdown.Table {
			cellBase += len(state.parsed.Cells(&state.parsed.Blocks[i]))
		}
	}
	cellCount = len(state.parsed.Cells(&state.parsed.Blocks[renderedIndex]))
	return cellBase, cellCount
}

func (state *model) moveCodeBlockBoundary(event gfx.KeyEvent) gfx.EventResult {
	code := &state.codeBlock
	if event.Release || event.Modifiers != 0 || !code.active || code.input == nil || state.codeBlock.codeBlockComposing() {
		return gfx.EventResult{}
	}
	selection := code.input.Selection()
	if selection.Start != selection.End {
		return gfx.EventResult{}
	}
	value := code.input.String()
	caret := byteOffsetOfRune(value, code.input.Caret())
	switch event.Key {
	case gfx.KeyUp:
		if !strings.ContainsRune(value[:caret], '\n') && code.renderedIndex > 0 {
			return state.enterRenderedBlock(code.renderedIndex-1, true)
		}
	case gfx.KeyLeft:
		if caret == 0 && code.renderedIndex > 0 {
			return state.enterRenderedBlock(code.renderedIndex-1, true)
		}
	case gfx.KeyDown:
		if !strings.ContainsRune(value[caret:], '\n') {
			if next := code.renderedIndex + 1; next < len(state.parsed.Blocks) {
				if state.parsed.Blocks[next].Kind == markdown.Table {
					if _, cells := state.renderedTableRange(next); cells > 0 {
						return state.enterRenderedBlock(next, false)
					}
				}
				if state.parsed.Blocks[next].Kind == markdown.Code {
					blocks := markdownedit.Parse([]byte(code.source))
					if specialSourceBlockIndex(code.source, &state.parsed, next, blocks) >= 0 {
						return state.enterRenderedBlock(next, false)
					}
				}
			}
			return state.exitCodeBlockToParagraph()
		}
	case gfx.KeyRight:
		if caret == len(value) {
			if next := code.renderedIndex + 1; next < len(state.parsed.Blocks) {
				return state.enterRenderedBlock(next, false)
			}
			return state.exitCodeBlockToParagraph()
		}
	}
	return gfx.EventResult{}
}

func (state *model) moveTableBoundary(event gfx.KeyEvent) gfx.EventResult {
	table := &state.table
	if event.Release || event.Modifiers != 0 || !table.active || table.input == nil || table.moreOpen || state.table.tableComposing() {
		return gfx.EventResult{}
	}
	selection := table.input.Selection()
	if selection.Start != selection.End {
		return gfx.EventResult{}
	}
	if grid, ok := state.csvGridFor(state.session.Current()); ok {
		value := table.input.String()
		caret := byteOffsetOfRune(value, table.input.Caret())
		index := table.row*grid.columns + table.column
		switch {
		case event.Key == gfx.KeyLeft && caret == 0:
			index--
		case event.Key == gfx.KeyRight && caret == len(value):
			index++
		case event.Key == gfx.KeyUp && !strings.Contains(value[:caret], "\n"):
			index -= grid.columns
		case event.Key == gfx.KeyDown && !strings.Contains(value[caret:], "\n"):
			index += grid.columns
		default:
			return gfx.EventResult{}
		}
		if index < 0 || index >= len(grid.rows)*grid.columns {
			return gfx.EventResult{Handled: true, Focus: tableInputID}
		}
		result := activateTableCell(state, index)
		if event.Key == gfx.KeyRight || event.Key == gfx.KeyDown {
			state.table.input.MoveTo(0, false)
		}
		return result
	}
	cells := table.block.Cells
	if len(cells) == 0 {
		return gfx.EventResult{}
	}
	cellBase, _ := state.renderedTableRange(table.renderedIndex)
	pos, maxRow := -1, 0
	for i, cell := range cells {
		if cell.Row > maxRow {
			maxRow = cell.Row
		}
		if cell.Row == table.row && cell.Column == table.column {
			pos = i
		}
	}
	if pos < 0 {
		return gfx.EventResult{}
	}
	activateCellAt := func(cellIdx int, atEnd bool) gfx.EventResult {
		res := activateTableCell(state, cellBase+cellIdx)
		if state.table.active && state.table.input != nil {
			p := 0
			if atEnd {
				p = state.table.input.RuneCount()
			}
			state.table.input.MoveTo(p, false)
		}
		return res
	}
	exitDownward := func() gfx.EventResult {
		if !state.flushCardDraft() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
		}
		next := table.renderedIndex + 1
		if next < len(state.parsed.Blocks) {
			return state.enterRenderedBlock(next, false)
		}
		context := state.formatContext()
		return state.openParagraphAfter(context, context.end, next)
	}
	value := table.input.String()
	caret := byteOffsetOfRune(value, table.input.Caret())
	switch event.Key {
	case gfx.KeyUp:
		if !strings.ContainsRune(value[:caret], '\n') {
			if table.row > 0 {
				for i, cell := range cells {
					if cell.Row == table.row-1 && cell.Column == table.column {
						return activateCellAt(i, true)
					}
				}
			}
			if table.renderedIndex > 0 {
				return state.enterRenderedBlock(table.renderedIndex-1, true)
			}
		}
	case gfx.KeyDown:
		if !strings.ContainsRune(value[caret:], '\n') {
			if table.row < maxRow {
				for i, cell := range cells {
					if cell.Row == table.row+1 && cell.Column == table.column {
						return activateCellAt(i, false)
					}
				}
			}
			return exitDownward()
		}
	case gfx.KeyLeft:
		if caret == 0 {
			if pos > 0 {
				return activateCellAt(pos-1, true)
			}
			if table.renderedIndex > 0 {
				return state.enterRenderedBlock(table.renderedIndex-1, true)
			}
		}
	case gfx.KeyRight:
		if caret == len(value) {
			if pos+1 < len(cells) {
				return activateCellAt(pos+1, false)
			}
			return exitDownward()
		}
	}
	return gfx.EventResult{}
}

func (state *model) moveAtomicSelectionBoundary(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Modifiers != 0 || event.Target != renderedSelectionID || !state.selection.active || state.selection.sourceSelection.Card < 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyUp, gfx.KeyLeft:
		if state.selection.first > 0 {
			return state.enterRenderedBlock(state.selection.first-1, true)
		}
	case gfx.KeyDown, gfx.KeyRight:
		if next := state.selection.last + 1; next < len(state.parsed.Blocks) {
			return state.enterRenderedBlock(next, false)
		}
		return state.activateDocumentEnd()
	}
	return gfx.EventResult{}
}

func (rich *renderedEditor) atInlineExit() bool {
	if rich.caretState.inlineExit == 0 || rich.input == nil {
		return false
	}
	sel := rich.input.Selection()
	if sel.Start != sel.End || sel.End != rich.caretState.exitCaret || rich.input.String() != rich.block.Visible {
		rich.caretState.inlineExit = 0
		return false
	}
	return true
}

func exitInline(state *model, typed string) bool {
	rich := &state.rich
	if rich.virtual || rich.block.IsCard() || !rich.block.Styled() || rich.input.String() != rich.block.Visible || rich.atInlineExit() {
		return false
	}
	locator, i, spans := inlineMarkerData(state)
	if i < 0 || locator.Blocks[i].Visible != rich.block.Visible {
		return false
	}
	caret := rich.input.Caret()
	inside := locator.VisibleToSourceUpstream(i, byteOffsetOfRune(rich.block.Visible, caret))
	outside := inside
	// Inner spans follow their parents. Cross only contiguous closing markers,
	// including the hidden destination of a link, never the next opening.
	for j := len(spans) - 1; j >= 0; j-- {
		in := spans[j]
		if in.Kind == "link" && typed != "" {
			continue
		}
		if in.MarkerClose.Start == outside && in.MarkerClose.End <= rich.block.End && in.Kind != "image" {
			if outside == inside && typed != "" {
				marker := rich.source[inside:in.MarkerClose.End]
				if len(marker) == 0 || typed != marker && typed != marker[:1] {
					return false
				}
			}
			outside = in.MarkerClose.End
		}
	}
	if outside <= inside {
		return false
	}
	rich.remainingCloser = ""
	if typed != "" {
		rich.remainingCloser = rich.source[inside+len(typed) : outside]
	}
	rich.caretState.inlineExit, rich.caretState.exitCaret = outside, caret
	rich.caretState.exitByEnd = false
	rich.caretState.upstream = false
	return true
}

func (state *model) moveRichHorizontalBoundary(key gfx.Key) (gfx.EventResult, bool) {
	rich := &state.rich
	if !rich.active || rich.input == nil || state.rich.richComposing() || rich.revealState.active != nil || rich.revealState.live != nil {
		return gfx.EventResult{}, false
	}
	sel := rich.input.Selection()
	if sel.Start != sel.End {
		return gfx.EventResult{}, false
	}
	switch key {
	case gfx.KeyLeft:
		if rich.atInlineExit() {
			rich.caretState.inlineExit = 0
			if rich.caretState.exitByEnd {
				rich.caretState.exitByEnd = false
				return gfx.EventResult{}, false
			}
			rich.caretState.upstream = true
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
		}
		if sel.Start == 0 && rich.index > 0 {
			return state.enterRenderedBlock(rich.index-1, true), true
		}
	case gfx.KeyRight:
		if exitInline(state, "") {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}, true
		}
		if sel.Start == rich.input.RuneCount() {
			nextIndex := rich.index
			if !state.virtualParagraphNeedsPlaceholder() {
				nextIndex++
			}
			if nextIndex < len(state.parsed.Blocks) {
				return state.enterRenderedBlock(nextIndex, false), true
			}
		}
	}
	return gfx.EventResult{}, false
}

func horizontalMoveKey(cmd vivaapp.TextCommand) (gfx.Key, bool) {
	switch cmd {
	case vivaapp.TextMoveLeft:
		return gfx.KeyLeft, true
	case vivaapp.TextMoveRight:
		return gfx.KeyRight, true
	default:
		return 0, false
	}
}

func (state *model) handleRichHorizontalTextCommand(cmd vivaapp.TextCommand) (vivaapp.TextState, bool) {
	key, ok := horizontalMoveKey(cmd)
	if !ok {
		return vivaapp.TextState{}, false
	}
	res, handled := state.moveRichHorizontalBoundary(key)
	if !handled {
		return vivaapp.TextState{}, false
	}
	state.focusRequest = res.Focus
	state.invalidator.Invalidate()
	if res.Focus != richInputID || state.rich.input == nil {
		return vivaapp.TextState{Redraw: true}, true
	}
	next := renderedInputState(state.rich.input)
	next.Redraw = true
	return next, true
}

func (state *model) handleCodeBlockHorizontalTextCommand(cmd vivaapp.TextCommand) (vivaapp.TextState, bool) {
	key, ok := horizontalMoveKey(cmd)
	if !ok || !state.codeBlock.active || state.codeBlock.input == nil || state.codeBlock.codeBlockComposing() {
		return vivaapp.TextState{}, false
	}
	res := state.moveCodeBlockBoundary(gfx.KeyEvent{Key: key})
	if !res.Handled {
		return vivaapp.TextState{}, false
	}
	state.focusRequest = res.Focus
	state.invalidator.Invalidate()
	if res.Focus != codeInputID || state.codeBlock.input == nil {
		return vivaapp.TextState{Redraw: true}, true
	}
	next := renderedInputState(state.codeBlock.input)
	next.Redraw = true
	return next, true
}

func (state *model) handleTableHorizontalTextCommand(cmd vivaapp.TextCommand) (vivaapp.TextState, bool) {
	key, ok := horizontalMoveKey(cmd)
	if !ok || !state.table.active || state.table.input == nil || state.table.tableComposing() {
		return vivaapp.TextState{}, false
	}
	res := state.moveTableBoundary(gfx.KeyEvent{Key: key})
	if !res.Handled {
		return vivaapp.TextState{}, false
	}
	state.focusRequest = res.Focus
	state.invalidator.Invalidate()
	if res.Focus != tableInputID || state.table.input == nil {
		return vivaapp.TextState{Redraw: true}, true
	}
	next := renderedInputState(state.table.input)
	next.Redraw = true
	return next, true
}

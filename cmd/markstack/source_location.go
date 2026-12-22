package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

var (
	sourceLocationApplyID     = controlTree.ID(page, "source-location-apply")
	sourceLocationOpenID      = controlTree.ID(page, "source-location-open")
	sourceLocationCloseID     = controlTree.ID(page, "source-location-close")
	sourceLocationDiscardID   = controlTree.ID(page, "source-location-discard")
	sourceLocationCopyDraftID = controlTree.ID(page, "source-location-copy-draft")
	blockDrawerInputID        = controlTree.ID(page, "block-drawer-input")
	blockDrawerScrollID       = controlTree.ID(page, "block-drawer-scroll")
)

type sourceLocation struct {
	documentID           int
	source               string
	selection            markdownedit.Selection
	reason               string
	blockStart, blockEnd int
	editor               *text.Editor
	input                vivaapp.TextInput
	codeView             components.CodeEditor
	rect                 ui.Rect
	properties           *propertyEditor
	confirmDiscard       bool
	warning              string
}

func trimTrailingLineBreak(source string, start, end int) int {
	end = min(len(source), end)
	if end > start && source[end-1] == '\n' {
		end--
	}
	if end > start && source[end-1] == '\r' {
		end--
	}
	return max(start, end)
}

func lineStartPreservingBOM(source string, offset int) int {
	bs := strings.LastIndexByte(source[:offset], '\n') + 1
	if bs == 0 && offset >= 3 && strings.HasPrefix(source, "\xef\xbb\xbf") {
		return 3
	}
	return bs
}

func enclosingSourceDrawerBounds(source string, start, end int) (int, int) {
	if len(source) == 0 {
		return 0, 0
	}
	for _, b := range markdownedit.Parse([]byte(source)) {
		if b.Start <= start && b.End >= end && b.End > b.Start {
			bs := lineStartPreservingBOM(source, b.Start)
			return bs, trimTrailingLineBreak(source, bs, b.End)
		}
	}
	if end > start && end <= len(source) {
		atLineStart := start == 0 || source[start-1] == '\n' || (start == 3 && strings.HasPrefix(source, "\xef\xbb\xbf"))
		atLineEnd := end == len(source) || source[end-1] == '\n' || source[end] == '\n' || source[end] == '\r'
		if atLineStart && atLineEnd {
			return start, trimTrailingLineBreak(source, start, end)
		}
	}
	bs := lineStartPreservingBOM(source, start)
	be := len(source)
	if nl := strings.IndexByte(source[end:], '\n'); nl >= 0 {
		be = end + nl
	}
	return bs, trimTrailingLineBreak(source, bs, be)
}

func (state *model) revealSourceLocation(start, end int, reason string) {
	if existing := state.sourceLocation; existing != nil && existing.hasDraft() {
		existing.blockPendingExit(state)
		return
	}
	current := state.session.Current()
	if current == nil {
		return
	}
	source := current.Text()
	start = max(0, min(start, len(source)))
	end = max(start, min(end, len(source)))
	bs, be := enclosingSourceDrawerBounds(source, start, end)
	expandSectionRange(state, bs, be)
	snippet := strings.ReplaceAll(source[bs:be], "\r\n", "\n")
	ed := text.NewEditor(snippet)
	relStart := max(0, min(len(snippet), len(strings.ReplaceAll(source[bs:start], "\r\n", "\n"))))
	relEnd := max(relStart, min(len(snippet), len(strings.ReplaceAll(source[bs:end], "\r\n", "\n"))))
	ed.SetSelection(text.Range{
		Start: utf8.RuneCountInString(snippet[:relStart]),
		End:   utf8.RuneCountInString(snippet[:relEnd]),
	})
	if !(activeSurfaceController{state: state}).ActivateExclusive(surfaceSourceLocation) {
		return
	}
	loc := &sourceLocation{
		documentID: current.ID,
		source:     source,
		selection:  markdownedit.TextSelection(start, end),
		reason:     reason,
		blockStart: bs,
		blockEnd:   be,
		editor:     ed,
	}
	loc.input.Editor = ed
	state.sourceLocation = loc
	state.message = ""
	state.invalidator.Invalidate()
}

func (state *model) applyBlockSourceDrawer() bool {
	loc := state.sourceLocation
	cur := state.session.Current()
	if loc == nil || loc.editor == nil || cur == nil || cur.ReadOnly() || cur.ID != loc.documentID || cur.Text() != loc.source {
		return false
	}
	if _, composing := loc.editor.Composition(); composing {
		return false
	}
	if loc.properties != nil {
		return loc.applyProperties(state)
	}
	updated := loc.editor.CommittedString()
	if cur.Newline() == "\r\n" {
		updated = strings.ReplaceAll(strings.ReplaceAll(updated, "\r\n", "\n"), "\n", "\r\n")
	}
	if err := cur.EditRange(loc.blockStart, loc.blockEnd, updated); err != nil {
		state.message = err.Error()
		return false
	}
	state.sourceLocation = nil
	state.preview.layoutKey = previewLayoutKey{}
	state.focusRequest = renderedModeID
	state.invalidator.Invalidate()
	return true
}

// focusMarkdownSource is the common navigation boundary. It never changes the
// view mode, source bytes or the hidden source editor's selection.
func (state *model) focusMarkdownSource(start, end int, activate bool) bool {
	current := state.session.Current()
	if current == nil {
		return false
	}
	source := current.Text()
	if start < 0 || end < start || end > len(source) || !utf8.ValidString(source[:start]) || !utf8.ValidString(source[:end]) {
		return false
	}
	if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
		state.focusRequest = focus
		return false
	}
	if !state.flushCardDraft() {
		return false
	}
	// A draft may have committed a new revision. Do not navigate with stale offsets.
	if source != current.Text() {
		return false
	}
	expandSectionRange(state, start, end)
	defer state.invalidator.Invalidate()
	state.parseEditableMarkdown(source)
	locator := markdownedit.NewLocator([]byte(source))
	owner := locator.BlockAt(start)
	index := -1
	for i, r := range state.parsed.Blocks {
		if r.Start <= start && start < r.End || start == end && start == r.End {
			index = i
			break
		}
	}
	if index >= 0 {
		state.viewport.PendingAnchor = state.parsed.Blocks[index].Start
		if index < len(state.preview.blocks) {
			state.previewScroll = max(0, state.preview.blocks[index].top-8)
		}
	}
	state.sourceLocation = nil
	state.message = ""
	state.historyReveal = true
	if index >= 0 && owner >= 0 {
		block := locator.Blocks[owner]
		a, b := locator.SourceToVisible(owner, start), locator.SourceToVisible(owner, end)
		value := markdownview.Plain(&state.parsed, index)
		projected := a >= 0 && b >= a && b <= len(value) && value == block.Visible
		// Source markers, link destinations and entity spellings need a source
		// reveal even when there is a nearby visible caret.
		literal := projected && source[start:end] == value[a:b]
		if start == end && owner >= 0 {
			literal = literal && (locator.VisibleToSource(owner, a) == start || locator.VisibleToSourceUpstream(owner, a) == start)
		}
		if literal && !activate {
			return true
		}
		if activate && literal && block.Editable {
			result := state.activateRendered(index)
			if state.rich.active && state.rich.input != nil {
				state.rich.input.SetSelection(text.Range{Start: utf8.RuneCountInString(value[:a]), End: utf8.RuneCountInString(value[:b])})
				state.focusRequest = result.Focus
				return true
			}
		}
		if activate && state.parsed.Blocks[index].Kind == markdown.Code && block.Code.Editable && start >= block.Code.Start && end <= block.Code.End {
			result := state.activateCodeBlock(index)
			if state.codeBlock.active {
				a := utf8.RuneCountInString(strings.ReplaceAll(source[block.Code.Start:start], "\r\n", "\n"))
				b := utf8.RuneCountInString(strings.ReplaceAll(source[block.Code.Start:end], "\r\n", "\n"))
				state.codeBlock.input.SetSelection(text.Range{Start: a, End: b})
				state.focusRequest = result.Focus
				return true
			}
		}
		if activate && state.parsed.Blocks[index].Kind == markdown.Table {
			cellBase := 0
			for i := 0; i < index; i++ {
				r := &state.parsed.Blocks[i]
				if r.Kind == markdown.Table {
					cellBase += len(state.parsed.Cells(r))
				}
			}
			for c, cell := range block.Cells {
				if start >= cell.Start && end <= cell.End && cell.Editable {
					result := activateTableCell(state, cellBase+c)
					if state.table.active {
						state.table.input.SetSelection(text.Range{Start: utf8.RuneCountInString(cell.Visible[:markdownedit.CellVisibleOffset(source, cell, start)]), End: utf8.RuneCountInString(cell.Visible[:markdownedit.CellVisibleOffset(source, cell, end)])})
						state.focusRequest = result.Focus
						return true
					}
				}
			}
		}
	}
	state.revealSourceLocation(start, end, "此位置包含隐藏标记或只读语法，已展开原文")
	if state.mode == renderedMode {
		state.focusRequest = renderedModeID
	} else if state.mode == readMode {
		state.focusRequest = readModeID
	}
	return true
}

func (state *model) openSourceLocation() {
	location := state.sourceLocation
	current := state.session.Current()
	if location == nil || current == nil || current.ID != location.documentID || current.Text() != location.source || state.pendingCompositionFocus() != (gfx.ID{}) {
		return
	}
	if location.hasDraft() {
		location.blockPendingExit(state)
		return
	}
	a, b := location.selection.Range()
	state.cmdReg().setViewMode(editMode)
	current.Editor.SetSelection(text.Range{Start: utf8.RuneCountInString(location.source[:a]), End: utf8.RuneCountInString(location.source[:b])})
	state.sourceLocation = nil
	state.deferEditingFocus()
}

func (loc *sourceLocation) hasDraft() bool {
	if loc == nil || loc.editor == nil {
		return false
	}
	_, composing := loc.editor.Composition()
	return composing || strings.ReplaceAll(loc.source[loc.blockStart:loc.blockEnd], "\r\n", "\n") != loc.editor.CommittedString()
}

func (loc *sourceLocation) hasConflict(state *model) bool {
	if loc == nil {
		return false
	}
	cur := state.session.Current()
	return cur == nil || cur.ID != loc.documentID || cur.Text() != loc.source
}

func (loc *sourceLocation) blockPendingExit(state *model) {
	if loc == nil {
		return
	}
	if loc.properties != nil {
		loc.properties.warning = state.local("请先应用或放弃属性修改", "Apply or discard changes first")
		state.focusRequest = blockDrawerInputID
		state.invalidator.Invalidate()
		return
	}
	loc.confirmDiscard = true
	_, composing := false, false
	if loc.editor != nil {
		_, composing = loc.editor.Composition()
	}
	switch {
	case loc.hasConflict(state):
		loc.warning = state.local("原文已更改，已保留只读草稿（请复制草稿或点击「放弃修改」）", "Document changed; draft preserved read-only (copy or discard)")
	case composing:
		loc.warning = state.local("请先完成输入法组合，再应用或放弃源码修改", "Finish composition before applying or discarding source edits")
	default:
		loc.warning = state.local("存在未应用的局部源码草稿，请点击「应用修改」或「放弃修改」", "Unapplied source draft; click Apply or Discard")
	}
	state.message = loc.warning
	state.focusRequest = blockDrawerInputID
	state.invalidator.Invalidate()
}

func (loc *sourceLocation) closeDrawer(state *model) {
	if loc != nil && loc.properties != nil {
		loc.closeProperties(state)
		return
	}
	state.sourceLocation = nil
	switch state.mode {
	case readMode:
		state.focusRequest = readModeID
	case renderedMode:
		state.focusRequest = renderedModeID
	default:
		state.deferEditingFocus()
	}
	state.invalidator.Invalidate()
}

func (loc *sourceLocation) dismissDrawer(state *model) bool {
	if loc == nil {
		return true
	}
	if loc.properties != nil {
		return loc.dismissProperties(state)
	}
	if loc.hasDraft() {
		loc.blockPendingExit(state)
		return false
	}
	loc.closeDrawer(state)
	return true
}

func (loc *sourceLocation) clearIfClean(slot **sourceLocation) bool {
	if loc == nil {
		return true
	}
	if loc.hasDraft() {
		return false
	}
	if slot != nil && *slot == loc {
		*slot = nil
	}
	return true
}

func (loc *sourceLocation) copyDraft(state *model) {
	if loc == nil || loc.editor == nil {
		return
	}
	if err := vivaapp.SetClipboardText(loc.editor.CommittedString()); err != nil {
		state.message = err.Error()
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	msg := state.local("已复制源码草稿到剪贴板", "Copied source draft to clipboard")
	state.message = msg
	state.showToast(msg, msg)
}

func (loc *sourceLocation) resolveAnchor(state *model, canvas *gfx.Canvas, bounds ui.Rect) (anchorTop, anchorBottom float32, ok bool) {
	if loc == nil || loc.hasConflict(state) {
		return 0, 0, false
	}
	if state.mode != renderedMode && state.mode != readMode {
		return 0, 0, false
	}
	if len(state.parsed.Blocks) == 0 || len(state.preview.blocks) != len(state.parsed.Blocks) || state.preview.source != loc.source {
		return 0, 0, false
	}
	firstIdx, lastIdx := -1, -1
	for i, b := range state.parsed.Blocks {
		overlaps := (b.Start < loc.blockEnd && b.End > loc.blockStart) ||
			(loc.blockStart == loc.blockEnd && b.Start <= loc.blockStart && loc.blockStart <= b.End)
		if overlaps {
			if firstIdx < 0 {
				firstIdx = i
			}
			lastIdx = i
		}
	}
	if firstIdx < 0 {
		return 0, 0, false
	}
	hasFolded, hasLazy := false, false
	for i := firstIdx; i <= lastIdx; i++ {
		if state.preview.blocks[i].folded {
			hasFolded = true
		}
		if state.preview.blocks[i].lazyPending {
			hasLazy = true
		}
	}
	if hasFolded {
		if expandSectionRange(state, loc.blockStart, loc.blockEnd) {
			state.invalidator.Invalidate()
		}
	}
	if hasLazy && canvas != nil {
		state.preview.ensureRangeLaidOut(canvas, firstIdx, lastIdx)
	}
	for i := firstIdx; i <= lastIdx; i++ {
		if state.preview.blocks[i].folded || state.preview.blocks[i].lazyPending {
			return 0, 0, false
		}
	}
	rect := state.previewRect
	if rect.Width <= 0 || rect.Height <= 0 {
		rect = bounds
	}
	baseY := rect.Y + previewTopInset - state.previewScroll + state.preview.topOffset
	first := state.preview.blocks[firstIdx]
	last := state.preview.blocks[lastIdx]
	return baseY + first.top, baseY + last.top + last.height, true
}

// paintSourceLocation renders an in-place editable Block Source Drawer right inside
// the live canvas so users can tweak raw HTML or complex syntax without mode-switching.
func (state *model) paintSourceLocation(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	location := state.sourceLocation
	current := state.session.Current()
	if location == nil {
		return
	}
	if location.properties != nil {
		return
	}
	if state.settingsOpen || state.panels.presentation.open || state.panels.manuscriptBinder.open || state.panels.vaultGraph.open || state.panels.vaultHealth.open {
		location.rect = ui.Rect{}
		return
	}
	conflict := location.hasConflict(state)
	hasDraft := location.hasDraft()
	if (conflict || state.mode == editMode) && !hasDraft {
		state.sourceLocation = nil
		return
	}
	if conflict {
		location.warning = state.local("原文已更改，已保留只读草稿（请复制草稿或点击「放弃修改」）", "Document changed; draft preserved read-only (copy or discard)")
	}
	val := ""
	composing := false
	if location.editor != nil {
		val = location.editor.String()
		_, composing = location.editor.Composition()
	}

	minTop := bounds.Y + 8
	maxBottom := bounds.Y + bounds.Height - 8
	availH := max(116, maxBottom-minTop)
	headerH := float32(30)
	warningH := float32(0)
	if location.warning != "" {
		warningH = 20
	}
	footerH := float32(36)
	chromeH := headerH + warningH + footerH + 10

	estWrapped := max(1, (utf8.RuneCountInString(val)+34)/35)
	lineCount := min(10, max(3, max(strings.Count(val, "\n")+1, estWrapped)))
	desiredEditorH := float32(lineCount)*21 + 14
	maxPanelH := min(availH, max(168, availH*0.62))
	editorH := max(48, min(desiredEditorH, maxPanelH-chromeH))
	height := min(availH, editorH+chromeH)
	editorH = max(44, height-chromeH)

	panelW := max(0, bounds.Width-28)
	panelX := bounds.X + 14
	panelY := max(minTop, maxBottom-height)
	if anchorTop, anchorBottom, ok := location.resolveAnchor(state, canvas, bounds); ok {
		const gap = float32(8)
		belowY := anchorBottom + gap
		aboveY := anchorTop - gap - height
		switch {
		case belowY >= minTop && belowY+height <= maxBottom:
			panelY = belowY
		case aboveY >= minTop && aboveY+height <= maxBottom:
			panelY = aboveY
		case anchorBottom < minTop:
			panelY = minTop
		case anchorTop > maxBottom:
			panelY = max(minTop, maxBottom-height)
		default:
			spaceBelow := maxBottom - anchorBottom
			spaceAbove := anchorTop - minTop
			if spaceBelow >= spaceAbove {
				panelY = max(minTop, min(belowY, maxBottom-height))
			} else {
				panelY = max(minTop, min(aboveY, maxBottom-height))
			}
		}
	}

	panel := ui.Rect{X: panelX, Y: panelY, Width: panelW, Height: height}
	location.rect = panel
	canvas.PushLayer(layerSourceDrawer)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, panel)
	title := state.local("原位局部源码抽屉 · ", "In-Place Block Source · ") + location.reason
	canvas.Label(ellipsizeWeight(canvas, title, max(0, panel.Width-28), palette.textSize(12), gfx.WeightMedium), ui.Rect{X: panel.X + 14, Y: panel.Y + 8, Width: max(0, panel.Width-28), Height: 22}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.inkSecondary})

	readOnlyDoc := current == nil || current.ReadOnly()
	if location.editor != nil && (!readOnlyDoc || hasDraft) {
		edRect := ui.Rect{X: panel.X + 12, Y: panel.Y + headerH + 2, Width: max(40, panel.Width-24), Height: editorH}
		location.paintInput(state, canvas, palette, edRect, val, conflict || readOnlyDoc)
	}
	if location.warning != "" {
		warnY := panel.Y + headerH + 4 + editorH
		canvas.Label(ellipsize(canvas, location.warning, max(0, panel.Width-28), palette.textSize(11)), ui.Rect{X: panel.X + 14, Y: warnY, Width: max(0, panel.Width-28), Height: 18}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.warning})
	}

	footerY := panel.Y + height - 34
	closeW := float32(54)
	closeX := panel.X + panel.Width - closeW - 14
	cursorX := panel.X + 14
	if location.editor != nil && !readOnlyDoc {
		changed := strings.ReplaceAll(location.source[location.blockStart:location.blockEnd], "\r\n", "\n") != location.editor.CommittedString()
		applyW := float32(84)
		paintStyledButton(canvas, sourceLocationApplyID, state.local("应用修改", "Apply"), state.local("将局部源码修改写回当前块", "Apply block source edit"), gfx.Icon{}, ui.Rect{X: cursorX, Y: footerY, Width: applyW, Height: 26}, btnPrimary, false, !changed || composing || conflict, palette, func() {
			state.applyBlockSourceDrawer()
		})
		cursorX += applyW + 8
	}
	if conflict && location.editor != nil {
		copyW := float32(84)
		paintStyledButton(canvas, sourceLocationCopyDraftID, state.local("复制草稿", "Copy Draft"), state.local("复制当前源码草稿", "Copy current source draft"), gfx.Icon{}, ui.Rect{X: cursorX, Y: footerY, Width: copyW, Height: 26}, btnSecondary, false, false, palette, func() {
			location.copyDraft(state)
		})
		cursorX += copyW + 8
	}
	if hasDraft || location.confirmDiscard || conflict {
		discardW := float32(84)
		paintStyledButton(canvas, sourceLocationDiscardID, state.local("放弃修改", "Discard changes"), state.local("放弃未应用的局部源码修改", "Discard unapplied block source draft"), gfx.Icon{}, ui.Rect{X: cursorX, Y: footerY, Width: discardW, Height: 26}, btnDangerSubtle, false, composing, palette, func() {
			location.closeDrawer(state)
		})
		cursorX += discardW + 8
	}
	if availOpen := closeX - cursorX - 8; availOpen >= 68 && !conflict {
		openLabel := state.local("在源码模式中打开此位置", "Open this location in source mode")
		openW := min(float32(180), availOpen)
		if openW < 136 {
			openLabel = state.local("源码模式", "Source Mode")
		}
		paintStyledButton(canvas, sourceLocationOpenID, openLabel, "", gfx.Icon{}, ui.Rect{X: cursorX, Y: footerY, Width: openW, Height: 26}, btnSecondary, false, hasDraft, palette, state.openSourceLocation)
	}
	paintStyledButton(canvas, sourceLocationCloseID, state.local("关闭", "Close"), "", gfx.Icon{}, ui.Rect{X: closeX, Y: footerY, Width: closeW, Height: 26}, btnGhost, false, false, palette, func() {
		location.dismissDrawer(state)
	})
}

func (location *sourceLocation) paintInput(state *model, canvas *gfx.Canvas, palette colors, edRect ui.Rect, val string, readOnly bool) {
	canvas.RoundedBorder(edRect, radiusSM, 1, palette.borderControl, palette.background)
	theme, _ := state.look()
	theme.Border = palette.background
	theme.Ring = palette.accent
	theme.Selection = palette.accent.WithAlpha(0.25)
	theme.Metrics.FontSizeM = 13
	sel := location.editor.Selection()
	focused := canvas.Focused() == blockDrawerInputID
	snap := components.CodeEditorSnapshot{
		ID:             blockDrawerInputID,
		ScrollbarID:    blockDrawerScrollID,
		Label:          state.local("局部源码编辑", "Edit block source"),
		Value:          val,
		Language:       "markdown",
		Wrap:           true,
		FontSize:       13,
		ReadOnly:       readOnly,
		Focused:        focused,
		ShowCaret:      focused,
		SelectionStart: byteOffsetOfRune(val, sel.Start),
		SelectionEnd:   byteOffsetOfRune(val, sel.End),
		Caret:          byteOffsetOfRune(val, location.editor.Caret()),
		Highlight: func(_ string, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
			return markdownSourceRuns(line, palette, runs)
		},
	}
	if marked, composing := location.editor.Composition(); composing {
		snap.CompositionStart = byteOffsetOfRune(val, marked.Start)
		snap.CompositionEnd = byteOffsetOfRune(val, marked.End)
	}
	location.codeView.Paint(canvas, theme, edRect.Inset(gfx.All(4)), snap)
}

// projectedRange derives highlighting from source overlap, including read-only
// blocks and cards. first/last offsets remain pointer hit-test caches only.
func (selection *renderedSelection) projectedRange(index, length int) (int, int, bool) {
	if selection.tableText != nil && index == selection.first && selection.first == selection.last {
		return min(selection.firstOffset, length), min(selection.lastOffset, length), true
	}
	if selection.locator == nil || index < 0 || index >= len(selection.projection) {
		return 0, 0, false
	}
	span := selection.projection[index]
	a, b := selection.sourceSelection.Range()
	if b <= span.Start || a >= span.End {
		return 0, 0, false
	}
	block := selection.locator.BlockAt(span.Start)
	if block < 0 {
		return 0, length, true
	}
	base := selection.locator.SourceToVisible(block, span.Start)
	from, to := 0, length
	if a > span.Start {
		from = selection.locator.SourceToVisible(block, a) - base
	}
	if b < span.End {
		to = selection.locator.SourceToVisible(block, b) - base
	}
	return max(0, min(from, length)), max(0, min(to, length)), true
}

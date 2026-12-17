package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/markdownedit"
)

var (
	sourceLocationApplyID = controlTree.ID(page, "source-location-apply")
	sourceLocationOpenID  = controlTree.ID(page, "source-location-open")
	sourceLocationCloseID = controlTree.ID(page, "source-location-close")
	blockDrawerInputID    = controlTree.ID(page, "block-drawer-input")
	blockDrawerScrollID   = controlTree.ID(page, "block-drawer-scroll")
)

type sourceLocation struct {
	documentID           int
	source               string
	selection            markdownedit.Selection
	reason               string
	blockStart, blockEnd int
	editor               *text.Editor
	input                app.TextInput
	codeView             components.CodeEditor
	rect                 ui.Rect
	properties           *propertyEditor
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
	current := state.session.Current()
	if current == nil {
		return
	}
	source := current.Text()
	start = max(0, min(start, len(source)))
	end = max(start, min(end, len(source)))
	bs, be := enclosingSourceDrawerBounds(source, start, end)
	snippet := strings.ReplaceAll(source[bs:be], "\r\n", "\n")
	ed := text.NewEditor(snippet)
	relStart := max(0, min(len(snippet), len(strings.ReplaceAll(source[bs:start], "\r\n", "\n"))))
	relEnd := max(relStart, min(len(snippet), len(strings.ReplaceAll(source[bs:end], "\r\n", "\n"))))
	ed.SetSelection(text.Range{
		Start: utf8.RuneCountInString(snippet[:relStart]),
		End:   utf8.RuneCountInString(snippet[:relEnd]),
	})
	state.deactivateRenderedView(current)
	state.table, state.codeBlock = tableEditor{}, codeBlockEditor{}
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
		state.pendingAnchor = state.parsed.Blocks[index].Start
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
		value := renderedPlain(&state.parsed, index)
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
	a, b := location.selection.Range()
	state.cmdReg().setViewMode(editMode)
	current.Editor.SetSelection(text.Range{Start: utf8.RuneCountInString(location.source[:a]), End: utf8.RuneCountInString(location.source[:b])})
	state.sourceLocation = nil
	state.deferEditingFocus()
}

func (loc *sourceLocation) hasDraft() bool {
	if loc.editor == nil {
		return false
	}
	_, composing := loc.editor.Composition()
	return composing || strings.ReplaceAll(loc.source[loc.blockStart:loc.blockEnd], "\r\n", "\n") != loc.editor.CommittedString()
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
	if current == nil || location.documentID != current.ID || location.source != current.Text() || state.mode == editMode {
		state.sourceLocation = nil
		return
	}
	val := ""
	if location.editor != nil {
		val = location.editor.String()
	}
	estWrapped := max(1, (utf8.RuneCountInString(val)+34)/35)
	lineCount := min(10, max(3, max(strings.Count(val, "\n")+1, estWrapped)))
	editorH := float32(lineCount)*21 + 14
	height := editorH + 78
	panel := ui.Rect{X: bounds.X + 14, Y: max(bounds.Y+42, bounds.Y+bounds.Height-height-14), Width: max(0, bounds.Width-28), Height: height}
	location.rect = panel
	canvas.PushLayer(layerSourceDrawer)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, panel)
	title := state.local("原位局部源码抽屉 · ", "In-Place Block Source · ") + location.reason
	canvas.Label(ellipsizeWeight(canvas, title, panel.Width-28, palette.textSize(12), gfx.WeightMedium), ui.Rect{X: panel.X + 14, Y: panel.Y + 8, Width: panel.Width - 28, Height: 22}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.inkSecondary})

	if location.editor != nil && !current.ReadOnly() {
		edRect := ui.Rect{X: panel.X + 12, Y: panel.Y + 32, Width: max(40, panel.Width-24), Height: editorH}
		location.paintInput(state, canvas, palette, edRect, val)
	}

	footerY := panel.Y + height - 34
	if location.editor != nil && !current.ReadOnly() {
		changed := strings.ReplaceAll(location.source[location.blockStart:location.blockEnd], "\r\n", "\n") != location.editor.CommittedString()
		paintStyledButton(canvas, sourceLocationApplyID, state.local("应用修改", "Apply"), state.local("将局部源码修改写回当前块", "Apply block source edit"), gfx.Icon{}, ui.Rect{X: panel.X + 14, Y: footerY, Width: 88, Height: 26}, btnPrimary, false, !changed, palette, func() {
			state.applyBlockSourceDrawer()
		})
		paintStyledButton(canvas, sourceLocationOpenID, state.local("在源码模式中打开此位置", "Open this location in source mode"), "", gfx.Icon{}, ui.Rect{X: panel.X + 110, Y: footerY, Width: 184, Height: 26}, btnSecondary, false, false, palette, state.openSourceLocation)
	} else {
		paintStyledButton(canvas, sourceLocationOpenID, state.local("在源码模式中打开此位置", "Open this location in source mode"), "", gfx.Icon{}, ui.Rect{X: panel.X + 14, Y: footerY, Width: 184, Height: 26}, btnSecondary, false, false, palette, state.openSourceLocation)
	}
	paintStyledButton(canvas, sourceLocationCloseID, state.local("关闭", "Close"), "", gfx.Icon{}, ui.Rect{X: panel.X + panel.Width - 68, Y: footerY, Width: 54, Height: 26}, btnGhost, false, false, palette, func() { state.sourceLocation = nil })
}

func (location *sourceLocation) paintInput(state *model, canvas *gfx.Canvas, palette colors, edRect ui.Rect, val string) {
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

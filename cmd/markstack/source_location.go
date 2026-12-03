package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/markdownedit"
)

var sourceLocationOpenID = controlTree.ID(page, "source-location-open")
var sourceLocationCloseID = controlTree.ID(page, "source-location-close")

type sourceLocation struct {
	documentID int
	source     string
	selection  markdownedit.Selection
	reason     string
}

func (state *model) revealSourceLocation(start, end int, reason string) {
	current := state.session.Current()
	if current == nil {
		return
	}
	source := current.Text()
	start = max(0, min(start, len(source)))
	end = max(start, min(end, len(source)))
	state.deactivateRenderedView(current)
	state.table, state.codeBlock = tableEditor{}, codeBlockEditor{}
	state.sourceLocation = &sourceLocation{current.ID, source, markdownedit.TextSelection(start, end), reason}
	state.message = ""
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
					result := state.activateTableCell(cellBase + c)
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
	state.setViewMode(editMode)
	current.Editor.SetSelection(text.Range{Start: utf8.RuneCountInString(location.source[:a]), End: utf8.RuneCountInString(location.source[:b])})
	state.sourceLocation = nil
	state.deferEditingFocus()
}

// A source reveal is a read-only inspection surface. Editing is still explicit
// through the existing Source mode, so unimplemented command semantics cannot
// accidentally mutate a hidden block.
func (state *model) paintSourceLocation(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	location := state.sourceLocation
	current := state.session.Current()
	if location == nil {
		return
	}
	if current == nil || location.documentID != current.ID || location.source != current.Text() || state.mode == editMode {
		state.sourceLocation = nil
		return
	}
	a, b := location.selection.Range()
	start := strings.LastIndexByte(location.source[:a], '\n') + 1
	snippet := location.source[start:]
	lines := strings.SplitN(snippet, "\n", 7)
	if len(lines) > 6 {
		lines = lines[:6]
	}
	height := float32(74 + len(lines)*22)
	panel := ui.Rect{X: bounds.X + 14, Y: max(bounds.Y+42, bounds.Y+bounds.Height-height-14), Width: max(0, bounds.Width-28), Height: height}
	canvas.PushLayer(7)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, panel)
	canvas.Label(location.reason, ui.Rect{X: panel.X + 14, Y: panel.Y + 8, Width: panel.Width - 28, Height: 22}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.inkSecondary})
	canvas.Clip(panel)
	offset := start
	for i, line := range lines {
		rawLength := len(line) + 1
		line = strings.TrimSuffix(line, "\r")
		row := ui.Rect{X: panel.X + 14, Y: panel.Y + 34 + float32(i)*22, Width: panel.Width - 28, Height: 22}
		lineOffset := offset
		// Keep a match deep inside a long line visible in the inspection surface.
		if i == 0 && a > offset {
			left := a - offset
			cut := max(0, left-256)
			for cut < len(line) && !utf8.RuneStart(line[cut]) {
				cut++
			}
			line, lineOffset, left = line[cut:], lineOffset+cut, left-cut
			for left > 0 && canvas.TextWidth(line[:left], 13) > row.Width/3 {
				_, size := utf8.DecodeRuneInString(line)
				line = line[size:]
				lineOffset += size
				left -= size
			}
		}
		if len(line) > 512 {
			cut := 512
			for cut > 0 && !utf8.RuneStart(line[cut]) {
				cut--
			}
			line = line[:cut]
		}
		from, to := max(a, lineOffset)-lineOffset, min(b, lineOffset+len(line))-lineOffset
		if from >= 0 && to >= from && to <= len(line) && utf8.ValidString(line[:from]) && utf8.ValidString(line[:to]) {
			x := canvas.TextWidth(line[:from], 13)
			w := canvas.TextWidth(line[from:to], 13)
			color := palette.accent
			color.Alpha = 0.25
			canvas.Rounded(ui.Rect{X: row.X + x, Y: row.Y + 2, Width: max(w, 2), Height: 18}, 3, color)
		}
		canvas.Label(line, row, gfx.TextStyle{Size: 13, Color: palette.ink})
		offset += rawLength
	}
	canvas.Unclip()
	paintStyledButton(canvas, sourceLocationOpenID, "在源码模式中打开此位置", "", gfx.Icon{}, ui.Rect{X: panel.X + 14, Y: panel.Y + height - 34, Width: 184, Height: 26}, btnSecondary, false, false, palette, state.openSourceLocation)
	paintStyledButton(canvas, sourceLocationCloseID, "关闭", "", gfx.Icon{}, ui.Rect{X: panel.X + panel.Width - 68, Y: panel.Y + height - 34, Width: 54, Height: 26}, btnGhost, false, false, palette, func() { state.sourceLocation = nil })
}

// projectedRange derives highlighting from source overlap, including read-only
// blocks and cards. first/last offsets remain pointer hit-test caches only.
func (selection *renderedSelection) projectedRange(index, length int) (int, int, bool) {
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

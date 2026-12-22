package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) statusCaret(target gfx.ID) (line, column int) {
	current := state.session.Current()
	editor := state.fileMenuEditor(target)
	if editor == nil && state.mode == renderedMode {
		for _, id := range []gfx.ID{codeInputID, tableInputID, richInputID} {
			if editor = state.fileMenuEditor(id); editor != nil {
				target = id
				break
			}
		}
	}
	source := current.CommittedText()
	state.stats.Update(source)
	offset := 0
	if editor != nil && editor != editoradapter.Native(current.Editor) {
		visibleOffset := byteOffsetOfRune(editor.CommittedString(), committedCaret(editor))
		switch target {
		case richInputID:
			if state.rich.source == source {
				if state.virtualParagraphNeedsPlaceholder() {
					offset = state.rich.virtualBlock.start
				} else {
					offset = state.rich.block.CaretSourceOffsetIn(source, visibleOffset)
				}
			}
		case codeInputID:
			if state.codeBlock.source == source {
				body := state.codeBlock.block.Code
				offset = body.Start + normalizedCodeByte(source[body.Start:body.End], visibleOffset)
			}
		case tableInputID:
			if state.table.source == source {
				offset = markdownedit.CellSourceOffset(source, state.table.cell, visibleOffset)
			}
		}
	} else {
		offset = min(len(source), current.Editor.ByteOffset(committedCaret(editoradapter.Native(current.Editor))))
	}
	return state.stats.CaretLocation(offset)
}

func committedCaret(editor *text.Editor) int {
	if marked, composing := editor.Composition(); composing {
		return marked.Start
	}
	return editor.Caret()
}

func normalizedCodeByte(raw string, visibleOffset int) int {
	position := 0
	for visibleOffset > 0 {
		newline := strings.Index(raw[position:], "\r\n")
		if newline < 0 || visibleOffset <= newline {
			return min(len(raw), position+visibleOffset)
		}
		position += newline + 2
		visibleOffset -= newline + 1
	}
	return position
}

func (state *model) statusDocumentStats(showSelection bool) string {
	current := state.session.Current()
	stats := &state.stats
	stats.Update(current.CommittedText())
	if showSelection {
		if selected := state.selectedWordCount(stats); selected >= 0 {
			return fmt.Sprintf(state.local("选中 %d / %d 字", "Sel %d / %d words"), selected, stats.WordCount)
		}
	}
	return fmt.Sprintf(state.local("%d 字", "%d words"), stats.WordCount)
}

func (state *model) statisticsLabel() string {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return ""
	}
	stats := &state.stats
	stats.Update(current.CommittedText())
	if stats.WordsStale && state.chrome.statsOpen {
		stats.Source = ""
		stats.Update(current.CommittedText())
	}
	words := fmt.Sprintf("%d 字", stats.WordCount)
	if selected := state.selectedWordCount(stats); selected >= 0 {
		words = fmt.Sprintf("选中 %d / %s", selected, words)
	}
	reading := "0 分钟"
	if stats.WordCount > 0 {
		if editorcore.ReadingDuration(stats.Cjk, stats.WordCount-stats.Cjk) < 1 {
			reading = "<1 分钟"
		} else {
			reading = fmt.Sprintf("约 %d 分钟", editorcore.ReadingMinutes(stats.Cjk, stats.WordCount-stats.Cjk))
		}
	}
	return fmt.Sprintf("%s  ·  %d 字符  ·  %d 行  ·  %s", words, stats.Characters, stats.Lines, reading)
}

func (state *model) selectedWordCount(stats *editorcore.DocumentStats) int {
	current := state.session.Current()
	selected := -1
	if state.mode == renderedMode {
		var editor *text.Editor
		switch {
		case state.selection.active:
			startByte, endByte := state.selection.sourceSelection.Range()
			if state.selection.tableText == nil && current != nil &&
				state.selection.documentID == current.ID &&
				state.selection.source == current.CommittedText() &&
				startByte >= 0 && startByte < endByte && endByte <= len(state.selection.source) {
				if stats.Source != state.selection.source {
					stats.Update(state.selection.source)
				}
				selected = stats.Selected(startByte, endByte)
			} else {
				state.selectionStats.Update(state.selection.visible)
				selected = state.selectionStats.WordCount
			}
		case state.codeBlock.active:
			editor = state.codeBlock.input
		case state.table.active:
			editor = state.table.input
		case state.rich.active:
			editor = state.rich.input
		}
		if editor != nil && !editor.CompositionActive() {
			selection := editor.Selection()
			if selection.Start < selection.End {
				state.selectionStats.Update(editor.CommittedString())
				selected = state.selectionStats.Selected(state.selectionStats.ByteAt(selection.Start), state.selectionStats.ByteAt(selection.End))
			}
		}
	} else if state.mode != readMode && !current.Composing() {
		selection := current.Editor.Selection()
		if selection.Start < selection.End {
			startByte := current.Editor.ByteOffset(selection.Start)
			endByte := current.Editor.ByteOffset(selection.End)
			selected = stats.Selected(startByte, endByte)
		}
	}
	return selected
}

// paintDocInfoCard renders the elevated Document Info & Statistics card
// lifted 8px above the footer so it never covers the footer trigger.
func paintDocInfoCard(state *model, canvas *gfx.Canvas, palette colors, viewport ui.Rect, statusHeight float32) {
	if !state.chrome.statsOpen {
		return
	}
	current := state.session.Current()
	if current == nil {
		state.chrome.statsOpen = false
		return
	}
	source := current.CommittedText()
	stats := &state.stats
	nonSpaceChars, paragraphs := stats.EnsureDocInfo(source)
	proseWords := stats.DocInfoProseWords
	dailyNet := session.ObserveDailyProgress(state.settingsStore, current, proseWords, state.aux.currentDailyClock())
	local := state.local
	reading := local("0 分钟", "0 min")
	if stats.WordCount > 0 {
		if editorcore.ReadingDuration(stats.Cjk, stats.WordCount-stats.Cjk) < 1 {
			reading = local("< 1 分钟", "< 1 min")
		} else {
			mins := editorcore.ReadingMinutes(stats.Cjk, stats.WordCount-stats.Cjk)
			reading = fmt.Sprintf(local("约 %d 分钟", "~%d min"), mins)
		}
	}
	encoding := documentEncodingLabel(current)
	eol := "LF"
	if current.Newline() == "\r\n" {
		eol = "CRLF"
	}
	selected := state.selectedWordCount(stats)

	type infoRow struct{ label, value string }
	rows := []infoRow{
		{local("总字数", "Words"), strconv.Itoa(stats.WordCount)},
		{local("净字数", "Net words"), strconv.Itoa(proseWords)},
		{local("今日净增", "Today's net"), session.FormatSignedWordDelta(dailyNet)},
		{local("中文字数", "CJK characters"), strconv.Itoa(stats.Cjk)},
		{local("字符数", "Characters"), strconv.Itoa(stats.Characters)},
		{local("不含空白", "No spaces"), strconv.Itoa(nonSpaceChars)},
		{local("段落 / 行", "Paragraphs / Lines"), fmt.Sprintf("%d / %d", paragraphs, stats.Lines)},
		{local("预计阅读", "Reading time"), reading},
		{local("编码", "Encoding"), encoding},
		{local("换行符", "Line ending"), eol},
	}
	if selected >= 0 {
		rows = append([]infoRow{{local("已选中字数", "Selected words"), strconv.Itoa(selected)}}, rows...)
	}

	width := min(palette.scaled(268), max(220, viewport.Width-16))
	const pad = float32(13)
	goalSectionH := float32(90)
	if state.labEnabled(labFocusTimer) {
		goalSectionH = 120
	}
	fixedH := 44 + goalSectionH + documentEncodingControlsHeight
	rowH := max(float32(17), min(float32(23), (viewport.Height-statusHeight-16-fixedH)/float32(len(rows))))
	height := float32(len(rows))*rowH + fixedH
	anchor := state.chrome.statsAnchor
	footerTop := viewport.Height - statusHeight
	if statusHeight <= 0 && anchor.Y > 0 {
		footerTop = anchor.Y
	}
	x := max(8, min(anchor.X+anchor.Width-width, viewport.Width-width-12))
	y := max(8, footerTop-height-8)
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}

	canvas.PushLayer(layerDropdownMenu)
	defer canvas.PopLayer()
	canvas.HitWithOptions(statusStatsBackdropID, viewport, local("关闭统计浮层", "Close document info"), gfx.HitOptions{
		Role:          gfx.RoleButton,
		Backdrop:      true,
		PassSecondary: true,
		SkipFocus:     true,
	})
	if canvas.Clicked(statusStatsBackdropID) {
		state.chrome.statsOpen = false
		state.focusRequest = statusStatsID
		return
	}
	paintPopoverSurface(canvas, palette, box)

	// Header with title and subtle EOL · Encoding badge
	badgeText := eol + " · " + encoding
	badgeFont := palette.textSize(10)
	badgeW := canvas.TextWidthWeight(badgeText, badgeFont, gfx.WeightMedium) + 12
	badgeRect := ui.Rect{X: box.X + width - pad - badgeW, Y: box.Y + 10, Width: badgeW, Height: 18}
	canvas.RoundedBorder(badgeRect, 4.5, 1, palette.border, palette.well.WithAlpha(0.65))
	canvas.LabelCenter(badgeText, badgeRect, gfx.TextStyle{Size: badgeFont, Weight: gfx.WeightMedium, Color: palette.inkSecondary})

	titleW := max(40, badgeRect.X-(box.X+pad)-6)
	canvas.Label(ellipsizeWeight(canvas, local("文档统计", "Document Info"), titleW, palette.textSize(12), gfx.WeightSemibold), ui.Rect{X: box.X + pad, Y: box.Y + 9, Width: titleW, Height: 20}, gfx.TextStyle{
		Size:   palette.textSize(12),
		Weight: gfx.WeightSemibold,
		Color:  palette.ink,
	})
	canvas.Fill(ui.Rect{X: box.X + pad, Y: box.Y + 34, Width: width - 2*pad, Height: 1}, palette.border)

	rowFont := palette.textSize(11.5)
	for i, item := range rows {
		ry := box.Y + 39 + float32(i)*rowH
		vw := canvas.TextWidthWeight(item.value, rowFont, gfx.WeightMedium)
		valX := box.X + width - pad - vw - 1
		lblW := max(40, valX-(box.X+pad)-8)
		canvas.Label(ellipsize(canvas, item.label, lblW, rowFont), ui.Rect{X: box.X + pad, Y: ry, Width: lblW, Height: rowH}, gfx.TextStyle{
			Size:  rowFont,
			Color: palette.muted,
		})
		canvas.Label(item.value, ui.Rect{X: valX, Y: ry, Width: vw + 2, Height: rowH}, gfx.TextStyle{
			Size:   rowFont,
			Weight: gfx.WeightMedium,
			Color:  palette.ink,
		})
	}
	goalWords := stats.WordCount
	if state.preferences.WritingGoalMode == "daily" {
		goalWords = max(0, dailyNet)
	}
	state.paintWritingGoalSection(canvas, palette, ui.Rect{
		X:      box.X + pad,
		Y:      box.Y + 43 + float32(len(rows))*rowH,
		Width:  width - 2*pad,
		Height: goalSectionH - 8,
	}, goalWords)
	state.paintDocumentEncodingControls(canvas, palette, ui.Rect{X: box.X + pad, Y: box.Bottom() - documentEncodingControlsHeight, Width: width - 2*pad, Height: documentEncodingControlsHeight})
}

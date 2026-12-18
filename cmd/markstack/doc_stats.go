package main

import (
	"fmt"
	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/workspace"
)

const (
	statsStride                 = 256
	largeDocumentStatsThreshold = 256 << 10
)

type documentStats struct {
	source                 string
	characters, lines, cjk int
	wordCount              int
	wordsValid             bool
	offsetsValid           bool
	wordsStale             bool
	offsets                []int
	lineStarts             []int
	words                  []text.Range
}

func (stats *documentStats) update(source string) {
	stats.updateWithWords(source, true)
}

func (stats *documentStats) updateSummary(source string) {
	stats.updateWithWords(source, false)
}

func (stats *documentStats) ensureWords() {
	if stats.wordsValid {
		return
	}
	stats.scanWords()
}

func (stats *documentStats) ensureOffsets() {
	if stats.offsetsValid && len(stats.offsets) > 0 {
		return
	}
	stats.offsets = stats.offsets[:0]
	count := 0
	for offset := range stats.source {
		if count%statsStride == 0 {
			stats.offsets = append(stats.offsets, offset)
		}
		count++
	}
	stats.offsetsValid = true
}

func (stats *documentStats) applyLocalLineEdit(before, nextSource string, editStart, oldEnd, newEnd int) bool {
	if stats.lines == 0 || len(stats.lineStarts) == 0 || stats.source == "" || len(nextSource) < largeDocumentStatsThreshold || stats.source != before {
		return false
	}
	if editStart < 0 || oldEnd < editStart || oldEnd > len(stats.source) || newEnd < editStart || newEnd > len(nextSource) {
		return false
	}
	delta := newEnd - oldEnd
	if len(nextSource) != len(stats.source)+delta || strings.ContainsAny(stats.source[editStart:oldEnd], "\r\n") || strings.ContainsAny(nextSource[editStart:newEnd], "\r\n") {
		return false
	}
	// Removing text between a bare CR and LF joins two line endings.
	if editStart > 0 && before[editStart-1] == '\r' && oldEnd < len(before) && before[oldEnd] == '\n' {
		return false
	}
	line := stats.lineAt(editStart)
	if line < 0 || line >= len(stats.lineStarts) {
		return false
	}
	// The first ordinary rune on each side establishes the word boundary.
	// Apostrophes and combining marks may depend on the preceding letter.
	from, to := editStart, oldEnd
	for from > 0 {
		r, size := utf8.DecodeLastRuneInString(stats.source[:from])
		from -= size
		if r != '\'' && r != '’' && !unicode.IsMark(r) {
			break
		}
	}
	for to < len(stats.source) {
		r, size := utf8.DecodeRuneInString(stats.source[to:])
		to += size
		if r != '\'' && r != '’' && !unicode.IsMark(r) {
			break
		}
	}
	var old, next documentStats
	old.updateSummary(stats.source[from:to])
	next.updateSummary(nextSource[from : to+delta])
	for i := line + 1; i < len(stats.lineStarts); i++ {
		stats.lineStarts[i] += delta
	}
	stats.characters += next.characters - old.characters
	stats.wordCount += next.wordCount - old.wordCount
	stats.cjk += next.cjk - old.cjk
	stats.source = nextSource
	stats.wordsValid = false
	stats.offsetsValid = false
	stats.wordsStale = true
	return true
}

func countLineWords(segment string) (words, cjk int) {
	return editorcore.CountLineWords(segment)
}

func (stats *documentStats) updateWithWords(source string, recordWords bool) {
	if stats.lines != 0 && stats.source == source {
		if recordWords && !stats.wordsValid {
			stats.scanWords()
		}
		return
	}
	stats.source = source
	stats.characters, stats.lines, stats.cjk, stats.wordCount = 0, 1, 0, 0
	stats.wordsValid = recordWords
	stats.offsetsValid = true
	stats.wordsStale = false
	stats.offsets, stats.words = stats.offsets[:0], stats.words[:0]
	stats.lineStarts = append(stats.lineStarts[:0], 0)
	start := -1
	lastEnd := 0
	for offset, character := range source {
		if stats.characters%statsStride == 0 {
			stats.offsets = append(stats.offsets, offset)
		}
		stats.characters++
		if character == '\n' || character == '\r' && (offset+1 == len(source) || source[offset+1] != '\n') {
			stats.lines++
			stats.lineStarts = append(stats.lineStarts, offset+1)
		}
		if cjkLetter(character) {
			if start >= 0 {
				stats.wordCount++
				if recordWords {
					stats.words = append(stats.words, text.Range{Start: start, End: lastEnd})
				}
				start = -1
			}
			stats.cjk++
			stats.wordCount++
			if recordWords {
				stats.words = append(stats.words, text.Range{Start: offset, End: offset + utf8.RuneLen(character)})
			}
		} else if wordLetter(character) || start >= 0 && unicode.IsMark(character) {
			if start < 0 {
				start = offset
			}
			lastEnd = offset + utf8.RuneLen(character)
		} else if start >= 0 {
			if character == '\'' || character == '’' {
				next, _ := utf8.DecodeRuneInString(source[offset+utf8.RuneLen(character):])
				if wordLetter(next) && !cjkLetter(next) {
					continue
				}
			}
			stats.wordCount++
			if recordWords {
				stats.words = append(stats.words, text.Range{Start: start, End: lastEnd})
			}
			start = -1
		}
	}
	if start >= 0 {
		stats.wordCount++
		if recordWords {
			stats.words = append(stats.words, text.Range{Start: start, End: lastEnd})
		}
	}
}

func (stats *documentStats) scanWords() {
	stats.wordsValid = true
	stats.words = stats.words[:0]
	source := stats.source
	start := -1
	lastEnd := 0
	for offset, character := range source {
		if cjkLetter(character) {
			if start >= 0 {
				stats.words = append(stats.words, text.Range{Start: start, End: lastEnd})
				start = -1
			}
			stats.words = append(stats.words, text.Range{Start: offset, End: offset + utf8.RuneLen(character)})
		} else if wordLetter(character) || start >= 0 && unicode.IsMark(character) {
			if start < 0 {
				start = offset
			}
			lastEnd = offset + utf8.RuneLen(character)
		} else if start >= 0 {
			if character == '\'' || character == '’' {
				next, _ := utf8.DecodeRuneInString(source[offset+utf8.RuneLen(character):])
				if wordLetter(next) && !cjkLetter(next) {
					continue
				}
			}
			stats.words = append(stats.words, text.Range{Start: start, End: lastEnd})
			start = -1
		}
	}
	if start >= 0 {
		stats.words = append(stats.words, text.Range{Start: start, End: lastEnd})
	}
}

func (stats *documentStats) lineAt(offset int) int {
	return sort.Search(len(stats.lineStarts), func(index int) bool { return stats.lineStarts[index] > offset }) - 1
}

func (stats *documentStats) caretLocation(offset int) (line, column int) {
	offset = max(0, min(offset, len(stats.source)))
	line = stats.lineAt(offset)
	end := offset
	if end > 0 && end < len(stats.source) && stats.source[end-1] == '\r' && stats.source[end] == '\n' {
		end--
	}
	return line + 1, utf8.RuneCountInString(stats.source[stats.lineStarts[line]:end]) + 1
}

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
	source := current.Editor.CommittedString()
	state.stats.updateSummary(source)
	offset := 0
	if editor != nil && editor != current.Editor {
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
		offset = min(len(source), current.Editor.ByteOffset(committedCaret(current.Editor)))
	}
	return state.stats.caretLocation(offset)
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
	stats.updateSummary(current.Editor.CommittedString())
	if showSelection {
		if selected := state.selectedWordCount(stats); selected >= 0 {
			return fmt.Sprintf(state.local("选中 %d / %d 字", "Sel %d / %d words"), selected, stats.wordCount)
		}
	}
	return fmt.Sprintf(state.local("%d 字", "%d words"), stats.wordCount)
}

func wordLetter(character rune) bool {
	if character < utf8.RuneSelf {
		return character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9'
	}
	return unicode.IsLetter(character) || unicode.IsNumber(character)
}

func cjkLetter(character rune) bool {
	return character >= 0x2e80 && unicode.IsLetter(character) && unicode.In(character, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Bopomofo)
}

func (stats *documentStats) byteAt(index int) int {
	index = max(0, index)
	if index >= stats.characters {
		return len(stats.source)
	}
	stats.ensureOffsets()
	base := stats.offsets[index/statsStride]
	return base + byteOffsetOfRune(stats.source[base:], index%statsStride)
}

func (stats *documentStats) selected(start, end int) int {
	if start >= end {
		return 0
	}
	stats.ensureWords()
	first := sort.Search(len(stats.words), func(index int) bool { return stats.words[index].End > start })
	last := sort.Search(len(stats.words), func(index int) bool { return stats.words[index].Start >= end })
	return last - first
}

func (state *model) statisticsLabel() string {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return ""
	}
	stats := &state.stats
	stats.updateSummary(current.Editor.CommittedString())
	if stats.wordsStale && state.chrome.statsOpen {
		stats.source = ""
		stats.updateSummary(current.Editor.CommittedString())
	}
	words := fmt.Sprintf("%d 字", stats.wordCount)
	if selected := state.selectedWordCount(stats); selected >= 0 {
		words = fmt.Sprintf("选中 %d / %s", selected, words)
	}
	reading := "0 分钟"
	if stats.wordCount > 0 {
		if editorcore.ReadingDuration(stats.cjk, stats.wordCount-stats.cjk) < 1 {
			reading = "<1 分钟"
		} else {
			reading = fmt.Sprintf("约 %d 分钟", editorcore.ReadingMinutes(stats.cjk, stats.wordCount-stats.cjk))
		}
	}
	return fmt.Sprintf("%s  ·  %d 字符  ·  %d 行  ·  %s", words, stats.characters, stats.lines, reading)
}

func (state *model) selectedWordCount(stats *documentStats) int {
	current := state.session.Current()
	selected := -1
	if state.mode == renderedMode {
		var editor *text.Editor
		switch {
		case state.selection.active:
			state.selectionStats.updateSummary(state.selection.visible)
			selected = state.selectionStats.wordCount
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
				state.selectionStats.update(editor.CommittedString())
				selected = state.selectionStats.selected(state.selectionStats.byteAt(selection.Start), state.selectionStats.byteAt(selection.End))
			}
		}
	} else if state.mode != readMode && !current.Composing() {
		selection := current.Editor.Selection()
		if selection.Start < selection.End {
			startByte := current.Editor.ByteOffset(selection.Start)
			endByte := current.Editor.ByteOffset(selection.End)
			selected = stats.selected(startByte, endByte)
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
	source := current.Editor.CommittedString()
	state.stats.update(source)
	stats := &state.stats
	local := state.local

	nonSpaceChars := 0
	for _, r := range source {
		if !unicode.IsSpace(r) {
			nonSpaceChars++
		}
	}
	paragraphs := 0
	for _, block := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n\n") {
		if strings.TrimSpace(block) != "" {
			paragraphs++
		}
	}
	reading := local("0 分钟", "0 min")
	if stats.wordCount > 0 {
		if editorcore.ReadingDuration(stats.cjk, stats.wordCount-stats.cjk) < 1 {
			reading = local("< 1 分钟", "< 1 min")
		} else {
			mins := editorcore.ReadingMinutes(stats.cjk, stats.wordCount-stats.cjk)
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
		{local("总字数", "Words"), strconv.Itoa(stats.wordCount)},
		{local("中文字数", "CJK characters"), strconv.Itoa(stats.cjk)},
		{local("字符数", "Characters"), strconv.Itoa(stats.characters)},
		{local("不含空白", "No spaces"), strconv.Itoa(nonSpaceChars)},
		{local("段落 / 行", "Paragraphs / Lines"), fmt.Sprintf("%d / %d", paragraphs, stats.lines)},
		{local("预计阅读", "Reading time"), reading},
		{local("编码", "Encoding"), encoding},
		{local("换行符", "Line ending"), eol},
	}
	if selected >= 0 {
		rows = append([]infoRow{{local("已选中字数", "Selected words"), strconv.Itoa(selected)}}, rows...)
	}

	width := min(palette.scaled(268), max(220, viewport.Width-16))
	const pad = float32(13)
	goalSectionH := float32(64)
	if state.labEnabled(labFocusTimer) {
		goalSectionH = 94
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
	state.paintWritingGoalSection(canvas, palette, ui.Rect{
		X:      box.X + pad,
		Y:      box.Y + 43 + float32(len(rows))*rowH,
		Width:  width - 2*pad,
		Height: goalSectionH - 8,
	}, stats.wordCount)
	state.paintDocumentEncodingControls(canvas, palette, ui.Rect{X: box.X + pad, Y: box.Bottom() - documentEncodingControlsHeight, Width: width - 2*pad, Height: documentEncodingControlsHeight})
}

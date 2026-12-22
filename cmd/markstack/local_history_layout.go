package main

import (
	"strings"
	"unicode/utf8"
	"weak"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func localHistoryPointAt(canvas *gfx.Canvas, h *localHistoryModal, layoutRows []localHistoryWrappedRow, style gfx.TextStyle, textX float32, pt ui.Point) (localHistoryPoint, bool) {
	if len(layoutRows) == 0 {
		return localHistoryPoint{}, false
	}
	contentY := pt.Y - h.diffRect.Y + h.diffScroll
	rowIdx := len(layoutRows) - 1
	if contentY < layoutRows[0].top {
		rowIdx = 0
	} else {
		for i, lr := range layoutRows {
			if contentY < lr.top+lr.height {
				rowIdx = i
				break
			}
		}
	}
	lr := layoutRows[rowIdx]
	if len(lr.rows) == 0 {
		return localHistoryPoint{line: rowIdx, offset: 0}, true
	}
	relY := contentY - (lr.top + localHistoryRowPadY/2)
	subIdx := int(relY / localHistoryVisualLineH)
	if subIdx < 0 {
		subIdx = 0
	}
	if subIdx >= len(lr.rows) {
		subIdx = len(lr.rows) - 1
	}
	seg := lr.rows[subIdx]
	subText := lr.display[seg.Start:seg.End]
	relX := pt.X - textX
	subOff := 0
	if relX > 0 && subText != "" {
		subOff = canvas.TextOffsetAtStyle(subText, style, relX)
	}
	return localHistoryPoint{line: rowIdx, offset: seg.Start + subOff}, true
}

func (h *localHistoryModal) selectedText() string {
	sel := localHistorySelectionFor(h)
	start, end, ok := sel.ordered()
	if !ok {
		return ""
	}
	lineCount := len(h.diff.Lines)
	if h.showFull {
		lineCount = len(h.previewLines)
	}
	if lineCount == 0 || start.line < 0 || start.line >= lineCount {
		return ""
	}
	endLine := min(end.line, lineCount-1)
	var out strings.Builder
	for lineIdx := start.line; lineIdx <= endLine; lineIdx++ {
		raw := ""
		if h.showFull {
			raw = h.previewLines[lineIdx]
		} else {
			raw = h.diff.Lines[lineIdx].Text
		}
		from := 0
		if lineIdx == start.line {
			from = displayOffsetToRawByte(raw, start.offset)
		}
		to := len(raw)
		if lineIdx == endLine {
			to = displayOffsetToRawByte(raw, end.offset)
		}
		if from > to {
			from = to
		}
		out.WriteString(raw[from:to])
		if lineIdx < endLine {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func wrapLocalHistoryDisplay(canvas *gfx.Canvas, raw string, style gfx.TextStyle, width float32) (string, []gfx.TextRow) {
	display := raw
	if !utf8.ValidString(display) {
		display = strings.ToValidUTF8(display, "\uFFFD")
	}
	if strings.ContainsRune(display, '\t') {
		display = strings.ReplaceAll(display, "\t", "    ")
	}
	if display == "" {
		return "", []gfx.TextRow{{Start: 0, End: 0}}
	}
	rows := canvas.WrapRowsStyle(nil, display, style, max(24, width))
	if len(rows) == 0 {
		rows = []gfx.TextRow{{Start: 0, End: len(display)}}
	}
	return display, rows
}

func computeLocalHistoryLayout(canvas *gfx.Canvas, h *localHistoryModal, style gfx.TextStyle, width float32) ([]localHistoryWrappedRow, float32) {
	lineCount := len(h.diff.Lines)
	if h.showFull {
		lineCount = len(h.previewLines)
	}
	key := localHistoryLayoutKey{
		canvas:         weak.Make(canvas),
		filePath:       h.filePath,
		previewID:      h.previewID,
		previewDoc:     h.previewDoc,
		showFull:       h.showFull,
		lineCount:      lineCount,
		width:          width,
		fontGeneration: canvas.FontGeneration(),
	}
	localHistoryLayoutMu.Lock()
	if localHistoryLayoutCache.key == key && len(localHistoryLayoutCache.rows) == lineCount {
		rows, totalH := localHistoryLayoutCache.rows, localHistoryLayoutCache.totalH
		localHistoryLayoutMu.Unlock()
		return rows, totalH
	}
	localHistoryLayoutMu.Unlock()

	rows := make([]localHistoryWrappedRow, lineCount)
	y := float32(6)
	for i := 0; i < lineCount; i++ {
		raw := ""
		if h.showFull {
			raw = h.previewLines[i]
		} else {
			raw = h.diff.Lines[i].Text
		}
		display, wrapped := wrapLocalHistoryDisplay(canvas, raw, style, width)
		rowH := float32(len(wrapped))*localHistoryVisualLineH + localHistoryRowPadY
		rows[i] = localHistoryWrappedRow{
			top:     y,
			height:  rowH,
			display: display,
			rows:    wrapped,
		}
		y += rowH
	}
	totalH := y + 6

	localHistoryLayoutMu.Lock()
	localHistoryLayoutCache = localHistoryLayout{key: key, rows: rows, totalH: totalH}
	localHistoryLayoutMu.Unlock()
	return rows, totalH
}

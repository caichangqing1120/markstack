package editproposal

import "strings"

func StreamingPreview(value string, limit int) ([]DiffLine, bool) {
	if value == "" {
		return nil, false
	}
	start := len(value)
	truncated := true
	if limit <= 0 {
		return nil, true
	}
	for range limit {
		start = strings.LastIndexByte(value[:start], '\n')
		if start < 0 {
			truncated = false
			break
		}
	}
	var lines []DiffLine
	for line := range strings.SplitSeq(value[start+1:], "\n") {
		lines = append(lines, DiffLine{Kind: DiffContext, Text: strings.TrimSuffix(line, "\r")})
	}
	return lines, truncated
}

type DisplayRow struct {
	Line      DiffLine
	Spans     []DiffSpan
	HunkIndex int
	IsHeader  bool
	Dimmed    bool
}

func DisplayRows(hunks []Hunk, status Status, lines []DiffLine) []DisplayRow {
	if status == StatusPending && len(hunks) > 1 {
		rows := make([]DisplayRow, 0, len(hunks)*4)
		for hi := range hunks {
			h := &hunks[hi]
			dimmed := h.Decision == HunkRejected
			rows = append(rows, DisplayRow{HunkIndex: hi, IsHeader: true, Dimmed: dimmed})
			inlineMap := pairHunkInlineSpans(h.Lines)
			for li, line := range h.Lines {
				rows = append(rows, DisplayRow{
					Line:      line,
					Spans:     inlineMap[li],
					HunkIndex: hi,
					Dimmed:    dimmed,
				})
			}
		}
		return rows
	}
	inlineMap := pairHunkInlineSpans(lines)
	rows := make([]DisplayRow, len(lines))
	for i, line := range lines {
		rows[i] = DisplayRow{Line: line, Spans: inlineMap[i], HunkIndex: -1}
	}
	return rows
}

func pairHunkInlineSpans(lines []DiffLine) [][]DiffSpan {
	out := make([][]DiffSpan, len(lines))
	for i := 0; i < len(lines); {
		if lines[i].Kind != DiffRemoved {
			i++
			continue
		}
		remStart := i
		for i < len(lines) && lines[i].Kind == DiffRemoved {
			i++
		}
		remEnd := i
		addStart := i
		for i < len(lines) && lines[i].Kind == DiffAdded {
			i++
		}
		addEnd := i
		pairs := min(remEnd-remStart, addEnd-addStart)
		for k := 0; k < pairs; k++ {
			bSpans, aSpans := ComputeInlineDiffSpans(lines[remStart+k].Text, lines[addStart+k].Text)
			out[remStart+k] = bSpans
			out[addStart+k] = aSpans
		}
	}
	return out
}

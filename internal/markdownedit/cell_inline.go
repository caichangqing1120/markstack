package markdownedit

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

type cellInlineUnit struct {
	start, end, visibleStart, visibleEnd int
	code                                 bool
	atomic                               bool
}
type cellInlineProjection struct{ units []cellInlineUnit }

// Keep parser-proven inline cells editable without flattening their markers.
// Raw HTML other than a line break remains opaque. Formula/image objects expose
// only their two outer boundaries; their source spelling is never editable text.
func projectInlineCell(source []byte, node ast.Node, cell *Cell, captured map[ast.Node]InlineSpan, softBreaks bool) bool {
	var visible strings.Builder
	p := &cellInlineProjection{}
	add := func(start, end int, value string, code bool) {
		at := visible.Len()
		visible.WriteString(value)
		p.units = append(p.units, cellInlineUnit{start: start, end: end, visibleStart: at, visibleEnd: visible.Len(), code: code})
	}
	var walk func(ast.Node, bool) bool
	walk = func(n ast.Node, code bool) bool {
		switch v := n.(type) {
		case *ast.Text:
			seg := v.Segment
			if seg.Start < cell.Start || seg.Stop > cell.End || seg.Padding != 0 || v.SoftLineBreak() && !softBreaks || v.HardLineBreak() {
				return false
			}
			// Decode a single segment once. Copying its remaining suffix for
			// every rune makes a long paragraph with one break quadratic.
			rest := string(source[seg.Start:seg.Stop])
			for at := seg.Start; at < seg.Stop; {
				var size int
				var value string
				if code && !strings.HasPrefix(rest, "\\|") {
					_, size = utf8.DecodeRuneInString(rest)
					value = rest[:size]
				} else {
					size, value = cellUnit(rest)
				}
				add(at, at+size, value, code)
				rest = rest[size:]
				at += size
			}
			if v.SoftLineBreak() {
				end := bytes.IndexByte(source[seg.Stop:cell.End], '\n')
				if end < 0 {
					return false
				}
				start := seg.Stop + end
				end = start + 1
				if start > seg.Stop && source[start-1] == '\r' {
					start--
				}
				add(start, end, "\n", false)
			}
			return true
		case *ast.AutoLink:
			span := autoLinkSpan(source, v)
			if span.Kind == "" || span.Span != span.Content || span.Span.Start < cell.Start || span.Span.End > cell.End {
				return false
			}
			for at := span.Span.Start; at < span.Span.End; {
				_, size := utf8.DecodeRune(source[at:span.Span.End])
				add(at, at+size, string(source[at:at+size]), false)
				at += size
			}
			return true
		case *extast.TaskCheckBox:
			return true
		case *ast.Emphasis, *ast.Link, *extast.Strikethrough, *markdownsyntax.Inline:
		case *ast.CodeSpan:
			code = true
		case *mathrender.Inline:
			if v.Range.Start < cell.Start || v.Range.Stop > cell.End {
				return false
			}
			add(v.Range.Start, v.Range.Stop, string(v.Range.Value(source)), false)
			p.units[len(p.units)-1].atomic = true
			return true
		case *ast.Image:
			span, ok := captured[n]
			if !ok || span.Span.Start < cell.Start || span.Span.End > cell.End {
				return false
			}
			label := string(source[span.Content.Start:span.Content.End])
			if !strings.HasPrefix(string(source[span.MarkerClose.Start:span.MarkerClose.End]), "](") {
				label = string(source[span.Span.Start:span.Span.End])
			}
			if label == "" {
				label = "\ufffc"
			}
			add(span.Span.Start, span.Span.End, label, false)
			p.units[len(p.units)-1].atomic = true
			return true
		case *markdownsyntax.InlineBreak:
			seg := v.Range
			if seg.Start < cell.Start || seg.Stop > cell.End {
				return false
			}
			add(seg.Start, seg.Stop, "\n", false)
			return true
		default:
			return false
		}
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			if !walk(child, code) {
				return false
			}
		}
		return true
	}
	for n := node.FirstChild(); n != nil; n = n.NextSibling() {
		if !walk(n, false) {
			return false
		}
	}
	if len(p.units) == 0 {
		return false
	}
	cell.Visible, cell.inline = visible.String(), p
	return true
}

// CellTextBoundary rejects positions inside an embedded object as well as
// positions inside a UTF-8 character. Native pointer/key placement snaps to an
// object's complete visible extent before attempting an edit.
func CellTextBoundary(cell Cell, offset int) bool {
	if offset < 0 || offset > len(cell.Visible) || !utf8.ValidString(cell.Visible[:offset]) {
		return false
	}
	if cell.inline != nil {
		for _, unit := range cell.inline.units {
			if unit.atomic && offset > unit.visibleStart && offset < unit.visibleEnd {
				return false
			}
		}
	}
	return true
}

func CellSnapTextOffset(cell Cell, offset int, forward bool) int {
	offset = max(0, min(offset, len(cell.Visible)))
	for !utf8.ValidString(cell.Visible[:offset]) {
		offset--
	}
	if cell.inline != nil {
		for _, unit := range cell.inline.units {
			if unit.atomic && offset > unit.visibleStart && offset < unit.visibleEnd {
				if forward {
					return unit.visibleEnd
				}
				return unit.visibleStart
			}
		}
	}
	return offset
}

func CellAtomicTextRange(cell Cell, offset int, backward bool) (start, end int, ok bool) {
	if cell.inline != nil {
		for _, unit := range cell.inline.units {
			if unit.atomic && (backward && offset == unit.visibleEnd || !backward && offset == unit.visibleStart) {
				return unit.visibleStart, unit.visibleEnd, true
			}
		}
	}
	return 0, 0, false
}

func CellHasInline(cell Cell) bool { return cell.inline != nil }
func CellCodeAt(cell Cell, offset int) bool {
	if cell.inline == nil {
		return false
	}
	for _, u := range cell.inline.units {
		if offset >= u.visibleStart && offset <= u.visibleEnd {
			return u.code
		}
	}
	return false
}

func replaceLiteralInline(source []byte, block Block, value string) ([]byte, error) {
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End > len(source) {
		return nil, ErrStaleBlock
	}
	if !block.Editable || !utf8.ValidString(value) {
		return nil, ErrReadOnlyBlock
	}
	if value == block.Visible {
		return source, nil
	}
	patch, ok := planLiteralInlinePatch(source, block, value)
	if !ok {
		return nil, ErrReadOnlyBlock
	}
	from, to, inserted := patch.Start, patch.End, patch.Text
	next := make([]byte, 0, len(source)-(to-from)+len(inserted))
	next = append(next, source[:from]...)
	next = append(next, inserted...)
	next = append(next, source[to:]...)
	for _, candidate := range Parse(next) {
		if candidate.Kind == block.Kind && candidate.Start == block.Start && candidate.End == block.End+len(inserted)-(to-from) && candidate.Visible == value && candidate.Editable && candidate.Task == block.Task && candidate.Checked == block.Checked {
			return next, nil
		}
	}
	return nil, ErrReadOnlyBlock
}

// CellInlineFormat enumerates supported inline formats inside a GFM table cell.
type CellInlineFormat int

const (
	CellFormatBold CellInlineFormat = iota
	CellFormatItalic
	CellFormatStrike
	CellFormatInlineCode
	CellFormatHighlight
	CellFormatUnderline
	CellFormatClear
)

var cellInlineWrappers = map[CellInlineFormat][2]string{
	CellFormatBold:       {"**", "**"},
	CellFormatItalic:     {"*", "*"},
	CellFormatStrike:     {"~~", "~~"},
	CellFormatInlineCode: {"`", "`"},
	CellFormatHighlight:  {"==", "=="},
	CellFormatUnderline:  {"<u>", "</u>"},
}

var cellClearMarkup = []*regexp.Regexp{
	regexp.MustCompile(`(^|[^!\\])\[([^\]\r\n]+)\]\([^\s()]+\)`),
	regexp.MustCompile(`(^|[^\\])(?:\*\*\*|___)([^\r\n]+?)(?:\*\*\*|___)`),
	regexp.MustCompile(`(^|[^\\])\*\*([^\r\n]+?)\*\*`),
	regexp.MustCompile(`(^|[^\\])__([^\r\n]+?)__`),
	regexp.MustCompile(`(^|[^\\])\*([^*\r\n]+)\*`),
	regexp.MustCompile(`(^|[^\\\w])_([^_\r\n]+)_`),
	regexp.MustCompile(`(^|[^\\])~~([^\r\n]+?)~~`),
	regexp.MustCompile(`(^|[^\\])==([^\r\n]+?)==`),
	regexp.MustCompile(`(^|[^\\])<u>([^\r\n]+?)</u>`),
	regexp.MustCompile(`(^|[^\\])<sub>([^\r\n]+?)</sub>`),
	regexp.MustCompile(`(^|[^\\])<sup>([^\r\n]+?)</sup>`),
	regexp.MustCompile(`(^|[^~\\])~([^~\s]+)~($|[^~])`),
	regexp.MustCompile(`(^|[^\^\\])\^([^\^\s]+)\^($|[^\^])`),
}

var (
	cellClearCodeSpans = regexp.MustCompile("`+")
	cellClearLinkTail  = regexp.MustCompile(`^\]\((?:[^\s()\\]|\\.)+\)`)
)

func locateEditableCell(source []byte, block Block, row, column int) (Cell, int, error) {
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End > len(source) {
		return Cell{}, -1, ErrStaleBlock
	}
	if block.Kind != Table || len(block.Cells) == 0 {
		return Cell{}, -1, ErrReadOnlyBlock
	}
	for idx, cell := range block.Cells {
		if cell.Row == row && cell.Column == column {
			if !cell.Editable || cell.Start < block.Start || cell.End > block.End {
				return Cell{}, -1, ErrReadOnlyBlock
			}
			return cell, idx, nil
		}
	}
	return Cell{}, -1, ErrReadOnlyBlock
}

func cellRangeCrossesForbidden(source []byte, cell Cell, start, end int) bool {
	if start < 0 || end <= start || end > len(cell.Visible) {
		return true
	}
	if !utf8.ValidString(cell.Visible[:start]) || !utf8.ValidString(cell.Visible[:end]) {
		return true
	}
	if !CellTextBoundary(cell, start) || !CellTextBoundary(cell, end) {
		return true
	}
	if strings.ContainsAny(cell.Visible[start:end], "\r\n") {
		return true
	}
	if cell.inline != nil {
		for _, unit := range cell.inline.units {
			if unit.atomic && unit.visibleStart < end && unit.visibleEnd > start {
				return true
			}
		}
	}
	from, to, _ := CellEditRange(string(source), cell, start, end)
	if from < cell.Start || to < from || to > cell.End {
		return true
	}
	raw := string(source[from:to])
	if strings.ContainsAny(raw, "\r\n") || strings.Contains(raw, "<br>") || strings.Contains(raw, "<br/>") || strings.Contains(raw, "<br />") {
		return true
	}
	return false
}

func escapeTablePipes(s string) string {
	if !strings.ContainsRune(s, '|') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	slashes := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '|' && slashes%2 == 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
		if s[i] == '\\' {
			slashes++
		} else {
			slashes = 0
		}
	}
	return b.String()
}

func escapeCellLinkLabel(raw string) string {
	raw = escapeTablePipes(raw)
	if !strings.ContainsAny(raw, "[]") {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw) + 4)
	slashes := 0
	for i := 0; i < len(raw); i++ {
		if (raw[i] == '[' || raw[i] == ']') && slashes%2 == 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(raw[i])
		if raw[i] == '\\' {
			slashes++
		} else {
			slashes = 0
		}
	}
	return b.String()
}

func trimCellVisibleRange(visible string, start, end int) (int, int) {
	selected := visible[start:end]
	leftTrimmed := strings.TrimLeftFunc(selected, unicode.IsSpace)
	trimmed := strings.TrimRightFunc(leftTrimmed, unicode.IsSpace)
	if trimmed == "" {
		return start, start
	}
	newStart := start + (len(selected) - len(leftTrimmed))
	return newStart, newStart + len(trimmed)
}

func verifyCellTablePatch(source []byte, block Block, cellIndex, row, column int, patch SourcePatch) (TablePatch, error) {
	next := patch.apply(source)
	for _, updated := range Parse(next) {
		if updated.Kind != Table || updated.Start != block.Start || len(updated.Cells) != len(block.Cells) {
			continue
		}
		structureOK := true
		for i := range updated.Cells {
			if updated.Cells[i].Row != block.Cells[i].Row || updated.Cells[i].Column != block.Cells[i].Column {
				structureOK = false
				break
			}
		}
		if !structureOK {
			continue
		}
		updatedCell := updated.Cells[cellIndex]
		if updatedCell.Editable && updatedCell.Row == row && updatedCell.Column == column {
			return TablePatch{SourcePatch: patch, Cell: updatedCell}, nil
		}
	}
	return TablePatch{}, ErrReadOnlyBlock
}

// PatchCellInlineFormat applies or toggles an inline format (Bold, Italic, Strike,
// InlineCode, Highlight, Underline, or Clear) over the visible byte range [start, end)
// inside a GFM table cell, rejecting <br>, atomic math/image crossings, read-only cells,
// or any mutation that alters table structure upon reparse.
func PatchCellInlineFormat(source []byte, block Block, row, column, start, end int, format CellInlineFormat) (TablePatch, error) {
	cell, cellIndex, err := locateEditableCell(source, block, row, column)
	if err != nil {
		return TablePatch{}, err
	}
	if cellRangeCrossesForbidden(source, cell, start, end) {
		return TablePatch{}, ErrReadOnlyBlock
	}

	if format == CellFormatClear {
		from, to, _ := CellEditRange(string(source), cell, start, end)
		from, to = expandCellInlineEnvelope(string(source), cell.Start, cell.End, from, to)
		cleared := escapeTablePipes(clearCellInlineMarkup(string(source[from:to])))
		patch := SourcePatch{Start: from, End: to, Text: cleared}
		return verifyCellTablePatch(source, block, cellIndex, row, column, patch)
	}

	wrapper, ok := cellInlineWrappers[format]
	if !ok {
		return TablePatch{}, ErrReadOnlyBlock
	}
	if format != CellFormatInlineCode {
		start, end = trimCellVisibleRange(cell.Visible, start, end)
		if start >= end || cellRangeCrossesForbidden(source, cell, start, end) {
			return TablePatch{}, ErrReadOnlyBlock
		}
	} else if strings.TrimSpace(cell.Visible[start:end]) == "" {
		return TablePatch{}, ErrReadOnlyBlock
	}

	from, to, _ := CellEditRange(string(source), cell, start, end)
	if from < cell.Start || to <= from || to > cell.End {
		return TablePatch{}, ErrReadOnlyBlock
	}
	raw := string(source[from:to])
	open, close := wrapper[0], wrapper[1]
	var replacement string

	isBoldAround := format == CellFormatItalic && from >= cell.Start+2 && to+2 <= cell.End &&
		string(source[from-2:from]) == "**" && string(source[to:to+2]) == "**" &&
		!(from >= cell.Start+3 && to+3 <= cell.End && string(source[from-3:from]) == "***" && string(source[to:to+3]) == "***")

	switch {
	case len(raw) >= len(open)+len(close) && strings.HasPrefix(raw, open) && strings.HasSuffix(raw, close) &&
		!(format == CellFormatItalic && strings.HasPrefix(raw, "**") && strings.HasSuffix(raw, "**")):
		replacement = raw[len(open) : len(raw)-len(close)]
	case from-len(open) >= cell.Start && to+len(close) <= cell.End &&
		string(source[from-len(open):from]) == open && string(source[to:to+len(close)]) == close &&
		!isBoldAround:
		from -= len(open)
		to += len(close)
		replacement = raw
	default:
		if format == CellFormatInlineCode {
			for strings.Contains(raw, open) {
				open += "`"
			}
			close = open
			if strings.HasPrefix(raw, "`") || strings.HasSuffix(raw, "`") {
				open += " "
				close = " " + close
			}
		}
		replacement = open + escapeTablePipes(raw) + close
	}

	patch := SourcePatch{Start: from, End: to, Text: replacement}
	return verifyCellTablePatch(source, block, cellIndex, row, column, patch)
}

// PatchCellInlineLink wraps the visible byte range [start, end) inside a GFM table cell
// as a Markdown link with a validated SafeLinkURL, escaping pipes (\|) and verifying
// that reparsing preserves the exact GFM table structure.
func PatchCellInlineLink(source []byte, block Block, row, column, start, end int, destination string) (TablePatch, error) {
	cell, cellIndex, err := locateEditableCell(source, block, row, column)
	if err != nil {
		return TablePatch{}, err
	}
	destination = strings.TrimSpace(destination)
	if !SafeLinkURL(destination) {
		return TablePatch{}, ErrReadOnlyBlock
	}
	start, end = trimCellVisibleRange(cell.Visible, start, end)
	if start >= end || cellRangeCrossesForbidden(source, cell, start, end) {
		return TablePatch{}, ErrReadOnlyBlock
	}
	from, to, _ := CellEditRange(string(source), cell, start, end)
	if from < cell.Start || to <= from || to > cell.End {
		return TablePatch{}, ErrReadOnlyBlock
	}
	label := escapeCellLinkLabel(string(source[from:to]))
	escapedDest := escapeTablePipes(destination)
	patch := SourcePatch{Start: from, End: to, Text: "[" + label + "](" + escapedDest + ")"}
	return verifyCellTablePatch(source, block, cellIndex, row, column, patch)
}

func expandCellInlineEnvelope(source string, cellStart, cellEnd, start, end int) (int, int) {
	for {
		before := start
		if start > cellStart && source[start-1] == '[' && (start < cellStart+2 || !strings.ContainsRune(`!\`, rune(source[start-2]))) {
			if tail := cellClearLinkTail.FindString(source[end:cellEnd]); tail != "" {
				start, end = start-1, end+len(tail)
			}
		}
		for _, pair := range [][2]string{
			{"***", "***"}, {"___", "___"}, {"**", "**"}, {"__", "__"},
			{"~~", "~~"}, {"==", "=="}, {"<u>", "</u>"}, {"<sup>", "</sup>"}, {"<sub>", "</sub>"},
			{"`", "`"}, {"*", "*"}, {"_", "_"}, {"~", "~"}, {"^", "^"},
		} {
			from, to := start-len(pair[0]), end+len(pair[1])
			if from >= cellStart && to <= cellEnd && source[from:start] == pair[0] && source[end:to] == pair[1] && (from == cellStart || source[from-1] != '\\') {
				start, end = from, to
				break
			}
		}
		if start == before {
			return start, end
		}
	}
}

func clearCellInlineMarkup(value string) string {
	var result strings.Builder
	var restore []string
	marker := "\x00"
	for strings.Contains(value, marker) {
		marker += "\x00"
	}
	last := 0
	ranges := cellClearCodeSpans.FindAllStringIndex(value, -1)
	for index := 0; index < len(ranges); index++ {
		open := ranges[index]
		if open[0] > 0 && value[open[0]-1] == '\\' {
			continue
		}
		for closing := index + 1; closing < len(ranges); closing++ {
			close := ranges[closing]
			code := value[open[1]:close[0]]
			if strings.ContainsAny(code, "\r\n") {
				break
			}
			if open[1]-open[0] == close[1]-close[0] {
				token := marker + strconv.Itoa(index) + marker
				result.WriteString(value[last:open[0]])
				result.WriteString(token)
				if strings.HasPrefix(code, " ") && strings.HasSuffix(code, " ") && strings.TrimSpace(code) != "" {
					code = code[1 : len(code)-1]
				}
				restore = append(restore, token, code)
				last, index = close[1], closing
				break
			}
		}
	}
	result.WriteString(value[last:])
	cleaned := result.String()
	for {
		before := cleaned
		for _, pattern := range cellClearMarkup {
			cleaned = pattern.ReplaceAllString(cleaned, "${1}${2}${3}")
		}
		if cleaned == before {
			break
		}
	}
	if len(restore) == 0 {
		return cleaned
	}
	return strings.NewReplacer(restore...).Replace(cleaned)
}

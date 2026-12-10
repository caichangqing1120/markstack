package markdownedit

import (
	"bytes"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"markstack/internal/markdownsyntax"
)

type CrossBlockEdge struct {
	Offset int
	Retain string
}

const (
	maxCopyMarkdownTokenBytes      = 16 * 1024
	maxCopyMarkdownTokenCandidates = 64
)

func (block Block) CaretSourceOffset(offset int) int {
	if !block.Editable {
		return block.Start
	}
	offset = max(0, min(offset, len(block.Visible)))
	if block.literalInline != nil {
		return CellSourceOffset("", Cell{Visible: block.Visible, inline: block.literalInline}, offset)
	}
	if !block.styled {
		return block.Start + offset
	}
	if len(block.parts) == 0 {
		return block.textFrom + offset
	}
	for _, part := range block.parts {
		if offset >= part.visibleStart && offset <= part.visibleEnd {
			return part.sourceStart + offset - part.visibleStart
		}
	}
	return block.Start
}

func VisibleRangeAtSource(source []byte, block Block, start, end int) (int, int, error) {
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End < block.Start || block.End > len(source) {
		return 0, 0, ErrStaleBlock
	}
	if !block.Editable || start < block.Start || end > block.End || start > end || !utf8.Valid(source[block.Start:start]) || !utf8.Valid(source[start:end]) {
		return 0, 0, ErrReadOnlyBlock
	}
	if block.literalInline != nil {
		cell := Cell{Start: block.Start, End: block.End, Visible: block.Visible, inline: block.literalInline}
		a, b := CellVisibleOffset(string(source), cell, start), CellVisibleOffset(string(source), cell, end)
		if CellSourceOffset(string(source), cell, a) == start && CellSourceOffset(string(source), cell, b) == end {
			return a, b, nil
		}
		return 0, 0, ErrReadOnlyBlock
	}
	if !block.styled {
		if string(source[block.Start:block.End]) == block.Visible {
			return start - block.Start, end - block.Start, nil
		}
		return 0, 0, ErrReadOnlyBlock
	}
	if len(block.parts) == 0 {
		if block.textFrom >= block.Start && block.textTo <= block.End && block.textFrom <= start && end <= block.textTo && string(source[block.textFrom:block.textTo]) == block.Visible {
			return start - block.textFrom, end - block.textFrom, nil
		}
		return 0, 0, ErrReadOnlyBlock
	}
	for position, part := range block.parts {
		if part.sourceStart < block.Start || part.sourceEnd > block.End || part.sourceStart > part.sourceEnd || part.visibleStart < 0 || part.visibleEnd > len(block.Visible) || part.visibleStart > part.visibleEnd ||
			string(source[part.sourceStart:part.sourceEnd]) != block.Visible[part.visibleStart:part.visibleEnd] || start < part.sourceStart || end > part.sourceEnd {
			continue
		}
		from, to := part.visibleStart+start-part.sourceStart, part.visibleStart+end-part.sourceStart
		if start == end && position > 0 {
			previous := block.parts[position-1]
			if previous.visibleEnd == from && previous.sourceEnd != start {
				return 0, 0, ErrReadOnlyBlock
			}
		}
		return from, to, nil
	}
	return 0, 0, ErrReadOnlyBlock
}

func CrossBlockBoundary(source []byte, block Block, visibleOffset int, selectedEnd bool) (int, error) {
	edge, err := CrossBlockEdgeAt(source, block, visibleOffset, selectedEnd)
	if err != nil {
		return 0, err
	}
	if edge.Retain != "" {
		return 0, ErrReadOnlyBlock
	}
	return edge.Offset, nil
}

func CopyMarkdownRange(source []byte, block Block, start, end int) (string, error) {
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End < block.Start || block.End > len(source) {
		return "", ErrStaleBlock
	}
	if !block.Editable || start < 0 || start >= end || end > len(block.Visible) ||
		!utf8.ValidString(block.Visible[:start]) || !utf8.ValidString(block.Visible[:end]) {
		return "", ErrReadOnlyBlock
	}
	if start == 0 && end == len(block.Visible) {
		if fragment, ok := wholeBlockMarkdown(source, block); ok {
			return fragment, nil
		}
		if block.Kind == Heading || block.Kind == Quote || block.Kind == ListItem {
			return "", ErrReadOnlyBlock
		}
	}
	first, firstErr := CrossBlockEdgeAt(source, block, start, false)
	last, lastErr := CrossBlockEdgeAt(source, block, end, true)
	if firstErr == nil && lastErr == nil && first.Retain == "" && last.Retain == "" &&
		first.Offset >= block.Start && last.Offset <= block.End && first.Offset < last.Offset &&
		copyMarkdownFragmentMatches(source[first.Offset:last.Offset], block.Visible[start:end]) {
		return string(source[first.Offset:last.Offset]), nil
	}
	if block.Kind == Paragraph && len(block.parts) == 0 && block.styled &&
		block.textFrom >= block.Start && block.textTo <= block.End &&
		string(source[block.textFrom:block.textTo]) == block.Visible {
		if fragment, ok := partialMarkdownToken(source, block.Start, block.End, block.textFrom, block.textTo, start, end, block.Visible); ok {
			return fragment, nil
		}
	}
	if block.Kind != Paragraph {
		return "", ErrReadOnlyBlock
	}
	for _, part := range block.parts {
		if start < part.visibleStart || end > part.visibleEnd || part.sourceStart <= block.Start ||
			part.sourceEnd > block.End || part.sourceStart >= part.sourceEnd ||
			string(source[part.sourceStart:part.sourceEnd]) != block.Visible[part.visibleStart:part.visibleEnd] {
			continue
		}
		outer := part.sourceStart
		for outer > block.Start && part.sourceStart-outer < 16 && strings.ContainsRune("*_~`[", rune(source[outer-1])) {
			outer--
		}
		if outer == part.sourceStart || part.sourceEnd-outer >= maxCopyMarkdownTokenBytes {
			continue
		}
		limit := min(block.End, outer+maxCopyMarkdownTokenBytes)
		candidates := 0
		for from := outer; from < part.sourceStart; from++ {
			for to := part.sourceEnd + 1; to <= limit; to++ {
				if !strings.ContainsRune(")*_~`", rune(source[to-1])) {
					continue
				}
				candidates++
				if candidates > maxCopyMarkdownTokenCandidates {
					return "", ErrReadOnlyBlock
				}
				if fragment, ok := partialMarkdownToken(source, from, to, part.sourceStart, part.sourceEnd,
					start-part.visibleStart, end-part.visibleStart, block.Visible[part.visibleStart:part.visibleEnd]); ok {
					return fragment, nil
				}
			}
		}
	}
	return "", ErrReadOnlyBlock
}

func wholeBlockMarkdown(source []byte, block Block) (string, bool) {
	if block.Kind != Heading && block.Kind != Quote && block.Kind != ListItem {
		return "", false
	}
	line := bytes.LastIndexByte(source[:block.Start], '\n') + 1
	parseStart := line
	if block.List != nil {
		line = block.List.Line
		parseStart = block.List.Start
	}
	if line == 0 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
		line = 3
		if parseStart == 0 {
			parseStart = 3
		}
	}
	if line < 0 || line >= block.Start || parseStart < line || parseStart >= block.Start ||
		block.Start > block.End || block.End > len(source) ||
		block.List != nil && len(bytes.Trim(source[line:parseStart], " ")) != 0 {
		return "", false
	}
	fragment := source[parseStart:block.End]
	candidates := Parse(append(append([]byte(nil), fragment...), '\n'))
	if len(candidates) != 1 || candidates[0].Kind != block.Kind || !candidates[0].Editable ||
		candidates[0].Visible != block.Visible || candidates[0].Task != block.Task || candidates[0].Checked != block.Checked {
		return "", false
	}
	return string(fragment), true
}

func copyMarkdownFragmentMatches(fragment []byte, visible string) bool {
	if len(fragment) == 0 || bytes.ContainsAny(fragment, "\r\n") {
		return false
	}
	candidates := Parse(append(append([]byte(nil), fragment...), '\n'))
	return len(candidates) == 1 && candidates[0].Kind == Paragraph && candidates[0].Editable &&
		candidates[0].Start == 0 && candidates[0].End == len(fragment) && candidates[0].Visible == visible
}

type copyMarkdownWrapper struct {
	kind        ast.NodeKind
	level       int
	destination string
	title       string
}

func copyMarkdownWrappers(source []byte, leafStart, leafEnd int, original bool) ([]copyMarkdownWrapper, bool) {
	reader := text.NewReader(source)
	if original {
		if metadata, ok := markdownsyntax.Metadata(string(source)); ok {
			reader.Advance(metadata.End)
		} else if bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
			reader.Advance(3)
		}
	}
	root := parser.Parser().Parse(reader)
	var found []copyMarkdownWrapper
	var visit func(ast.Node, []copyMarkdownWrapper) bool
	visit = func(node ast.Node, wrappers []copyMarkdownWrapper) bool {
		switch typed := node.(type) {
		case *ast.Text:
			if typed.Segment.Start == leafStart && typed.Segment.Stop == leafEnd &&
				!typed.IsRaw() && !typed.SoftLineBreak() && !typed.HardLineBreak() {
				found = append([]copyMarkdownWrapper(nil), wrappers...)
				return true
			}
			return false
		case *ast.Emphasis:
			if typed.Level != 1 && typed.Level != 2 {
				return false
			}
			wrappers = append(wrappers, copyMarkdownWrapper{kind: typed.Kind(), level: typed.Level})
		case *ast.Link:
			wrappers = append(wrappers, copyMarkdownWrapper{kind: typed.Kind(), destination: string(typed.Destination), title: string(typed.Title)})
		default:
			if node.Type() == ast.TypeInline && node.Kind() != ast.KindParagraph {
				return false
			}
		}
		for child := node.FirstChild(); child != nil; child = child.NextSibling() {
			if visit(child, wrappers) {
				return true
			}
		}
		return false
	}
	if !visit(root, nil) || len(found) == 0 {
		return nil, false
	}
	return found, true
}

func partialMarkdownToken(source []byte, tokenStart, tokenEnd, leafStart, leafEnd, start, end int, visible string) (string, bool) {
	if tokenStart < 0 || leafStart <= tokenStart || leafEnd >= tokenEnd || tokenEnd > len(source) ||
		start < 0 || end > leafEnd-leafStart || start >= end || string(source[leafStart:leafEnd]) != visible {
		return "", false
	}
	fragment := source[tokenStart:tokenEnd]
	if !copyMarkdownFragmentMatches(fragment, visible) {
		return "", false
	}
	originalWrappers, originalOK := copyMarkdownWrappers(source, leafStart, leafEnd, true)
	tokenWrappers, tokenOK := copyMarkdownWrappers(append(append([]byte(nil), fragment...), '\n'), leafStart-tokenStart, leafEnd-tokenStart, false)
	if !originalOK || !tokenOK || !slices.Equal(originalWrappers, tokenWrappers) {
		return "", false
	}
	selected := source[leafStart+start : leafStart+end]
	result := make([]byte, 0, len(fragment)-(end-start)+len(selected))
	result = append(result, source[tokenStart:leafStart]...)
	result = append(result, selected...)
	result = append(result, source[leafEnd:tokenEnd]...)
	if !copyMarkdownFragmentMatches(result, string(selected)) {
		return "", false
	}
	reparsedWrappers, reparsedOK := copyMarkdownWrappers(append(append([]byte(nil), result...), '\n'), leafStart-tokenStart, leafStart-tokenStart+len(selected), false)
	if !reparsedOK || !slices.Equal(originalWrappers, reparsedWrappers) {
		return "", false
	}
	return string(result), true
}

func CrossBlockEdgeAt(source []byte, block Block, visibleOffset int, selectedEnd bool) (CrossBlockEdge, error) {
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End < block.Start || block.End > len(source) {
		return CrossBlockEdge{}, ErrStaleBlock
	}
	if !block.Editable || block.IsCard() || visibleOffset < 0 || visibleOffset > len(block.Visible) || !utf8.ValidString(block.Visible[:visibleOffset]) {
		return CrossBlockEdge{}, ErrReadOnlyBlock
	}
	if visibleOffset == 0 {
		return CrossBlockEdge{Offset: block.Start}, nil
	}
	if visibleOffset == len(block.Visible) {
		return CrossBlockEdge{Offset: block.End}, nil
	}
	if block.literalInline != nil {
		// Encoded plain text has exact atom boundaries. Partial styled ranges
		// still need the command layer's marker repair and cannot be raw slices.
		if block.literalStyled {
			return CrossBlockEdge{}, ErrReadOnlyBlock
		}
		cell := Cell{Start: block.Start, End: block.End, Visible: block.Visible, inline: block.literalInline}
		at := CellSourceOffset(string(source), cell, visibleOffset)
		if CellVisibleOffset(string(source), cell, at) == visibleOffset {
			return CrossBlockEdge{Offset: at}, nil
		}
		return CrossBlockEdge{}, ErrReadOnlyBlock
	}
	if !block.styled {
		if string(source[block.Start:block.End]) != block.Visible {
			return CrossBlockEdge{}, ErrReadOnlyBlock
		}
		return CrossBlockEdge{Offset: block.Start + visibleOffset}, nil
	}
	if len(block.parts) == 0 && block.Kind == Paragraph && block.textFrom > block.Start && block.textTo < block.End &&
		string(source[block.textFrom:block.textTo]) == block.Visible {
		open, close := source[block.Start:block.textFrom], source[block.textTo:block.End]
		if bytes.Equal(open, close) && (bytes.Equal(open, []byte("*")) || bytes.Equal(open, []byte("**")) || bytes.Equal(open, []byte("_")) || bytes.Equal(open, []byte("__"))) {
			return CrossBlockEdge{Offset: block.textFrom + visibleOffset, Retain: string(open)}, nil
		}
	}
	validPart := func(part inlinePart) bool {
		return part.crossSafe && part.visibleStart >= 0 && part.visibleEnd <= len(block.Visible) && part.visibleStart < part.visibleEnd &&
			part.rawStart >= block.Start && part.rawStart <= part.sourceStart && part.sourceStart <= part.sourceEnd &&
			part.sourceEnd <= part.rawEnd && part.rawEnd <= block.End &&
			string(source[part.sourceStart:part.sourceEnd]) == block.Visible[part.visibleStart:part.visibleEnd]
	}
	for _, part := range block.parts {
		if visibleOffset > part.visibleStart && visibleOffset < part.visibleEnd {
			if validPart(part) {
				edge := CrossBlockEdge{Offset: part.sourceStart + visibleOffset - part.visibleStart}
				if selectedEnd {
					edge.Retain = string(source[part.rawStart:part.sourceStart])
				} else {
					edge.Retain = string(source[part.sourceEnd:part.rawEnd])
				}
				return edge, nil
			}
			return CrossBlockEdge{}, ErrReadOnlyBlock
		}
	}
	if selectedEnd {
		for index := len(block.parts) - 1; index >= 0; index-- {
			part := block.parts[index]
			if visibleOffset == part.visibleEnd && validPart(part) {
				return CrossBlockEdge{Offset: part.rawEnd}, nil
			}
		}
	} else {
		for _, part := range block.parts {
			if visibleOffset == part.visibleStart && validPart(part) {
				return CrossBlockEdge{Offset: part.rawStart}, nil
			}
		}
	}
	return CrossBlockEdge{}, ErrReadOnlyBlock
}

// ReplaceSelection edits a visible range spanning simple inline style groups.
// It keeps source outside those groups byte-identical and rejects a candidate
// whose reparsed visible text or block position differs from the requested edit.
func ReplaceSelection(source []byte, block Block, start, end int, replacement string) ([]byte, error) {
	if block.literalInline != nil {
		return nil, ErrReadOnlyBlock
	}
	if block.IsCard() {
		return replaceCardRange(source, block, start, end, replacement)
	}
	if replacement == "" {
		if next, err := RemoveInlineToken(source, block, start, end); err == nil {
			return next, nil
		}
	}
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End > len(source) {
		return nil, ErrStaleBlock
	}
	if !block.Editable || block.Kind != Paragraph || len(block.parts) < 2 || start < 0 || end <= start || end > len(block.Visible) || !utf8.ValidString(block.Visible[:start]) || !utf8.ValidString(block.Visible[:end]) || !utf8.ValidString(replacement) || bytes.ContainsAny([]byte(replacement), "\x00\r\n") {
		return nil, ErrReadOnlyBlock
	}
	first, last := -1, -1
	for index, part := range block.parts {
		if start >= part.visibleStart && start < part.visibleEnd {
			first = index
		}
		if end > part.visibleStart && end <= part.visibleEnd {
			last = index
		}
	}
	if first < 0 || last <= first {
		return nil, ErrReadOnlyBlock
	}
	for index := first; index <= last; index++ {
		part := block.parts[index]
		if !part.crossSafe || part.rawStart < block.Start || part.rawEnd > block.End || part.rawStart > part.sourceStart || part.rawEnd < part.sourceEnd || index > first && block.parts[index-1].rawEnd > part.rawStart {
			return nil, ErrReadOnlyBlock
		}
	}
	begin, finish := block.parts[first], block.parts[last]
	insert := make([]byte, 0, len(replacement)+end-start)
	if start > begin.visibleStart {
		insert = append(insert, source[begin.rawStart:begin.sourceStart]...)
		insert = append(insert, source[begin.sourceStart:begin.sourceStart+start-begin.visibleStart]...)
		insert = append(insert, source[begin.sourceEnd:begin.rawEnd]...)
	}
	insert = append(insert, replacement...)
	if end < finish.visibleEnd {
		insert = append(insert, source[finish.rawStart:finish.sourceStart]...)
		insert = append(insert, source[finish.sourceStart+end-finish.visibleStart:finish.sourceEnd]...)
		insert = append(insert, source[finish.sourceEnd:finish.rawEnd]...)
	}
	next := make([]byte, 0, len(source)-finish.rawEnd+begin.rawStart+len(insert))
	next = append(next, source[:begin.rawStart]...)
	next = append(next, insert...)
	next = append(next, source[finish.rawEnd:]...)
	want := block.Visible[:start] + replacement + block.Visible[end:]
	wantEnd := block.End + len(insert) - (finish.rawEnd - begin.rawStart)
	for _, candidate := range Parse(next) {
		if candidate.Kind == block.Kind && candidate.Start == block.Start && candidate.End == wantEnd && candidate.Visible == want && candidate.Editable {
			return next, nil
		}
	}
	return nil, ErrReadOnlyBlock
}

func RemoveInlineToken(source []byte, block Block, start, end int) ([]byte, error) {
	if block.literalInline != nil {
		return nil, ErrReadOnlyBlock
	}
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End > len(source) {
		return nil, ErrStaleBlock
	}
	if !block.Editable || block.Kind != Paragraph || start < 0 || start >= end || end > len(block.Visible) ||
		!utf8.ValidString(block.Visible[:start]) || !utf8.ValidString(block.Visible[:end]) {
		return nil, ErrReadOnlyBlock
	}
	visible := block.Visible[:start] + block.Visible[end:]
	for _, part := range block.parts {
		if !part.crossSafe || part.link || part.visibleStart != start || part.visibleEnd != end ||
			part.rawStart < block.Start || part.rawStart >= part.sourceStart || part.sourceEnd >= part.rawEnd || part.rawEnd > block.End {
			continue
		}
		next := make([]byte, 0, len(source)-(part.rawEnd-part.rawStart))
		next = append(next, source[:part.rawStart]...)
		next = append(next, source[part.rawEnd:]...)
		for _, candidate := range Parse(next) {
			if candidate.Kind == block.Kind && candidate.Start == block.Start &&
				candidate.End == block.End-(part.rawEnd-part.rawStart) && candidate.Visible == visible && candidate.Editable &&
				candidate.Task == block.Task && candidate.Checked == block.Checked {
				return next, nil
			}
		}
		return nil, ErrReadOnlyBlock
	}
	return nil, ErrReadOnlyBlock
}

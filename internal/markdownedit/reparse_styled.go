package markdownedit

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// PlanOrdinaryBlockPatch maps a visible edit back to the exact source range.
// Styled blocks use their verified inline parts; encoded literal blocks use
// their projected atoms. No parser is invoked.
func PlanOrdinaryBlockPatch(source []byte, block Block, visibleText string) (SourcePatch, bool) {
	if !block.Editable || block.Start < 0 || block.End > len(source) || block.Start > block.End {
		return SourcePatch{}, false
	}
	if !utf8.ValidString(visibleText) || sourceFingerprint(source) != block.source {
		return SourcePatch{}, false
	}
	if block.literalInline != nil {
		return planLiteralInlinePatch(source, block, visibleText)
	}
	if !block.styled {
		if !bytesEqualStr(source[block.Start:block.End], block.Visible) {
			return SourcePatch{}, false
		}
		start, endBefore, endAfter := visibleDiff(block.Visible, visibleText)
		return SourcePatch{Start: block.Start + start, End: block.Start + endBefore, Text: visibleText[start:endAfter]}, true
	}
	if len(block.parts) == 0 {
		if block.textFrom < block.Start || block.textTo > block.End || block.textFrom > block.textTo {
			return SourcePatch{}, false
		}
		// Standalone links and whitespace appended after a styled token are
		// placed outside the delimiters by Replace; defer to that path so the
		// WYSIWYG boundary semantics stay identical.
		if (block.standaloneLink || block.trailingLink) && len(visibleText) > len(block.Visible) &&
			strings.HasPrefix(visibleText, block.Visible) {
			return SourcePatch{}, false
		}
		if styledWhitespaceAppend(block, visibleText) {
			return SourcePatch{}, false
		}
		start, endBefore, endAfter := visibleDiff(block.Visible, visibleText)
		return SourcePatch{Start: block.textFrom + start, End: block.textFrom + endBefore, Text: visibleText[start:endAfter]}, true
	}
	if block.trailingLink && len(visibleText) > len(block.Visible) && strings.HasPrefix(visibleText, block.Visible) {
		return SourcePatch{}, false
	}
	if styledWhitespaceAppend(block, visibleText) {
		return SourcePatch{}, false
	}
	oldStart, oldEnd, newEnd := visibleDiff(block.Visible, visibleText)
	for _, part := range block.parts {
		if part.link && oldStart == oldEnd && oldStart == part.visibleEnd {
			continue
		}
		if oldStart < part.visibleStart || oldEnd > part.visibleEnd {
			continue
		}
		if oldStart == part.visibleStart && oldEnd == part.visibleEnd && strings.TrimSpace(visibleText[oldStart:newEnd]) == "" &&
			(part.link || part.rawStart < part.sourceStart && part.sourceEnd < part.rawEnd) {
			return SourcePatch{}, false
		}
		start := part.sourceStart + oldStart - part.visibleStart
		end := part.sourceStart + oldEnd - part.visibleStart
		if start < block.Start || end > block.End || start > end {
			return SourcePatch{}, false
		}
		return SourcePatch{Start: start, End: end, Text: visibleText[oldStart:newEnd]}, true
	}
	return SourcePatch{}, false
}

// styledWhitespaceAppend reports edits that Replace handles by appending or
// prepending outside a styled token's delimiters rather than inside it.
func styledWhitespaceAppend(block Block, visibleText string) bool {
	if len(visibleText) <= len(block.Visible) {
		return false
	}
	if strings.HasPrefix(visibleText, block.Visible) {
		return strings.Trim(visibleText[len(block.Visible):], " ") == ""
	}
	if strings.HasSuffix(visibleText, block.Visible) {
		return strings.Trim(visibleText[:len(visibleText)-len(block.Visible)], "\u00a0") == ""
	}
	return false
}

func planLiteralInlinePatch(source []byte, block Block, visibleText string) (SourcePatch, bool) {
	start, end, newEnd := visibleDiff(block.Visible, visibleText)
	if start == end && start == newEnd {
		return SourcePatch{Start: block.Start, End: block.Start, Text: ""}, true
	}
	cell := Cell{Start: block.Start, End: block.End, Visible: block.Visible, inline: block.literalInline}
	if !CellTextBoundary(cell, start) || !CellTextBoundary(cell, end) ||
		strings.ContainsAny(visibleText[start:newEnd], "\r\n") || strings.ContainsAny(block.Visible[start:end], "\r\n") {
		return SourcePatch{}, false
	}
	from, to := literalCellSourceOffset(cell, start), literalCellSourceOffset(cell, end)
	if start < end {
		for _, unit := range block.literalInline.units {
			if start >= unit.visibleStart && start < unit.visibleEnd {
				from = unit.start
				break
			}
		}
	}
	if from < block.Start || to > block.End || from > to {
		return SourcePatch{}, false
	}
	return SourcePatch{Start: from, End: to, Text: visibleText[start:newEnd]}, true
}

func literalCellSourceOffset(cell Cell, visible int) int {
	units := cell.inline.units
	for _, unit := range units {
		if visible <= unit.visibleStart {
			return unit.start
		}
		if visible <= unit.visibleEnd {
			return unit.end
		}
	}
	if len(units) == 0 {
		return cell.Start
	}
	return units[len(units)-1].end
}

// styledBlockLocalSafe is the conservative escape hatch for block-local edits.
// Any syntax that can change block boundaries or resolve globally returns false.
func styledBlockLocalSafe(source []byte, block Block, patch SourcePatch, hasLinkDefs bool) bool {
	if !block.Editable || block.IsCard() || block.Task || block.literalInline != nil {
		return false
	}
	switch block.Kind {
	case Paragraph, Heading, Quote:
	default:
		return false
	}
	if patch.Start < block.Start || patch.End > block.End || patch.Start > patch.End || patch.Start < 0 || patch.End > len(source) {
		return false
	}
	oldRaw := source[block.Start:block.End]
	if len(bytes.TrimSpace(oldRaw)) == 0 {
		return false
	}
	switch block.Kind {
	case Heading:
		if !atxHeadingContentStart(source, block.Start) || bytes.ContainsAny(oldRaw, "\r\n") {
			return false
		}
	case Quote:
		if !singleQuoteContentStart(source, block.Start) || bytes.ContainsAny(oldRaw, "\r\n") {
			return false
		}
	}
	if patchSplitsCRLF(source, patch) {
		return false
	}
	updated := make([]byte, 0, len(oldRaw)+len(patch.Text)-(patch.End-patch.Start))
	updated = append(updated, source[block.Start:patch.Start]...)
	updated = append(updated, patch.Text...)
	updated = append(updated, source[patch.End:block.End]...)
	if len(bytes.TrimSpace(updated)) == 0 {
		return false
	}
	if hasBareCR(updated) {
		return false
	}
	if block.Kind == Heading || block.Kind == Quote {
		if bytes.ContainsAny(updated, "\r\n") {
			return false
		}
	}
	if updated[0] == '\n' || updated[0] == '\r' || updated[len(updated)-1] == '\n' || updated[len(updated)-1] == '\r' {
		return false
	}
	if hasBlankLine(updated) {
		return false
	}
	if !styledLinesSafe(updated) {
		return false
	}
	if tablePipeEscape(oldRaw, updated) {
		return false
	}
	if containsAnyBytes(oldRaw, updated, "]:", "][", "[^", "[!", "![") {
		return false
	}
	if bytes.IndexByte(oldRaw, '<') >= 0 || bytes.IndexByte(updated, '<') >= 0 {
		return false
	}
	if hasLinkDefs && (bytes.IndexAny(oldRaw, "[]") >= 0 || bytes.IndexAny(updated, "[]") >= 0) {
		return false
	}
	return true
}

func atxHeadingContentStart(source []byte, start int) bool {
	if start < 0 || start > len(source) {
		return false
	}
	lineStart := bytes.LastIndexByte(source[:start], '\n') + 1
	if lineStart == 0 && start >= 3 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
		lineStart = 3
	}
	prefix := source[lineStart:start]
	i := 0
	for i < len(prefix) && prefix[i] == ' ' && i < 3 {
		i++
	}
	hashes := 0
	for i+hashes < len(prefix) && prefix[i+hashes] == '#' && hashes < 7 {
		hashes++
	}
	if hashes == 0 || hashes > 6 {
		return false
	}
	rest := prefix[i+hashes:]
	if len(rest) == 0 {
		return false
	}
	for _, c := range rest {
		if c != ' ' && c != '\t' {
			return false
		}
	}
	return true
}

func singleQuoteContentStart(source []byte, start int) bool {
	if start < 0 || start > len(source) {
		return false
	}
	lineStart := bytes.LastIndexByte(source[:start], '\n') + 1
	if lineStart == 0 && start >= 3 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
		lineStart = 3
	}
	prefix := source[lineStart:start]
	i := 0
	for i < len(prefix) && prefix[i] == ' ' && i < 3 {
		i++
	}
	if i >= len(prefix) || prefix[i] != '>' {
		return false
	}
	rest := prefix[i+1:]
	for _, c := range rest {
		if c != ' ' && c != '\t' {
			return false
		}
	}
	return true
}

func patchSplitsCRLF(source []byte, patch SourcePatch) bool {
	if patch.Start > 0 && patch.Start < len(source) && source[patch.Start-1] == '\r' && source[patch.Start] == '\n' {
		return true
	}
	if patch.End > 0 && patch.End < len(source) && source[patch.End-1] == '\r' && source[patch.End] == '\n' {
		return true
	}
	return false
}

func hasBareCR(data []byte) bool {
	for i := 0; i < len(data); i++ {
		if data[i] == '\r' && (i+1 >= len(data) || data[i+1] != '\n') {
			return true
		}
	}
	return false
}

func hasBlankLine(data []byte) bool {
	start := 0
	for {
		end := bytes.IndexByte(data[start:], '\n')
		line := data[start:]
		if end >= 0 {
			line = data[start : start+end]
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(bytes.Trim(line, " \t")) == 0 {
			return true
		}
		if end < 0 {
			return false
		}
		start += end + 1
		if start >= len(data) {
			return true
		}
	}
}

func styledLinesSafe(updated []byte) bool {
	start := 0
	for {
		end := bytes.IndexByte(updated[start:], '\n')
		line := updated[start:]
		if end >= 0 {
			line = updated[start : start+end]
		}
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		if !styledLineSafe(line) {
			return false
		}
		if end < 0 {
			return true
		}
		start += end + 1
		if start >= len(updated) {
			return true
		}
	}
}

func styledLineSafe(line []byte) bool {
	spaces := 0
	for spaces < len(line) && line[spaces] == ' ' {
		spaces++
	}
	if spaces >= 4 || spaces < len(line) && line[spaces] == '\t' {
		return false
	}
	trimmed := line[spaces:]
	probe := trimmed
	for len(probe) > 0 && probe[0] == '>' {
		probe = probe[1:]
		if len(probe) > 0 && (probe[0] == ' ' || probe[0] == '\t') {
			probe = probe[1:]
		}
	}
	for _, marker := range []string{"```", "~~~", "$$", `\[`, `\begin{`, ":::"} {
		if bytes.HasPrefix(probe, []byte(marker)) {
			return false
		}
	}
	if len(trimmed) == 0 {
		return true
	}
	switch trimmed[0] {
	case '#', '>':
		return false
	}
	for _, marker := range []string{"- ", "* ", "+ ", "===", "---", "***", "___"} {
		if bytes.HasPrefix(trimmed, []byte(marker)) {
			return false
		}
	}
	if isOrderedListMarker(trimmed) || isSetextOrRuleLine(trimmed) {
		return false
	}
	return true
}

func isOrderedListMarker(line []byte) bool {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	return i > 0 && i < len(line) && (line[i] == '.' || line[i] == ')')
}

func isSetextOrRuleLine(line []byte) bool {
	trimmed := bytes.Trim(line, " \t")
	if len(trimmed) == 0 {
		return false
	}
	ch := trimmed[0]
	if ch != '=' && ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	count := 0
	for _, c := range trimmed {
		if c == ' ' || c == '\t' {
			continue
		}
		if c != ch {
			return false
		}
		count++
	}
	if ch == '=' || ch == '-' {
		return count >= 1
	}
	return count >= 3
}

func tablePipeEscape(oldRaw, updated []byte) bool {
	if !hasUnescapedPipe(oldRaw) && !hasUnescapedPipe(updated) {
		return false
	}
	if bytes.ContainsAny(oldRaw, "\n") || bytes.ContainsAny(updated, "\n") {
		return true
	}
	for _, raw := range [][]byte{oldRaw, updated} {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 && (trimmed[0] == '|' || trimmed[len(trimmed)-1] == '|') {
			return true
		}
	}
	return false
}

func hasUnescapedPipe(data []byte) bool {
	backslashes := 0
	for _, c := range data {
		if c == '\\' {
			backslashes++
			continue
		}
		if c == '|' && backslashes%2 == 0 {
			return true
		}
		backslashes = 0
	}
	return false
}

func containsAnyBytes(oldRaw, updated []byte, markers ...string) bool {
	for _, marker := range markers {
		needle := []byte(marker)
		if bytes.Contains(oldRaw, needle) || bytes.Contains(updated, needle) {
			return true
		}
	}
	return false
}

func (block Block) HasLiteralInline() bool { return block.literalInline != nil }

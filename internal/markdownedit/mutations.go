package markdownedit

import (
	"bytes"
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"unicode/utf8"
)

func Replace(source []byte, block Block, visibleText string) ([]byte, error) {
	if block.literalInline != nil {
		return replaceLiteralInline(source, block, visibleText)
	}
	if block.IsCard() {
		return replaceCard(source, block, visibleText)
	}
	if (block.Kind == Quote || block.Kind == Paragraph) && block.Editable && strings.Contains(block.Visible, "\n") {
		return replaceMultilineBlock(source, block, visibleText)
	}
	if !utf8.ValidString(visibleText) || bytes.ContainsAny([]byte(visibleText), "\r\n") {
		return nil, ErrReadOnlyBlock
	}
	if block.styled && block.Kind == Paragraph && sourceFingerprint(source) == block.source {
		first, last, replacementEnd := visibleDiff(block.Visible, visibleText)
		if first == replacementEnd && first < last {
			if next, err := RemoveInlineToken(source, block, first, last); err == nil {
				return next, nil
			}
		}
	}
	var next []byte
	var err error
	start, end, rawText, replaceRaw := 0, 0, "", false
	styledSimple := block.styled && (block.Kind == Paragraph || block.Kind == Heading)
	if block.styled && len(visibleText) > len(block.Visible) && strings.HasSuffix(visibleText, block.Visible) &&
		strings.Trim(visibleText[:len(visibleText)-len(block.Visible)], "\u00a0") == "" {
		start, end, rawText, replaceRaw = block.Start, block.Start, visibleText[:len(visibleText)-len(block.Visible)], true
	} else if block.styled && block.trailingLink && len(visibleText) > len(block.Visible) && strings.HasPrefix(visibleText, block.Visible) {
		start, end, rawText, replaceRaw = block.End, block.End, visibleText[len(block.Visible):], true
	} else if styledSimple && len(visibleText) > len(block.Visible) && strings.HasPrefix(visibleText, block.Visible) && strings.Trim(visibleText[len(block.Visible):], " ") == "" {
		start, end, rawText, replaceRaw = block.End, block.End, visibleText[len(block.Visible):], true
	} else if styledSimple && len(visibleText) < len(block.Visible) && strings.HasPrefix(block.Visible, visibleText) {
		if suffixStart, ok := plainStyledSuffixStart(block, len(visibleText)); ok {
			start, end, replaceRaw = suffixStart, block.End, true
		}
	}
	if replaceRaw {
		if sourceFingerprint(source) != block.source || !block.Editable || block.End < block.Start || block.End > len(source) {
			return nil, ErrStaleBlock
		}
		next = make([]byte, 0, len(source)-end+start+len(rawText))
		next = append(next, source[:start]...)
		next = append(next, rawText...)
		next = append(next, source[end:]...)
	} else {
		next, err = PatchRaw(source, block, visibleText)
	}
	if err != nil {
		if errors.Is(err, ErrReadOnlyBlock) && block.styled && len(block.parts) > 1 {
			start, end, newEnd := visibleDiff(block.Visible, visibleText)
			if start < end {
				return ReplaceSelection(source, block, start, end, visibleText[start:newEnd])
			}
		}
		return nil, err
	}
	wantedEnd := block.Start + len(visibleText)
	if block.styled {
		wantedEnd = block.End + len(visibleText) - len(block.Visible)
	}
	for _, candidate := range Parse(next) {
		if candidate.Kind == block.Kind && candidate.Start == block.Start && candidate.End == wantedEnd && candidate.Visible == visibleText && candidate.Editable && candidate.styled == block.styled && candidate.Task == block.Task && candidate.Checked == block.Checked {
			return next, nil
		}
	}
	return nil, ErrReadOnlyBlock
}

func (block Block) StandaloneLink() bool {
	return block.Editable && block.standaloneLink && len(block.parts) == 0
}

func ReplaceAfterStandaloneLink(source []byte, block Block, visibleText string) ([]byte, error) {
	if !block.StandaloneLink() || len(visibleText) <= len(block.Visible) || !strings.HasPrefix(visibleText, block.Visible) {
		return nil, ErrReadOnlyBlock
	}
	block.trailingLink = true
	return Replace(source, block, visibleText)
}

func ReplaceAfterLinkAt(source []byte, block Block, visibleText string, visibleOffset, sourceOffset int) ([]byte, error) {
	if sourceFingerprint(source) != block.source {
		return nil, ErrStaleBlock
	}
	if block.Kind != Paragraph || !block.Editable || block.Start < 0 || block.End > len(source) ||
		visibleOffset < 0 || visibleOffset > len(block.Visible) || sourceOffset < 1 || sourceOffset > len(source) ||
		sourceOffset <= block.Start || sourceOffset > block.End || source[sourceOffset-1] != ')' ||
		!utf8.ValidString(visibleText) || strings.ContainsAny(visibleText, "\r\n") ||
		!utf8.ValidString(block.Visible[:visibleOffset]) || len(visibleText) <= len(block.Visible) ||
		!strings.HasPrefix(visibleText, block.Visible[:visibleOffset]) || !strings.HasSuffix(visibleText, block.Visible[visibleOffset:]) {
		return nil, ErrReadOnlyBlock
	}
	inserted := visibleText[visibleOffset : len(visibleText)-len(block.Visible)+visibleOffset]
	next := make([]byte, 0, len(source)+len(inserted))
	next = append(next, source[:sourceOffset]...)
	next = append(next, inserted...)
	next = append(next, source[sourceOffset:]...)
	for _, candidate := range Parse(next) {
		if candidate.Kind == block.Kind && candidate.Start == block.Start && candidate.End == block.End+len(inserted) &&
			candidate.Visible == visibleText && candidate.Editable {
			return next, nil
		}
	}
	return nil, ErrReadOnlyBlock
}

func plainStyledSuffixStart(block Block, visiblePrefix int) (int, bool) {
	if visiblePrefix <= 0 || len(block.parts) < 2 {
		return 0, false
	}
	sourceStart, sourcePosition, visiblePosition := -1, -1, visiblePrefix
	for _, part := range block.parts {
		if part.visibleStart < visiblePrefix {
			continue
		}
		if sourceStart < 0 {
			if part.visibleStart != visiblePrefix {
				return 0, false
			}
			sourceStart, sourcePosition = part.sourceStart, part.sourceStart
		}
		if part.visibleStart != visiblePosition || part.sourceStart != sourcePosition || part.rawStart != part.sourceStart || part.rawEnd != part.sourceEnd {
			return 0, false
		}
		visiblePosition, sourcePosition = part.visibleEnd, part.sourceEnd
	}
	return sourceStart, sourceStart > block.Start && sourcePosition == block.End && visiblePosition == len(block.Visible)
}

func ReplaceCode(source []byte, block Block, visible string) ([]byte, error) {
	if sourceFingerprint(source) != block.source {
		return nil, ErrStaleBlock
	}
	code := block.Code
	if block.Kind != FencedCode || !code.Editable || code.Start < 1 || code.End < code.Start || code.End > len(source) || !utf8.ValidString(visible) || strings.ContainsAny(visible, "\r\x00") {
		return nil, ErrReadOnlyBlock
	}
	if visible == code.Visible {
		return append([]byte(nil), source...), nil
	}
	newline := "\n"
	if code.Start >= 2 && source[code.Start-2] == '\r' {
		newline = "\r\n"
	}
	body := strings.ReplaceAll(visible, "\n", newline)
	if visible != "" && !code.SingleLine {
		body += newline
	}
	next := make([]byte, 0, len(source)-code.End+code.Start+len(body))
	next = append(next, source[:code.Start]...)
	next = append(next, body...)
	next = append(next, source[code.End:]...)
	before := Parse(source)
	after := Parse(next)
	if len(before) != len(after) {
		return nil, ErrReadOnlyBlock
	}
	for index, candidate := range before {
		if candidate.Kind == FencedCode && candidate.Code.Start == code.Start {
			updated := after[index]
			if updated.Kind == FencedCode && updated.Code.Editable && updated.Code.Start == code.Start && updated.Code.End == code.Start+len(body) && updated.Code.Info == code.Info && updated.Code.Visible == visible && updated.Code.Math == code.Math && updated.Code.SingleLine == code.SingleLine {
				return next, nil
			}
			break
		}
	}
	return nil, ErrReadOnlyBlock
}

func ReplaceCell(source []byte, table Block, row, column int, visible string) ([]byte, error) {
	if sourceFingerprint(source) != table.source {
		return nil, ErrStaleBlock
	}
	if table.Kind != Table || row < 0 || column < 0 || !utf8.ValidString(visible) || strings.ContainsRune(visible, 0) {
		return nil, ErrReadOnlyBlock
	}
	index := -1
	for candidate := range table.Cells {
		if table.Cells[candidate].Row == row && table.Cells[candidate].Column == column {
			index = candidate
			break
		}
	}
	if index < 0 {
		return nil, ErrReadOnlyBlock
	}
	cell := table.Cells[index]
	if !cell.Editable || cell.Start < 0 || cell.End < cell.Start || cell.End > len(source) || decodeCell(string(source[cell.Start:cell.End])) != cell.Visible {
		return nil, ErrReadOnlyBlock
	}
	a, b, c := visibleDiff(cell.Visible, visible)
	from, to := CellSourceOffset(string(source), cell, a), CellSourceOffset(string(source), cell, b)
	encoded := string(source[cell.Start:from]) + CellText(visible[a:c]) + string(source[to:cell.End])
	// An untouched internal space may become a structural edge after deletion.
	left := len(encoded) - len(strings.TrimLeft(encoded, " \t"))
	if left > 0 {
		encoded = CellText(encoded[:left]) + encoded[left:]
	}
	right := len(strings.TrimRight(encoded, " \t"))
	if right < len(encoded) {
		encoded = encoded[:right] + CellText(encoded[right:])
	}
	next := make([]byte, 0, len(source)-cell.End+cell.Start+len(encoded))
	next = append(next, source[:cell.Start]...)
	next = append(next, encoded...)
	next = append(next, source[cell.End:]...)
	rightPadding := 0
	for cell.End+rightPadding < len(source) && (source[cell.End+rightPadding] == ' ' || source[cell.End+rightPadding] == '\t') {
		rightPadding++
	}
	for _, candidate := range Parse(next) {
		if candidate.Kind != Table || len(candidate.Cells) != len(table.Cells) {
			continue
		}
		valid := true
		for position, updated := range candidate.Cells {
			original := table.Cells[position]
			if updated.Row != original.Row || updated.Column != original.Column {
				valid = false
				break
			}
			if position == index {
				validRange := updated.Start == cell.Start && updated.End == cell.Start+len(encoded)
				if visible == "" {
					validRange = updated.Start == updated.End && updated.Start >= cell.Start && updated.Start <= cell.Start+rightPadding
				}
				if !updated.Editable || !validRange || updated.Visible != visible {
					valid = false
					break
				}
			} else if updated.Visible != original.Visible {
				valid = false
				break
			}
		}
		if valid {
			return next, nil
		}
	}
	return nil, ErrReadOnlyBlock
}

func ToggleTask(source []byte, block Block) ([]byte, error) {
	if sourceFingerprint(source) != block.source || block.TaskStart < 0 || block.TaskStart+3 > len(source) {
		return nil, ErrStaleBlock
	}
	if !block.Task || source[block.TaskStart] != '[' || source[block.TaskStart+2] != ']' {
		return nil, ErrReadOnlyBlock
	}
	next := append([]byte(nil), source...)
	if block.Checked {
		next[block.TaskStart+1] = ' '
	} else {
		next[block.TaskStart+1] = 'x'
	}
	for _, candidate := range Parse(next) {
		if candidate.Kind == ListItem && candidate.Task && candidate.Checked != block.Checked && candidate.Visible == block.Visible && candidate.Start == block.Start && candidate.TaskStart == block.TaskStart {
			return next, nil
		}
	}
	return nil, ErrReadOnlyBlock
}

func PatchRaw(source []byte, block Block, visibleText string) ([]byte, error) {
	if block.literalInline != nil {
		return replaceLiteralInline(source, block, visibleText)
	}
	if block.IsCard() {
		return replaceCard(source, block, visibleText)
	}
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End > len(source) || block.Start >= block.End {
		return nil, ErrStaleBlock
	}
	if !block.Editable || !utf8.ValidString(visibleText) {
		return nil, ErrReadOnlyBlock
	}
	start, end := block.Start, block.End
	if block.styled {
		if len(block.parts) > 0 {
			oldStart, oldEnd, newEnd := visibleDiff(block.Visible, visibleText)
			matched := false
			for _, part := range block.parts {
				if part.link && oldStart == oldEnd && oldStart == part.visibleEnd {
					continue
				}
				if oldStart >= part.visibleStart && oldEnd <= part.visibleEnd {
					if part.link && oldStart == part.visibleStart && oldEnd == part.visibleEnd &&
						strings.TrimSpace(visibleText[oldStart:newEnd]) == "" {
						return nil, ErrReadOnlyBlock
					}
					start = part.sourceStart + oldStart - part.visibleStart
					end = part.sourceStart + oldEnd - part.visibleStart
					visibleText = visibleText[oldStart:newEnd]
					matched = true
					break
				}
			}
			if !matched {
				return nil, ErrReadOnlyBlock
			}
		} else {
			start, end = block.textFrom, block.textTo
		}
		if start < block.Start || end > block.End || start > end {
			return nil, ErrStaleBlock
		}
	}
	next := make([]byte, 0, len(source)-end+start+len(visibleText))
	next = append(next, source[:start]...)
	next = append(next, visibleText...)
	next = append(next, source[end:]...)
	return next, nil
}

func EditableRange(block Block, start, end int) bool {
	if !block.Editable || start < 0 || end < start || end > len(block.Visible) || !utf8.ValidString(block.Visible[:start]) || !utf8.ValidString(block.Visible[:end]) {
		return false
	}
	// Encoded text uses the locator's exact source boundaries. The native
	// adapter routes it through the same source-patch command as mixed styles.
	if block.literalInline != nil {
		return false
	}
	if !block.styled || len(block.parts) == 0 {
		return true
	}
	for _, part := range block.parts {
		if start >= part.visibleStart && end <= part.visibleEnd {
			return true
		}
	}
	return false
}

func ToggleInline(source []byte, block Block, start, end int, marker string) ([]byte, error) {
	if block.literalInline != nil {
		return nil, ErrReadOnlyBlock
	}
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End > len(source) {
		return nil, ErrStaleBlock
	}
	closing := marker
	switch marker {
	case "**", "*", "~~", "`", "==":
	case "<u>", "<sub>", "<sup>":
		closing = "</" + marker[1:]
	default:
		return nil, ErrReadOnlyBlock
	}
	if !block.Editable || block.Kind != Paragraph || start < 0 || start >= end || end > len(block.Visible) || !utf8.ValidString(block.Visible[:start]) || !utf8.ValidString(block.Visible[:end]) {
		return nil, ErrReadOnlyBlock
	}
	parts := block.parts
	if len(parts) == 0 {
		from, to := block.Start, block.End
		if block.styled {
			from, to = block.textFrom, block.textTo
		}
		parts = []inlinePart{{visibleStart: 0, visibleEnd: len(block.Visible), sourceStart: from, sourceEnd: to}}
	}
	for _, part := range parts {
		if start < part.visibleStart || end > part.visibleEnd {
			continue
		}
		from := part.sourceStart + start - part.visibleStart
		to := part.sourceStart + end - part.visibleStart
		selected := block.Visible[start:end]
		replacement := marker + selected + closing
		if start == part.visibleStart && end == part.visibleEnd && from >= len(marker) && to+len(closing) <= len(source) && string(source[from-len(marker):from]) == marker && string(source[to:to+len(closing)]) == closing {
			if !(marker == "*" && from >= 2 && to+2 <= len(source) && string(source[from-2:from]) == "**" && string(source[to:to+2]) == "**") {
				from -= len(marker)
				to += len(closing)
				replacement = selected
			}
		} else if from >= 2 && to+2 <= len(source) && string(source[from-2:from]) == "**" && string(source[to:to+2]) == "**" && marker == "**" {
			return nil, ErrReadOnlyBlock
		}
		next := make([]byte, 0, len(source)+len(replacement)-(to-from))
		next = append(next, source[:from]...)
		next = append(next, replacement...)
		next = append(next, source[to:]...)
		for _, candidate := range Parse(next) {
			if candidate.Kind == block.Kind && candidate.Start == block.Start && candidate.Visible == block.Visible && candidate.Editable {
				return next, nil
			}
		}
		return nil, ErrReadOnlyBlock
	}
	return nil, ErrReadOnlyBlock
}

func LinkSelection(source []byte, block Block, start, end int, destination string) ([]byte, error) {
	next, _, err := LinkSelectionWithPatch(source, block, start, end, destination)
	return next, err
}

func LinkSelectionWithPatch(source []byte, block Block, start, end int, destination string) ([]byte, SourcePatch, error) {
	if block.literalInline != nil {
		return nil, SourcePatch{}, ErrReadOnlyBlock
	}
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End > len(source) {
		return nil, SourcePatch{}, ErrStaleBlock
	}
	if !block.Editable || block.Kind != Paragraph || !SafeLinkURL(destination) || start < 0 || start >= end || end > len(block.Visible) || !utf8.ValidString(block.Visible[:start]) || !utf8.ValidString(block.Visible[:end]) {
		return nil, SourcePatch{}, ErrReadOnlyBlock
	}
	parts := block.parts
	if len(parts) == 0 {
		from, to := block.Start, block.End
		if block.styled {
			from, to = block.textFrom, block.textTo
		}
		parts = []inlinePart{{visibleStart: 0, visibleEnd: len(block.Visible), sourceStart: from, sourceEnd: to}}
	}
	for _, part := range parts {
		if start < part.visibleStart || end > part.visibleEnd {
			continue
		}
		from := part.sourceStart + start - part.visibleStart
		to := part.sourceStart + end - part.visibleStart
		replacement := "[" + block.Visible[start:end] + "](" + destination + ")"
		next := make([]byte, 0, len(source)+len(replacement)-(to-from))
		next = append(next, source[:from]...)
		next = append(next, replacement...)
		next = append(next, source[to:]...)
		for _, candidate := range Parse(next) {
			if candidate.Kind == block.Kind && candidate.Start == block.Start && candidate.Visible == block.Visible && candidate.Editable {
				return next, SourcePatch{Start: from, End: to, Text: replacement}, nil
			}
		}
		return nil, SourcePatch{}, ErrReadOnlyBlock
	}
	return nil, SourcePatch{}, ErrReadOnlyBlock
}

func SafeLinkURL(destination string) bool {
	if destination == "" || strings.TrimSpace(destination) != destination || strings.ContainsAny(destination, "()<> \\ \t\r\n") {
		return false
	}
	parsed, err := url.Parse(destination)
	if err != nil {
		return false
	}
	// Literal brackets are valid only around an IPv6 host. All other
	// brackets must be escaped before building a Markdown destination.
	if strings.ContainsAny(destination, "[]") {
		ip, err := netip.ParseAddr(parsed.Hostname())
		if err != nil || !ip.Is6() || !strings.HasPrefix(parsed.Host, "[") || strings.Count(destination, "[") != 1 || strings.Count(destination, "]") != 1 {
			return false
		}
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return parsed.Host != ""
	case "mailto":
		return parsed.Opaque != ""
	default:
		return false
	}
}

func visibleDiff(before, after string) (start, endBefore, endAfter int) {
	for start < len(before) && start < len(after) {
		original, originalSize := utf8.DecodeRuneInString(before[start:])
		replacement, replacementSize := utf8.DecodeRuneInString(after[start:])
		if original != replacement || originalSize != replacementSize {
			break
		}
		start += originalSize
	}
	endBefore, endAfter = len(before), len(after)
	for endBefore > start && endAfter > start {
		original, originalSize := utf8.DecodeLastRuneInString(before[:endBefore])
		replacement, replacementSize := utf8.DecodeLastRuneInString(after[:endAfter])
		if original != replacement || originalSize != replacementSize {
			break
		}
		endBefore -= originalSize
		endAfter -= replacementSize
	}
	return start, endBefore, endAfter
}

package markdownedit

import (
	"bytes"
	"strings"
)

// PatchListExit promotes one item to prose without making it a lazy
// continuation of the previous item or swallowing the following list.
func PatchListExit(src []byte, b Block, nl string) (SourcePatch, int, error) {
	if b.source != sourceFingerprint(src) {
		return SourcePatch{}, 0, ErrStaleBlock
	}
	if b.List == nil || !b.Editable || b.Kind != ListItem || nl != "\n" && nl != "\r\n" {
		return SourcePatch{}, 0, ErrReadOnlyBlock
	}
	m := b.List
	if b.Visible == "" {
		patch, err := ExitEmptyList(src, b)
		return patch, patch.Start + len(patch.Text), err
	}
	end, err := listBranchEnd(src, *m)
	if err != nil {
		return SourcePatch{}, 0, err
	}
	start := m.Content
	if b.Task {
		start = b.Start
	}
	var out strings.Builder
	if m.Line > 0 && src[m.Line-1] == '\n' {
		prev := src[:m.Line-len(lineEndingBefore(src, m.Line))]
		if len(bytes.TrimSpace(prev[bytes.LastIndexByte(prev, '\n')+1:])) > 0 {
			out.WriteString(nl)
		}
	}
	target := m.Line + out.Len()
	firstEnd := nextLine(src, m.Line)
	out.Write(src[start:firstEnd])
	// The former children retain their subtrees as a separate list.
	if firstEnd < end {
		if firstEnd > b.End {
			out.WriteString(nl)
		}
		shift := m.Content - m.Line
		for line := firstEnd; line < end; {
			stop := nextLine(src, line)
			text := src[line:stop]
			if len(bytes.TrimSpace(text)) != 0 {
				if len(text) < shift || len(bytes.Trim(text[:shift], " ")) != 0 {
					return SourcePatch{}, 0, ErrReadOnlyBlock
				}
				text = text[shift:]
			}
			out.Write(text)
			line = stop
		}
	} else if end < len(src) && len(bytes.TrimSpace(src[end:nextLine(src, end)])) > 0 {
		out.WriteString(nl)
	}
	patch := SourcePatch{Start: m.Line, End: end, Text: out.String()}
	for _, v := range Parse(patch.apply(src)) {
		if v.Kind == Paragraph && v.Start == target && v.Visible == b.Visible {
			return patch, target, nil
		}
	}
	return SourcePatch{}, 0, ErrReadOnlyBlock
}

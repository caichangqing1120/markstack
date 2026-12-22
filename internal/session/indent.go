package session

import (
	"strings"
	"unicode/utf8"

	"markstack/internal/workspace"
)

func CompactSourceIndent(source string, edits []Replacement) Replacement {
	if len(edits) == 1 {
		return edits[0]
	}
	start, end := edits[0].Range.Start, edits[len(edits)-1].Range.End
	source = source[workspace.ByteOffsetOfRune(source, start):]
	position := start
	var replacement strings.Builder
	for _, edit := range edits {
		prefix := workspace.ByteOffsetOfRune(source, edit.Range.Start-position)
		replacement.WriteString(source[:prefix])
		replacement.WriteString(edit.Text)
		source = source[prefix+workspace.ByteOffsetOfRune(source[prefix:], edit.Range.End-edit.Range.Start):]
		position = edit.Range.End
	}
	return Replacement{Range: Range{Start: start, End: end}, Text: replacement.String()}
}

func IndentReplacements(source string, selection Range, caret int, outdent bool, tabSize int) ([]Replacement, Range) {
	start := workspace.ByteOffsetOfRune(source, selection.Start)
	end := workspace.ByteOffsetOfRune(source, selection.End)
	lineStart := strings.LastIndexByte(source[:start], '\n') + 1
	last := end
	if last > start && source[last-1] == '\n' {
		last--
	}
	lineEnd := len(source)
	if next := strings.IndexByte(source[last:], '\n'); next >= 0 {
		lineEnd = last + next
	}
	lines := strings.Split(source[lineStart:lineEnd], "\n")
	position := utf8.RuneCountInString(source[:lineStart])
	var edits []Replacement
	for _, line := range lines {
		if outdent {
			remove := 0
			if strings.HasPrefix(line, "\t") {
				remove = 1
			} else {
				for remove < tabSize && remove < len(line) && line[remove] == ' ' {
					remove++
				}
			}
			if remove > 0 {
				edits = append(edits, Replacement{Range: Range{Start: position, End: position + remove}})
			}
		} else {
			edits = append(edits, Replacement{Range: Range{Start: position, End: position}, Text: "\t"})
		}
		position += utf8.RuneCountInString(line) + 1
	}
	mapPosition := func(original int) int {
		delta := 0
		for _, edit := range edits {
			if original < edit.Range.Start {
				break
			}
			if original <= edit.Range.End {
				return edit.Range.Start + delta
			}
			delta += utf8.RuneCountInString(edit.Text) - (edit.Range.End - edit.Range.Start)
		}
		return original + delta
	}
	after := Range{Start: mapPosition(selection.Start), End: mapPosition(selection.End)}
	if caret == selection.Start {
		after.Start, after.End = after.End, after.Start
	}
	return edits, after
}

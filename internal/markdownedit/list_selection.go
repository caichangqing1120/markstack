package markdownedit

import "bytes"

// NestedListSelection dedents a copied subtree only when the projected
// list items still match the original, including checkbox state.
func NestedListSelection(source []byte, blocks []Block, mapping []int, firstRow, lastRow, lastOffset int, start, end int) (string, bool) {
	first := blocks[mapping[firstRow]]
	indent := first.List.Start - first.List.Line
	if indent <= 0 || start != first.List.Start {
		return "", false
	}
	var result bytes.Buffer
	cursor := start
	for row := firstRow + 1; row <= lastRow; row++ {
		block := blocks[mapping[row]]
		if block.List == nil || block.List.Line >= end {
			continue
		}
		lineIndent := block.List.Start - block.List.Line
		if lineIndent < indent || block.List.Line < cursor || block.List.Line+indent > end ||
			len(bytes.Trim(source[block.List.Line:block.List.Line+indent], " ")) != 0 {
			return "", false
		}
		result.Write(source[cursor:block.List.Line])
		cursor = block.List.Line + indent
	}
	result.Write(source[cursor:end])
	fragment := result.String()
	copied := Parse([]byte(fragment))
	count := lastRow - firstRow + 1
	if lastOffset == 0 {
		count--
	}
	if len(copied) != count {
		return "", false
	}
	for index, block := range copied {
		original := blocks[mapping[firstRow+index]]
		visible := original.Visible
		if firstRow+index == lastRow {
			visible = visible[:lastOffset]
		}
		if block.Kind != original.Kind || block.Visible != visible || block.Task != original.Task || block.Checked != original.Checked {
			return "", false
		}
		if original.List != nil && (block.List == nil || block.List.Depth != original.List.Depth-first.List.Depth) {
			return "", false
		}
	}
	return fragment, true
}

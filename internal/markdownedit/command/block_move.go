package command

import (
	"bytes"
	"errors"
	"sort"
	"strings"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

type BlockDropTarget struct {
	BeforeByte int
	ListSpan   markdownedit.Span
}

type moveNode struct {
	markdownedit.Skeleton
	list *moveNode
}

func moveNodes(snapshot *markdownedit.Snapshot) []*moveNode {
	var nodes []*moveNode
	var visit func([]markdownedit.Skeleton, *moveNode)
	visit = func(skeleton []markdownedit.Skeleton, list *moveNode) {
		for _, block := range skeleton {
			node := &moveNode{Skeleton: block, list: list}
			nodes = append(nodes, node)
			if block.Kind == "List" {
				visit(block.Children, node)
			} else {
				visit(block.Children, list)
			}
		}
	}
	visit(snapshot.Skeleton, nil)
	return nodes
}

// MoveBlockUnit moves parser-owned blocks, including every descendant of a
// list item. Target list identity is explicit so first/last slots never depend
// on guessing from nearby text. The result retains the original snapshot as
// proof for Document.ApplySourceSliceEdits, not a serialized replacement AST.
func MoveBlockUnit(src []byte, fromByte int, target BlockDropTarget, newline string) Result {
	sel := editing.TextSelection(fromByte, fromByte)
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if !boundary(src, target.BeforeByte) {
		return failure(sel, errors.New("invalid drop boundary"))
	}
	snapshot := markdownedit.ParseSnapshot(src)
	nodes := moveNodes(snapshot)
	var source, destination *moveNode
	for _, node := range nodes {
		if node.Kind == "ListItem" && node.Span.Start <= fromByte && fromByte < node.Span.End {
			source = node // descendants come after their enclosing item
		}
		if node.Kind == "List" && node.Span == target.ListSpan {
			destination = node
		}
	}
	if source == nil {
		for _, node := range snapshot.Skeleton {
			if node.Span.Start <= fromByte && fromByte < node.Span.End && node.Kind != "List" {
				source = &moveNode{Skeleton: node}
				break
			}
		}
	}
	if source == nil || source.Kind == string(markdownedit.FrontMatter) {
		return failure(sel, errors.New("this block cannot be moved"))
	}
	for _, node := range snapshot.Skeleton {
		if node.Kind == string(markdownedit.FrontMatter) && target.BeforeByte < node.Span.End {
			return failure(sel, errors.New("front matter must remain at the beginning"))
		}
	}
	if target.ListSpan != (markdownedit.Span{}) && destination == nil {
		return failure(sel, errors.New("drop list no longer matches the source"))
	}
	if destination != nil && source.Kind != "ListItem" {
		return failure(sel, errors.New("use an independent block slot to split a list"))
	}
	if destination != nil && destination != source.list && destination.Span.Start >= source.Span.Start && destination.Span.End <= source.Span.End {
		return failure(sel, errors.New("a block cannot move into its own descendants"))
	}
	allowed := target.BeforeByte == len(src)
	var representative *moveNode
	for _, node := range nodes {
		if destination != nil {
			if node.Kind == "ListItem" && node.list == destination {
				if node.Span.Start == target.BeforeByte {
					allowed, representative = true, node
				}
				if target.BeforeByte == destination.Span.End {
					allowed, representative = true, node
				}
			}
		} else if node.Span.Start == target.BeforeByte && node.Kind == "ListItem" && node.list.Level == 0 {
			allowed = true
		}
	}
	if destination == nil {
		for _, node := range snapshot.Skeleton {
			allowed = allowed || node.Span.Start == target.BeforeByte
		}
	}
	if !allowed || destination != nil && representative == nil {
		return failure(sel, errors.New("drop must be at a verified block or list-item slot"))
	}
	a, b := source.Span.Start, trimMoveEnding(src, source.Span.End)
	if target.BeforeByte > a && target.BeforeByte < b {
		return failure(sel, errors.New("a block cannot move into its own descendants"))
	}
	cutStart, cutEnd := a, moveGapAfter(src, b)
	if cutEnd == len(src) {
		cutStart, cutEnd = moveGapBefore(src, a), b
	}
	if target.BeforeByte == a || source.list == destination && target.BeforeByte >= b && target.BeforeByte <= moveGapAfter(src, b) {
		return Result{Sel: sel, Snapshot: snapshot}
	}
	insertionByte := target.BeforeByte
	if insertionByte > cutStart && insertionByte < cutEnd {
		// A preceding list's tail slot can lie in the blank gap removed with
		// the final source item. It still names that proven target list; after
		// deletion the same seam is cutStart, not an overlapping source edit.
		insertionByte = cutStart
	}
	// Remove only the moved unit and its adjoining gap. A newly exposed
	// independent block still needs a blank line; list siblings need one EOL.
	removeSuffix := ""
	if hasMoveContent(src[cutEnd:]) && hasMoveContent(src[:cutStart]) {
		needed := 2
		for _, node := range nodes {
			if node.Kind == "ListItem" && node.Span.Start == cutEnd && source.Kind == "ListItem" {
				needed = 1
			}
		}
		removeSuffix = strings.Repeat(newline, max(0, needed-moveTrailingBreaks(src[:cutStart])))
	}
	removed := replacement(src, cutStart, cutEnd, removeSuffix)
	at := insertionByte
	if at >= cutEnd {
		at += len(removeSuffix) - (cutEnd - cutStart)
	}
	fragments, moved, lineOffsets, caret, rootTask, rootChecked, err := movedSourceFragments(src, a, b, source, representative)
	if err != nil {
		return failure(sel, err)
	}
	neededBefore, neededAfter := 2, 2
	if destination != nil {
		neededBefore, neededAfter = 1, 1
		if target.BeforeByte == destination.Span.End && target.BeforeByte < len(src) {
			neededAfter = 2
			for _, node := range nodes {
				if node.Kind == "ListItem" && node.Span.Start == moveGapAfter(src, target.BeforeByte) {
					neededAfter = 1
				}
			}
		}
	}
	prefix, suffix := "", ""
	if hasMoveContent(removed[:at]) {
		prefix = strings.Repeat(newline, max(0, neededBefore-moveTrailingBreaks(removed[:at])))
	}
	if at < len(removed) {
		suffix = strings.Repeat(newline, max(0, neededAfter-moveLeadingBreaks(removed[at:])))
	} else if len(src) > 0 && src[len(src)-1] == '\n' {
		// Preserve the document's original EOF shape, including a mixed-EOL
		// final ending. This remains a copied source fragment, not new text.
		end := len(src)
		start := trimMoveEnding(src, end)
		fragments = append(fragments, editing.SourceFragment{Start: start, End: end})
		moved = append(moved, src[start:end]...)
	}
	if prefix != "" {
		fragments = append([]editing.SourceFragment{{Suffix: prefix}}, fragments...)
	}
	if suffix != "" {
		fragments = append(fragments, editing.SourceFragment{Suffix: suffix})
	}
	edits := []editing.SourceSliceEdit{
		{Start: cutStart, End: cutEnd, Fragments: []editing.SourceFragment{{Suffix: removeSuffix}}},
		{Start: insertionByte, End: insertionByte, Fragments: fragments},
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].Start < edits[j].Start })
	if edits[0].Start == edits[1].Start {
		// Adjacent moves into a different list can share the deletion start.
		// Represent that operation as one replacement, not colliding edits.
		edits = []editing.SourceSliceEdit{{Start: cutStart, End: cutEnd, Fragments: append(fragments, editing.SourceFragment{Suffix: removeSuffix})}}
	}
	next := replacement(removed, at, at, prefix+string(moved)+suffix)
	if bytes.Equal(next, src) {
		return Result{Sel: sel, Snapshot: snapshot}
	}
	start := at + len(prefix)
	if err := verifyMovedSource(snapshot, markdownedit.ParseSnapshot(next), source, representative, edits, lineOffsets, start, rootTask, rootChecked); err != nil {
		return failure(sel, err)
	}
	selection := editing.TextSelection(start+caret, start+caret)
	if err := selection.Validate(string(next)); err != nil {
		return failure(sel, err)
	}
	return Result{SourceEdits: edits, Sel: selection, Snapshot: snapshot}
}

func trimMoveEnding(src []byte, end int) int {
	for end > 0 && (src[end-1] == '\n' || src[end-1] == '\r') {
		end--
	}
	return end
}

func moveGapAfter(src []byte, end int) int {
	if end < len(src) && src[end] == '\r' {
		end++
	}
	if end < len(src) && src[end] == '\n' {
		end++
	}
	for end < len(src) {
		next := moveLineEnd(src, end)
		if len(bytes.TrimSpace(src[end:next])) != 0 {
			break
		}
		end = next
	}
	return end
}

func moveLineEnd(src []byte, start int) int {
	if relative := bytes.IndexByte(src[start:], '\n'); relative >= 0 {
		return start + relative + 1
	}
	return len(src)
}

func moveGapBefore(src []byte, start int) int {
	for start > 0 {
		end := trimMoveEnding(src, start)
		line := lineStart(src, end)
		if len(bytes.TrimSpace(src[line:end])) != 0 {
			return end
		}
		start = line
	}
	return start
}

func hasMoveContent(src []byte) bool {
	return len(bytes.TrimSpace(bytes.TrimPrefix(src, []byte("\xef\xbb\xbf")))) != 0
}

func moveTrailingBreaks(src []byte) int {
	count := 0
	for i := len(src) - 1; i >= 0; i-- {
		if src[i] == '\n' {
			count++
		} else if src[i] != '\r' && src[i] != ' ' && src[i] != '\t' {
			break
		}
	}
	return count
}

func moveLeadingBreaks(src []byte) int {
	count := 0
	for _, char := range src {
		if char == '\n' {
			count++
		} else if char != '\r' && char != ' ' && char != '\t' {
			break
		}
	}
	return count
}

type moveMarker struct {
	indent, marker, gap string
	content             int
	task, checked       bool
	checkboxEnd         int
}

func sourceMoveMarker(src []byte, start int) (moveMarker, error) {
	end := lineEnd(src, start)
	at := start
	for at < end && (src[at] == ' ' || src[at] == '\t') {
		at++
	}
	markerStart := at
	if at < end && strings.ContainsRune("+-*", rune(src[at])) {
		at++
	} else {
		for at < end && src[at] >= '0' && src[at] <= '9' {
			at++
		}
		if at == markerStart || at >= end || src[at] != '.' && src[at] != ')' {
			return moveMarker{}, errors.New("unrecognized list marker")
		}
		at++
	}
	markerEnd := at
	for at < end && (src[at] == ' ' || src[at] == '\t') {
		at++
	}
	m := moveMarker{indent: string(src[start:markerStart]), marker: string(src[markerStart:markerEnd]), gap: string(src[markerEnd:at]), content: at}
	if at+3 < end && src[at] == '[' && src[at+2] == ']' && (src[at+1] == ' ' || src[at+1] == 'x' || src[at+1] == 'X') && (src[at+3] == ' ' || src[at+3] == '\t') {
		m.task, m.checked = true, src[at+1] != ' '
		at += 4
		m.checkboxEnd = at
	}
	return m, nil
}

func indentColumns(value string) int {
	column := 0
	for _, r := range value {
		if r == '\t' {
			column += 4 - column%4
		} else {
			column++
		}
	}
	return column
}

func movedSourceFragments(src []byte, a, b int, source, destination *moveNode) ([]editing.SourceFragment, []byte, map[int]int, int, bool, bool, error) {
	var fragments []editing.SourceFragment
	var output []byte
	lineOffsets := map[int]int{}
	appendFragment := func(start, end int, suffix string) {
		fragments = append(fragments, editing.SourceFragment{Start: start, End: end, Suffix: suffix})
		output = append(output, src[start:end]...)
		output = append(output, suffix...)
	}
	if source.Kind != "ListItem" {
		appendFragment(a, b, "")
		return fragments, output, lineOffsets, 0, false, false, nil
	}
	marker, err := sourceMoveMarker(src, a)
	if err != nil {
		return nil, nil, nil, 0, false, false, err
	}
	newIndent, newMarker := marker.indent, marker.marker
	if source.list.Level > 0 {
		newIndent = ""
	}
	newTask, newChecked := marker.task, marker.checked
	if destination != nil {
		target, err := sourceMoveMarker(src, destination.Span.Start)
		if err != nil {
			return nil, nil, nil, 0, false, false, err
		}
		newIndent = marker.indent
		if source.list != destination.list {
			newIndent = target.indent
			newMarker, newTask = target.marker, target.task
			if len(marker.marker) > 1 && len(target.marker) > 1 && marker.marker[len(marker.marker)-1] == target.marker[len(target.marker)-1] {
				newMarker = marker.marker
			}
			if marker.task && newTask {
				newChecked = marker.checked
			} else {
				newChecked = false
			}
		}
	}
	delta := indentColumns(newIndent+newMarker+marker.gap) - indentColumns(marker.indent+marker.marker+marker.gap)
	for line := a; line < b; {
		end := min(moveLineEnd(src, line), b)
		lineOffsets[line] = len(output)
		if line == a {
			prefix := newIndent + newMarker + marker.gap
			appendFragment(0, 0, prefix)
			content := marker.content
			if marker.task && !newTask {
				content = marker.checkboxEnd
			} else if !marker.task && newTask {
				appendFragment(0, 0, "[ ] ")
			}
			appendFragment(content, end, "")
		} else if delta == 0 || len(bytes.TrimSpace(src[line:end])) == 0 {
			appendFragment(line, end, "")
		} else {
			content := line
			for content < end && (src[content] == ' ' || src[content] == '\t') {
				content++
			}
			indent := max(0, indentColumns(string(src[line:content]))+delta)
			appendFragment(0, 0, strings.Repeat(" ", indent))
			appendFragment(content, end, "")
		}
		line = end
	}
	caret := len(newIndent + newMarker + marker.gap)
	if newTask {
		if marker.task {
			caret += marker.checkboxEnd - marker.content
		} else {
			caret += 4
		}
	}
	return fragments, output, lineOffsets, caret, newTask, newChecked, nil
}

func movedPosition(edits []editing.SourceSliceEdit, at int) int {
	position := at
	for _, edit := range edits {
		if at >= edit.End {
			size := 0
			for _, fragment := range edit.Fragments {
				size += fragment.End - fragment.Start + len(fragment.Suffix)
			}
			position += size - (edit.End - edit.Start)
		}
	}
	return position
}

func verifyMovedSource(before, after *markdownedit.Snapshot, source, destination *moveNode, edits []editing.SourceSliceEdit, lines map[int]int, start int, rootTask, rootChecked bool) error {
	items := map[int]markdownedit.Block{}
	count := 0
	for _, block := range after.Blocks {
		if block.List != nil {
			items[block.List.Line] = block
		}
	}
	translate := func(line int) int {
		if offset, ok := lines[line]; ok {
			return start + offset
		}
		if line < 0 {
			return line
		}
		return movedPosition(edits, line)
	}
	for _, block := range before.Blocks {
		if block.List == nil {
			continue
		}
		count++
		updated, ok := items[translate(block.List.Line)]
		if !ok || updated.Visible != block.Visible {
			return errors.New("move would change another list item's content")
		}
		task, checked := block.Task, block.Checked
		if block.List.Line == source.Span.Start {
			task, checked = rootTask, rootChecked
		} else if updated.List.Parent != translate(block.List.Parent) {
			return errors.New("move would change an unrelated list subtree")
		}
		if updated.Task != task || updated.Checked != checked {
			return errors.New("move would change an unrelated task state")
		}
	}
	if count != len(items) {
		return errors.New("move would add or remove list items")
	}
	if destination != nil {
		var movedList, targetList *moveNode
		for _, node := range moveNodes(after) {
			if node.Kind == "ListItem" && node.Span.Start == start {
				movedList = node.list
			}
			if node.Kind == "ListItem" && node.Span.Start == translate(destination.Span.Start) {
				targetList = node.list
			}
		}
		if movedList == nil || targetList == nil || movedList != targetList {
			return errors.New("move would miss the explicit target list")
		}
	}
	for _, node := range before.Skeleton {
		if node.Kind == "List" || node.Span == source.Span {
			continue
		}
		found := false
		for _, updated := range after.Skeleton {
			if updated.Kind == node.Kind && updated.Span.Start == movedPosition(edits, node.Span.Start) {
				found = true
				break
			}
		}
		if !found {
			return errors.New("move would absorb an unrelated block")
		}
	}
	return nil
}

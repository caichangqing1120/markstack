package command

import (
	"bytes"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

// Empty items have a single caret position. Both deletion directions use
// the structural snapshot, without first building a text locator for every row.
func removeEmptyListItem(src []byte, sel Selection, snapshot *markdownedit.Snapshot) (Result, bool) {
	if snapshot == nil || !bytes.Equal(src, snapshot.Source) {
		return Result{}, false
	}
	for i, item := range snapshot.Blocks {
		if item.Start > sel.Head {
			break
		}
		if item.Start == sel.Head && item.End == sel.Head && item.List != nil {
			return deleteEmptyItem(src, sel, snapshot.Blocks, i, snapshot)
		}
	}
	return Result{}, false
}

func deleteEmptyItem(src []byte, sel Selection, blocks []markdownedit.Block, i int, snap *markdownedit.Snapshot) (Result, bool) {
	item := blocks[i]
	m := item.List
	if m == nil || item.Task || !item.Editable || item.Visible != "" || sel.Head != item.Start || sel.Head != item.End || m.Content != item.End || lineEnd(src, m.Line) != item.End {
		return Result{}, false
	}
	if snap == nil {
		snap = markdownedit.ParseSnapshot(src)
	}
	if i+1 < len(blocks) && blocks[i+1].List != nil && blocks[i+1].List.Parent == m.Line {
		return deleteWithChildren(snap, sel, i, i), true
	}
	if i > 0 {
		prev := blocks[i-1]
		if prev.List != nil && prev.Editable && prev.End <= m.Line && (m.Parent >= 0 || m.Previous >= 0) && len(bytes.Trim(src[prev.End:m.Line], "\r\n")) == 0 {
			return finishPatch(snap, sel, nil, Patch{Start: prev.End, End: item.End}, editing.TextSelection(prev.End, prev.End), false, nil), true
		}
	}
	patch, err := snap.ExitEmptyList(i)
	if err != nil {
		return failure(sel, err), true
	}
	at := patch.Start + len(patch.Text)
	return finishListDeletion(snap, sel, patch, at), true
}

// DeleteRenderedRange removes the structural prefix only for fully
// selected items across rows. Partial text and atomic cards keep their
// existing edit contracts. The original range remains the undo selection.
func DeleteRenderedRange(src []byte, sel Selection, nl string) Result {
	return DeleteRenderedRangeIn(src, sel, nl, nil)
}

// DeleteRenderedRangeIn validates the drag range against its current source.
// A stale frame can never supply the item boundaries for another revision.
func DeleteRenderedRangeIn(src []byte, sel Selection, nl string, snap *markdownedit.Snapshot) Result {
	if err := valid(src, sel, nl); err != nil {
		return failure(sel, err)
	}
	a, b := sel.Range()
	if sel.Card >= 0 || sel.IsGap() || a == b || !bytes.Contains(src[a:b], []byte("\n")) {
		return DeleteRange(src, sel, nl)
	}
	if snap == nil || !bytes.Equal(src, snap.Source) {
		snap = markdownedit.ParseSnapshot(src)
	}
	blocks := snap.Blocks
	first, last := -1, -1
	for i, item := range blocks {
		if item.Start == a {
			first = i
		}
		if item.End == b {
			last = i
		}
	}
	if first < 0 || last <= first || blocks[first].List == nil || blocks[last].List == nil {
		return DeleteRange(src, sel, nl)
	}
	for _, v := range blocks[first : last+1] {
		if !v.Editable || v.List == nil || v.HasRawInlineHTML {
			return DeleteRange(src, sel, nl)
		}
	}
	start := blocks[first].List.Line
	end := lineEnd(src, b)
	if len(bytes.Trim(src[b:end], " \t")) > 0 {
		return DeleteRange(src, sel, nl)
	}
	at := start
	// Adjacent siblings share a line break. Removing a tail subtree should
	// bring the insertion point back to the surviving text, not leave a gap.
	if last+1 < len(blocks) && blocks[last+1].List != nil {
		following := blocks[last+1]
		if following.List.Parent >= start {
			return deleteWithChildren(snap, sel, first, last)
		}
		if bytes.Equal(src[end:following.List.Line], []byte(nl)) {
			end = following.List.Line
			at = start + (following.Start - following.List.Line)
		}
	}
	if at == start && first > 0 {
		prior := blocks[first-1]
		if prior.List != nil && prior.Editable && prior.End <= start && len(bytes.Trim(src[prior.End:start], "\r\n")) == 0 {
			start, at = prior.End, prior.End
		}
	}
	return finishListDeletion(snap, sel, Patch{Start: start, End: end}, at)
}

// Deleting one marker and deleting a whole selected list can leave the
// same virtual paragraph. Preserve its meaning across history in both cases.
func finishListDeletion(snap *markdownedit.Snapshot, sel Selection, patch Patch, at int) Result {
	r := finishPatch(snap, sel, nil, patch, editing.TextSelection(at, at), false, nil)
	r.RemovedListMarker = r.Err == nil && len(r.Patches) > 0
	return r
}

// Preserve unselected descendants by lifting their branch to the vacated
// level. Never infer ownership of code or other non-list blocks from spaces.
func deleteWithChildren(snap *markdownedit.Snapshot, sel Selection, first, last int) Result {
	src, blocks := snap.Source, snap.Blocks
	start := blocks[first].List.Line
	// Each orphan replaces its highest deleted ancestor. The first row of
	// a drag may be in a different, much deeper branch.
	targets := make(map[int]*markdownedit.ListMarker, last-first+1)
	for _, block := range blocks[first : last+1] {
		m := block.List
		target := targets[m.Parent]
		if target == nil {
			target = m
		}
		targets[m.Line] = target
	}
	end := start
	var out bytes.Buffer
	caret := -1
	for i := last + 1; i < len(blocks); {
		child := blocks[i]
		if child.List == nil || targets[child.List.Parent] == nil {
			break
		}
		target := targets[child.List.Parent]
		shift := child.List.Start - child.List.Line - (target.Start - target.Line)
		if shift < 0 || !child.Editable {
			return failure(sel, markdownedit.ErrReadOnlyBlock)
		}
		if caret < 0 {
			caret = start + child.Start - child.List.Line - shift
		}
		stop := i + 1
		for stop < len(blocks) && blocks[stop].List != nil && blocks[stop].List.Depth > child.List.Depth {
			stop++
		}
		if stop < len(blocks) && blocks[stop].List != nil && targets[blocks[stop].List.Parent] != nil {
			end = blocks[stop].List.Line
		} else {
			end = lineEnd(src, blocks[stop-1].End)
		}
		for pos := child.List.Line; pos < end; {
			next := end
			if n := bytes.IndexByte(src[pos:end], '\n'); n >= 0 {
				next = pos + n + 1
			}
			row := src[pos:next]
			if len(bytes.TrimSpace(row)) > 0 {
				if len(row) < shift || len(bytes.Trim(row[:shift], " ")) != 0 {
					return failure(sel, markdownedit.ErrReadOnlyBlock)
				}
				row = row[shift:]
			}
			out.Write(row)
			pos = next
		}
		i = stop
	}
	if caret < 0 {
		return failure(sel, markdownedit.ErrReadOnlyBlock)
	}
	next := replacement(src, start, end, out.String())
	r := finish(snap, sel, next, editing.TextSelection(caret, caret), false)
	if r.Err != nil {
		return r
	}
	n := last - first + 1
	if len(r.Snapshot.Blocks) != len(blocks)-n {
		return failure(sel, markdownedit.ErrReadOnlyBlock)
	}
	for i, remaining := range r.Snapshot.Blocks[first:] {
		old := blocks[last+1+i]
		if old.Kind != remaining.Kind || old.Visible != remaining.Visible || old.Task != remaining.Task || old.Checked != remaining.Checked {
			return failure(sel, markdownedit.ErrReadOnlyBlock)
		}
	}
	return r
}

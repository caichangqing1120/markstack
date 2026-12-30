package command

import (
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

// HardBreak keeps the surrounding block. A code span, HTML attribute, link
// destination or other hidden syntax must never get a literal tag. Verify
// the rendered replacement as well as the usual structural edit contract.
func HardBreak(src []byte, sel Selection, newline string) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	a, b := sel.Range()
	loc := markdownedit.NewLocator(src)
	i := loc.BlockAt(a)
	if i < 0 || sel.IsGap() || sel.Card >= 0 {
		return failure(sel, markdownedit.ErrReadOnlyBlock)
	}
	owner := loc.Blocks[i]
	if owner.Kind == markdownedit.ListItem {
		return ListBreak(src, sel, newline)
	}
	if !owner.Editable || a < owner.Start || b > owner.End || (owner.Kind != markdownedit.Heading && owner.Kind != markdownedit.Paragraph && owner.Kind != markdownedit.Quote) {
		return failure(sel, markdownedit.ErrReadOnlyBlock)
	}
	from, to := loc.SourceToVisible(i, a), loc.SourceToVisible(i, b)
	if from < 0 || to < from || to > len(owner.Visible) || a != loc.VisibleToSource(i, from) && a != loc.VisibleToSourceUpstream(i, from) || b != loc.VisibleToSource(i, to) && b != loc.VisibleToSourceUpstream(i, to) {
		return failure(sel, markdownedit.ErrReadOnlyBlock)
	}
	const br = "<br>"
	r := finish(markdownedit.ParseSnapshot(src), sel, replacement(src, a, b, br), editing.TextSelection(a+len(br), a+len(br)), false)
	if r.Err != nil {
		return r
	}
	if len(r.Snapshot.Blocks) != len(loc.Blocks) || r.Snapshot.Blocks[i].Kind != owner.Kind || r.Snapshot.Blocks[i].Visible != owner.Visible[:from]+"\n"+owner.Visible[to:] {
		return failure(sel, markdownedit.ErrReadOnlyBlock)
	}
	return r
}

package markdownedit

import "markstack/internal/editing"

// Aliases preserve the existing markdownedit selection API; there is only one
// shared selection representation for source, Markdown and HTML views.
type Selection = editing.Selection
type Affinity = editing.Affinity
type GapKind = editing.GapKind

const (
	Downstream     = editing.Downstream
	Upstream       = editing.Upstream
	GapNone        = editing.GapNone
	GapBeforeBlock = editing.GapBeforeBlock
	GapAfterBlock  = editing.GapAfterBlock
)

func TextSelection(anchor, head int) Selection { return editing.TextSelection(anchor, head) }
func GapCursor(source string, start, end int, kind GapKind) (Selection, error) {
	return editing.GapCursor(source, start, end, kind)
}
func AffinityFromUpstream(upstream bool) Affinity { return editing.AffinityFromUpstream(upstream) }

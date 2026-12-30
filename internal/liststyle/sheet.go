package liststyle

import (
	"strings"

	"markstack/internal/markdownedit"
)

// Choices are local presentation, independent of the Markdown payload.
type Choice struct {
	ID       string `json:"style"`
	Continue bool   `json:"continue,omitempty"`
}
type Sheet struct {
	Index
	Source  string
	Choices []Choice
}

func (v *Sheet) Style(group int) string {
	if v == nil || group < 0 || group >= len(v.Choices) {
		return ""
	}
	return v.Choices[group].ID
}
func (v *Sheet) Linked(group int) bool {
	return v != nil && group >= 0 && group < len(v.Choices) && v.Choices[group].Continue
}
func (v *Sheet) HasLinks() bool {
	for _, c := range v.Choices {
		if c.Continue {
			return true
		}
	}
	return false
}
func (v *Sheet) GroupAt(offset int) int {
	if v != nil {
		if i := v.At(offset); i >= 0 {
			return v.Items[i].Group
		}
	}
	return -1
}
func (v *Sheet) Start(group int) int { return v.Items[v.Groups[group].First].Line }

// Edit positions follow the editor's UTF-8 primitive journal, including
// undo and redo. Identical prefixes alone cannot identify a surviving item.
type Edit = struct{ Start, Removed, Inserted int }

func (v *Sheet) survivingMarker(g Group, edits []Edit) int {
	for _, item := range v.Items[g.First:g.Limit] {
		if item.Parent >= 0 {
			continue
		}
		at := item.Start
		for _, e := range edits {
			if at < e.Start {
				continue
			}
			if at < e.Start+e.Removed {
				// A marker-only replacement (e.g. 9. to 10.) preserves
				// the paragraph it labels.
				if e.Inserted > 0 && e.Start+e.Removed <= at+item.Content-item.Start {
					at = e.Start
					continue
				}
				at = -1
				break
			}
			at += e.Inserted - e.Removed
		}
		if at >= 0 {
			return at
		}
	}
	return -1
}

// Refresh also accepts proposed edits without a native journal. For those
// infer the unchanged ranges before the transaction is committed.
func (v *Sheet) Refresh(source string, blocks []markdownedit.Block, ordered, bullet string, edits ...Edit) {
	if v.Source == source {
		return
	}
	if blocks == nil {
		blocks = markdownedit.Parse([]byte(source))
	}
	next := Sheet{Index: Build(source, blocks), Source: source}
	next.Choices = make([]Choice, len(next.Groups))
	for i, g := range next.Groups {
		id := bullet
		if g.Ordered {
			id = ordered
		}
		next.Choices[i].ID = Default(g.Ordered, id)
	}
	if len(v.Groups) > 0 && len(next.Groups) > 0 {
		prefix := 0
		for len(edits) == 0 && prefix < len(source) && prefix < len(v.Source) && v.Source[prefix] == source[prefix] {
			prefix++
		}
		end, delta := len(v.Source), len(source)-len(v.Source)
		for len(edits) == 0 && end > prefix && end+delta > prefix && v.Source[end-1] == source[end+delta-1] {
			end--
		}
		mapped := make(map[int]int)
		for old, g := range v.Groups {
			line := v.Start(old)
			switch {
			case len(edits) > 0:
				line = v.survivingMarker(g, edits)
			case line >= end:
				line += delta
			case line < prefix:
			case g.Limit > g.First+1 && v.Items[g.Limit-1].Line >= end:
				// A deletion can include the first marker without deleting
				// the group. Re-anchor it to the first surviving sibling.
				line = -1
				for _, item := range v.Items[g.First+1 : g.Limit] {
					if item.Line >= end && item.Parent < 0 {
						line = item.Line + delta
						break
					}
				}
				if line < 0 {
					continue
				}
			case v.Choices[old].Continue && len(v.Groups) == len(next.Groups):
				// Renumbering the dependent marker and editing its predecessor
				// change two separate ranges in the same Undo unit.
				a, b := v.Items[g.First], next.Items[next.Groups[old].First]
				if v.Source[a.Content:a.End] != source[b.Content:b.End] {
					continue
				}
				line = b.Line
			case line == prefix && strings.HasPrefix(source[prefix:], v.Source[line:v.Items[g.First].Content]):
			default:
				continue
			}
			dest := next.GroupAt(line)
			if dest < 0 || (len(edits) == 0 && next.Start(dest) != line) || next.Groups[dest].Ordered != g.Ordered || next.Groups[dest].Task != g.Task {
				continue
			}
			choice := v.Choices[old]
			if choice.Continue {
				prior, known := mapped[g.Prior]
				number := next.Items[next.Groups[dest].First].Number
				choice.Continue = known && next.Groups[dest].Prior == prior && (number == v.Items[g.First].Number || number == next.Next(dest))
			}
			mapped[old] = dest
			next.Choices[dest] = choice
		}
	}
	*v = next
}

// Label can preview another template without changing the committed sheet.
func (v *Sheet) Label(item int, previewGroup int, preview string) string {
	if v == nil || item < 0 || item >= len(v.Items) {
		return ""
	}
	it := v.Items[item]
	id := v.Style(it.Group)
	if it.Group == previewGroup && preview != "" {
		id = preview
	} else if !Valid(id, it.Ordered) {
		id = Default(it.Ordered, "")
	}
	return v.Marker(item, id)
}

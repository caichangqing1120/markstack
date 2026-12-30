package liststyle

import (
	"sort"
	"unicode/utf8"

	"markstack/internal/markdownedit"
)

// Item is indexed in UTF-8 bytes, like the source projection. Parent and
// Previous in the parser refer to line positions, not display row numbers.
type Item struct {
	Line, Start, Content, End     int
	Parent, Group, Depth, Number  int
	Ordered, Task, HasOtherBlocks bool
}
type Group struct {
	First, Limit, Prior int
	Ordered, Task       bool
	MarkerExtra         int
}
type Index struct {
	Items  []Item
	Groups []Group
}

// Build uses the existing Markdown parse, including its treatment of
// fenced blocks, task boxes, list boundaries and explicit starting numbers.
func Build(source string, blocks []markdownedit.Block) Index {
	var idx Index
	byLine := make(map[int]int)
	candidate := -1
	for _, b := range blocks {
		m := b.List
		if m == nil || b.Kind != markdownedit.ListItem {
			if b.Kind != markdownedit.Paragraph {
				candidate = -1
			}
			continue
		}
		if m.Line < 0 || m.Start < m.Line || m.Content <= m.Start || m.Content > len(source) || b.End > len(source) {
			candidate = -1
			continue
		}
		item := Item{Line: m.Line, Start: m.Start, Content: m.Content, End: max(m.Content, b.End), Parent: -1, Depth: m.Depth, Number: 1, Task: b.Task, HasOtherBlocks: m.HasOtherBlocks}
		if m.Ordinal >= 0 {
			item.Number = m.Ordinal
			item.Ordered = true
		}
		prev, hasPrev := byLine[m.Previous]
		if parent, ok := byLine[m.Parent]; ok {
			item.Parent = parent
			item.Group = idx.Items[parent].Group
		} else if hasPrev && idx.Items[prev].Task == item.Task && idx.Items[prev].Ordered == item.Ordered {
			item.Group = idx.Items[prev].Group
		} else {
			item.Group = len(idx.Groups)
			prior := -1
			if item.Ordered && !item.Task {
				prior = candidate
			}
			idx.Groups = append(idx.Groups, Group{First: len(idx.Items), Ordered: item.Ordered, Task: item.Task, Prior: prior})
		}
		g := &idx.Groups[item.Group]
		if hasPrev && idx.Items[prev].Group == item.Group {
			item.Number = idx.Items[prev].Number + 1
		}
		g.Limit = len(idx.Items) + 1
		// Share one marker column per group. Reserve room for the longest
		// numbering preview so hovering a card never reflows the paragraph.
		if item.Ordered && !item.Task {
			units := utf8.RuneCountInString(chinese(item.Number))
			g.MarkerExtra = max(g.MarkerExtra, units*16+20-(24+item.Depth*20))
		}
		byLine[m.Line] = len(idx.Items)
		idx.Items = append(idx.Items, item)
		candidate = -1
		if g.Ordered && !g.Task && !item.Task {
			candidate = item.Group
		}
	}
	return idx
}

func (idx Index) At(offset int) int {
	i := sort.Search(len(idx.Items), func(n int) bool { return idx.Items[n].Line > offset }) - 1
	if i >= 0 && offset <= idx.Items[i].End {
		return i
	}
	return -1
}

// Next never continues a child counter. Zero is a legal explicit start;
// -1 means no preceding ordered list in this section.
func (idx Index) Next(group int) int {
	if group < 0 || group >= len(idx.Groups) {
		return -1
	}
	prior := idx.Groups[group].Prior
	if prior < 0 {
		return -1
	}
	g := idx.Groups[prior]
	for i := g.Limit - 1; i >= g.First; i-- {
		if idx.Items[i].Parent < 0 {
			if idx.Items[i].Number >= 999999999 {
				return -1
			}
			return idx.Items[i].Number + 1
		}
	}
	return -1
}

func (idx Index) Marker(i int, id string) string {
	if i < 0 || i >= len(idx.Items) {
		return ""
	}
	item := idx.Items[i]
	var buf [8]int
	path := buf[:0]
	depth := min(item.Depth, 64)
	if depth >= len(buf) {
		path = make([]int, depth+1)
	} else {
		path = buf[:depth+1]
	}
	for j := depth; j >= 0 && i >= 0; j-- {
		// A bullet is not part of an outline number. Keep the numbered
		// suffix below it, including any further ordered descendants.
		if id == Decimal && item.Ordered && !idx.Items[i].Ordered {
			path = path[j+1:]
			break
		}
		path[j] = idx.Items[i].Number
		i = idx.Items[i].Parent
	}
	return Marker(id, path...)
}

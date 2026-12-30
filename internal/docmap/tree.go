// Package docmap builds a navigation-only view of a committed Markdown
// document. Positions are source byte offsets, never title lookups.
package docmap

import (
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
	"sort"
	"strings"
	"unicode/utf8"
)

type Node struct {
	Title                       string
	Start, End                  int
	Parent, Last, Depth, Branch int
	Item                        bool
}

// All descendants immediately follow a node, ending at Last inclusive.
func build(src, title string, headings []markdownview.Entry, blocks []markdownedit.Block, lists bool) []Node {
	nodes := make([]Node, 1, len(headings)+1)
	nodes[0] = Node{Title: title, End: len(src), Parent: -1}
	stack := [7]int{}
	var listParents map[int]int
	if lists {
		listParents = make(map[int]int)
	} else {
		blocks = nil
	}
	add := func(n Node) int {
		i := len(nodes)
		parent := nodes[n.Parent]
		n.Last, n.Depth, n.Branch = i, parent.Depth+1, parent.Branch
		if n.Depth <= 2 {
			n.Branch = i
		}
		n.Title = strings.Join(strings.Fields(n.Title), " ")
		nodes = append(nodes, n)
		return i
	}
	h, b, level := 0, 0, 0
	for h < len(headings) || b < len(blocks) {
		for b < len(blocks) && blocks[b].List == nil {
			b++
		}
		if h < len(headings) && (b == len(blocks) || headings[h].Start <= blocks[b].List.Line) {
			e := headings[h]
			h++
			if e.Start < 0 || e.Start > len(src) {
				continue
			}
			l := max(1, min(e.Level, 6))
			for level >= l || stack[level] == 0 && level > 0 {
				level--
			}
			stack[l] = add(Node{Title: e.Title, Start: e.Start, End: e.End, Parent: stack[level]})
			clear(stack[l+1:])
			level = l
			continue
		}
		if b >= len(blocks) {
			break
		}
		block := blocks[b]
		b++
		m := block.List
		if m.Line < 0 || m.Line > len(src) {
			continue
		}
		parent := stack[level]
		if ancestor, ok := listParents[m.Parent]; ok && ancestor > parent {
			parent = ancestor
		}
		listParents[m.Line] = add(Node{Title: block.Visible, Start: m.Line, End: block.End, Parent: parent, Item: true})
	}
	for i := len(nodes) - 1; i > 0; i-- {
		p := nodes[i].Parent
		nodes[p].Last = max(nodes[p].Last, nodes[i].Last)
	}
	return nodes
}

func (v *View) At(offset int) int {
	i := sort.Search(len(v.Nodes), func(i int) bool { return v.Nodes[i].Start > offset }) - 1
	if i <= 0 {
		return 0
	}
	if v.Nodes[i].Item && offset > v.Nodes[i].End {
		for v.Nodes[i].Item {
			i = v.Nodes[i].Parent
		}
	}
	return i
}

func (v *View) Needs(source, title string) bool {
	return len(v.Nodes) == 0 || source != v.Source || v.Lists != v.builtLists || title != v.Nodes[0].Title
}

// Rebase folds, branch focus and the local return stack without guessing
// which occurrence of a repeated title was meant.
func (v *View) rebase(nodes []Node, next string, shape bool) {
	var patch *command.Patch
	if next != v.Source {
		if changes := command.Diff([]byte(v.Source), []byte(next)); len(changes) > 0 {
			patch = &changes[0]
		}
	}
	shift := func(at int) (int, bool) {
		if patch == nil || at < patch.Start {
			return at, true
		}
		if at >= patch.End {
			return at + len(patch.Text) - (patch.End - patch.Start), true
		}
		return patch.Start, false
	}
	if shape {
		index := func(old int) int {
			if old <= 0 || old >= len(v.Nodes) {
				return 0
			}
			n := v.Nodes[old]
			pos, ok := shift(n.Start)
			if !ok {
				return 0
			}
			j := sort.Search(len(nodes), func(i int) bool { return i > 0 && nodes[i].Start >= pos })
			if j < len(nodes) && nodes[j].Start == pos && nodes[j].Item == n.Item {
				return j
			}
			return 0
		}
		folded := make(map[int]bool)
		for old := range v.Collapsed {
			if k := index(old); k > 0 && nodes[k].Last > k {
				folded[k] = true
			}
		}
		v.Collapsed = folded
		v.Root = index(v.Root)
		v.Cursor = index(v.Cursor)
		trail := v.trail[:0]
		if v.Root != 0 {
			for _, entry := range v.trail {
				if j := index(entry.root); entry.root == 0 || j != 0 {
					entry.root = j
					trail = append(trail, entry)
				}
			}
		}
		v.trail = trail
	}
	for i, at := range v.history {
		pos, _ := shift(at)
		v.history[i] = max(0, min(pos, len(next)))
	}
}

func (v *View) Remember(from, to int) {
	if from == to || from < 0 || from > len(v.Source) || from < len(v.Source) && !utf8.RuneStart(v.Source[from]) {
		return
	}
	if len(v.history) > 0 && v.history[len(v.history)-1] == from {
		return
	}
	if len(v.history) >= 64 {
		v.history = v.history[1:]
	}
	v.history = append(v.history, from)
}
func (v *View) CanBack() bool { return len(v.history) > 0 }
func (v *View) Back() (int, bool) {
	if len(v.history) == 0 {
		return 0, false
	}
	i := len(v.history) - 1
	at := v.history[i]
	v.history = v.history[:i]
	return at, true
}

// WritingPosition lands on visible text, outside the Markdown heading or
// list prefix. Resolve against the same committed revision used by the map.
func (v *View) WritingPosition(start int) int {
	loc := markdownedit.NewLocator([]byte(v.Source))
	i := loc.BlockAt(start)
	if i < 0 {
		return start
	}
	if i+1 < len(loc.Blocks) && loc.Spans[i].End <= start {
		i++
	}
	b := loc.Blocks[i]
	if b.Kind == markdownedit.Heading || b.Kind == markdownedit.ListItem {
		if pos := loc.VisibleToSource(i, 0); pos >= start && pos <= b.End {
			return pos
		}
	}
	return start
}

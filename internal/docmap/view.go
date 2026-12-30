package docmap

import (
	"strings"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

type Point struct{ X, Y float32 }
type Box struct {
	X, Y, W, H float32
	Visible    bool
}
type bookmark struct {
	root   int
	origin Point
	zoom   float32
}
type View struct {
	Source               string
	Nodes                []Node
	Boxes                []Box
	Collapsed            map[int]bool
	Root, Active, Cursor int
	Style                int
	Lists                bool
	Compact              bool
	builtLists           bool
	singleTitle          bool
	trail                []bookmark
	history              []int
	Width, Height, Zoom  float32
	Origin               Point
	contentW, contentH   float32
}

// Sync only rebuilds when committed text or list visibility changes. The host
// can pass nil indexes for a caret move or a resize on the same revision.
func (v *View) Sync(source, title string, headings []markdownview.Entry, blocks []markdownedit.Block, caret int, width, height float32) {
	initial := len(v.Nodes) == 0
	width, height = max(1, width), max(1, height)
	resized := width != v.Width || height != v.Height
	// A tall side pane has room below each section for its children. Use
	// indentation there so deeper labels do not disappear off the right.
	compact := width < 480 && height >= width*.9
	reflow := compact != v.Compact
	if resized && !initial && !reflow {
		v.Pan((width-v.Width)/2, (height-v.Height)/2)
	}
	v.Width, v.Height, v.Compact = width, height, compact
	listsChanged := v.builtLists != v.Lists
	changed := v.Needs(source, title)
	if changed {
		next := build(source, title, headings, blocks, v.Lists)
		// Ordinary body edits shift offsets but do not change the tree
		// geometry. Keep the existing layout, focus and per-branch choices.
		changedShape := len(next) != len(v.Nodes)
		if !changedShape {
			for i, n := range next {
				before := v.Nodes[i]
				if before.Title != n.Title || before.Parent != n.Parent || before.Item != n.Item {
					changedShape = true
					break
				}
			}
		}
		if changedShape || len(v.history) > 0 {
			v.rebase(next, source, changedShape)
		}
		v.Source, v.Nodes, v.builtLists = source, next, v.Lists
		if changedShape {
			name := strings.TrimSuffix(strings.TrimSuffix(title, ".md"), ".markdown")
			v.singleTitle = len(next) > 1 && !next[1].Item && next[1].Last == len(next)-1 && next[1].Title == name
		}
		if changedShape || reflow {
			v.layout()
		}
	} else if reflow {
		v.layout()
	}
	current := v.At(caret)
	if v.singleTitle && current == 0 {
		current = 1
	}
	moved := current != v.Active
	v.Active = current
	if moved && v.Root != 0 && (current < v.Root || current > v.Nodes[v.Root].Last) {
		for v.Root != 0 && (current < v.Root || current > v.Nodes[v.Root].Last) {
			if !v.Unfocus() {
				v.Root = 0
				v.layout()
				break
			}
		}
	}
	if initial {
		v.Fit()
		v.Zoom = max(.72, v.Zoom)
		v.Cursor = v.Active
		v.Locate()
	} else if listsChanged || reflow {
		// Surface children just added to the diagram. On very large maps keep
		// the current branch readable instead of shrinking to a field of dots.
		v.Fit()
		v.Cursor = v.Representative()
		if v.Zoom < .46 || v.Compact && v.Zoom < .75 {
			v.Zoom = .85
			b := v.Boxes[v.Cursor]
			v.Origin = Point{v.Width/2 - (b.X+b.W/2)*v.Zoom, v.Height/2 - (b.Y+b.H/2)*v.Zoom}
			v.Ensure(v.Cursor)
		}
	} else if moved || changed || resized {
		if moved || !v.visible(v.Cursor) {
			v.Cursor = v.Representative()
		}
		if moved || resized {
			v.Ensure(v.Representative())
		}
	}
}

// Top avoids an extra copy of the title when the file and its single
// top-level heading have the same name.
func (v *View) Top() int {
	if v.Root == 0 && v.singleTitle {
		return 1
	}
	return v.Root
}
func (v *View) visible(i int) bool { return i >= 0 && i < len(v.Boxes) && v.Boxes[i].Visible }
func (v *View) Representative() int {
	i := v.Active
	if i < v.Root || i > v.Nodes[v.Root].Last {
		return v.Root
	}
	for i > v.Root && !v.visible(i) {
		i = v.Nodes[i].Parent
	}
	return i
}

func labelWidth(title string) float32 {
	width := float32(0)
	for _, c := range title {
		if c < 128 {
			width += 7.6
		} else {
			width += 14
		}
		if width >= 172 {
			break
		}
	}
	return max(84, min(206, width+34))
}

// One bottom-up pass measures each branch. Positions are assigned in
// document order, including arbitrarily deep list levels without recursion.
func (v *View) layout() {
	v.Boxes = append(v.Boxes[:0], make([]Box, len(v.Nodes))...)
	root := v.Top()
	end := v.Nodes[root].Last
	for i := root; i <= end; i++ {
		n := v.Nodes[i]
		if i != root && (!v.Boxes[n.Parent].Visible || v.Collapsed[n.Parent]) {
			continue
		}
		w, h := labelWidth(n.Title), float32(34)
		if i == root {
			h = 42
			w = max(w+15, 118)
		} else if n.Item {
			h = 30
		}
		v.Boxes[i] = Box{W: w, H: h, Visible: true}
	}
	if v.Compact {
		v.layoutVertical(root, end)
		return
	}
	sizes := make([]float32, len(v.Nodes))
	next := make([]float32, len(v.Nodes))
	const gap = float32(13)
	for i := end; i >= root; i-- {
		box := &v.Boxes[i]
		if !box.Visible {
			continue
		}
		sizes[i] = max(box.H, sizes[i]-gap)
		if i != root {
			sizes[v.Nodes[i].Parent] += sizes[i] + gap
		}
	}
	v.contentW, v.contentH = 0, sizes[root]
	for i := root; i <= end; i++ {
		box := &v.Boxes[i]
		if !box.Visible {
			continue
		}
		if i != root {
			p := v.Nodes[i].Parent
			parent := v.Boxes[p]
			box.X = parent.X + parent.W + 43
			next[i] = next[p]
			next[p] += sizes[i] + gap
		}
		box.Y = next[i] + (sizes[i]-box.H)/2
		v.contentW = max(v.contentW, box.X+box.W+12)
	}
}

// Preserve source order and reserve space for the disclosure control.
// Depth is relative to the focused branch, so zooming into it restores
// the entire pane width to its descendants.
func (v *View) layoutVertical(root, end int) {
	v.contentW, v.contentH = 0, 0
	for i := root; i <= end; i++ {
		box := &v.Boxes[i]
		if !box.Visible {
			continue
		}
		n := v.Nodes[i]
		box.X = 25 * float32(n.Depth-v.Nodes[root].Depth)
		box.H = 31
		if i == root {
			box.H = 37
		} else if n.Item {
			box.H = 28
		}
		if i != root {
			v.contentH += 7
		}
		box.Y = v.contentH
		v.contentH += box.H
		right := box.X + box.W
		if n.Last > i {
			right += 27
		}
		v.contentW = max(v.contentW, right)
	}
}

func (v *View) Rect(i int) Box {
	if !v.visible(i) {
		return Box{}
	}
	b := v.Boxes[i]
	return Box{X: v.Origin.X + b.X*v.Zoom, Y: v.Origin.Y + b.Y*v.Zoom, W: b.W * v.Zoom, H: b.H * v.Zoom, Visible: true}
}
func (v *View) Center(i int) Point { r := v.Rect(i); return Point{r.X + r.W/2, r.Y + r.H/2} }
func (v *View) World(p Point) Point {
	return Point{(p.X - v.Origin.X) / v.Zoom, (p.Y - v.Origin.Y) / v.Zoom}
}
func (v *View) Hit(p Point) int {
	if v.Zoom <= 0 {
		return -1
	}
	q := v.World(p)
	for i, r := range v.Boxes {
		if r.Visible && q.X >= r.X && q.X <= r.X+r.W && q.Y >= r.Y && q.Y <= r.Y+r.H {
			return i
		}
	}
	return -1
}
func (v *View) Pan(dx, dy float32) { v.Origin.X += dx; v.Origin.Y += dy }
func (v *View) Fit() {
	v.Zoom = min(1.15, max(1, v.Width-40)/max(1, v.contentW), max(1, v.Height-38)/max(1, v.contentH))
	v.Origin = Point{(v.Width - v.contentW*v.Zoom) / 2, (v.Height - v.contentH*v.Zoom) / 2}
}
func (v *View) ZoomAt(p Point, factor float32) {
	if v.Zoom <= 0 || factor <= 0 {
		return
	}
	q := v.World(p)
	v.Zoom = max(min(.2, v.Zoom), min(2.5, v.Zoom*factor))
	v.Origin = Point{p.X - v.Zoom*q.X, p.Y - v.Zoom*q.Y}
}
func (v *View) Ensure(i int) {
	if !v.visible(i) {
		return
	}
	r := v.Rect(i)
	dx, dy := float32(0), float32(0)
	if r.X < 16 {
		dx = 16 - r.X
	} else if r.X+r.W > v.Width-23 {
		dx = v.Width - 23 - r.X - r.W
	}
	if r.Y < 15 {
		dy = 15 - r.Y
	} else if r.Y+r.H > v.Height-15 {
		dy = v.Height - 15 - r.Y - r.H
	}
	v.Pan(dx, dy)
}
func (v *View) Locate() {
	if len(v.Nodes) == 0 {
		return
	}
	if v.Active < v.Root || v.Active > v.Nodes[v.Root].Last {
		v.Root = 0
		v.trail = nil
	}
	for i := v.Nodes[v.Active].Parent; i >= v.Root; i = v.Nodes[i].Parent {
		delete(v.Collapsed, i)
	}
	v.layout()
	v.Cursor = v.Active
	if v.Zoom < .67 {
		v.Zoom = .85
	}
	if v.contentW*v.Zoom < v.Width {
		v.Origin.X = (v.Width - v.contentW*v.Zoom) / 2
	}
	if v.contentH*v.Zoom < v.Height {
		v.Origin.Y = (v.Height - v.contentH*v.Zoom) / 2
	} else {
		v.Origin.Y = v.Height/2 - (v.Boxes[v.Active].Y+v.Boxes[v.Active].H/2)*v.Zoom
	}
	v.Ensure(v.Active)
}
func (v *View) Toggle(i int) {
	if i <= 0 || !v.visible(i) || v.Nodes[i].Last == i {
		return
	}
	anchor := v.Center(i)
	if v.Collapsed[i] {
		delete(v.Collapsed, i)
	} else {
		v.Collapsed[i] = true
	}
	v.Cursor = i
	v.layout()
	after := v.Center(i)
	v.Pan(anchor.X-after.X, anchor.Y-after.Y)
}
func (v *View) Focus(i int) {
	if i <= v.Top() || !v.visible(i) || v.Nodes[i].Last == i {
		return
	}
	v.trail = append(v.trail, bookmark{v.Root, v.Origin, v.Zoom})
	v.Root, v.Cursor = i, i
	delete(v.Collapsed, i)
	v.layout()
	v.Fit()
}
func (v *View) Unfocus() bool {
	if len(v.trail) == 0 {
		return false
	}
	j := len(v.trail) - 1
	b := v.trail[j]
	v.trail = v.trail[:j]
	v.Cursor = v.Root
	v.Root, v.Origin, v.Zoom = b.root, b.origin, b.zoom
	v.layout()
	v.Ensure(v.Cursor)
	return true
}
func (v *View) Move(step int) {
	for i := v.Cursor + step; step != 0 && i >= v.Top() && i < len(v.Nodes); i += step {
		if v.visible(i) {
			v.Cursor = i
			v.Ensure(i)
			return
		}
	}
}

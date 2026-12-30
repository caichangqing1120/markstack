// Package structureview adapts a document map to a native Viva canvas.
// It has no editor or filesystem handle. The host validates navigation.
package structureview

import (
	"github.com/vivaui/viva/gfx"
	"markstack/internal/docmap"
	"math"
	"strings"
)

type Kind int

const (
	Ignore Kind = iota
	Stay
	Jump
	Back
	Resume
	Close
)

type Action struct {
	Kind   Kind
	Offset int
}

const (
	CloseButton = iota
	ListButton
	FocusButton
	StyleButton
	BackButton
	BranchButton
	ZoomOutButton
	ZoomInButton
	ResetButton
	FitButton
	LocateButton
	StyleFirst
)
const nodeStart = 32

func NodeButton(index int) int { return nodeStart + index*2 }
func FoldButton(index int) int { return NodeButton(index) + 1 }

type Panel struct {
	BodyID           gfx.ID
	Controls         gfx.Scope
	View             *docmap.View
	Rect, Body       gfx.Rect
	buttonBounds     map[int]gfx.Rect
	styles           bool
	down, drag       bool
	pressed          gfx.ID
	anchor, previous gfx.Point
}

func (p *Panel) Layout(bounds gfx.Rect) {
	if p.Rect != bounds {
		p.Cancel()
	}
	p.Rect = bounds
	p.Body = bounds
	if bounds.Height >= 125 {
		p.Body.Height -= 38
	}
	p.Body.Y += 36
	p.Body.Height = max(1, p.Body.Height-36)
}
func (p *Panel) Cancel() { p.down, p.drag, p.styles = false, false, false }
func inside(b gfx.Rect, x, y float32) bool {
	return x >= b.X && x < b.Right() && y >= b.Y && y < b.Bottom()
}
func (p *Panel) Pointer(e gfx.PointerEvent) Action {
	if p == nil || p.View == nil {
		return Action{}
	}
	_, button := e.Target.In(p.Controls)
	if !p.down && !button && e.Target != p.BodyID {
		return Action{}
	}
	a := Action{Kind: Stay}
	switch e.Kind {
	case gfx.PointerDown:
		if e.Button != gfx.PointerButtonPrimary {
			return a
		}
		p.down, p.drag, p.pressed = true, false, e.Target
		p.previous = gfx.Point{X: e.X, Y: e.Y}
		p.anchor = p.previous
	case gfx.PointerMove:
		if !p.down {
			return Action{}
		}
		n, _ := p.pressed.In(p.Controls)
		if p.pressed != p.BodyID && n < nodeStart {
			return a
		}
		dx, dy := e.X-p.anchor.X, e.Y-p.anchor.Y
		if !p.drag && dx*dx+dy*dy < 16 {
			return a
		}
		p.drag = true
		p.View.Pan(e.X-p.previous.X, e.Y-p.previous.Y)
		p.previous = gfx.Point{X: e.X, Y: e.Y}
	case gfx.PointerExit:
		p.down, p.drag = false, false
	case gfx.PointerUp:
		was := p.down && !p.drag && e.Target == p.pressed && inside(p.Rect, e.X, e.Y)
		p.down, p.drag = false, false
		if !was {
			return a
		}
		n, hit := e.Target.In(p.Controls)
		if p.styles && (!hit || n >= nodeStart) {
			p.styles = false
			return a
		}
		if hit {
			return p.Activate(n)
		}
		p.styles = false
	}
	return a
}

// Activate dispatches a visible command from a pointer release, keyboard
// or accessibility press. The caller owns document and IME validation.
func (p *Panel) Activate(n int) Action {
	v := p.View
	if n != StyleButton {
		p.styles = false
	}
	center := docmap.Point{X: v.Width / 2, Y: v.Height / 2}
	switch n {
	case CloseButton:
		return Action{Kind: Close}
	case ListButton:
		v.Lists = !v.Lists
	case BackButton:
		if v.CanBack() {
			return Action{Kind: Back}
		}
	case BranchButton:
		v.Unfocus()
	case ZoomInButton:
		v.ZoomAt(center, 1.2)
	case ZoomOutButton:
		v.ZoomAt(center, 1/1.2)
	case ResetButton:
		v.ZoomAt(center, 1/max(.00001, v.Zoom))
	case FitButton:
		v.Fit()
	case LocateButton:
		v.Locate()
	case FocusButton:
		i := v.Cursor
		if i >= 0 && i < len(v.Nodes) && v.Nodes[i].Last == i {
			i = v.Nodes[i].Parent
		}
		v.Focus(i)
	case StyleButton:
		p.styles = !p.styles
	default:
		if n >= StyleFirst && n < StyleFirst+4 {
			v.Style = n - StyleFirst
		}
		if n >= nodeStart {
			i := (n - nodeStart) / 2
			if i >= len(v.Nodes) || !v.Boxes[i].Visible {
				return Action{Kind: Stay}
			}
			v.Cursor = i
			if n == FoldButton(i) {
				v.Toggle(i)
			} else {
				return Action{Kind: Jump, Offset: v.Nodes[i].Start}
			}
		}
	}
	return Action{Kind: Stay}
}

func (p *Panel) Scroll(e gfx.ScrollEvent, primary gfx.Modifiers) bool {
	if p == nil || p.View == nil || !inside(p.Rect, e.X, e.Y) {
		return false
	}
	if !inside(p.Body, e.X, e.Y) || p.styles {
		return true
	}
	x, y := e.StepXIn(32, p.Body.Width), e.StepYIn(32, p.Body.Height)
	if e.Modifiers&primary != 0 {
		scale := math.Exp(float64(min(100, max(-100, -y))) * .005)
		p.View.ZoomAt(docmap.Point{X: e.X - p.Body.X, Y: e.Y - p.Body.Y}, float32(scale))
	} else {
		if e.Modifiers&gfx.ModifierShift != 0 && x == 0 {
			x, y = y, 0
		}
		p.View.Pan(-x, -y)
	}
	return true
}
func (p *Panel) Key(e gfx.KeyEvent) Action {
	if p == nil || p.View == nil || e.Release {
		return Action{}
	}
	n, hit := e.Target.In(p.Controls)
	if !hit && e.Target != p.BodyID {
		return Action{}
	}
	if e.Modifiers != 0 && e.Modifiers != gfx.ModifierShift {
		return Action{}
	}
	if hit && (e.Key == gfx.KeyEnter || e.Key == gfx.KeySpace) {
		return p.Activate(n)
	}
	v := p.View
	if p.styles {
		switch e.Key {
		case gfx.KeyLeft, gfx.KeyUp:
			v.Style = (v.Style + 3) % 4
		case gfx.KeyRight, gfx.KeyDown:
			v.Style = (v.Style + 1) % 4
		case gfx.KeyEnter, gfx.KeyEscape, gfx.KeySpace:
			p.styles = false
		}
		return Action{Kind: Stay}
	}
	switch e.Key {
	case gfx.KeyEscape:
		return Action{Kind: Resume}
	case gfx.KeyEnter:
		return p.Activate(NodeButton(v.Cursor))
	case gfx.KeyBackspace:
		if !v.Unfocus() {
			return p.Activate(BackButton)
		}
	case gfx.KeySpace:
		v.Toggle(v.Cursor)
	case gfx.KeyUp:
		v.Move(-1)
	case gfx.KeyDown:
		v.Move(1)
	case gfx.KeyRight:
		if v.Collapsed[v.Cursor] {
			v.Toggle(v.Cursor)
		} else if v.Cursor < len(v.Nodes) && v.Nodes[v.Cursor].Last > v.Cursor {
			v.Move(1)
		}
	case gfx.KeyLeft:
		if v.Cursor != 0 && v.Cursor < len(v.Nodes) && v.Nodes[v.Cursor].Last > v.Cursor && !v.Collapsed[v.Cursor] {
			v.Toggle(v.Cursor)
		} else if v.Cursor > v.Top() {
			v.Cursor = v.Nodes[v.Cursor].Parent
			v.Ensure(v.Cursor)
		}
	case gfx.KeyHome:
		v.Cursor = v.Top()
		v.Ensure(v.Top())
	default:
		switch strings.ToLower(e.Text) {
		case "+", "=":
			return p.Activate(ZoomInButton)
		case "-":
			return p.Activate(ZoomOutButton)
		case "0":
			return p.Activate(FitButton)
		case "f":
			return p.Activate(FocusButton)
		case "l":
			return p.Activate(ListButton)
		default:
			return Action{}
		}
	}
	return Action{Kind: Stay}
}

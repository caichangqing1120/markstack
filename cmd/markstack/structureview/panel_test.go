package structureview

import (
	"github.com/vivaui/viva/gfx"
	"markstack/internal/docmap"
	"markstack/internal/i18n"
	"markstack/internal/markdownview"
	"math"
	"strings"
	"testing"
)

func fixture(w, h float32) *Panel {
	var tree gfx.Tree
	scope := tree.Feature("document-map")
	p := &Panel{BodyID: tree.ID(scope, "map"), Controls: tree.Sub(scope, tree.Name("actions")), View: &docmap.View{}}
	p.Layout(gfx.Rect{X: 10, Y: 20, Width: w, Height: h})
	const source = "# 一\n\n## 标题\n\n### 一个有足够长度的中文标题\n\n## 标题\n\n### 末尾"
	p.View.Sync(source, "文档", markdownview.OutlineOf(source), nil, strings.Index(source, "一个"), p.Body.Width, p.Body.Height)
	return p
}
func TestPanOrJumpAndKeyboard(t *testing.T) {
	p := fixture(510, 450)
	id := p.Controls.At(NodeButton(2))
	pos := p.View.Center(2)
	press := gfx.PointerEvent{Kind: gfx.PointerDown, Target: id, X: p.Body.X + pos.X, Y: p.Body.Y + pos.Y, Button: gfx.PointerButtonPrimary}
	if p.Pointer(press).Kind != Stay {
		t.Fatal("press")
	}
	up := press
	up.Kind = gfx.PointerUp
	act := p.Pointer(up)
	if act.Kind != Jump || act.Offset != p.View.Nodes[2].Start {
		t.Fatal("click did not navigate", act)
	}
	p.Pointer(press)
	move := press
	move.Kind = gfx.PointerMove
	move.Target = p.BodyID
	move.X += 44
	move.Y -= 10
	p.Pointer(move)
	move.Kind = gfx.PointerUp
	if p.Pointer(move).Kind != Stay || math.Abs(float64(p.View.Center(2).X-(pos.X+44))) > 0.01 {
		t.Fatal("panning navigated or lost input")
	}
	p.View.Cursor = 2
	if p.Key(gfx.KeyEvent{Key: gfx.KeyEnter, Target: p.BodyID}).Kind != Jump {
		t.Fatal("enter")
	}
	p.Key(gfx.KeyEvent{Key: gfx.KeySpace, Target: p.BodyID})
	if !p.View.Collapsed[2] {
		t.Fatal("space")
	}
	p.Key(gfx.KeyEvent{Key: gfx.KeyDown, Target: p.BodyID})
	if p.View.Cursor != 4 {
		t.Fatal("keyboard entered hidden branch")
	}
	if p.Key(gfx.KeyEvent{Key: gfx.KeyEscape, Target: p.BodyID}).Kind != Resume {
		t.Fatal("Esc")
	}
}
func TestMapToolbarStylesAndSizing(t *testing.T) {
	for _, w := range []float32{242, 312, 590, 1100} {
		for _, lang := range []i18n.Locale{i18n.ZhCN, i18n.ZhTW, i18n.Japanese, i18n.Korean, i18n.English} {
			p := fixture(w, 400)
			var c gfx.Canvas
			for theme := 0; theme < 4; theme++ {
				p.View.Style = theme
				c.BeginFrame()
				p.Paint(&c, Look{Dark: theme%2 == 0}, lang)
				c.EndFrame()
				for _, id := range []int{CloseButton, ListButton, FitButton, StyleButton, ZoomInButton, ZoomOutButton} {
					b, ok := p.buttonBounds[id]
					if !ok || b.Width < 21 || b.X < p.Rect.X || b.X+b.Width > p.Rect.Right()+.1 || b.Y < p.Rect.Y || b.Bottom() > p.Rect.Bottom()+.1 {
						t.Fatalf("w=%.0f %s bad control %d: %+v", w, lang, id, b)
					}
				}
			}
		}
	}
}

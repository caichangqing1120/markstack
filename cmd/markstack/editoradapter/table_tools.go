package editoradapter

import "github.com/vivaui/viva/gfx"

// TableTools measures the table controls and their exclusion zones in the
// same coordinate system as the editor. A four-point gutter remains for
// resizing the adjacent panes.
type TableTools struct {
	Clip, Bounds          gfx.Rect
	Row, Column, More, AI gfx.Rect
	RowGrip, ColumnGrip   gfx.Rect
	RowTop, ColumnRight   float32
	ColumnOnRow           bool
}

func overlaps(a, b gfx.Rect) bool {
	return b.Width > 0 && b.Height > 0 && a.X < b.Right() && a.Right() > b.X && a.Y < b.Bottom() && a.Bottom() > b.Y
}
func (t TableTools) Inside(b gfx.Rect) bool {
	return b.X >= t.Clip.X+4 && b.Right() <= t.Clip.Right()-4 && b.Y >= t.Clip.Y+1 && b.Bottom() <= t.Clip.Bottom()-1
}
func TableControlGeometry(clip, box gfx.Rect, width float32, rows, cols []float32, row, col int, avoidTop bool) TableTools {
	const size, mw = float32(24), float32(26)
	t := TableTools{Clip: clip, Bounds: box, RowTop: box.Y, ColumnRight: box.X}
	gap := func(space, control float32) float32 { return max(0, min(3, space-4-control)) }
	for _, h := range rows[:row] {
		t.RowTop += h
	}
	for _, w := range cols[:col+1] {
		t.ColumnRight += w
	}
	t.Row = gfx.Rect{X: box.X - size - gap(box.X-clip.X, size), Y: t.RowTop + rows[row] - size/2, Width: size, Height: size}
	t.Column = gfx.Rect{X: t.ColumnRight - size/2, Y: box.Y - size - 3, Width: size, Height: size}
	t.More = gfx.Rect{X: box.Right() + gap(clip.Right()-box.Right(), mw), Y: max(clip.Y+2, min(t.RowTop+2, clip.Bottom()-size-2)), Width: mw, Height: size}
	t.ColumnOnRow = avoidTop || !t.Inside(t.Column)
	if t.ColumnOnRow {
		t.Column.Y = t.RowTop + (rows[row]-size)/2
	}
	if width > box.Width || !t.Inside(t.More) || t.ColumnOnRow && t.Inside(t.Column) && overlaps(t.More, t.Column) {
		t.More.X = box.X - mw - gap(box.X-clip.X, mw)
	}
	t.AI = gfx.Rect{X: t.More.X, Y: t.More.Bottom() + 3, Width: mw, Height: size}
	if !t.Inside(t.AI) {
		t.AI.Y = t.More.Y - size - 3
	}
	if row > 0 && len(rows) > 2 {
		t.RowGrip = gfx.Rect{X: max(clip.X+4, box.X-26), Y: t.RowTop + 2, Width: 22, Height: min(22, rows[row]-16)}
		if t.More.X < box.X {
			t.RowGrip.X, t.RowGrip.Width = box.X, 12
		}
	}
	if len(cols) > 1 {
		t.ColumnGrip = gfx.Rect{X: t.ColumnRight - cols[col]/2 - 15, Y: box.Y - 26, Width: 30, Height: 22}
		if t.ColumnOnRow {
			t.ColumnGrip.Y, t.ColumnGrip.Height = t.RowTop-6, 12
		}
	}
	return t
}
func (t TableTools) ShowAI() bool {
	return t.Inside(t.AI) && (!t.Inside(t.Row) || !overlaps(t.AI, t.Row)) && (!t.Inside(t.Column) || !overlaps(t.AI, t.Column))
}

// CopyButton places the copy action above or below a column range and
// beside a row range. Keep it clear of the pointer's drag handles. If the
// entire axis is clipped, use a free slot beside the regular menu instead.
func (t TableTools) CopyButton(sizes []float32, first, last int, columns, roomBelow bool) (gfx.Rect, bool) {
	b := gfx.Rect{Width: 26, Height: 24}
	free := func() bool {
		if !t.Inside(b) {
			return false
		}
		for _, obstacle := range []gfx.Rect{t.Row, t.Column, t.More, t.AI, t.ColumnGrip, t.RowGrip} {
			if overlaps(b, obstacle) {
				return false
			}
		}
		return true
	}
	box := t.Bounds
	if first >= 0 && first <= last && last < len(sizes) {
		lo, hi := float32(0), float32(0)
		for i, size := range sizes[:last+1] {
			if i < first {
				lo += size
			}
			hi += size
		}
		if columns {
			left, right := max(t.Clip.X+4, box.X+lo), min(t.Clip.Right()-4, box.X+hi)
			for _, y := range []float32{box.Y - 32, box.Bottom() + 8} {
				if t.ColumnOnRow && y < box.Y || !roomBelow && y > box.Y {
					continue
				}
				for _, dx := range []float32{0, -38, 38, -76, 76} {
					b.X, b.Y = (left+right-b.Width)/2+dx, y
					if b.X >= left && b.Right() <= right && free() {
						return b, true
					}
				}
			}
		} else {
			top, bottom := max(t.Clip.Y, box.Y+lo), min(t.Clip.Bottom(), box.Y+hi)
			for _, x := range []float32{box.Right() + 1, box.X - b.Width - 1} {
				for _, dy := range []float32{0, 27, -27, 54, -54} {
					b.X, b.Y = x, (top+bottom-b.Height)/2+dy
					if b.Y >= top && b.Bottom() <= bottom && free() {
						return b, true
					}
				}
			}
		}
	}
	b.X = t.More.X
	for _, y := range []float32{t.More.Bottom() + 30, t.More.Y - 27, t.More.Y - 54} {
		b.Y = y
		if free() {
			return b, true
		}
	}
	return gfx.Rect{}, false
}

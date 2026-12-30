package icons

import "github.com/vivaui/viva/gfx"

// DocumentMap shows a page branching to two section cards.
var DocumentMap = outline(
	gfx.MoveTo(3, 6), gfx.LineTo(9, 6), gfx.LineTo(9, 18), gfx.LineTo(3, 18), gfx.ClosePath(),
	gfx.MoveTo(5.5, 9), gfx.LineTo(6.5, 9), gfx.MoveTo(5.5, 12), gfx.LineTo(6.5, 12),
	gfx.MoveTo(9, 12), gfx.LineTo(12.5, 12), gfx.MoveTo(15.5, 5.5), gfx.LineTo(14.5, 5.5), gfx.QuadTo(12.5, 5.5, 12.5, 7.5), gfx.LineTo(12.5, 16.5), gfx.QuadTo(12.5, 18.5, 14.5, 18.5), gfx.LineTo(15.5, 18.5),
	gfx.MoveTo(16, 3), gfx.LineTo(21.5, 3), gfx.LineTo(21.5, 8), gfx.LineTo(16, 8), gfx.ClosePath(),
	gfx.MoveTo(16, 16), gfx.LineTo(21.5, 16), gfx.LineTo(21.5, 21), gfx.LineTo(16, 21), gfx.ClosePath(),
)

var FocusBranch = outline(
	gfx.MoveTo(3, 9), gfx.LineTo(3, 4), gfx.LineTo(8, 4), gfx.MoveTo(16, 4), gfx.LineTo(21, 4), gfx.LineTo(21, 9),
	gfx.MoveTo(3, 15), gfx.LineTo(3, 20), gfx.LineTo(8, 20), gfx.MoveTo(16, 20), gfx.LineTo(21, 20), gfx.LineTo(21, 15),
	gfx.MoveTo(7, 12), gfx.LineTo(11, 12), gfx.MoveTo(16, 8), gfx.LineTo(11, 8), gfx.LineTo(11, 16), gfx.LineTo(16, 16),
)

var MapExtent = outline(
	gfx.MoveTo(3, 8), gfx.LineTo(3, 3.5), gfx.LineTo(8, 3.5), gfx.MoveTo(16, 3.5), gfx.LineTo(21, 3.5), gfx.LineTo(21, 8),
	gfx.MoveTo(3, 16), gfx.LineTo(3, 20.5), gfx.LineTo(8, 20.5), gfx.MoveTo(16, 20.5), gfx.LineTo(21, 20.5), gfx.LineTo(21, 16),
	gfx.MoveTo(7, 8.5), gfx.LineTo(17, 8.5), gfx.LineTo(17, 15.5), gfx.LineTo(7, 15.5), gfx.ClosePath(),
)

var MapLocate = outline(
	gfx.MoveTo(12, 2), gfx.LineTo(12, 7), gfx.MoveTo(12, 17), gfx.LineTo(12, 22),
	gfx.MoveTo(2, 12), gfx.LineTo(7, 12), gfx.MoveTo(17, 12), gfx.LineTo(22, 12),
	gfx.MoveTo(12, 4.5), gfx.CubicTo(22, 4.5, 22, 19.5, 12, 19.5), gfx.CubicTo(2, 19.5, 2, 4.5, 12, 4.5),
	gfx.MoveTo(12, 11), gfx.LineTo(12, 13),
)
var MapSwatches = outline(
	gfx.MoveTo(4, 5), gfx.LineTo(10, 5), gfx.LineTo(10, 16), gfx.QuadTo(10, 22, 4.5, 19), gfx.QuadTo(4, 18, 4, 16), gfx.ClosePath(),
	gfx.MoveTo(10, 10), gfx.LineTo(15, 4.5), gfx.LineTo(19, 9), gfx.LineTo(10, 18),
	gfx.MoveTo(15, 13), gfx.LineTo(21, 13), gfx.LineTo(21, 19.5), gfx.LineTo(8, 19.5),
	gfx.MoveTo(7, 16), gfx.LineTo(7, 16.6),
)

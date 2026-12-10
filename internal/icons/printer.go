package icons

import "github.com/vivaui/viva/gfx"

var Printer = gfx.Icon{
	ViewBox: 24, Stroke: 1.65, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(6, 9), gfx.LineTo(6, 3), gfx.LineTo(18, 3), gfx.LineTo(18, 9),
		gfx.MoveTo(6, 18), gfx.LineTo(3, 18), gfx.LineTo(3, 10),
		gfx.CubicTo(3, 9.45, 3.45, 9, 4, 9), gfx.LineTo(20, 9),
		gfx.CubicTo(20.55, 9, 21, 9.45, 21, 10), gfx.LineTo(21, 18), gfx.LineTo(18, 18),
		gfx.MoveTo(6, 14), gfx.LineTo(18, 14), gfx.LineTo(18, 21), gfx.LineTo(6, 21), gfx.ClosePath(),
		gfx.MoveTo(17, 11.5), gfx.LineTo(18, 11.5),
	},
}

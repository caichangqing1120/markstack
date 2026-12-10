package icons

import "github.com/vivaui/viva/gfx"

// Alignment icons are adapted from Markverse under MIT; see assets/markverse-icons/LICENSE.
var ImageAlignLeft = gfx.Icon{
	ViewBox: 24, Stroke: 1.65, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 6), gfx.LineTo(20, 6), gfx.MoveTo(4, 12), gfx.LineTo(14, 12), gfx.MoveTo(4, 18), gfx.LineTo(18, 18),
	},
}

var ImageAlignCenter = gfx.Icon{
	ViewBox: 24, Stroke: 1.65, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 6), gfx.LineTo(20, 6), gfx.MoveTo(7, 12), gfx.LineTo(17, 12), gfx.MoveTo(5, 18), gfx.LineTo(19, 18),
	},
}

var ImageAlignRight = gfx.Icon{
	ViewBox: 24, Stroke: 1.65, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 6), gfx.LineTo(20, 6), gfx.MoveTo(10, 12), gfx.LineTo(20, 12), gfx.MoveTo(6, 18), gfx.LineTo(20, 18),
	},
}

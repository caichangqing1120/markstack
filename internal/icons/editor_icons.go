package icons

import "github.com/vivaui/viva/gfx"

func circleCommands(cx, cy, r float32) []gfx.PathCommand {
	const k = 0.55228475
	c := r * k
	return []gfx.PathCommand{
		gfx.MoveTo(cx+r, cy),
		gfx.CubicTo(cx+r, cy+c, cx+c, cy+r, cx, cy+r),
		gfx.CubicTo(cx-c, cy+r, cx-r, cy+c, cx-r, cy),
		gfx.CubicTo(cx-r, cy-c, cx-c, cy-r, cx, cy-r),
		gfx.CubicTo(cx+c, cy-r, cx+r, cy-c, cx+r, cy),
		gfx.ClosePath(),
	}
}

// Heading1 is a 24x24 H1 heading level vector icon.
var Heading1 = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3.5, 6.0),
		gfx.LineTo(3.5, 18.0),
		gfx.MoveTo(11.5, 6.0),
		gfx.LineTo(11.5, 18.0),
		gfx.MoveTo(3.5, 12.0),
		gfx.LineTo(11.5, 12.0),
		gfx.MoveTo(15.5, 12.0),
		gfx.LineTo(18.0, 10.0),
		gfx.LineTo(18.0, 18.0),
		gfx.MoveTo(15.5, 18.0),
		gfx.LineTo(20.5, 18.0),
	},
}

// Heading2 is a 24x24 H2 heading level vector icon.
var Heading2 = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3.5, 6.0),
		gfx.LineTo(3.5, 18.0),
		gfx.MoveTo(11.5, 6.0),
		gfx.LineTo(11.5, 18.0),
		gfx.MoveTo(3.5, 12.0),
		gfx.LineTo(11.5, 12.0),
		gfx.MoveTo(15.2, 12.2),
		gfx.CubicTo(15.4, 10.8, 16.5, 10.0, 17.85, 10.0),
		gfx.CubicTo(19.35, 10.0, 20.5, 11.0, 20.5, 12.3),
		gfx.CubicTo(20.5, 13.5, 19.6, 14.3, 18.3, 15.2),
		gfx.LineTo(15.0, 18.0),
		gfx.LineTo(20.5, 18.0),
	},
}

// Heading3 is a 24x24 H3 heading level vector icon.
var Heading3 = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3.5, 6.0),
		gfx.LineTo(3.5, 18.0),
		gfx.MoveTo(11.5, 6.0),
		gfx.LineTo(11.5, 18.0),
		gfx.MoveTo(3.5, 12.0),
		gfx.LineTo(11.5, 12.0),
		gfx.MoveTo(15.3, 10.5),
		gfx.CubicTo(16.0, 10.1, 16.9, 10.0, 17.8, 10.0),
		gfx.CubicTo(19.3, 10.0, 20.3, 10.85, 20.3, 12.0),
		gfx.CubicTo(20.3, 13.15, 19.2, 13.9, 17.6, 13.9),
		gfx.CubicTo(19.4, 13.9, 20.5, 14.75, 20.5, 16.0),
		gfx.CubicTo(20.5, 17.2, 19.35, 18.0, 17.7, 18.0),
		gfx.CubicTo(16.6, 18.0, 15.7, 17.75, 15.0, 17.3),
	},
}

// Appearance is a 24x24 crisp 1.65px Aa typography & appearance icon.
var Appearance = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: append(
		[]gfx.PathCommand{
			gfx.MoveTo(2, 18),
			gfx.LineTo(7, 5.5),
			gfx.LineTo(12, 18),
			gfx.MoveTo(3.75, 13.5),
			gfx.LineTo(10.25, 13.5),
		},
		append(
			circleCommands(18.2, 14.5, 3.35),
			gfx.MoveTo(21.55, 11.15),
			gfx.LineTo(21.55, 18),
		)...,
	),
}

// ParagraphFocus is a 24x24 focus-mode icon with 4 rounded corner brackets and centered prose bar.
var ParagraphFocus = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3.5, 8.5),
		gfx.LineTo(3.5, 5.5),
		gfx.CubicTo(3.5, 4.3954, 4.3954, 3.5, 5.5, 3.5),
		gfx.LineTo(8.5, 3.5),
		gfx.MoveTo(15.5, 3.5),
		gfx.LineTo(18.5, 3.5),
		gfx.CubicTo(19.6046, 3.5, 20.5, 4.3954, 20.5, 5.5),
		gfx.LineTo(20.5, 8.5),
		gfx.MoveTo(20.5, 15.5),
		gfx.LineTo(20.5, 18.5),
		gfx.CubicTo(20.5, 19.6046, 19.6046, 20.5, 18.5, 20.5),
		gfx.LineTo(15.5, 20.5),
		gfx.MoveTo(8.5, 20.5),
		gfx.LineTo(5.5, 20.5),
		gfx.CubicTo(4.3954, 20.5, 3.5, 19.6046, 3.5, 18.5),
		gfx.LineTo(3.5, 15.5),
		gfx.MoveTo(7.5, 12.0),
		gfx.LineTo(16.5, 12.0),
	},
}

// Typewriter keeps the sheet and the space bar legible in the status strip.
var Typewriter = outline(
	gfx.MoveTo(6.25, 10.5), gfx.LineTo(6.25, 3.5), gfx.LineTo(17.75, 3.5), gfx.LineTo(17.75, 10.5),
	gfx.MoveTo(9.5, 7), gfx.LineTo(14.5, 7),
	gfx.MoveTo(4, 10.5), gfx.LineTo(20, 10.5),
	gfx.LineTo(22, 18.5), gfx.CubicTo(22.2, 19.6, 21.6, 20.5, 20.5, 20.5),
	gfx.LineTo(3.5, 20.5), gfx.CubicTo(2.4, 20.5, 1.8, 19.6, 2, 18.5), gfx.ClosePath(),
	gfx.MoveTo(7, 14), gfx.LineTo(7.5, 14),
	gfx.MoveTo(11.75, 14), gfx.LineTo(12.25, 14),
	gfx.MoveTo(16.5, 14), gfx.LineTo(17, 14),
	gfx.MoveTo(8.25, 17.2), gfx.LineTo(15.75, 17.2),
)

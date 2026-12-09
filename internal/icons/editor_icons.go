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
			gfx.MoveTo(2.5, 17.5),
			gfx.LineTo(7.25, 6.5),
			gfx.LineTo(12.0, 17.5),
			gfx.MoveTo(4.25, 14.0),
			gfx.LineTo(10.25, 14.0),
		},
		append(
			circleCommands(17.8, 14.3, 3.0),
			gfx.MoveTo(20.8, 11.3),
			gfx.LineTo(20.8, 17.5),
		)...,
	),
}

// GripVertical is a 24x24 six-dot block drag handle icon.
var GripVertical = func() gfx.Icon {
	var cmds []gfx.PathCommand
	for _, pt := range [][2]float32{
		{9.0, 6.0}, {15.0, 6.0},
		{9.0, 12.0}, {15.0, 12.0},
		{9.0, 18.0}, {15.0, 18.0},
	} {
		cmds = append(cmds, circleCommands(pt[0], pt[1], 0.85)...)
	}
	return gfx.Icon{
		ViewBox:  24.0,
		Stroke:   1.65,
		Cap:      gfx.CapRound,
		Join:     gfx.JoinRound,
		Commands: cmds,
	}
}()

// RowAbove is a 24x24 table micro-icon for inserting a row above.
var RowAbove = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(18.5, 13.5),
		gfx.CubicTo(19.6046, 13.5, 20.5, 14.3954, 20.5, 15.5),
		gfx.LineTo(20.5, 18.0),
		gfx.CubicTo(20.5, 19.1046, 19.6046, 20.0, 18.5, 20.0),
		gfx.LineTo(5.5, 20.0),
		gfx.CubicTo(4.3954, 20.0, 3.5, 19.1046, 3.5, 18.0),
		gfx.LineTo(3.5, 15.5),
		gfx.CubicTo(3.5, 14.3954, 4.3954, 13.5, 5.5, 13.5),
		gfx.ClosePath(),
		gfx.MoveTo(12.0, 13.5),
		gfx.LineTo(12.0, 20.0),
		gfx.MoveTo(9.0, 7.0),
		gfx.LineTo(15.0, 7.0),
		gfx.MoveTo(12.0, 4.0),
		gfx.LineTo(12.0, 10.0),
	},
}

// RowBelow is a 24x24 table micro-icon for inserting a row below.
var RowBelow = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(18.5, 4.0),
		gfx.CubicTo(19.6046, 4.0, 20.5, 4.8954, 20.5, 6.0),
		gfx.LineTo(20.5, 8.5),
		gfx.CubicTo(20.5, 9.6046, 19.6046, 10.5, 18.5, 10.5),
		gfx.LineTo(5.5, 10.5),
		gfx.CubicTo(4.3954, 10.5, 3.5, 9.6046, 3.5, 8.5),
		gfx.LineTo(3.5, 6.0),
		gfx.CubicTo(3.5, 4.8954, 4.3954, 4.0, 5.5, 4.0),
		gfx.ClosePath(),
		gfx.MoveTo(12.0, 4.0),
		gfx.LineTo(12.0, 10.5),
		gfx.MoveTo(9.0, 17.0),
		gfx.LineTo(15.0, 17.0),
		gfx.MoveTo(12.0, 14.0),
		gfx.LineTo(12.0, 20.0),
	},
}

// RowDelete is a 24x24 table micro-icon for deleting the current row.
var RowDelete = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(12.7, 8.5),
		gfx.CubicTo(13.6941, 8.5, 14.5, 9.3059, 14.5, 10.3),
		gfx.LineTo(14.5, 13.7),
		gfx.CubicTo(14.5, 14.6941, 13.6941, 15.5, 12.7, 15.5),
		gfx.LineTo(4.8, 15.5),
		gfx.CubicTo(3.8059, 15.5, 3.0, 14.6941, 3.0, 13.7),
		gfx.LineTo(3.0, 10.3),
		gfx.CubicTo(3.0, 9.3059, 3.8059, 8.5, 4.8, 8.5),
		gfx.ClosePath(),
		gfx.MoveTo(8.75, 8.5),
		gfx.LineTo(8.75, 15.5),
		gfx.MoveTo(17.0, 10.0),
		gfx.LineTo(21.0, 14.0),
		gfx.MoveTo(21.0, 10.0),
		gfx.LineTo(17.0, 14.0),
	},
}

// ColBefore is a 24x24 table micro-icon for inserting a column to the left.
var ColBefore = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(18.0, 3.5),
		gfx.CubicTo(19.1046, 3.5, 20.0, 4.3954, 20.0, 5.5),
		gfx.LineTo(20.0, 18.5),
		gfx.CubicTo(20.0, 19.6046, 19.1046, 20.5, 18.0, 20.5),
		gfx.LineTo(15.5, 20.5),
		gfx.CubicTo(14.3954, 20.5, 13.5, 19.6046, 13.5, 18.5),
		gfx.LineTo(13.5, 5.5),
		gfx.CubicTo(13.5, 4.3954, 14.3954, 3.5, 15.5, 3.5),
		gfx.ClosePath(),
		gfx.MoveTo(13.5, 12.0),
		gfx.LineTo(20.0, 12.0),
		gfx.MoveTo(4.0, 12.0),
		gfx.LineTo(10.0, 12.0),
		gfx.MoveTo(7.0, 9.0),
		gfx.LineTo(7.0, 15.0),
	},
}

// ColAfter is a 24x24 table micro-icon for inserting a column to the right.
var ColAfter = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(8.5, 3.5),
		gfx.CubicTo(9.6046, 3.5, 10.5, 4.3954, 10.5, 5.5),
		gfx.LineTo(10.5, 18.5),
		gfx.CubicTo(10.5, 19.6046, 9.6046, 20.5, 8.5, 20.5),
		gfx.LineTo(6.0, 20.5),
		gfx.CubicTo(4.8954, 20.5, 4.0, 19.6046, 4.0, 18.5),
		gfx.LineTo(4.0, 5.5),
		gfx.CubicTo(4.0, 4.3954, 4.8954, 3.5, 6.0, 3.5),
		gfx.ClosePath(),
		gfx.MoveTo(4.0, 12.0),
		gfx.LineTo(10.5, 12.0),
		gfx.MoveTo(14.0, 12.0),
		gfx.LineTo(20.0, 12.0),
		gfx.MoveTo(17.0, 9.0),
		gfx.LineTo(17.0, 15.0),
	},
}

// ColDelete is a 24x24 table micro-icon for deleting the current column.
var ColDelete = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(13.7, 3.0),
		gfx.CubicTo(14.6941, 3.0, 15.5, 3.8059, 15.5, 4.8),
		gfx.LineTo(15.5, 12.7),
		gfx.CubicTo(15.5, 13.6941, 14.6941, 14.5, 13.7, 14.5),
		gfx.LineTo(10.3, 14.5),
		gfx.CubicTo(9.3059, 14.5, 8.5, 13.6941, 8.5, 12.7),
		gfx.LineTo(8.5, 4.8),
		gfx.CubicTo(8.5, 3.8059, 9.3059, 3.0, 10.3, 3.0),
		gfx.ClosePath(),
		gfx.MoveTo(8.5, 8.75),
		gfx.LineTo(15.5, 8.75),
		gfx.MoveTo(10.0, 17.0),
		gfx.LineTo(14.0, 21.0),
		gfx.MoveTo(14.0, 17.0),
		gfx.LineTo(10.0, 21.0),
	},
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

// Typewriter is a 24x24 typewriter-scrolling icon with centered active line, guide ticks, and context lines.
var Typewriter = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.65,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(5.0, 12.0),
		gfx.LineTo(19.0, 12.0),
		gfx.MoveTo(2.5, 9.8),
		gfx.LineTo(2.5, 14.2),
		gfx.MoveTo(21.5, 9.8),
		gfx.LineTo(21.5, 14.2),
		gfx.MoveTo(7.0, 6.5),
		gfx.LineTo(17.0, 6.5),
		gfx.MoveTo(7.0, 17.5),
		gfx.LineTo(15.0, 17.5),
	},
}

// OutlineList is a 24x24 table-of-contents hierarchy icon with root heading and indented dotted items.
var OutlineList = func() gfx.Icon {
	cmds := []gfx.PathCommand{
		gfx.MoveTo(4.0, 6.5),
		gfx.LineTo(20.0, 6.5),
	}
	cmds = append(cmds, circleCommands(4.5, 12.0, 0.65)...)
	cmds = append(cmds,
		gfx.MoveTo(9.0, 12.0),
		gfx.LineTo(20.0, 12.0),
	)
	cmds = append(cmds, circleCommands(4.5, 17.5, 0.65)...)
	cmds = append(cmds,
		gfx.MoveTo(9.0, 17.5),
		gfx.LineTo(17.5, 17.5),
	)
	return gfx.Icon{
		ViewBox:  24.0,
		Stroke:   1.65,
		Cap:      gfx.CapRound,
		Join:     gfx.JoinRound,
		Commands: cmds,
	}
}()

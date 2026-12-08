package icons

import "github.com/vivaui/viva/gfx"

// Activity is a 24x24 diagnostic pulse waveform icon.
var Activity = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(22.0, 12.0),
		gfx.LineTo(18.0, 12.0),
		gfx.LineTo(15.0, 21.0),
		gfx.LineTo(9.0, 3.0),
		gfx.LineTo(6.0, 12.0),
		gfx.LineTo(2.0, 12.0),
	},
}

// ArrowLeftRight is a 24x24 bidirectional exchange icon for sequence diagrams.
var ArrowLeftRight = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(8.0, 3.0),
		gfx.LineTo(4.0, 7.0),
		gfx.LineTo(8.0, 11.0),
		gfx.MoveTo(4.0, 7.0),
		gfx.LineTo(20.0, 7.0),
		gfx.MoveTo(16.0, 21.0),
		gfx.LineTo(20.0, 17.0),
		gfx.LineTo(16.0, 13.0),
		gfx.MoveTo(20.0, 17.0),
		gfx.LineTo(4.0, 17.0),
	},
}

// BookMarked is a 24x24 closed book with a ribbon bookmark.
var BookMarked = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4.0, 19.5),
		gfx.LineTo(4.0, 4.5),
		gfx.CubicTo(4.0, 3.11929, 5.11929, 2.0, 6.5, 2.0),
		gfx.LineTo(19.0, 2.0),
		gfx.CubicTo(19.5523, 2.0, 20.0, 2.44772, 20.0, 3.0),
		gfx.LineTo(20.0, 21.0),
		gfx.CubicTo(20.0, 21.5523, 19.5523, 22.0, 19.0, 22.0),
		gfx.LineTo(6.5, 22.0),
		gfx.CubicTo(5.11929, 22.0, 4.0, 20.8807, 4.0, 19.5),
		gfx.CubicTo(4.0, 18.1193, 5.11929, 17.0, 6.5, 17.0),
		gfx.LineTo(20.0, 17.0),
		gfx.MoveTo(10.0, 2.0),
		gfx.LineTo(10.0, 10.0),
		gfx.LineTo(13.0, 8.0),
		gfx.LineTo(16.0, 10.0),
		gfx.LineTo(16.0, 2.0),
	},
}

// CalendarDays is a 24x24 calendar icon with top rings, header bar, and day grid.
var CalendarDays = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(8.0, 2.0),
		gfx.LineTo(8.0, 6.0),
		gfx.MoveTo(16.0, 2.0),
		gfx.LineTo(16.0, 6.0),
		gfx.MoveTo(19.0, 4.0),
		gfx.CubicTo(20.1046, 4.0, 21.0, 4.89543, 21.0, 6.0),
		gfx.LineTo(21.0, 20.0),
		gfx.CubicTo(21.0, 21.1046, 20.1046, 22.0, 19.0, 22.0),
		gfx.LineTo(5.0, 22.0),
		gfx.CubicTo(3.89543, 22.0, 3.0, 21.1046, 3.0, 20.0),
		gfx.LineTo(3.0, 6.0),
		gfx.CubicTo(3.0, 4.89543, 3.89543, 4.0, 5.0, 4.0),
		gfx.ClosePath(),
		gfx.MoveTo(3.0, 10.0),
		gfx.LineTo(21.0, 10.0),
		gfx.MoveTo(8.0, 14.0),
		gfx.LineTo(8.01, 14.0),
		gfx.MoveTo(12.0, 14.0),
		gfx.LineTo(12.01, 14.0),
		gfx.MoveTo(16.0, 14.0),
		gfx.LineTo(16.01, 14.0),
		gfx.MoveTo(8.0, 18.0),
		gfx.LineTo(8.01, 18.0),
		gfx.MoveTo(12.0, 18.0),
		gfx.LineTo(12.01, 18.0),
		gfx.MoveTo(16.0, 18.0),
		gfx.LineTo(16.01, 18.0),
	},
}

// CircleHelp is a 24x24 circle with a question mark curve and dot.
var CircleHelp = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(22.0, 12.0),
		gfx.CubicTo(22.0, 17.5228, 17.5228, 22.0, 12.0, 22.0),
		gfx.CubicTo(6.47715, 22.0, 2.0, 17.5228, 2.0, 12.0),
		gfx.CubicTo(2.0, 6.47715, 6.47715, 2.0, 12.0, 2.0),
		gfx.CubicTo(17.5228, 2.0, 22.0, 6.47715, 22.0, 12.0),
		gfx.ClosePath(),
		gfx.MoveTo(9.09, 9.0),
		gfx.CubicTo(9.57, 7.64, 10.97, 6.84, 12.41, 7.08),
		gfx.CubicTo(13.85, 7.33, 14.92, 8.56, 14.92, 10.0),
		gfx.CubicTo(14.92, 12.0, 12.0, 13.0, 12.0, 13.0),
		gfx.MoveTo(12.0, 17.0),
		gfx.LineTo(12.01, 17.0),
	},
}

// Clock is a 24x24 clock face icon with 12-to-4 hands.
var Clock = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(22.0, 12.0),
		gfx.CubicTo(22.0, 17.5228, 17.5228, 22.0, 12.0, 22.0),
		gfx.CubicTo(6.47715, 22.0, 2.0, 17.5228, 2.0, 12.0),
		gfx.CubicTo(2.0, 6.47715, 6.47715, 2.0, 12.0, 2.0),
		gfx.CubicTo(17.5228, 2.0, 22.0, 6.47715, 22.0, 12.0),
		gfx.ClosePath(),
		gfx.MoveTo(12.0, 6.0),
		gfx.LineTo(12.0, 12.0),
		gfx.LineTo(16.0, 14.0),
	},
}

// Compass is a 24x24 compass circle with a diamond needle.
var Compass = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(22.0, 12.0),
		gfx.CubicTo(22.0, 17.5228, 17.5228, 22.0, 12.0, 22.0),
		gfx.CubicTo(6.47715, 22.0, 2.0, 17.5228, 2.0, 12.0),
		gfx.CubicTo(2.0, 6.47715, 6.47715, 2.0, 12.0, 2.0),
		gfx.CubicTo(17.5228, 2.0, 22.0, 6.47715, 22.0, 12.0),
		gfx.ClosePath(),
		gfx.MoveTo(16.24, 7.76),
		gfx.LineTo(14.12, 14.12),
		gfx.LineTo(7.76, 16.24),
		gfx.LineTo(9.88, 9.88),
		gfx.ClosePath(),
	},
}

// FlaskConical is a 24x24 Erlenmeyer laboratory flask with liquid line.
var FlaskConical = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(8.5, 2.0),
		gfx.LineTo(15.5, 2.0),
		gfx.MoveTo(10.0, 2.0),
		gfx.LineTo(10.0, 9.53),
		gfx.CubicTo(10.0, 9.84, 9.93, 10.15, 9.79, 10.42),
		gfx.LineTo(4.72, 20.55),
		gfx.CubicTo(4.38, 21.22, 4.87, 22.0, 5.62, 22.0),
		gfx.LineTo(18.38, 22.0),
		gfx.CubicTo(19.13, 22.0, 19.62, 21.22, 19.28, 20.55),
		gfx.LineTo(14.21, 10.42),
		gfx.CubicTo(14.07, 10.15, 14.0, 9.84, 14.0, 9.53),
		gfx.LineTo(14.0, 2.0),
		gfx.MoveTo(7.0, 15.0),
		gfx.LineTo(17.0, 15.0),
	},
}

// FolderInput is a 24x24 folder outline with a right-pointing entry arrow.
var FolderInput = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(2.0, 9.0),
		gfx.LineTo(2.0, 5.0),
		gfx.CubicTo(2.0, 3.89543, 2.89543, 3.0, 4.0, 3.0),
		gfx.LineTo(7.93, 3.0),
		gfx.CubicTo(8.60259, 3.00011, 9.23008, 3.33828, 9.6, 3.9),
		gfx.LineTo(10.41, 5.1),
		gfx.CubicTo(10.7838, 5.66768, 11.4203, 6.00666, 12.1, 6.0),
		gfx.LineTo(20.0, 6.0),
		gfx.CubicTo(21.1046, 6.0, 22.0, 6.89543, 22.0, 8.0),
		gfx.LineTo(22.0, 18.0),
		gfx.CubicTo(22.0, 19.1046, 21.1046, 20.0, 20.0, 20.0),
		gfx.LineTo(4.0, 20.0),
		gfx.CubicTo(2.89543, 20.0, 2.0, 19.1046, 2.0, 18.0),
		gfx.LineTo(2.0, 17.0),
		gfx.MoveTo(2.0, 13.0),
		gfx.LineTo(12.0, 13.0),
		gfx.MoveTo(9.0, 16.0),
		gfx.LineTo(12.0, 13.0),
		gfx.LineTo(9.0, 10.0),
	},
}

// FolderX is a 24x24 folder outline with an inner close mark.
var FolderX = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(20.0, 20.0),
		gfx.CubicTo(21.1046, 20.0, 22.0, 19.1046, 22.0, 18.0),
		gfx.LineTo(22.0, 8.0),
		gfx.CubicTo(22.0, 6.89543, 21.1046, 6.0, 20.0, 6.0),
		gfx.LineTo(12.1, 6.0),
		gfx.CubicTo(11.4203, 6.00666, 10.7838, 5.66768, 10.41, 5.1),
		gfx.LineTo(9.6, 3.9),
		gfx.CubicTo(9.23008, 3.33828, 8.60259, 3.00011, 7.93, 3.0),
		gfx.LineTo(4.0, 3.0),
		gfx.CubicTo(2.89543, 3.0, 2.0, 3.89543, 2.0, 5.0),
		gfx.LineTo(2.0, 18.0),
		gfx.CubicTo(2.0, 19.1046, 2.89543, 20.0, 4.0, 20.0),
		gfx.ClosePath(),
		gfx.MoveTo(9.5, 10.5),
		gfx.LineTo(14.5, 15.5),
		gfx.MoveTo(14.5, 10.5),
		gfx.LineTo(9.5, 15.5),
	},
}

// ImageDown is a 24x24 image frame with sun, mountain ridge, and downward export arrow.
var ImageDown = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(10.5, 21.0),
		gfx.LineTo(5.0, 21.0),
		gfx.CubicTo(3.89543, 21.0, 3.0, 20.1046, 3.0, 19.0),
		gfx.LineTo(3.0, 5.0),
		gfx.CubicTo(3.0, 3.89543, 3.89543, 3.0, 5.0, 3.0),
		gfx.LineTo(19.0, 3.0),
		gfx.CubicTo(20.1046, 3.0, 21.0, 3.89543, 21.0, 5.0),
		gfx.LineTo(21.0, 12.0),
		gfx.MoveTo(11.0, 9.0),
		gfx.CubicTo(11.0, 10.1046, 10.1046, 11.0, 9.0, 11.0),
		gfx.CubicTo(7.89543, 11.0, 7.0, 10.1046, 7.0, 9.0),
		gfx.CubicTo(7.0, 7.89543, 7.89543, 7.0, 9.0, 7.0),
		gfx.CubicTo(10.1046, 7.0, 11.0, 7.89543, 11.0, 9.0),
		gfx.ClosePath(),
		gfx.MoveTo(3.0, 16.0),
		gfx.LineTo(8.0, 11.0),
		gfx.LineTo(12.0, 15.0),
		gfx.MoveTo(18.0, 15.0),
		gfx.LineTo(18.0, 22.0),
		gfx.MoveTo(15.0, 19.0),
		gfx.LineTo(18.0, 22.0),
		gfx.LineTo(21.0, 19.0),
	},
}

// LayoutTemplate is a 24x24 3-panel page template layout icon.
var LayoutTemplate = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(20.0, 3.0),
		gfx.CubicTo(20.5523, 3.0, 21.0, 3.44772, 21.0, 4.0),
		gfx.LineTo(21.0, 9.0),
		gfx.CubicTo(21.0, 9.55228, 20.5523, 10.0, 20.0, 10.0),
		gfx.LineTo(4.0, 10.0),
		gfx.CubicTo(3.44772, 10.0, 3.0, 9.55228, 3.0, 9.0),
		gfx.LineTo(3.0, 4.0),
		gfx.CubicTo(3.0, 3.44772, 3.44772, 3.0, 4.0, 3.0),
		gfx.ClosePath(),
		gfx.MoveTo(11.0, 14.0),
		gfx.CubicTo(11.5523, 14.0, 12.0, 14.4477, 12.0, 15.0),
		gfx.LineTo(12.0, 20.0),
		gfx.CubicTo(12.0, 20.5523, 11.5523, 21.0, 11.0, 21.0),
		gfx.LineTo(4.0, 21.0),
		gfx.CubicTo(3.44772, 21.0, 3.0, 20.5523, 3.0, 20.0),
		gfx.LineTo(3.0, 15.0),
		gfx.CubicTo(3.0, 14.4477, 3.44772, 14.0, 4.0, 14.0),
		gfx.ClosePath(),
		gfx.MoveTo(20.0, 14.0),
		gfx.CubicTo(20.5523, 14.0, 21.0, 14.4477, 21.0, 15.0),
		gfx.LineTo(21.0, 20.0),
		gfx.CubicTo(21.0, 20.5523, 20.5523, 21.0, 20.0, 21.0),
		gfx.LineTo(17.0, 21.0),
		gfx.CubicTo(16.4477, 21.0, 16.0, 20.5523, 16.0, 20.0),
		gfx.LineTo(16.0, 15.0),
		gfx.CubicTo(16.0, 14.4477, 16.4477, 14.0, 17.0, 14.0),
		gfx.ClosePath(),
	},
}

// MessageCircle is a 24x24 clean speech bubble icon.
var MessageCircle = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(7.9, 19.9),
		gfx.LineTo(3.0, 21.0),
		gfx.LineTo(4.1, 16.1),
		gfx.CubicTo(3.38, 14.85, 3.0, 13.45, 3.0, 12.0),
		gfx.CubicTo(3.0, 7.02944, 7.02944, 3.0, 12.0, 3.0),
		gfx.CubicTo(16.9706, 3.0, 21.0, 7.02944, 21.0, 12.0),
		gfx.CubicTo(21.0, 16.9706, 16.9706, 21.0, 12.0, 21.0),
		gfx.CubicTo(10.55, 21.0, 9.15, 20.62, 7.9, 19.9),
		gfx.ClosePath(),
	},
}

// Share2 is a 24x24 three-node connected share graph icon.
var Share2 = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(21.0, 5.0),
		gfx.CubicTo(21.0, 6.65685, 19.6569, 8.0, 18.0, 8.0),
		gfx.CubicTo(16.3431, 8.0, 15.0, 6.65685, 15.0, 5.0),
		gfx.CubicTo(15.0, 3.34315, 16.3431, 2.0, 18.0, 2.0),
		gfx.CubicTo(19.6569, 2.0, 21.0, 3.34315, 21.0, 5.0),
		gfx.ClosePath(),
		gfx.MoveTo(9.0, 12.0),
		gfx.CubicTo(9.0, 13.6569, 7.65685, 15.0, 6.0, 15.0),
		gfx.CubicTo(4.34315, 15.0, 3.0, 13.6569, 3.0, 12.0),
		gfx.CubicTo(3.0, 10.3431, 4.34315, 9.0, 6.0, 9.0),
		gfx.CubicTo(7.65685, 9.0, 9.0, 10.3431, 9.0, 12.0),
		gfx.ClosePath(),
		gfx.MoveTo(21.0, 19.0),
		gfx.CubicTo(21.0, 20.6569, 19.6569, 22.0, 18.0, 22.0),
		gfx.CubicTo(16.3431, 22.0, 15.0, 20.6569, 15.0, 19.0),
		gfx.CubicTo(15.0, 17.3431, 16.3431, 16.0, 18.0, 16.0),
		gfx.CubicTo(19.6569, 16.0, 21.0, 17.3431, 21.0, 19.0),
		gfx.ClosePath(),
		gfx.MoveTo(8.59, 13.51),
		gfx.LineTo(15.42, 17.49),
		gfx.MoveTo(15.41, 6.51),
		gfx.LineTo(8.59, 10.49),
	},
}

// ShareCard is a 24x24 vertical rounded card frame with quote and title lines.
var ShareCard = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(18.0, 2.0),
		gfx.CubicTo(19.1046, 2.0, 20.0, 2.89543, 20.0, 4.0),
		gfx.LineTo(20.0, 20.0),
		gfx.CubicTo(20.0, 21.1046, 19.1046, 22.0, 18.0, 22.0),
		gfx.LineTo(6.0, 22.0),
		gfx.CubicTo(4.89543, 22.0, 4.0, 21.1046, 4.0, 20.0),
		gfx.LineTo(4.0, 4.0),
		gfx.CubicTo(4.0, 2.89543, 4.89543, 2.0, 6.0, 2.0),
		gfx.ClosePath(),
		gfx.MoveTo(8.0, 7.0),
		gfx.LineTo(11.0, 7.0),
		gfx.MoveTo(8.0, 11.0),
		gfx.LineTo(16.0, 11.0),
		gfx.MoveTo(8.0, 14.5),
		gfx.LineTo(14.0, 14.5),
		gfx.MoveTo(8.0, 18.0),
		gfx.LineTo(16.0, 18.0),
	},
}

// Sparkles is a 24x24 4-point star with accent sparkles for AI actions.
var Sparkles = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(10.0, 5.0),
		gfx.QuadTo(10.5, 9.5, 12.0, 10.0),
		gfx.QuadTo(12.5, 10.5, 17.0, 12.0),
		gfx.QuadTo(12.5, 13.5, 12.0, 14.0),
		gfx.QuadTo(10.5, 14.5, 10.0, 19.0),
		gfx.QuadTo(9.5, 14.5, 8.0, 14.0),
		gfx.QuadTo(7.5, 13.5, 3.0, 12.0),
		gfx.QuadTo(7.5, 10.5, 8.0, 10.0),
		gfx.QuadTo(9.5, 9.5, 10.0, 5.0),
		gfx.ClosePath(),
		gfx.MoveTo(19.0, 3.0),
		gfx.LineTo(19.0, 7.0),
		gfx.MoveTo(21.0, 5.0),
		gfx.LineTo(17.0, 5.0),
		gfx.MoveTo(18.5, 17.0),
		gfx.LineTo(18.5, 20.0),
		gfx.MoveTo(20.0, 18.5),
		gfx.LineTo(17.0, 18.5),
	},
}

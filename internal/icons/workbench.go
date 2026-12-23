package icons

import "github.com/vivaui/viva/gfx"

// Workbench glyphs are built once in the same 24-unit grid as the editor set.
// The caller supplies the ink, including focus, theme and disabled states.
func outline(commands ...gfx.PathCommand) gfx.Icon {
	return gfx.Icon{ViewBox: 24, Stroke: 1.65, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: commands}
}

// AIAssistant leaves the bubble open so the glint has its own silhouette at 18 DIP.
var AIAssistant = outline(
	gfx.MoveTo(10, 3.75), gfx.LineTo(8, 3.75),
	gfx.CubicTo(4.96, 3.75, 2.5, 6.21, 2.5, 9.25),
	gfx.LineTo(2.5, 13.5),
	gfx.CubicTo(2.5, 15.2, 3.28, 16.78, 4.6, 17.8),
	gfx.LineTo(3.75, 21.5), gfx.LineTo(9.25, 19), gfx.LineTo(14.75, 19),
	gfx.CubicTo(17.96, 19, 20.5, 16.55, 20.5, 13.45),

	gfx.MoveTo(16.6, 1.6),
	gfx.CubicTo(18.1, 5.6, 18.1, 5.6, 22.1, 7.1),
	gfx.CubicTo(18.1, 8.6, 18.1, 8.6, 16.6, 12.6),
	gfx.CubicTo(15.1, 8.6, 15.1, 8.6, 11.1, 7.1),
	gfx.CubicTo(15.1, 5.6, 15.1, 5.6, 16.6, 1.6),
	gfx.ClosePath(),
)

// MCP uses two interlocking bends with open ends to distinguish it from a link.
var MCP = outline(
	gfx.MoveTo(2.25, 11.65), gfx.LineTo(10.15, 3.75),
	gfx.CubicTo(11.64, 2.26, 14.06, 2.26, 15.55, 3.75),
	gfx.CubicTo(17.04, 5.24, 17.04, 7.66, 15.55, 9.15),
	gfx.LineTo(9.65, 15.05),
	gfx.MoveTo(6.95, 12.35), gfx.LineTo(12.85, 6.45),
	gfx.MoveTo(3.25, 16.05), gfx.LineTo(5.75, 18.55),
	gfx.CubicTo(7.24, 20.04, 9.66, 20.04, 11.15, 18.55),
	gfx.LineTo(17.05, 12.65),
	gfx.MoveTo(15.55, 9.15),
	gfx.CubicTo(16.99, 7.71, 19.31, 7.71, 20.75, 9.15),
	gfx.CubicTo(22.19, 10.59, 22.19, 12.91, 20.75, 14.35),
	gfx.LineTo(15.65, 19.45), gfx.LineTo(17.9, 21.7),
)

// Export lifts a document out of its tray.
var Export = outline(
	gfx.MoveTo(7.5, 7.5), gfx.LineTo(12, 3), gfx.LineTo(16.5, 7.5),
	gfx.MoveTo(12, 3), gfx.LineTo(12, 15),
	gfx.MoveTo(7, 10.5), gfx.LineTo(5.5, 10.5),
	gfx.CubicTo(4.4, 10.5, 3.5, 11.4, 3.5, 12.5),
	gfx.LineTo(3.5, 19), gfx.CubicTo(3.5, 20.1, 4.4, 21, 5.5, 21),
	gfx.LineTo(18.5, 21), gfx.CubicTo(19.6, 21, 20.5, 20.1, 20.5, 19),
	gfx.LineTo(20.5, 12.5), gfx.CubicTo(20.5, 11.4, 19.6, 10.5, 18.5, 10.5),
	gfx.LineTo(17, 10.5),
)

// Template is a page with a masthead and two columns.
var Template = outline(
	gfx.MoveTo(6.5, 2.5), gfx.LineTo(17.5, 2.5),
	gfx.CubicTo(18.75, 2.5, 19.75, 3.5, 19.75, 4.75),
	gfx.LineTo(19.75, 19.25), gfx.CubicTo(19.75, 20.5, 18.75, 21.5, 17.5, 21.5),
	gfx.LineTo(6.5, 21.5), gfx.CubicTo(5.25, 21.5, 4.25, 20.5, 4.25, 19.25),
	gfx.LineTo(4.25, 4.75), gfx.CubicTo(4.25, 3.5, 5.25, 2.5, 6.5, 2.5),
	gfx.ClosePath(),
	gfx.MoveTo(4.25, 8.25), gfx.LineTo(19.75, 8.25),
	gfx.MoveTo(10.25, 8.25), gfx.LineTo(10.25, 21.5),
)

// Writing pairs a pen nib with the stroke it leaves on paper.
var Writing = outline(
	gfx.MoveTo(3.5, 20.5), gfx.LineTo(6, 9.5), gfx.LineTo(15, 5.5),
	gfx.LineTo(18.5, 9), gfx.LineTo(14.5, 18), gfx.ClosePath(),
	gfx.MoveTo(15, 5.5), gfx.LineTo(18, 2.5), gfx.LineTo(21.5, 6), gfx.LineTo(18.5, 9),
	gfx.MoveTo(3.5, 20.5), gfx.LineTo(10.5, 13.5),
	gfx.MoveTo(12.15, 11.85), gfx.LineTo(12.25, 11.75),
)

var Window = outline(
	gfx.MoveTo(5, 4), gfx.LineTo(19, 4),
	gfx.CubicTo(20.38, 4, 21.5, 5.12, 21.5, 6.5),
	gfx.LineTo(21.5, 17.5), gfx.CubicTo(21.5, 18.88, 20.38, 20, 19, 20),
	gfx.LineTo(5, 20), gfx.CubicTo(3.62, 20, 2.5, 18.88, 2.5, 17.5),
	gfx.LineTo(2.5, 6.5), gfx.CubicTo(2.5, 5.12, 3.62, 4, 5, 4), gfx.ClosePath(),
	gfx.MoveTo(2.5, 9), gfx.LineTo(21.5, 9),
)

var ArrowRight = outline(
	gfx.MoveTo(12, 5), gfx.LineTo(19, 12), gfx.LineTo(12, 19),
	gfx.MoveTo(5, 12), gfx.LineTo(19, 12),
)

var SortAscending = outline(
	gfx.MoveTo(2.5, 8.5), gfx.LineTo(6.5, 4.5), gfx.LineTo(10.5, 8.5),
	gfx.MoveTo(6.5, 4.5), gfx.LineTo(6.5, 19.5),
	gfx.MoveTo(14, 6), gfx.LineTo(16, 6),
	gfx.MoveTo(14, 12), gfx.LineTo(18.5, 12),
	gfx.MoveTo(14, 18), gfx.LineTo(21.5, 18),
)

var SortDescending = outline(
	gfx.MoveTo(2.5, 15.5), gfx.LineTo(6.5, 19.5), gfx.LineTo(10.5, 15.5),
	gfx.MoveTo(6.5, 4.5), gfx.LineTo(6.5, 19.5),
	gfx.MoveTo(14, 6), gfx.LineTo(21.5, 6),
	gfx.MoveTo(14, 12), gfx.LineTo(18.5, 12),
	gfx.MoveTo(14, 18), gfx.LineTo(16, 18),
)

// Mean uses the statistical x-bar symbol.
var Mean = outline(
	gfx.MoveTo(5.5, 4.5), gfx.LineTo(18.5, 4.5),
	gfx.MoveTo(6.5, 9), gfx.LineTo(17.5, 20),
	gfx.MoveTo(17.5, 9), gfx.LineTo(6.5, 20),
)

var CloudUpload = outline(
	gfx.MoveTo(5.25, 16.9),
	gfx.CubicTo(3.3, 16.4, 2, 14.7, 2, 12.5),
	gfx.CubicTo(2, 10.1, 3.65, 8.25, 6, 7.95),
	gfx.CubicTo(6.85, 4.9, 9.05, 3.25, 12, 3.25),
	gfx.CubicTo(15.55, 3.25, 17.95, 5.7, 18.25, 9.05),
	gfx.CubicTo(20.45, 9.3, 22, 10.9, 22, 13.05),
	gfx.CubicTo(22, 14.95, 20.8, 16.4, 18.8, 16.9),
	gfx.MoveTo(8.5, 14.75), gfx.LineTo(12, 11.25), gfx.LineTo(15.5, 14.75),
	gfx.MoveTo(12, 11.25), gfx.LineTo(12, 21),
)

var RefreshCw = outline(
	gfx.MoveTo(3.25, 10.25), gfx.CubicTo(4.1, 6.1, 7.7, 3.25, 12, 3.25),
	gfx.CubicTo(15.75, 3.25, 18, 5.05, 20.5, 8.25),
	gfx.MoveTo(20.5, 3.5), gfx.LineTo(20.5, 8.25), gfx.LineTo(15.75, 8.25),
	gfx.MoveTo(20.75, 13.75), gfx.CubicTo(19.9, 17.9, 16.3, 20.75, 12, 20.75),
	gfx.CubicTo(8.25, 20.75, 6, 18.95, 3.5, 15.75),
	gfx.MoveTo(3.5, 20.5), gfx.LineTo(3.5, 15.75), gfx.LineTo(8.25, 15.75),
)

// Short key strokes leave visible space between rows on standard-density displays.
var Keyboard = outline(
	gfx.MoveTo(4.75, 4.75), gfx.LineTo(19.25, 4.75),
	gfx.CubicTo(20.5, 4.75, 21.5, 5.75, 21.5, 7), gfx.LineTo(21.5, 17),
	gfx.CubicTo(21.5, 18.25, 20.5, 19.25, 19.25, 19.25), gfx.LineTo(4.75, 19.25),
	gfx.CubicTo(3.5, 19.25, 2.5, 18.25, 2.5, 17), gfx.LineTo(2.5, 7),
	gfx.CubicTo(2.5, 5.75, 3.5, 4.75, 4.75, 4.75), gfx.ClosePath(),
	gfx.MoveTo(6, 8.6), gfx.LineTo(6.3, 8.6),
	gfx.MoveTo(9.9, 8.6), gfx.LineTo(10.2, 8.6),
	gfx.MoveTo(13.8, 8.6), gfx.LineTo(14.1, 8.6),
	gfx.MoveTo(17.7, 8.6), gfx.LineTo(18, 8.6),
	gfx.MoveTo(7.95, 12), gfx.LineTo(8.25, 12),
	gfx.MoveTo(11.85, 12), gfx.LineTo(12.15, 12),
	gfx.MoveTo(15.75, 12), gfx.LineTo(16.05, 12),
	gfx.MoveTo(8.1, 15.4), gfx.LineTo(15.9, 15.4),
)

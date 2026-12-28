package icons

import "github.com/vivaui/viva/gfx"

// ParallelReading shows two pages with independent reading marks. All paths
// below are original 24-unit drawings, with no shared artwork or transforms.
var ParallelReading = outline(
	gfx.MoveTo(3.6, 3.7), gfx.LineTo(8.6, 3.7), gfx.QuadTo(10.25, 3.7, 10.25, 5.35),
	gfx.LineTo(10.25, 18.65), gfx.QuadTo(10.25, 20.3, 8.6, 20.3), gfx.LineTo(3.6, 20.3),
	gfx.QuadTo(2, 20.3, 2, 18.65), gfx.LineTo(2, 5.35), gfx.QuadTo(2, 3.7, 3.6, 3.7), gfx.ClosePath(),
	gfx.MoveTo(15.4, 3.7), gfx.LineTo(20.4, 3.7), gfx.QuadTo(22, 3.7, 22, 5.35),
	gfx.LineTo(22, 18.65), gfx.QuadTo(22, 20.3, 20.4, 20.3), gfx.LineTo(15.4, 20.3),
	gfx.QuadTo(13.75, 20.3, 13.75, 18.65), gfx.LineTo(13.75, 5.35), gfx.QuadTo(13.75, 3.7, 15.4, 3.7), gfx.ClosePath(),
	gfx.MoveTo(4.8, 9), gfx.LineTo(7.45, 9),
	gfx.MoveTo(16.55, 15), gfx.LineTo(19.2, 15),
)

// OpenBeside moves a passage out of a page towards a second margin.
var OpenBeside = outline(
	gfx.MoveTo(11, 7.1), gfx.LineTo(11, 5.6), gfx.QuadTo(11, 3.8, 9.2, 3.8),
	gfx.LineTo(4.15, 3.8), gfx.QuadTo(2.4, 3.8, 2.4, 5.6),
	gfx.LineTo(2.4, 18.4), gfx.QuadTo(2.4, 20.2, 4.15, 20.2),
	gfx.LineTo(9.2, 20.2), gfx.QuadTo(11, 20.2, 11, 18.4), gfx.LineTo(11, 16.9),
	gfx.MoveTo(7.1, 12), gfx.LineTo(17.5, 12), gfx.MoveTo(14.2, 8.7), gfx.LineTo(17.5, 12), gfx.LineTo(14.2, 15.3),
	gfx.MoveTo(17.9, 3.8), gfx.LineTo(20.1, 3.8), gfx.QuadTo(21.6, 3.8, 21.6, 5.3),
	gfx.LineTo(21.6, 18.7), gfx.QuadTo(21.6, 20.2, 20.1, 20.2), gfx.LineTo(17.9, 20.2),
)

var ArrangeColumns = outline(
	gfx.MoveTo(8.3, 4.2), gfx.LineTo(4.6, 4.2), gfx.QuadTo(2.6, 4.2, 2.6, 6.2),
	gfx.LineTo(2.6, 17.8), gfx.QuadTo(2.6, 19.8, 4.6, 19.8), gfx.LineTo(8.3, 19.8),
	gfx.MoveTo(15.7, 4.2), gfx.LineTo(19.4, 4.2), gfx.QuadTo(21.4, 4.2, 21.4, 6.2),
	gfx.LineTo(21.4, 17.8), gfx.QuadTo(21.4, 19.8, 19.4, 19.8), gfx.LineTo(15.7, 19.8),
	gfx.MoveTo(12, 2.75), gfx.LineTo(12, 21.25),
	gfx.MoveTo(5.9, 9), gfx.LineTo(8.6, 9), gfx.MoveTo(15.4, 15), gfx.LineTo(18.1, 15),
)

var ArrangeRows = outline(
	gfx.MoveTo(3.1, 8.25), gfx.LineTo(3.1, 4.9), gfx.QuadTo(3.1, 3, 5, 3),
	gfx.LineTo(19, 3), gfx.QuadTo(20.9, 3, 20.9, 4.9), gfx.LineTo(20.9, 8.25),
	gfx.MoveTo(3.1, 15.75), gfx.LineTo(3.1, 19.1), gfx.QuadTo(3.1, 21, 5, 21),
	gfx.LineTo(19, 21), gfx.QuadTo(20.9, 21, 20.9, 19.1), gfx.LineTo(20.9, 15.75),
	gfx.MoveTo(1.9, 12), gfx.LineTo(22.1, 12),
	gfx.MoveTo(6.6, 7.2), gfx.LineTo(12.4, 7.2), gfx.MoveTo(11.6, 16.8), gfx.LineTo(17.4, 16.8),
)

var SwapPanes = outline(
	gfx.MoveTo(2.8, 10), gfx.LineTo(2.8, 7.6), gfx.QuadTo(2.8, 6, 4.4, 6), gfx.LineTo(17, 6),
	gfx.MoveTo(13.7, 2.8), gfx.LineTo(17, 6), gfx.LineTo(13.7, 9.2),
	gfx.MoveTo(21.2, 14), gfx.LineTo(21.2, 16.4), gfx.QuadTo(21.2, 18, 19.6, 18), gfx.LineTo(7, 18),
	gfx.MoveTo(10.3, 14.8), gfx.LineTo(7, 18), gfx.LineTo(10.3, 21.2),
	gfx.MoveTo(21.2, 4), gfx.LineTo(21.2, 9.1),
	gfx.MoveTo(2.8, 14.9), gfx.LineTo(2.8, 20),
)

var MirrorParagraph = outline(
	gfx.MoveTo(7.8, 4), gfx.LineTo(4.3, 4), gfx.QuadTo(2.5, 4, 2.5, 5.8),
	gfx.LineTo(2.5, 18.2), gfx.QuadTo(2.5, 20, 4.3, 20), gfx.LineTo(7.8, 20),
	gfx.MoveTo(16.2, 4), gfx.LineTo(19.7, 4), gfx.QuadTo(21.5, 4, 21.5, 5.8),
	gfx.LineTo(21.5, 18.2), gfx.QuadTo(21.5, 20, 19.7, 20), gfx.LineTo(16.2, 20),
	gfx.MoveTo(6, 10.2), gfx.LineTo(9.6, 10.2), gfx.MoveTo(6, 13.8), gfx.LineTo(9.6, 13.8),
	gfx.MoveTo(14.4, 10.2), gfx.LineTo(18, 10.2), gfx.MoveTo(14.4, 13.8), gfx.LineTo(18, 13.8),
	gfx.MoveTo(12, 3.1), gfx.LineTo(12, 6.7), gfx.MoveTo(12, 17.3), gfx.LineTo(12, 20.9),
)

var BackToPassage = outline(
	gfx.MoveTo(8.1, 4), gfx.LineTo(3.3, 8.5), gfx.LineTo(8.1, 13),
	gfx.MoveTo(3.7, 8.5), gfx.LineTo(14.2, 8.5), gfx.CubicTo(22.1, 8.5, 22.7, 19, 15.4, 19),
	gfx.LineTo(12.7, 19), gfx.MoveTo(3.5, 19), gfx.LineTo(8.8, 19),
)

var FindInPage = outline(
	gfx.MoveTo(19, 8), gfx.LineTo(19, 4.8), gfx.QuadTo(19, 3, 17.2, 3), gfx.LineTo(5.3, 3),
	gfx.QuadTo(3.5, 3, 3.5, 4.8), gfx.LineTo(3.5, 19), gfx.QuadTo(3.5, 20.8, 5.3, 20.8), gfx.LineTo(10, 20.8),
	gfx.MoveTo(7, 7.5), gfx.LineTo(12.8, 7.5), gfx.MoveTo(7, 11.5), gfx.LineTo(8.8, 11.5),
	gfx.MoveTo(19.6, 14.6), gfx.CubicTo(19.6, 20, 11.5, 20, 11.5, 14.6),
	gfx.CubicTo(11.5, 9.2, 19.6, 9.2, 19.6, 14.6), gfx.ClosePath(),
	gfx.MoveTo(18.6, 17.6), gfx.LineTo(21.8, 20.8),
)

var CollapseReading = outline(
	gfx.MoveTo(10, 3.25), gfx.LineTo(4.8, 3.25), gfx.QuadTo(3, 3.25, 3, 5.1),
	gfx.LineTo(3, 18.9), gfx.QuadTo(3, 20.75, 4.8, 20.75), gfx.LineTo(10, 20.75),
	gfx.MoveTo(15.2, 3.25), gfx.LineTo(19.1, 3.25), gfx.QuadTo(21, 3.25, 21, 5.1),
	gfx.LineTo(21, 18.9), gfx.QuadTo(21, 20.75, 19.1, 20.75), gfx.LineTo(15.2, 20.75),
	gfx.MoveTo(8.6, 8.6), gfx.LineTo(15.4, 15.4), gfx.MoveTo(15.4, 8.6), gfx.LineTo(8.6, 15.4),
)

var WritingPage = outline(
	gfx.MoveTo(19.4, 6.2), gfx.LineTo(19.4, 4.6), gfx.QuadTo(19.4, 2.8, 17.6, 2.8),
	gfx.LineTo(5.3, 2.8), gfx.QuadTo(3.5, 2.8, 3.5, 4.6), gfx.LineTo(3.5, 19.4),
	gfx.QuadTo(3.5, 21.2, 5.3, 21.2), gfx.LineTo(9, 21.2),
	gfx.MoveTo(7.2, 7.7), gfx.LineTo(13.8, 7.7), gfx.MoveTo(7.2, 11.6), gfx.LineTo(10.1, 11.6),
	gfx.MoveTo(11.7, 21.2), gfx.LineTo(12.6, 17.3), gfx.LineTo(19.1, 10.8),
	gfx.LineTo(22, 13.7), gfx.LineTo(15.5, 20.1), gfx.ClosePath(),
)

var ReferencePage = outline(
	gfx.MoveTo(18.8, 2.9), gfx.LineTo(5.1, 2.9), gfx.QuadTo(3.2, 2.9, 3.2, 4.8),
	gfx.LineTo(3.2, 19.2), gfx.QuadTo(3.2, 21.1, 5.1, 21.1), gfx.LineTo(18.8, 21.1),
	gfx.QuadTo(20.7, 21.1, 20.7, 19.2), gfx.LineTo(20.7, 4.8), gfx.QuadTo(20.7, 2.9, 18.8, 2.9), gfx.ClosePath(),
	gfx.MoveTo(11, 3.1), gfx.LineTo(11, 12.4), gfx.LineTo(14.1, 10), gfx.LineTo(17, 12.4), gfx.LineTo(17, 3.1),
	gfx.MoveTo(7.3, 16.4), gfx.LineTo(15.2, 16.4),
)

var EditInPlace = outline(
	gfx.MoveTo(3.5, 4), gfx.LineTo(3.5, 18.3), gfx.QuadTo(3.5, 20.5, 5.7, 20.5), gfx.LineTo(20, 20.5),
	gfx.MoveTo(8, 16), gfx.LineTo(8.9, 11.9), gfx.LineTo(17.5, 3.3),
	gfx.QuadTo(18.4, 2.4, 19.3, 3.3), gfx.LineTo(20.7, 4.7), gfx.QuadTo(21.6, 5.6, 20.7, 6.5),
	gfx.LineTo(12.1, 15.1), gfx.ClosePath(),
	gfx.MoveTo(15, 5.8), gfx.LineTo(18.2, 9),
)

var SourcePreview = outline(
	gfx.MoveTo(5.1, 6.7), gfx.LineTo(1.6, 12), gfx.LineTo(5.1, 17.3),
	gfx.MoveTo(8.2, 6.7), gfx.LineTo(11.7, 12), gfx.LineTo(8.2, 17.3),
	gfx.MoveTo(14.5, 3.1), gfx.LineTo(14.5, 20.9),
	gfx.MoveTo(17.9, 7), gfx.LineTo(22, 7), gfx.MoveTo(17.9, 12), gfx.LineTo(22, 12),
	gfx.MoveTo(17.9, 17), gfx.LineTo(20.8, 17),
)

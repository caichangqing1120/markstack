package icons

import (
	"slices"

	"github.com/vivaui/viva/gfx"
)

// Keep the tab or folded corner fixed, even when two actions are adjacent in a
// menu. Build independent paths at package initialization, never during paint.
func withDetail(frame gfx.Icon, detail ...gfx.PathCommand) gfx.Icon {
	frame.Commands = slices.Concat(frame.Commands, detail)
	return frame
}

var FileText = withDetail(FileSheet,
	gfx.MoveTo(8, 12.5), gfx.LineTo(16, 12.5),
	gfx.MoveTo(8, 16.5), gfx.LineTo(13.25, 16.5),
)

var FilePlus2 = withDetail(FileSheet,
	gfx.MoveTo(12, 11), gfx.LineTo(12, 17.5),
	gfx.MoveTo(8.75, 14.25), gfx.LineTo(15.25, 14.25),
)

var FileInput = withDetail(FileSheet,
	gfx.MoveTo(8, 14), gfx.LineTo(15.75, 14),
	gfx.MoveTo(12.75, 11), gfx.LineTo(15.75, 14), gfx.LineTo(12.75, 17),
)

var FileDown = withDetail(FileSheet,
	gfx.MoveTo(12, 10.5), gfx.LineTo(12, 17.5),
	gfx.MoveTo(8.75, 14.25), gfx.LineTo(12, 17.5), gfx.LineTo(15.25, 14.25),
)

var FileType2 = withDetail(FileSheet,
	gfx.MoveTo(8.5, 11.25), gfx.LineTo(15.5, 11.25),
	gfx.MoveTo(12, 11.25), gfx.LineTo(12, 17.5),
	gfx.MoveTo(10.5, 17.5), gfx.LineTo(13.5, 17.5),
)

var FileCode2 = withDetail(FileSheet,
	gfx.MoveTo(10.25, 11.75), gfx.LineTo(7.5, 14.5), gfx.LineTo(10.25, 17.25),
	gfx.MoveTo(13.75, 11.75), gfx.LineTo(16.5, 14.5), gfx.LineTo(13.75, 17.25),
)

var FolderPlus = withDetail(Folder,
	gfx.MoveTo(12, 10.5), gfx.LineTo(12, 16.5),
	gfx.MoveTo(9, 13.5), gfx.LineTo(15, 13.5),
)

var FolderInput = withDetail(Folder,
	gfx.MoveTo(8, 13.5), gfx.LineTo(16, 13.5),
	gfx.MoveTo(13.25, 10.75), gfx.LineTo(16, 13.5), gfx.LineTo(13.25, 16.25),
)

var FolderX = withDetail(Folder,
	gfx.MoveTo(9.5, 11), gfx.LineTo(14.5, 16),
	gfx.MoveTo(14.5, 11), gfx.LineTo(9.5, 16),
)

// The open folder keeps the same tab and lifts the front lip.
var FolderOpen = outline(
	gfx.MoveTo(2.5, 18), gfx.LineTo(2.5, 6.25),
	gfx.CubicTo(2.5, 5, 3.5, 4, 4.75, 4),
	gfx.LineTo(8.85, 4), gfx.CubicTo(9.6, 4, 10.15, 4.25, 10.65, 4.85),
	gfx.LineTo(12.5, 7), gfx.LineTo(17.75, 7),
	gfx.CubicTo(19, 7, 20, 8, 20, 9.25), gfx.LineTo(20, 10.5),
	gfx.MoveTo(4.65, 12), gfx.CubicTo(4.9, 11.1, 5.7, 10.5, 6.65, 10.5),
	gfx.LineTo(20.3, 10.5), gfx.CubicTo(21.55, 10.5, 22.3, 11.35, 21.9, 12.6),
	gfx.LineTo(20.1, 18.45), gfx.CubicTo(19.8, 19.45, 18.95, 20, 17.95, 20),
	gfx.LineTo(4.35, 20), gfx.CubicTo(3.05, 20, 2.25, 18.95, 2.65, 17.65),
	gfx.ClosePath(),
)

// The clipboard outline groups paste actions. Leave the interior free for
// a text, check or alignment mark that remains legible in a 16 DIP menu slot.
var clipboard = outline(
	gfx.MoveTo(9, 3), gfx.LineTo(15, 3),
	gfx.CubicTo(15.55, 3, 16, 3.45, 16, 4), gfx.LineTo(16, 6),
	gfx.CubicTo(16, 6.55, 15.55, 7, 15, 7), gfx.LineTo(9, 7),
	gfx.CubicTo(8.45, 7, 8, 6.55, 8, 6), gfx.LineTo(8, 4),
	gfx.CubicTo(8, 3.45, 8.45, 3, 9, 3), gfx.ClosePath(),
	gfx.MoveTo(8, 5), gfx.LineTo(6.25, 5),
	gfx.CubicTo(5, 5, 4, 6, 4, 7.25), gfx.LineTo(4, 19.25),
	gfx.CubicTo(4, 20.5, 5, 21.5, 6.25, 21.5), gfx.LineTo(17.75, 21.5),
	gfx.CubicTo(19, 21.5, 20, 20.5, 20, 19.25), gfx.LineTo(20, 7.25),
	gfx.CubicTo(20, 6, 19, 5, 17.75, 5), gfx.LineTo(16, 5),
)

var ClipboardPaste = withDetail(clipboard,
	gfx.MoveTo(8, 14), gfx.LineTo(16, 14),
	gfx.MoveTo(13, 11), gfx.LineTo(16, 14), gfx.LineTo(13, 17),
)

var ClipboardText = withDetail(clipboard,
	gfx.MoveTo(8.5, 11), gfx.LineTo(15.5, 11),
	gfx.MoveTo(12, 11), gfx.LineTo(12, 17.5),
)

var ClipboardCheck = withDetail(clipboard,
	gfx.MoveTo(8, 14), gfx.LineTo(11, 17), gfx.LineTo(16, 11.5),
)

var ClipboardAlign = withDetail(clipboard,
	gfx.MoveTo(8, 11), gfx.LineTo(16, 11),
	gfx.MoveTo(8, 14.25), gfx.LineTo(13.5, 14.25),
	gfx.MoveTo(8, 17.5), gfx.LineTo(16, 17.5),
)

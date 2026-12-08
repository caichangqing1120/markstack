package icons

import (
	"math"
	"reflect"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMenuIconsGeometryAndDistinctness(t *testing.T) {
	named := []struct {
		name string
		icon gfx.Icon
	}{
		{"Activity", Activity},
		{"ArrowLeftRight", ArrowLeftRight},
		{"BookMarked", BookMarked},
		{"CalendarDays", CalendarDays},
		{"CircleHelp", CircleHelp},
		{"Clock", Clock},
		{"Compass", Compass},
		{"FlaskConical", FlaskConical},
		{"FolderInput", FolderInput},
		{"FolderX", FolderX},
		{"ImageDown", ImageDown},
		{"LayoutTemplate", LayoutTemplate},
		{"MessageCircle", MessageCircle},
		{"Share2", Share2},
		{"ShareCard", ShareCard},
		{"Sparkles", Sparkles},
	}

	existing := []struct {
		name string
		icon gfx.Icon
	}{
		{"ArrowUp", ArrowUp},
		{"BookOpen", BookOpen},
		{"Check", Check},
		{"CircleCheck", CircleCheck},
		{"ClipboardPaste", ClipboardPaste},
		{"CodeXml", CodeXml},
		{"Columns2", Columns2},
		{"Copy", Copy},
		{"Eraser", Eraser},
		{"ExternalLink", ExternalLink},
		{"FileCode2", FileCode2},
		{"FileDown", FileDown},
		{"FileInput", FileInput},
		{"FilePlus2", FilePlus2},
		{"FileText", FileText},
		{"FileType2", FileType2},
		{"Folder", Folder},
		{"FolderOpen", FolderOpen},
		{"FolderPlus", FolderPlus},
		{"History", History},
		{"Image", Image},
		{"Info", Info},
		{"Link2", Link2},
		{"NotebookPen", NotebookPen},
		{"PanelsTopLeft", PanelsTopLeft},
		{"PenLine", PenLine},
		{"Pencil", Pencil},
		{"Plus", Plus},
		{"RefreshCw", RefreshCw},
		{"Save", Save},
		{"SaveAll", SaveAll},
		{"Settings2", Settings2},
		{"Table", Table},
		{"Workflow", Workflow},
		{"X", X},
	}

	for i, entry := range named {
		ic := entry.icon
		if ic.ViewBox != 24.0 || ic.Stroke != 2.0 {
			t.Fatalf("%s: unexpected ViewBox=%v Stroke=%v", entry.name, ic.ViewBox, ic.Stroke)
		}
		if len(ic.Commands) < 2 {
			t.Fatalf("%s: expected vector commands, got %d", entry.name, len(ic.Commands))
		}
		for ci, cmd := range ic.Commands {
			for _, v := range []float32{cmd.Point.X, cmd.Point.Y, cmd.Control1.X, cmd.Control1.Y, cmd.Control2.X, cmd.Control2.Y} {
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v < 0 || v > 24 {
					t.Fatalf("%s command[%d] coordinate %v out of [0,24] bounds: %+v", entry.name, ci, v, cmd)
				}
			}
		}
		var canvas gfx.Canvas
		canvas.DrawIcon(ic, gfx.Rect{X: 0, Y: 0, Width: 24, Height: 24}, gfx.Color{Red: 1, Green: 1, Blue: 1, Alpha: 1})
		for j := i + 1; j < len(named); j++ {
			if reflect.DeepEqual(ic, named[j].icon) {
				t.Fatalf("duplicate icon geometry between %s and %s", entry.name, named[j].name)
			}
		}
		for _, ex := range existing {
			if reflect.DeepEqual(ic, ex.icon) {
				t.Fatalf("new icon %s duplicates existing icon %s", entry.name, ex.name)
			}
		}
	}
}

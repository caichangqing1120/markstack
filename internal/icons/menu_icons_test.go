package icons

import (
	"math"
	"reflect"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMenuAndEditorIconsGeometryAndCalibration(t *testing.T) {
	custom := []struct {
		name string
		icon gfx.Icon
	}{
		// documents.go
		{"ClipboardText", ClipboardText},
		{"ClipboardCheck", ClipboardCheck},
		{"ClipboardAlign", ClipboardAlign},
		// workbench.go
		{"ArrowRight", ArrowRight},
		{"SortAscending", SortAscending},
		{"SortDescending", SortDescending},
		{"Mean", Mean},
		{"AIAssistant", AIAssistant},
		{"MCP", MCP},
		{"Export", Export},
		{"Template", Template},
		{"Writing", Writing},
		{"Window", Window},
		// menu_icons.go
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
		// editor_icons.go
		{"Heading1", Heading1},
		{"Heading2", Heading2},
		{"Heading3", Heading3},
		{"Appearance", Appearance},
		{"GripVertical", GripVertical},
		{"RowAbove", RowAbove},
		{"RowBelow", RowBelow},
		{"RowDelete", RowDelete},
		{"ColBefore", ColBefore},
		{"ColAfter", ColAfter},
		{"ColDelete", ColDelete},
		{"ParagraphFocus", ParagraphFocus},
		{"Typewriter", Typewriter},
		{"OutlineList", OutlineList},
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
		{"Heading", Heading},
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

	for i, entry := range custom {
		ic := entry.icon
		stroke := float32(1.65)
		if entry.name == "GripVertical" {
			stroke = 0 // Solid drag dots retain their silhouette at small sizes.
		}
		if ic.ViewBox != 24.0 || ic.Stroke != stroke {
			t.Fatalf("%s: unexpected ViewBox=%v Stroke=%v", entry.name, ic.ViewBox, ic.Stroke)
		}
		if len(ic.Commands) < 2 {
			t.Fatalf("%s: expected non-empty vector commands, got %d", entry.name, len(ic.Commands))
		}
		if len(ic.Layers) != 0 {
			t.Fatalf("%s: expected single-color Commands without multi-color Layers, got %d layers", entry.name, len(ic.Layers))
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
		for j := i + 1; j < len(custom); j++ {
			if reflect.DeepEqual(ic, custom[j].icon) {
				t.Fatalf("duplicate icon geometry between %s and %s", entry.name, custom[j].name)
			}
		}
		for _, ex := range existing {
			if ex.icon.ViewBox != 24.0 || ex.icon.Stroke != 1.65 {
				t.Fatalf("existing icon %s not calibrated to 1.65: ViewBox=%v Stroke=%v", ex.name, ex.icon.ViewBox, ex.icon.Stroke)
			}
			if reflect.DeepEqual(ic, ex.icon) {
				t.Fatalf("custom icon %s duplicates existing icon %s", entry.name, ex.name)
			}
		}
	}

	// Verify MarkstackMark multi-layer Inkstone Stacked Sheets geometry
	if MarkstackMark.ViewBox != 24.0 || MarkstackMark.Stroke != 1.65 {
		t.Fatalf("MarkstackMark: unexpected ViewBox=%v Stroke=%v", MarkstackMark.ViewBox, MarkstackMark.Stroke)
	}
	if len(MarkstackMark.Layers) != 5 {
		t.Fatalf("MarkstackMark: expected 5 Inkstone Stack layers, got %d", len(MarkstackMark.Layers))
	}
	for li, layer := range MarkstackMark.Layers {
		if len(layer.Commands) < 4 {
			t.Fatalf("MarkstackMark layer[%d]: expected closed shape commands, got %d", li, len(layer.Commands))
		}
		for ci, cmd := range layer.Commands {
			for _, v := range []float32{cmd.Point.X, cmd.Point.Y, cmd.Control1.X, cmd.Control1.Y, cmd.Control2.X, cmd.Control2.Y} {
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v < 0 || v > 24 {
					t.Fatalf("MarkstackMark layer[%d] command[%d] coordinate %v out of [0,24]", li, ci, v)
				}
			}
		}
	}
}

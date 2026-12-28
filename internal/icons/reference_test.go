package icons

import (
	"reflect"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestReferenceArtworkIsPurposeDrawn(t *testing.T) {
	original := []gfx.Icon{Columns2, BookOpen, BookMarked, Search, PenLine, X, ArrowLeftRight, ArrowLeft, PanelLeft, PanelRight, FileText, CodeXml}
	reading := []gfx.Icon{ParallelReading, OpenBeside, ArrangeColumns, ArrangeRows, SwapPanes, MirrorParagraph, FindInPage, BackToPassage, CollapseReading, WritingPage, ReferencePage, EditInPlace, SourcePreview}
	for i, glyph := range reading {
		if !glyph.HasContent() || glyph.ViewBox != 24 || glyph.Stroke != 1.65 || glyph.Bitmap != nil || len(glyph.Commands) < 5 {
			t.Fatalf("reading glyph %d has invalid geometry", i)
		}
		for _, old := range original {
			if reflect.DeepEqual(glyph.Commands, old.Commands) {
				t.Fatalf("reading glyph %d reused another drawing", i)
			}
		}
		original = append(original, glyph)
	}
}

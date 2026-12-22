package markdownedit

import (
	"bytes"
	"strings"
	"testing"
)

func TestUnwrapKeepsAdjacentInlineOffsets(t *testing.T) {
	for _, suffix := range []string{" *后文*", "[下一段](note.md#节)", " ==高亮==", " `code`", " **保留**"} {
		t.Run(suffix, func(t *testing.T) {
			original := "前文 **粗体**" + suffix + "\r\n"
			block, inlines, locator, i := unwrapFixture(t, original, "")
			span := findInline(t, inlines, "strong", "粗体", original)
			caret := locator.SourceToVisible(i, span.Content.End)
			result, ok := PlanInlineUnwrap(original, block, inlines, locator, i, UnwrapCloseInnerDelete, 0, caret)
			if !ok {
				t.Fatal("unwrapping rejected a neighboring span", original)
			}
			got := applyUnwrapPatches([]byte(original), result.Patches)
			if want := "前文 粗体" + suffix + "\r\n"; string(got) != want {
				t.Fatalf("got %q want %q", got, want)
			}
		})
	}
}

func TestLocalMarkerContextTracksTheSelectedBlock(t *testing.T) {
	for _, sep := range []string{"\n", "\r\n"} {
		prefix := "\ufeff" + strings.Repeat("相同 **粗体**"+sep+sep, 19)
		target := "相同 **粗体**"
		source := prefix + target + sep + "# 中文标题" + sep
		raw := []byte(source)
		full := NewLocator(raw)
		index := full.BlockAt(len(prefix))
		block := full.Blocks[index]
		loc, i, spans := LocalInlineMarkers(source, block)
		if loc == nil || i != 0 || len(loc.Blocks) != 1 {
			t.Fatalf("expected only active paragraph, got %v (index %d)", loc != nil, i)
		}
		span := findInline(t, spans, "strong", "粗体", source)
		if span.Span.Start != len(prefix+"相同 ") {
			t.Fatalf("span came from a different block: %+v", span)
		}
		for caret := 0; caret <= len(block.Visible); caret++ {
			if loc.VisibleToSource(i, caret) != full.VisibleToSource(index, caret) || loc.VisibleToSourceUpstream(i, caret) != full.VisibleToSourceUpstream(index, caret) {
				t.Fatalf("caret differs at byte %d", caret)
			}
		}
		result, ok := PlanInlineUnwrap(source, block, spans, loc, i, UnwrapCloseInnerDelete, 0, len(block.Visible))
		if !ok {
			t.Fatalf("lost active block %d", index)
		}
		want := prefix + "相同 粗体" + sep + "# 中文标题" + sep
		if string(result.Next) != want || !bytes.Equal(result.Next, applyUnwrapPatches(raw, result.Patches)) || result.Block.Start != len(prefix) || result.AfterCaret != len(prefix+"相同 粗体") {
			t.Fatal("mismatched validation and application", result.Block.Start, result.AfterCaret)
		}
	}
}

func TestLocalMarkerContextRejectsReferenceDependenciesAndInvalidRanges(t *testing.T) {
	src := "[note][link]\n\n[link]: page.md\n"
	block := NewLocator([]byte(src)).Blocks[0]
	for _, b := range []Block{block, {Start: -1, End: 0}, {Start: 4, End: 3}, {Start: 1, End: len(src) + 1}} {
		loc, i, spans := LocalInlineMarkers(src, b)
		if loc != nil || i != -1 || spans != nil {
			t.Fatal("accepted unsafe fragment")
		}
	}
}

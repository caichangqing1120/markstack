package markdownedit

import (
	"bytes"
	"testing"
)

func applyUnwrapPatches(source []byte, patches []SourcePatch) []byte {
	out := make([]byte, 0, len(source))
	at := 0
	for _, patch := range patches {
		out = append(out, source[at:patch.Start]...)
		out = append(out, patch.Text...)
		at = patch.End
	}
	out = append(out, source[at:]...)
	return out
}

func unwrapFixture(t *testing.T, source string, visible string) (Block, []InlineSpan, *Locator, int) {
	t.Helper()
	raw := []byte(source)
	locator := NewLocator(raw)
	index := -1
	for i, block := range locator.Blocks {
		if visible == "" || block.Visible == visible {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatalf("missing block %q in %q", visible, source)
	}
	return locator.Blocks[index], ParseInlines(raw), locator, index
}

func findInline(t *testing.T, inlines []InlineSpan, kind, content string, source string) InlineSpan {
	t.Helper()
	for _, in := range inlines {
		if in.Kind == kind && source[in.Content.Start:in.Content.End] == content {
			return in
		}
	}
	t.Fatalf("missing inline %s %q in %q", kind, content, source)
	return InlineSpan{}
}

func TestH88UnwrapInlineAllKindsAndBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, source, kind, content, want string
	}{
		{"strong-star", "前文 **粗体** 后文", "strong", "粗体", "前文 粗体 后文"},
		{"strong-underscore", "前文 __粗体__ 后文", "strong", "粗体", "前文 粗体 后文"},
		{"emphasis-star", "前文 *斜体* 后文", "emphasis", "斜体", "前文 斜体 后文"},
		{"emphasis-underscore", "前文 _斜体_ 后文", "emphasis", "斜体", "前文 斜体 后文"},
		{"code", "前文 `code` 后文", "code", "code", "前文 code 后文"},
		{"strike", "前文 ~~删除~~ 后文", "strike", "删除", "前文 删除 后文"},
		{"highlight", "前文 ==高亮== 后文", "highlight", "高亮", "前文 高亮 后文"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			block, inlines, locator, index := unwrapFixture(t, tc.source, "")
			span := findInline(t, inlines, tc.kind, tc.content, tc.source)
			// Boundary 1: closing marker outer edge + Backspace.
			res, ok := PlanInlineUnwrap(tc.source, block, inlines, locator, index, UnwrapCloseOuterBackspace, span.MarkerClose.End, 0)
			if !ok || res.Span != span || len(res.Patches) != 2 {
				t.Fatalf("boundary1 ok=%v res=%+v", ok, res)
			}
			if got := string(applyUnwrapPatches([]byte(tc.source), res.Patches)); got != tc.want {
				t.Fatalf("boundary1 got %q want %q", got, tc.want)
			}
			// Boundary 2: closing marker inner edge + Delete.
			caret := locator.SourceToVisible(index, span.Content.End)
			if got := locator.VisibleToSourceUpstream(index, caret); got != span.MarkerClose.Start {
				t.Fatalf("boundary2 fixture caret mapping got %d want %d", got, span.MarkerClose.Start)
			}
			res, ok = PlanInlineUnwrap(tc.source, block, inlines, locator, index, UnwrapCloseInnerDelete, 0, caret)
			if !ok || res.Span != span {
				t.Fatalf("boundary2 ok=%v res=%+v", ok, res)
			}
			if got := string(applyUnwrapPatches([]byte(tc.source), res.Patches)); got != tc.want {
				t.Fatalf("boundary2 got %q want %q", got, tc.want)
			}
			// Boundary 3: opening marker outer edge + Delete.
			caret = locator.SourceToVisible(index, span.Content.Start)
			if got := locator.VisibleToSourceUpstream(index, caret); got != span.MarkerOpen.Start {
				t.Fatalf("boundary3 fixture caret mapping got %d want %d", got, span.MarkerOpen.Start)
			}
			res, ok = PlanInlineUnwrap(tc.source, block, inlines, locator, index, UnwrapOpenOuterDelete, 0, caret)
			if !ok || res.Span != span {
				t.Fatalf("boundary3 ok=%v res=%+v", ok, res)
			}
			if got := string(applyUnwrapPatches([]byte(tc.source), res.Patches)); got != tc.want {
				t.Fatalf("boundary3 got %q want %q", got, tc.want)
			}
		})
	}
}

func TestH88UnwrapInlineLineStartBoundary(t *testing.T) {
	const source = "前文\n**粗体**"
	block, inlines, locator, index := unwrapFixture(t, source, "前文\n粗体")
	span := findInline(t, inlines, "strong", "粗体", source)
	caret := len("前文\n")
	if locator.VisibleToSource(index, caret) != span.MarkerOpen.End {
		t.Fatalf("line start mapping got %d want %d", locator.VisibleToSource(index, caret), span.MarkerOpen.End)
	}
	res, ok := PlanInlineUnwrap(source, block, inlines, locator, index, UnwrapOpenInnerLineStartBackspace, 0, caret)
	if !ok || res.Span != span {
		t.Fatalf("boundary4 ok=%v res=%+v", ok, res)
	}
	if got := string(applyUnwrapPatches([]byte(source), res.Patches)); got != "前文\n粗体" {
		t.Fatalf("boundary4 got %q", got)
	}
}

func TestH88UnwrapInlineNestedPeelsOneLayer(t *testing.T) {
	const source = "***重点***"
	block, inlines, locator, index := unwrapFixture(t, source, "重点")
	res, ok := PlanInlineUnwrap(source, block, inlines, locator, index, UnwrapCloseOuterBackspace, len(source), 0)
	if !ok {
		t.Fatal("nested outer layer was not peeled")
	}
	next := string(applyUnwrapPatches([]byte(source), res.Patches))
	if next != "**重点**" {
		t.Fatalf("nested peel got %q want **重点**", next)
	}
	if res.Span.Kind != "emphasis" {
		t.Fatalf("outer layer kind = %q", res.Span.Kind)
	}
	// Second layer from the new closing outer edge.
	nextBlock, nextInlines, nextLocator, nextIndex := unwrapFixture(t, next, "重点")
	res2, ok := PlanInlineUnwrap(next, nextBlock, nextInlines, nextLocator, nextIndex, UnwrapCloseOuterBackspace, len(next), 0)
	if !ok {
		t.Fatal("nested inner layer was not peeled")
	}
	if got := string(applyUnwrapPatches([]byte(next), res2.Patches)); got != "重点" {
		t.Fatalf("second peel got %q", got)
	}
}

func TestH88UnwrapInlinePreservesBOMAndCRLF(t *testing.T) {
	const source = "\xef\xbb\xbf前文\r\n\r\n**粗体**\r\n"
	block, inlines, locator, index := unwrapFixture(t, source, "粗体")
	span := findInline(t, inlines, "strong", "粗体", source)
	res, ok := PlanInlineUnwrap(source, block, inlines, locator, index, UnwrapCloseOuterBackspace, span.MarkerClose.End, 0)
	if !ok {
		t.Fatal("unwrap failed")
	}
	got := applyUnwrapPatches([]byte(source), res.Patches)
	want := []byte("\xef\xbb\xbf前文\r\n\r\n粗体\r\n")
	if !bytes.Equal(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestH88UnwrapInlineRejectsDangerousAdhesion(t *testing.T) {
	const source = "*left***beta***right*"
	block, inlines, locator, index := unwrapFixture(t, source, "leftbetaright")
	span := findInline(t, inlines, "strong", "beta", source)
	if _, ok := PlanInlineUnwrap(source, block, inlines, locator, index, UnwrapCloseOuterBackspace, span.MarkerClose.End, 0); ok {
		t.Fatal("dangerous adjacent delimiter run was accepted")
	}
	if _, ok := PlanInlineUnwrap(source, block, inlines, locator, index, UnwrapOpenOuterDelete, 0, locator.SourceToVisible(index, span.Content.Start)); ok {
		t.Fatal("dangerous opening adjacency was accepted")
	}
}

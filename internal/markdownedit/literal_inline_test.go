package markdownedit

import (
	"strings"
	"testing"
)

func TestLiteralInlineProjectionKeepsEncodedAtomSourceBoundaries(t *testing.T) {
	for _, source := range []string{"plain \\*\\*bold\\*\\* &#91;link&#93;&#40;p.md&#41;\n", "prefix **\\*literal\\*** tail\n", "plain \\*a\\*\tb\n&#91;x&#93;\t\\<table\\>\n", "- [ ] plain \\*literal\\*\n"} {
		blocks := Parse([]byte(source))
		if len(blocks) != 1 || !blocks[0].Editable || blocks[0].literalInline == nil {
			t.Fatalf("literal source is not editable: %+v", blocks)
		}
		block := blocks[0]
		locator := NewLocator([]byte(source))
		if locator.Blocks[0].Visible != block.Visible {
			t.Fatalf("editing and locator projections differ: %q / %q", block.Visible, locator.Blocks[0].Visible)
		}
		for _, unit := range block.literalInline.units {
			for _, boundary := range []struct{ visible, raw int }{{unit.visibleStart, unit.start}, {unit.visibleEnd, unit.end}} {
				at := block.CaretSourceOffset(boundary.visible)
				if at < block.Start || at > block.End || locator.SourceToVisible(0, at) != boundary.visible {
					t.Fatalf("visible=%d mapped to wrong byte=%d source=%q", boundary.visible, at, source)
				}
			}
		}
		if at := strings.Index(source, "&#91;"); at >= 0 {
			if _, _, err := VisibleRangeAtSource([]byte(source), block, at+2, at+3); err == nil {
				t.Fatal("entity interior became an edit boundary")
			}
		}
	}
}

func TestLiteralInlineSnapshotShiftKeepsOriginalProjectionImmutable(t *testing.T) {
	const source = "prefix\n\nplain \\*atom\\* &#91;x&#93;\n"
	snapshot := ParseSnapshot([]byte(source))
	original := snapshot.Blocks[1].literalInline.units[0].start
	next, err := snapshot.Reparse(0, len("prefix"), "prefix++", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshot.Blocks[1].literalInline.units[0].start; got != original {
		t.Fatalf("old snapshot projection changed: %d -> %d", original, got)
	}
	if got := next.Blocks[1].literalInline.units[0].start; got != original+2 {
		t.Fatalf("unchanged literal block did not shift: %d want %d", got, original+2)
	}
	locator := NewLocator(next.Source)
	for at := range len(next.Blocks[1].Visible) + 1 {
		if raw := next.Blocks[1].CaretSourceOffset(at); locator.SourceToVisible(1, raw) != at {
			t.Fatalf("shifted caret=%d source=%d", at, raw)
		}
	}
}

func TestLiteralInlineRawMutationPreservesUntouchedSourceAndCrossBlockProof(t *testing.T) {
	const source = "prefix **a &amp; b** tail\r\n"
	block := Parse([]byte(source))[0]
	want := "prefix **a &amp; b** TAIL\r\n"
	for _, mutate := range []struct {
		name  string
		apply func([]byte, Block, string) ([]byte, error)
	}{{"replace", Replace}, {"raw patch", PatchRaw}} {
		next, err := mutate.apply([]byte(source), block, strings.Replace(block.Visible, "tail", "TAIL", 1))
		if err != nil || string(next) != want {
			t.Errorf("%s flattened encoded/style source: %q err=%v", mutate.name, next, err)
		}
	}
	if edge, err := CrossBlockEdgeAt([]byte(source), block, len("prefix a"), false); err == nil && edge.Retain == "" {
		t.Fatal("partial escaped style claimed a raw cross-block edit range")
	}
}

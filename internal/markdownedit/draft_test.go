package markdownedit

import "testing"

func TestDraftPreservesSurroundingTextAndProjection(t *testing.T) {
	src := "前 $x$ 后"
	d := InlineDraft{ViewPrefix: len("前 "), ViewSuffix: len(" 后")}
	if !d.Track(src, "前 $x甲$ 后") || !d.Dirty || d.Track(src, "前 $x$ 后!") || d.Track(src, "尾") || !d.Dirty {
		t.Fatal("guard did not preserve visible surroundings")
	}
	raw := "## 标题\r\n"
	blocks := Parse([]byte(raw))
	if len(blocks) != 1 {
		t.Fatal(blocks)
	}
	r := BuildInlineReveal(raw, blocks[0], nil, 0)
	if r == nil || !r.Prefix || r.SourceAt(r.ViewAt(3), false) != 3 {
		t.Fatalf("heading prefix mapping %+v", r)
	}
}

func TestDraftRejectsInconsistentSourceRanges(t *testing.T) {
	const src = "$x$"
	block := Block{Start: 0, End: len(src), Editable: true, Kind: Paragraph}
	valid := inlineSourceSpan("math", 0, 1, 2, 3)
	if !CanRevealInline(block, src, valid) {
		t.Fatal("rejected a valid math span")
	}
	for _, span := range []InlineSpan{
		inlineSourceSpan("math", 2, 1, 2, 1),
		inlineSourceSpan("math", 0, -1, 2, 3),
		inlineSourceSpan("math", 0, 1, 5, 3),
		inlineSourceSpan("math", 0, 1, 2, 4),
	} {
		if CanRevealInline(block, src, span) {
			t.Errorf("accepted invalid range %+v", span)
		}
	}
	block.Kind, block.Start, block.End = Heading, 2, 1
	if BuildInlineReveal(src, block, nil, 0) != nil {
		t.Fatal("reversed source bounds")
	}
}

func TestDraftSnapshotPreservesNeighborsAndRejectsBlockChange(t *testing.T) {
	const src = "前 $x$ 后\r\n\r\n## 标题"
	snap := ParseSnapshot([]byte(src))
	b := snap.Blocks[0]
	d := InlineDraft{BaseSource: src, BlockStart: b.Start, BlockEnd: b.End, BlockKind: b.Kind, Span: inlineSourceSpan("math", 4, 5, 6, 7), ViewPrefix: 4, ViewSuffix: 4, RawOriginal: "$x$"}
	const next = "前 $字$ 后\r\n\r\n## 标题"
	got, ok := d.CandidateSnapshot(snap, "$字$", next, true)
	if !ok || string(got.Source) != next || string(snap.Source) != src {
		t.Fatal("unexpected edit or mutation")
	}
	if _, ok := d.CandidateSnapshot(snap, "$x$\n", src, false); ok {
		t.Fatal("accepted a multi-line replacement")
	}
	if _, ok := d.CandidateSnapshot(nil, "$字$", next+"!", true); ok {
		t.Fatal("accepted a mismatched candidate")
	}
}

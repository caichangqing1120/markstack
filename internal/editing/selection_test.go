package editing

import (
	"testing"
	"unsafe"
)

func TestSharedSelectionAcrossCardsAndGaps(t *testing.T) {
	const source = "段落\r\n---\r\n尾"
	s := TextSelection(len(source), 0)
	s.Affinity = Upstream
	if err := s.Validate(source); err != nil {
		t.Fatal(err)
	}
	if a, b := s.Range(); a != 0 || b != len(source) || !s.Overlaps(8, 11) {
		t.Fatal("backward selection lost a card")
	}
	card := Selection{Anchor: 8, Head: 11, Card: 8}
	if err := card.Validate(source); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []GapKind{GapBeforeBlock, GapAfterBlock} {
		gap, err := GapCursor(source, 8, 11, kind)
		if err != nil || !gap.IsGap() || gap.Card != -1 || gap.Overlaps(8, 11) {
			t.Fatalf("gap=%+v err=%v", gap, err)
		}
		want := 8
		if kind == GapAfterBlock {
			want = 11
		}
		if gap.Anchor != want || gap.Head != want {
			t.Fatal("gap moved into the block")
		}
	}
	if unsafe.Sizeof(s) >= 48 {
		t.Fatalf("selection is not lightweight: %d", unsafe.Sizeof(s))
	}
	if TextSelection(9, 9).Overlaps(8, 11) || s.Overlaps(9, 9) {
		t.Fatal("empty range was highlighted as a selection")
	}
}

func TestSelectionRejectsSplitClustersAndInvalidStates(t *testing.T) {
	for _, source := range []string{"中", "e\u0301", "👨‍👩‍👧‍👦", "\r\n"} {
		for at := 1; at < len(source); at++ {
			s := TextSelection(at, at)
			if s.Validate(source) == nil {
				t.Fatalf("accepted split cluster %q at %d", source, at)
			}
		}
	}
	for _, s := range []Selection{
		{Anchor: 0, Head: 2, Card: -1, Gap: GapBeforeBlock},
		{Card: 0, Gap: GapAfterBlock},
		{Anchor: 1, Head: 2, Card: 0},
		{Card: -2}, {Card: -1, Affinity: 9}, {Card: -1, Gap: 9},
		{Anchor: -1, Card: -1}, {Head: 4, Card: -1},
	} {
		if s.Validate("abc") == nil {
			t.Fatalf("accepted invalid state %+v", s)
		}
	}
	// At the shared edge the byte offset is equal, but the owning side differs.
	a, _ := GapCursor("ab", 0, 1, GapAfterBlock)
	b, _ := GapCursor("ab", 1, 2, GapBeforeBlock)
	if a.Anchor != b.Anchor || a == b {
		t.Fatal("adjacent gap identities were lost")
	}
}

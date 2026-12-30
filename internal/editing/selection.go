// Package editing defines source-coordinate contracts shared by both editors.
package editing

import (
	"errors"
	"unicode/utf8"

	"markstack/internal/grapheme"
)

// RuneRange stores native editor rune indices. Source selections and
// Markdown patches continue to use byte offsets.
type RuneRange = struct{ Start, End int }

type Affinity uint8

const (
	Downstream Affinity = iota
	Upstream
)

func AffinityFromUpstream(upstream bool) Affinity {
	if upstream {
		return Upstream
	}
	return Downstream
}

type GapKind uint8

const (
	GapNone GapKind = iota
	GapBeforeBlock
	GapAfterBlock
)

// Selection is the existing directed source selection, shared across .md/.mh.
// Positions are UTF-8 byte offsets, never visible-text or rune indices. Card is
// -1 for text/gaps, or the source start of an atomically selected block. Use
// TextSelection rather than the zero value, which denotes a card at byte zero.
type Selection struct {
	Anchor, Head int
	Affinity     Affinity
	Card         int
	Gap          GapKind
}

func TextSelection(anchor, head int) Selection {
	return Selection{Anchor: anchor, Head: head, Card: -1}
}
func (s Selection) Range() (int, int) { return min(s.Anchor, s.Head), max(s.Anchor, s.Head) }
func (s Selection) IsGap() bool       { return s.Card == -1 && s.Anchor == s.Head && s.Gap != GapNone }
func (s Selection) Overlaps(start, end int) bool {
	a, b := s.Range()
	return a < b && start < end && a < end && start < b
}

// Validate checks cluster boundaries and mutually exclusive text/card/gap
// states. The engine additionally checks that Card/Gap denotes a real block.
func (s Selection) Validate(source string) error {
	if !utf8.ValidString(source) {
		return errors.New("invalid source selection")
	}
	return s.ValidateKnownUTF8(source)
}

// ValidateKnownUTF8 validates bounds, card/gap invariants, and grapheme-cluster
// boundaries for s assuming caller already verified source is valid UTF-8.
func (s Selection) ValidateKnownUTF8(source string) error {
	return validateSelection(s, source)
}

// ValidateKnownUTF8Bytes is the no-copy variant for a verified byte slice.
func (s Selection) ValidateKnownUTF8Bytes(source []byte) error {
	return validateSelection(s, source)
}

func validateSelection[T string | []byte](s Selection, source T) error {
	if s.Card < -1 || s.Affinity > Upstream || s.Gap > GapAfterBlock ||
		s.Anchor < 0 || s.Head < 0 || s.Anchor > len(source) || s.Head > len(source) {
		return errors.New("invalid source selection")
	}
	if s.Gap != GapNone && !s.IsGap() {
		return errors.New("gap must be a collapsed non-card selection")
	}
	if s.Card >= 0 && s.Card != min(s.Anchor, s.Head) {
		return errors.New("card must start at the selection boundary")
	}
	if !grapheme.BoundaryUTF8(source, s.Anchor) || s.Head != s.Anchor && !grapheme.BoundaryUTF8(source, s.Head) {
		return errors.New("selection splits a grapheme cluster")
	}
	return nil
}

// GapCursor places a virtual caret at either edge of the supplied atomic block.
// No text is inserted; even adjacent blocks can share a byte offset while
// retaining distinct before/after affinity. Syntax ownership stays in engines.
func GapCursor(source string, start, end int, kind GapKind) (Selection, error) {
	if start < 0 || end <= start || end > len(source) || (kind != GapBeforeBlock && kind != GapAfterBlock) {
		return Selection{}, errors.New("invalid gap block")
	}
	if err := TextSelection(start, end).Validate(source); err != nil {
		return Selection{}, err
	}
	at, affinity := start, Downstream
	if kind == GapAfterBlock {
		at, affinity = end, Upstream
	}
	s := TextSelection(at, at)
	s.Gap, s.Affinity = kind, affinity
	if err := s.Validate(source); err != nil {
		return Selection{}, err
	}
	return s, nil
}

// SourceRuneRange converts a validated directed selection to editor runes.
func SourceRuneRange(src string, s Selection) RuneRange {
	return RuneRange{Start: utf8.RuneCountInString(src[:s.Anchor]), End: utf8.RuneCountInString(src[:s.Head])}
}

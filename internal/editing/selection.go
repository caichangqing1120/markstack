// Package editing defines source-coordinate contracts shared by both editors.
package editing

import (
	"errors"
	"strings"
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
	if !utf8.ValidString(source) || s.Card < -1 || s.Affinity > Upstream || s.Gap > GapAfterBlock ||
		s.Anchor < 0 || s.Head < 0 || s.Anchor > len(source) || s.Head > len(source) {
		return errors.New("invalid source selection")
	}
	if s.Gap != GapNone && !s.IsGap() {
		return errors.New("gap must be a collapsed non-card selection")
	}
	if s.Card >= 0 && s.Card != min(s.Anchor, s.Head) {
		return errors.New("card must start at the selection boundary")
	}
	anchor, head := s.Anchor == 0, s.Head == 0
	for at := 0; at < len(source) && (!anchor || !head); {
		at = grapheme.Next(source, at)
		anchor = anchor || at == s.Anchor
		head = head || at == s.Head
	}
	if !anchor || !head {
		return errors.New("selection splits a grapheme cluster")
	}
	return nil
}

// ValidateKnownUTF8 validates bounds, card/gap invariants, and grapheme-cluster
// boundaries for s assuming caller already verified source is valid UTF-8.
func (s Selection) ValidateKnownUTF8(source string) error {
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
	if !localGraphemeBoundary(source, s.Anchor) || !localGraphemeBoundary(source, s.Head) {
		return errors.New("selection splits a grapheme cluster")
	}
	return nil
}

// ValidateKnownUTF8Bytes validates bounds, card/gap invariants, and grapheme-cluster
// boundaries directly on a UTF-8 byte slice without copying the full document to string.
func (s Selection) ValidateKnownUTF8Bytes(source []byte) error {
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
	if !localGraphemeBoundaryBytes(source, s.Anchor) || !localGraphemeBoundaryBytes(source, s.Head) {
		return errors.New("selection splits a grapheme cluster")
	}
	return nil
}

func localGraphemeBoundaryBytes(source []byte, pos int) bool {
	if pos == 0 || pos == len(source) {
		return true
	}
	if pos < len(source) && pos > 0 && source[pos-1] < 0x80 && source[pos] < 0x80 {
		return !(source[pos-1] == '\r' && source[pos] == '\n')
	}
	start := max(0, pos-128)
	for start > 0 && !utf8.RuneStart(source[start]) {
		start--
	}
	end := min(len(source), pos+128)
	for end < len(source) && !utf8.RuneStart(source[end]) {
		end++
	}
	return localGraphemeBoundary(string(source[start:end]), pos-start)
}

func localGraphemeBoundary(source string, pos int) bool {
	if pos == 0 || pos == len(source) {
		return true
	}
	if pos < len(source) && pos > 0 && source[pos-1] < 0x80 && source[pos] < 0x80 {
		return !(source[pos-1] == '\r' && source[pos] == '\n')
	}
	start := max(0, pos-128)
	for start > 0 && !utf8.RuneStart(source[start]) {
		start--
	}
	if start > 0 {
		if nl := strings.LastIndexByte(source[start:pos], '\n'); nl >= 0 {
			start += nl + 1
		}
	}
	for at := start; at < pos; {
		at = grapheme.Next(source, at)
		if at == pos {
			return true
		}
		if at > pos {
			return false
		}
	}
	return false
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

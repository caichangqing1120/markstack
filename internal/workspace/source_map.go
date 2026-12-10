package workspace

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

type TextPatch struct {
	Start, End int
	Text       string
}

func (snapshot Snapshot) SourceMap() (*SourceMap, error) {
	decoded := snapshot.decoded
	if decoded.origin == nil {
		var err error
		decoded, err = DecodeTextAs(snapshot.Bytes, snapshot.Encoding)
		if err != nil {
			return nil, err
		}
	}
	if decoded.Text != snapshot.Text {
		return nil, ErrSourceProvenance
	}
	return NewSourceMap(decoded), nil
}
func (snapshot Snapshot) EncodePatches(patches []TextPatch) ([]byte, error) {
	source, err := snapshot.SourceMap()
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	position := 0
	for _, patch := range patches {
		if patch.Start < position || patch.End < patch.Start || patch.End > len(snapshot.Text) || !utf8.ValidString(snapshot.Text[:patch.Start]) || !utf8.ValidString(snapshot.Text[:patch.End]) || !utf8.ValidString(patch.Text) {
			return nil, ErrSourceProvenance
		}
		out.WriteString(snapshot.Text[position:patch.Start])
		out.WriteString(patch.Text)
		position = patch.End
	}
	out.WriteString(snapshot.Text[position:])
	for i := len(patches) - 1; i >= 0; i-- {
		patch := patches[i]
		if _, err := source.Splice(patch.Start, patch.End, NewSourceFragments(len(patch.Text))); err != nil {
			return nil, err
		}
	}
	return source.Encode(out.String())
}

type sourcePiece struct {
	origin     *sourceOrigin
	start, end int
}

// SourceFragments is immutable provenance metadata, not a second text buffer.
type SourceFragments struct {
	pieces []sourcePiece
	length int
}

func NewSourceFragments(length int) SourceFragments {
	if length <= 0 {
		return SourceFragments{}
	}
	return SourceFragments{[]sourcePiece{{start: 0, end: length}}, length}
}
func (fragments SourceFragments) Len() int { return fragments.length }
func (fragments SourceFragments) Append(next SourceFragments) SourceFragments {
	parts := make([]sourcePiece, 0, len(fragments.pieces)+len(next.pieces))
	parts = append(parts, fragments.pieces...)
	parts = append(parts, next.pieces...)
	return SourceFragments{parts, fragments.length + next.length}
}

type SourceMap struct {
	origin *sourceOrigin
	pieces []sourcePiece
	length int
}

func NewSourceMap(decoded DecodedText) *SourceMap {
	origin := decoded.origin
	if origin == nil {
		origin = &sourceOrigin{raw: decoded.Raw, encoding: decoded.Encoding, length: len(decoded.Text)}
		if decoded.BOM && decoded.Encoding == EncodingUTF8 {
			origin.bom = 3
		}
	}
	mapOf := &SourceMap{origin: origin, length: len(decoded.Text)}
	if mapOf.length > 0 {
		mapOf.pieces = []sourcePiece{{origin, 0, mapOf.length}}
	}
	return mapOf
}
func (source *SourceMap) Len() int { return source.length }
func slicePieces(parts []sourcePiece, start, end int) (SourceFragments, error) {
	if start < 0 || end < start {
		return SourceFragments{}, ErrSourceProvenance
	}
	var result SourceFragments
	at := 0
	for _, piece := range parts {
		length := piece.end - piece.start
		from, to := max(start-at, 0), min(end-at, length)
		if from < to {
			piece.start, piece.end = piece.start+from, piece.start+to
			if piece.origin != nil {
				if _, err := piece.origin.rawAt(piece.start); err != nil {
					return result, err
				}
				if _, err := piece.origin.rawAt(piece.end); err != nil {
					return result, err
				}
			}
			result.pieces = append(result.pieces, piece)
			result.length += to - from
		}
		at += length
	}
	if end > at {
		return SourceFragments{}, ErrSourceProvenance
	}
	return result, nil
}
func (source *SourceMap) Slice(start, end int) (SourceFragments, error) {
	return slicePieces(source.pieces, start, end)
}
func (source *SourceMap) Splice(start, end int, insert SourceFragments) (SourceFragments, error) {
	if start < 0 || end < start || end > source.length {
		return SourceFragments{}, ErrSourceProvenance
	}
	for _, piece := range insert.pieces {
		if piece.origin != nil && piece.origin.encoding != source.origin.encoding {
			return SourceFragments{}, ErrSourceProvenance
		}
	}
	left, err := source.Slice(0, start)
	if err != nil {
		return SourceFragments{}, err
	}
	removed, err := source.Slice(start, end)
	if err != nil {
		return SourceFragments{}, err
	}
	right, err := source.Slice(end, source.length)
	if err != nil {
		return SourceFragments{}, err
	}
	parts := make([]sourcePiece, 0, len(left.pieces)+len(insert.pieces)+len(right.pieces))
	appendParts := func(items []sourcePiece) {
		for _, piece := range items {
			if piece.end == piece.start {
				continue
			}
			if len(parts) > 0 {
				last := &parts[len(parts)-1]
				if last.origin == piece.origin && (last.origin == nil || last.end == piece.start) {
					if last.origin == nil {
						last.end += piece.end - piece.start
					} else {
						last.end = piece.end
					}
					continue
				}
			}
			parts = append(parts, piece)
		}
	}
	appendParts(left.pieces)
	appendParts(insert.pieces)
	appendParts(right.pieces)
	source.pieces = parts
	source.length = source.length - (end - start) + insert.length
	return removed, nil
}
func (source *SourceMap) Encode(value string) ([]byte, error) {
	if len(value) != source.length || !utf8.ValidString(value) {
		return nil, ErrSourceProvenance
	}
	out := make([]byte, 0, len(source.origin.raw)+len(value)/4)
	if source.origin.bom > 0 {
		out = append(out, source.origin.raw[:source.origin.bom]...)
	}
	at := 0
	for _, piece := range source.pieces {
		length := piece.end - piece.start
		if piece.origin != nil {
			from, err := piece.origin.rawAt(piece.start)
			if err != nil {
				return nil, err
			}
			to, err := piece.origin.rawAt(piece.end)
			if err != nil {
				return nil, err
			}
			out = append(out, piece.origin.raw[from:to]...)
		} else {
			encoded, err := EncodeText(value[at:at+length], source.origin.encoding, false)
			if err != nil {
				return nil, err
			}
			out = append(out, encoded...)
		}
		at += length
	}
	// Validate that raw-backed metadata still describes the actual committed
	// value; a missing history prefix must never quietly save stale bytes.
	d, err := decodeTextLimit(out, source.origin.encoding, MaxDocumentSize)
	if err != nil {
		return nil, err
	}
	if d.Text != value {
		return nil, ErrSourceProvenance
	}
	return out, nil
}

// MatchesBytes compares proven source pieces against a saved raw baseline
// without allocating or decoding a complete file. Callers use it after their
// committed text has already compared equal to that baseline's decoded text.
func (source *SourceMap) MatchesBytes(value string, raw []byte) (bool, error) {
	if len(value) != source.length {
		return false, ErrSourceProvenance
	}
	if len(raw) < source.origin.bom || !bytes.Equal(raw[:source.origin.bom], source.origin.raw[:source.origin.bom]) {
		return false, nil
	}
	textAt, rawAt := 0, source.origin.bom
	for _, piece := range source.pieces {
		length := piece.end - piece.start
		var part []byte
		if piece.origin != nil {
			start, err := piece.origin.rawAt(piece.start)
			if err != nil {
				return false, err
			}
			end, err := piece.origin.rawAt(piece.end)
			if err != nil {
				return false, err
			}
			part = piece.origin.raw[start:end]
		} else {
			var err error
			part, err = EncodeText(value[textAt:textAt+length], source.origin.encoding, false)
			if err != nil {
				return false, err
			}
		}
		if len(part) > len(raw)-rawAt || !bytes.Equal(part, raw[rawAt:rawAt+len(part)]) {
			return false, nil
		}
		textAt += length
		rawAt += len(part)
	}
	return rawAt == len(raw), nil
}

// EncodedSize counts proven raw pieces and encodes only new fragments. It can
// preflight an explicit edit's raw-byte limit without copying the whole file.
func (source *SourceMap) EncodedSize(value string) (int, error) {
	if len(value) != source.length {
		return 0, ErrSourceProvenance
	}
	at, size := 0, source.origin.bom
	for _, piece := range source.pieces {
		length := piece.end - piece.start
		if piece.origin != nil {
			start, err := piece.origin.rawAt(piece.start)
			if err != nil {
				return 0, err
			}
			end, err := piece.origin.rawAt(piece.end)
			if err != nil {
				return 0, err
			}
			size += end - start
		} else {
			encoded, err := EncodeText(value[at:at+length], source.origin.encoding, false)
			if err != nil {
				return 0, err
			}
			size += len(encoded)
		}
		at += length
	}
	return size, nil
}

type SourceSpan struct {
	Start  int  `json:"start"`
	End    int  `json:"end"`
	New    bool `json:"new,omitempty"`
	Origin int  `json:"origin,omitempty"`
}
type SourceState struct {
	Raw     []byte       `json:"raw"`
	Spans   []SourceSpan `json:"spans"`
	Origins [][]byte     `json:"origins,omitempty"`
}

func (source *SourceMap) State() SourceState {
	// Recovery restores only current content, not the old native Undo stack.
	// Avoid retaining an unused full-file origin after a whole-history restore
	// or AI rewrite; it can otherwise double the bounded journal size.
	primary := source.origin
	backed := false
	for _, piece := range source.pieces {
		if piece.origin != nil {
			backed = true
			if piece.origin.bom == source.origin.bom {
				primary = piece.origin
				break
			}
		}
	}
	raw := primary.raw
	if !backed {
		raw = raw[:primary.bom]
	}
	state := SourceState{Raw: raw, Spans: make([]SourceSpan, 0, len(source.pieces))}
	origins := map[*sourceOrigin]int{primary: 0}
	for _, piece := range source.pieces {
		originID := 0
		if piece.origin != nil {
			var exists bool
			originID, exists = origins[piece.origin]
			if !exists {
				state.Origins = append(state.Origins, piece.origin.raw)
				originID = len(state.Origins)
				origins[piece.origin] = originID
			}
		}
		state.Spans = append(state.Spans, SourceSpan{Start: piece.start, End: piece.end, New: piece.origin == nil, Origin: originID})
	}
	return state
}
func RestoreSourceMap(state SourceState, value string, kind TextEncoding) (*SourceMap, error) {
	decoded, err := DecodeTextAs(state.Raw, kind)
	if err != nil {
		return nil, ErrSourceProvenance
	}
	source := NewSourceMap(decoded)
	origins := []*sourceOrigin{source.origin}
	texts := []string{decoded.Text}
	for _, raw := range state.Origins {
		d, err := DecodeTextAs(raw, kind)
		if err != nil {
			return nil, ErrSourceProvenance
		}
		origins = append(origins, d.origin)
		texts = append(texts, d.Text)
	}
	source.pieces = nil
	source.length = 0
	for _, span := range state.Spans {
		if span.Start < 0 || span.End <= span.Start || span.End-span.Start > len(value)-source.length || span.Origin < 0 || span.Origin >= len(origins) {
			return nil, ErrSourceProvenance
		}
		end := source.length + span.End - span.Start
		if !utf8.ValidString(value[source.length:end]) {
			return nil, ErrSourceProvenance
		}
		piece := sourcePiece{origins[span.Origin], span.Start, span.End}
		if span.New {
			if span.Origin != 0 {
				return nil, ErrSourceProvenance
			}
			piece.origin = nil
		} else {
			original := texts[span.Origin]
			if span.End > len(original) || !utf8.ValidString(original[:span.Start]) || !utf8.ValidString(original[:span.End]) || !bytes.Equal([]byte(original[span.Start:span.End]), []byte(value[source.length:end])) {
				return nil, ErrSourceProvenance
			}
		}
		source.pieces = append(source.pieces, piece)
		source.length += span.End - span.Start
	}
	if source.length != len(value) || !utf8.ValidString(value) {
		return nil, ErrSourceProvenance
	}
	return source, nil
}

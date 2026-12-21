package editing

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// SourceFragment copies a half-open UTF-8 byte range of a verified source
// baseline, then appends new canonical text. Only the copied range may contain
// the source document's existing mixture of line endings.
type SourceFragment struct {
	Start, End int
	Suffix     string
}

// SourceSliceEdit replaces one source range with a sequence of copied fragments
// and new text. All positions refer to the same, unchanged source baseline.
type SourceSliceEdit struct {
	Start, End int
	Fragments  []SourceFragment
}

var (
	ErrNewlineMismatch = errors.New("replacement must use the document's newline")
	ErrSourceTooLarge  = errors.New("source edit exceeds the document size limit")
	// ErrCompositionPending is returned when a save or patch arrives before an
	// active text composition commits. It lives here so GUI-free packages can
	// match it without importing session.
	ErrCompositionPending = errors.New("finish text composition before saving")
)

// MaterializeSourceSliceEdits verifies all source provenance and new text before
// allocating the resulting source. maxBytes is the existing document limit,
// shared by the UI's selection mapping and the document's final native commit.
func MaterializeSourceSliceEdits(source string, edits []SourceSliceEdit, newline string, maxBytes int) (string, error) {
	if !utf8.ValidString(source) || maxBytes < 0 || newline != "\n" && newline != "\r\n" {
		return "", errors.New("invalid source edit baseline")
	}
	boundary := func(at int) bool {
		return at >= 0 && at <= len(source) && (at == len(source) || utf8.RuneStart(source[at])) &&
			!(at > 0 && at < len(source) && source[at-1] == '\r' && source[at] == '\n')
	}
	retained, inserted := len(source), 0
	previousStart, previousEnd := -1, -1
	for index, edit := range edits {
		if edit.End < edit.Start || !boundary(edit.Start) || !boundary(edit.End) ||
			edit.Start <= previousStart || edit.Start < previousEnd {
			return "", fmt.Errorf("invalid source-slice target at index %d", index)
		}
		retained -= edit.End - edit.Start
		for _, fragment := range edit.Fragments {
			if fragment.End < fragment.Start || !boundary(fragment.Start) || !boundary(fragment.End) {
				return "", fmt.Errorf("invalid source fragment at index %d", index)
			}
			length := fragment.End - fragment.Start
			if length > maxBytes-inserted || len(fragment.Suffix) > maxBytes-inserted-length {
				return "", ErrSourceTooLarge
			}
			if !utf8.ValidString(fragment.Suffix) || strings.IndexByte(fragment.Suffix, 0) >= 0 {
				return "", fmt.Errorf("invalid source fragment at index %d", index)
			}
			for i := 0; i < len(fragment.Suffix); i++ {
				if fragment.Suffix[i] == '\r' {
					if newline != "\r\n" || i+1 == len(fragment.Suffix) || fragment.Suffix[i+1] != '\n' {
						return "", ErrNewlineMismatch
					}
					i++
				} else if fragment.Suffix[i] == '\n' && newline == "\r\n" {
					return "", ErrNewlineMismatch
				}
			}
			inserted += length + len(fragment.Suffix)
		}
		previousStart, previousEnd = edit.Start, edit.End
	}
	if retained > maxBytes || inserted > maxBytes-retained {
		return "", ErrSourceTooLarge
	}
	if len(edits) == 0 {
		return source, nil
	}
	var result strings.Builder
	result.Grow(retained + inserted)
	position := 0
	for _, edit := range edits {
		result.WriteString(source[position:edit.Start])
		for _, fragment := range edit.Fragments {
			result.WriteString(source[fragment.Start:fragment.End])
			result.WriteString(fragment.Suffix)
		}
		position = edit.End
	}
	result.WriteString(source[position:])
	return result.String(), nil
}

package richedit

import (
	"crypto/sha256"
	"html"
	"strings"
)

// RawOffsetAtVisible maps decoded HTML bytes without bisecting an entity.
func RawOffsetAtVisible(raw, visible string, offset int) (int, bool) {
	return rawOffsetAtVisible(raw, visible, offset)
}

// SourceOffset maps a block-visible byte boundary to the original source.
// Image boundaries are atomic; callers use Card/Gap for an image interior.
func SourceOffset(source []byte, block Block, offset int) (int, error) {
	if block.ReadOnly || offset < 0 || offset > len(block.Visible) {
		return 0, ErrReadOnlyLeaf
	}
	digest := sha256.Sum256(source)
	at := 0
	for _, leaf := range block.Leaves {
		if leaf.sourceDigest != digest {
			return 0, ErrStaleLeaf
		}
		end := at + len(leaf.Visible)
		if offset >= at && offset <= end {
			if leaf.Start < 0 || leaf.End > len(source) {
				return 0, ErrReadOnlyLeaf
			}
			if leaf.ImageSource != "" {
				if offset == at {
					return leaf.Start, nil
				}
				if offset == end {
					return leaf.End, nil
				}
				return 0, ErrReadOnlyLeaf
			}
			if leaf.Visible == "\n" && strings.HasPrefix(strings.ToLower(string(source[leaf.Start:leaf.End])), "<br") {
				if offset == at {
					return leaf.Start, nil
				}
				if offset == end {
					return leaf.End, nil
				}
			}
			if leaf.Visible == "" && (leaf.Start == leaf.End || strings.HasPrefix(strings.ToLower(string(source[leaf.Start:leaf.End])), "<br")) {
				return leaf.Start, nil
			}
			if raw, ok := rawOffsetAtVisible(string(source[leaf.Start:leaf.End]), leaf.Visible, offset-at); ok {
				return leaf.Start + raw, nil
			}
		}
		at = end
	}
	if offset == 0 && len(block.Leaves) == 0 && block.OpenEnd == block.CloseStart {
		return block.OpenEnd, nil
	}
	return 0, ErrReadOnlyLeaf
}

// InlineParts splits the original inner HTML into balanced fragments. Tags and
// attributes are copied verbatim, never serialized through a DOM.
func InlineParts(source []byte, block Block, offset int) ([]byte, []byte, error) {
	if block.Visible == "" && offset == 0 && len(block.Leaves) == 1 && block.Leaves[0].Start == block.OpenEnd && block.Leaves[0].End == block.CloseStart && strings.HasPrefix(strings.ToLower(string(source[block.OpenEnd:block.CloseStart])), "<br") {
		return nil, nil, nil
	}

	cut, err := SourceOffset(source, block, offset)
	if err != nil {
		return nil, nil, err
	}
	if offset == 0 {
		cut = block.OpenEnd
	}
	if offset == len(block.Visible) {
		cut = block.CloseStart
	}
	closers, openers, err := splitInlineStack(source, block, cut)
	if err != nil {
		return nil, nil, err
	}
	left := append(append([]byte(nil), source[block.OpenEnd:cut]...), closers...)
	right := append(append([]byte(nil), openers...), source[cut:block.CloseStart]...)
	return left, right, nil
}

// VisibleOffset projects source bytes (including markup) onto block text.
func VisibleOffset(source []byte, block Block, offset int) int {
	at := 0
	for _, leaf := range block.Leaves {
		if offset < leaf.Start {
			return at
		}
		if offset <= leaf.End {
			if offset == leaf.End {
				return at + len(leaf.Visible)
			}
			raw := string(source[leaf.Start:leaf.End])
			limit := min(max(0, offset-leaf.Start), len(raw))
			for cut := limit; cut >= max(0, limit-64); cut-- {
				if cut < len(raw) && raw[cut]&0xc0 == 0x80 {
					continue
				}
				prefix := html.UnescapeString(raw[:cut])
				if prefix+html.UnescapeString(raw[cut:]) == leaf.Visible {
					return at + len(prefix)
				}
			}
			return at

		}
		at += len(leaf.Visible)
	}
	return len(block.Visible)
}

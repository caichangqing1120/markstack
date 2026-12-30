package markdownview

import (
	"github.com/vivaui/viva/markdown"
	"markstack/internal/markdownedit"
	"strings"
	"unicode/utf8"
)

// BlockPrefixStart bounds the source rows which can own this caret. In
// particular, skip unrelated rows before asking for an inline locator.
func BlockPrefixStart(src string, b markdownedit.Block) int {
	if b.List != nil {
		return b.List.Start
	}
	return markdownedit.FormatLineStart(src, b.Start)
}

// EmptyParagraphAt keeps the exact unparsed gap after a structural edit.
func EmptyParagraphAt(doc *markdown.Document, src string, at int, nl string) (int, *VirtualBlock) {
	if at < 0 || at > len(src) || strings.Trim(src[at:markdownedit.SourceLineEnd(src, at)], " \t\r") != "" {
		return 0, nil
	}
	row := 0
	for _, b := range doc.Blocks {
		if b.Start < at {
			row++
		}
	}
	end := min(len(src), markdownedit.SourceLineEnd(src, at)+1)
	if strings.Trim(src[at:], "\r\n") == "" {
		end = len(src)
	}
	if strings.ContainsAny(src[at:end], " \t") {
		end = at
	}
	v := &VirtualBlock{Kind: markdownedit.Paragraph, Start: at, End: end, Suffix: src[at:end]}
	if strings.HasSuffix(src[:at], nl) {
		v.Insert = nl
		if strings.HasSuffix(src[:at], nl+nl) {
			v.Insert += nl
		}
	}
	return row, v
}

// CommandCodeCaret resolves a position in the source span of its own
// rendered block. A gap between two fences belongs to neither body.
func CommandCodeCaret(doc *markdown.Document, src string, blocks []markdownedit.Block, at int) (int, int) {
	for row, b := range doc.Blocks {
		if b.Kind != markdown.Code || at < b.Start || at > b.End {
			continue
		}
		index := SpecialSourceIndex(src, doc, row, blocks)
		if index < 0 {
			continue
		}
		code := blocks[index].Code
		if at < code.Start {
			continue
		}
		// A paste may end at the closing fence. Clamp that position to
		// the last editable character, never into a neighbouring block.
		body := strings.ReplaceAll(src[code.Start:min(at, code.End)], "\r\n", "\n")
		return row, min(utf8.RuneCountInString(body), utf8.RuneCountInString(code.Visible))
	}
	return -1, 0
}

// EdgeCaret maps a collapsed selection without building a full inline locator.
// Escapes and styled prefixes still need the exact source-to-visible mapping.
func EdgeCaret(src string, b markdownedit.Block, anchor, head int) (int, bool) {
	if anchor != head || !b.Editable || b.IsCard() || b.HasRawInlineHTML {
		return 0, false
	}
	if head == b.End {
		return len(b.Visible), true
	}
	if head == b.Start && b.Start >= 0 && b.End <= len(src) && b.End >= b.Start && src[b.Start:b.End] == b.Visible {
		return 0, true
	}
	return 0, false
}

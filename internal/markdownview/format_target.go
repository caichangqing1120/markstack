package markdownview

import (
	"unicode/utf8"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

type FormatTarget struct {
	Index, Cell  int
	Selection    editing.RuneRange
	Virtual      *VirtualBlock
	ContinueLink bool
}

func FormatTargetAt(parsed *markdown.Document, blocks []markdownedit.Block, source string, at, caret int, kind markdownedit.Kind, cell int) FormatTarget {
	target := FormatTarget{Index: -1, Cell: cell}
	for index, rendered := range parsed.Blocks {
		if at < rendered.Start || at > rendered.End {
			continue
		}
		if kind == markdownedit.Table || kind == markdownedit.FencedCode {
			for _, block := range blocks {
				if block.Kind == kind && SpecialBlockMatches(source, parsed, index, block) {
					target.Index = index
					if kind == markdownedit.FencedCode {
						target.Selection = markdownedit.FormatCaretRange(block.Code.Visible, 0)
					}
					return target
				}
			}
		}
	}
	if kind == markdownedit.Table || kind == markdownedit.FencedCode {
		return target
	}
	for index, blockIndex := range Mapping(parsed, blocks) {
		if blockIndex < 0 {
			continue
		}
		rendered, block := parsed.Blocks[index], blocks[blockIndex]
		if at != markdownedit.FormatLineStart(source, block.Start) && (at < rendered.Start || at > rendered.End) {
			continue
		}
		if kind != "" && block.Kind != kind {
			continue
		}
		position := 0
		for position < len(block.Visible) && block.CaretSourceOffsetIn(source, position) < caret {
			_, size := utf8.DecodeRuneInString(block.Visible[position:])
			position += size
		}
		target.Index, target.Selection = index, markdownedit.FormatCaretRange(block.Visible, position)
		return target
	}
	if kind == markdownedit.Paragraph || kind == markdownedit.Heading || kind == markdownedit.Quote || kind == markdownedit.ListItem {
		end := markdownedit.FormatLineEnd(source, at)
		indent, prefix, body := markdownedit.SplitFormatPrefix(source[at:end])
		if body == "" {
			index := 0
			for index < len(parsed.Blocks) && parsed.Blocks[index].Start < at {
				index++
			}
			target.Index = index
			target.Virtual = &VirtualBlock{Kind: kind, Start: at + len(indent+prefix), End: end, Insert: indent + prefix}
		}
	}
	return target
}

type VirtualBlock struct {
	AfterListDeletion bool
	Kind              markdownedit.Kind
	Start, End        int
	Suffix, Insert    string
	Depth             int
	Literal           bool
}

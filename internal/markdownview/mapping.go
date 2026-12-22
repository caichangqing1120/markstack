package markdownview

import (
	"strings"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
)

func IsCard(block *markdown.Block) bool {
	return block.Kind == markdown.Paragraph && (block.Info == MetadataCardInfo || strings.HasPrefix(block.Info, CalloutCardInfo) || isExtendedMarkdownCardInfo(block.Info))
}

func isExtendedMarkdownCardInfo(info string) bool {
	return strings.HasPrefix(info, DetailsCardInfo) ||
		info == HTMLTableCardInfo ||
		strings.HasPrefix(info, AlignedCardInfo) ||
		strings.HasPrefix(info, TranscludeCardInfo) ||
		info == CodeGroupCardInfo
}

func TableRange(parsed *markdown.Document, renderedIndex int) (cellBase, cellCount int) {
	if renderedIndex < 0 || renderedIndex >= len(parsed.Blocks) || parsed.Blocks[renderedIndex].Kind != markdown.Table {
		return 0, 0
	}
	for i := 0; i < renderedIndex; i++ {
		if parsed.Blocks[i].Kind == markdown.Table {
			cellBase += len(parsed.Cells(&parsed.Blocks[i]))
		}
	}
	cellCount = len(parsed.Cells(&parsed.Blocks[renderedIndex]))
	return cellBase, cellCount
}

// Plain is the editable text for a block. Tables use tab-separated cells.
func Plain(document *markdown.Document, index int) string {
	if document == nil || index < 0 || index >= len(document.Blocks) {
		return ""
	}
	block := &document.Blocks[index]
	if block.Kind == markdown.Code || IsCard(block) {
		return block.Text
	}
	var visible strings.Builder
	if block.Kind == markdown.Table {
		for cellIndex, cell := range document.Cells(block) {
			if cellIndex > 0 {
				if block.Columns > 0 && cellIndex%block.Columns == 0 {
					visible.WriteByte('\n')
				} else {
					visible.WriteByte('\t')
				}
			}
			for _, span := range document.CellSpans(cell) {
				visible.WriteString(span.Text)
			}
		}
		return visible.String()
	}
	for _, span := range document.Spans(block) {
		visible.WriteString(span.Text)
	}
	return visible.String()
}

func VisitTasks(document *markdown.Document, blocks []markdownedit.Block, visit func(int, markdownedit.Block)) {
	index := 0
	for _, block := range blocks {
		if block.List == nil || !block.Task {
			continue
		}
		for index < len(document.Blocks) && document.Blocks[index].Start < block.List.Line {
			index++
		}
		if index < len(document.Blocks) && document.Blocks[index].Start == block.List.Line && document.Blocks[index].Kind == markdown.Item {
			visit(index, block)
		}
	}
}

func NormalizeTasks(document *markdown.Document, blocks []markdownedit.Block) {
	VisitTasks(document, blocks, func(index int, block markdownedit.Block) {
		spans := document.Spans(&document.Blocks[index])
		if len(spans) > 0 && len(spans[0].Text) >= 3 && spans[0].Text[0] == '[' && spans[0].Text[2] == ']' && strings.ContainsRune(" xX", rune(spans[0].Text[1])) {
			spans[0].Text = strings.TrimLeft(spans[0].Text[3:], " \t")
		}
	})
}

// Use source identity first. Content is only a compatibility fallback for
// renderer spans whose source extent is unavailable.
func Mapping(document *markdown.Document, blocks []markdownedit.Block) []int {
	mapping := make([]int, len(document.Blocks))
	cursor := 0
	for index, rendered := range document.Blocks {
		mapping[index] = -1
		// A projection may split one source extent across several render blocks.
		// Only discard source blocks wholly to the left, never scan candidates
		// away as a side effect of matching (or failing to match) this block.
		for cursor < len(blocks) && blocks[cursor].End <= rendered.Start {
			cursor++
		}
		best, extent := -1, int(^uint(0)>>1)
		for j := cursor; j < len(blocks); j++ {
			block := blocks[j]
			if block.Start > rendered.End {
				break
			}
			if !block.Editable {
				continue
			}
			if rendered.End > rendered.Start && block.Start >= rendered.Start && block.End <= rendered.End && block.End-block.Start < extent {
				best, extent = j, block.End-block.Start
			}
		}
		if best < 0 {
			for j := cursor; j < len(blocks); j++ {
				if blocks[j].Start > rendered.End {
					break
				}
				if blocks[j].Editable && renderedMatches(document, index, blocks[j]) {
					best = j
					break
				}
			}
		}
		if best >= 0 {
			mapping[index] = best
		}
	}
	return mapping
}

func renderedMatches(document *markdown.Document, index int, block markdownedit.Block) bool {
	rendered := &document.Blocks[index]
	plain := strings.TrimRight(block.Visible, " ")
	if block.Start < rendered.Start || block.End > rendered.End && block.End-len(block.Visible)+len(plain) > rendered.End {
		return false
	}
	switch block.Kind {
	case markdownedit.FrontMatter:
		return rendered.Info == MetadataCardInfo && rendered.Text == block.Visible
	case markdownedit.Callout:
		return strings.HasPrefix(rendered.Info, CalloutCardInfo) && rendered.Text == block.Visible
	case markdownedit.Heading:
		if rendered.Kind != markdown.Heading {
			return false
		}
	case markdownedit.Paragraph, markdownedit.Quote:
		if rendered.Kind != markdown.Paragraph || (block.Kind == markdownedit.Quote) != (rendered.Quote > 0) {
			return false
		}
	case markdownedit.ListItem:
		if rendered.Kind != markdown.Item {
			return false
		}
	default:
		return false
	}
	var visible strings.Builder
	for _, span := range document.Spans(rendered) {
		visible.WriteString(span.Text)
	}
	return visible.String() == block.Visible || visible.String() == plain
}

// renderedProseMaskForSpell builds a string of identical byte length to renderedPlain
// while masking inline code spans (markdown.Mono) with spaces so spell check skips inline
// code while keeping exact 1:1 byte offsets for block.view underline geometry.
func ProseMaskForSpell(doc *markdown.Document, blockIndex int) string {
	if doc == nil || blockIndex < 0 || blockIndex >= len(doc.Blocks) {
		return ""
	}
	spans := doc.Spans(&doc.Blocks[blockIndex])
	if len(spans) == 0 {
		return ""
	}
	var b strings.Builder
	for _, sp := range spans {
		if sp.Style&markdown.Mono != 0 {
			for i := 0; i < len(sp.Text); i++ {
				b.WriteByte(' ')
			}
		} else {
			b.WriteString(sp.Text)
		}
	}
	return b.String()
}

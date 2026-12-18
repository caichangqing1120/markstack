package exporthtml

import (
	"bytes"
	"strconv"

	"github.com/yuin/goldmark/ast"
	ext "github.com/yuin/goldmark/extension/ast"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

type PDFBlock struct {
	Tag   string
	Start int
}

// A block's editable anchor is the start of its original line, including
// heading and list markers. Wiki expansion and centering preserve line breaks.
func pdfSourceBlocks(root ast.Node, source, body []byte, prefix int) []PDFBlock {
	var blocks []PDFBlock
	srcLine, rawLine := 0, 0
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		block := PDFBlock{Start: -1}
		switch n := node.(type) {
		case *ast.Paragraph:
			block.Tag = "p"
		case *ast.Heading:
			block.Tag = "h" + strconv.Itoa(n.Level)
		case *ast.List:
			block.Tag = "ul"
			if n.IsOrdered() {
				block.Tag = "ol"
			}
		case *ast.Blockquote:
			block.Tag = "blockquote"
		case *ast.CodeBlock, *ast.FencedCodeBlock:
			block.Tag = "pre"
		case *ext.Table:
			block.Tag = "table"
		case *markdownsyntax.Callout, *ext.FootnoteList:
			block.Tag = "div"
		case *mathrender.Display:
			block.Tag = "markstack-vector"
		case *ast.ThematicBreak:
			block.Tag = "hr"
		case *safeDetailsNode:
			block.Tag = "details"
		case *pdfContentsNode:
			block.Tag = "markstack-toc"
		case *ast.HTMLBlock:
			// Goldmark omits raw blocks unless promoted to a safe node.
			continue
		}
		pos := pdfBlockPosition(node)
		if fence, ok := node.(*ast.FencedCodeBlock); ok && fence.Info != nil && bytes.EqualFold(fence.Language(source), []byte("mermaid")) {
			pos = fence.Info.Segment.Start
		}
		if pos >= srcLine && pos < len(source) {
			for {
				newline := bytes.IndexByte(source[srcLine:pos], '\n')
				if newline < 0 {
					break
				}
				rawNewline := bytes.IndexByte(body[rawLine:], '\n')
				if rawNewline < 0 {
					return nil
				}
				srcLine += newline + 1
				rawLine += rawNewline + 1
			}
			block.Start = prefix + rawLine
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func pdfBlockPosition(node ast.Node) int {
	switch n := node.(type) {
	case *markdownsyntax.Callout:
		return n.Start
	case *markdownsyntax.DialectBlock:
		return n.Start
	case *mathrender.Display:
		return n.Start
	case *ext.FootnoteList:
		return -1
	case *ast.Text:
		return n.Segment.Start
	}
	if node.Type() == ast.TypeBlock && node.Lines().Len() > 0 {
		return node.Lines().At(0).Start
	}
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		if pos := pdfBlockPosition(child); pos >= 0 {
			return pos
		}
	}
	return -1
}

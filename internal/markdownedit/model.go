package markdownedit

import (
	"bytes"
	"errors"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	gmparser "github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
	"strings"
	"unicode/utf8"
)

var (
	ErrStaleBlock    = errors.New("Markdown block is stale")
	ErrReadOnlyBlock = errors.New("Markdown block requires source editing")
)

type Kind string

const (
	Heading          Kind = "heading"
	Paragraph        Kind = "paragraph"
	ListItem         Kind = "list-item"
	Quote            Kind = "quote"
	FencedCode       Kind = "fenced-code"
	Table            Kind = "table"
	Raw              Kind = "raw"
	Callout          Kind = "callout"
	FrontMatter      Kind = "front-matter"
	DetailsCard      Kind = "details"
	HTMLTableCard    Kind = "html-table"
	AlignedHTMLCard  Kind = "html-align"
	TransclusionCard Kind = "transclusion"
	CodeGroupCard    Kind = "code-group"
)

type Block struct {
	Inlines                                   []InlineSpan
	Kind                                      Kind
	Start                                     int
	End                                       int
	Visible                                   string
	Editable                                  bool
	Comment                                   bool
	HasRawInlineHTML                          bool
	Code                                      CodeBody
	Cells                                     []Cell
	Task                                      bool
	Checked                                   bool
	TaskStart                                 int
	List                                      *ListMarker
	source                                    [32]byte
	styled                                    bool
	standaloneLink                            bool
	trailingLink                              bool
	textFrom                                  int
	textTo                                    int
	parts                                     []inlinePart
	literalInline                             *cellInlineProjection
	literalStyled                             bool
	cardBodyStart, cardBodyEnd, cardHeaderEnd int
}

type CodeBody struct {
	Start            int
	End              int
	Visible          string
	Info             string
	Editable         bool
	Math, SingleLine bool
}

type Cell struct {
	inline   *cellInlineProjection
	Row      int
	Column   int
	Start    int
	End      int
	Visible  string
	Editable bool
}

type inlinePart struct {
	visibleStart int
	visibleEnd   int
	sourceStart  int
	sourceEnd    int
	rawStart     int
	rawEnd       int
	crossSafe    bool
	link         bool
}

var parser = goldmark.New(goldmark.WithExtensions(extension.GFM, mathrender.Markdown{}, markdownsyntax.Markdown{}))

func Parse(source []byte) []Block { return parseBlocks(source, nil) }

// parseBlocks lets the locator reuse the same goldmark tree and source ranges.
func parseBlocks(source []byte, projection func(ast.Node)) []Block {
	if len(source) == 0 {
		return nil
	}
	fingerprint := sourceFingerprint(source)
	if !utf8.Valid(source) {
		return []Block{{Kind: Raw, Start: 0, End: len(source), source: fingerprint}}
	}
	_, metadata, hasMetadata := projectionReader(source)
	var captured map[ast.Node]InlineSpan
	root := parseHeadingSource(source, func(reader text.Reader) ast.Node {
		if !bytes.Contains(source, []byte("![")) {
			return parser.Parser().Parse(reader)
		}
		context := &inlineRangeContext{Context: gmparser.NewContext(), captured: make(map[ast.Node]InlineSpan)}
		root := inlineRangesParser().Parse(reader, gmparser.WithContext(context))
		captured = context.captured
		return root
	})
	if projection != nil {
		projection(root)
	}
	return blocksFromAST(source, root, fingerprint, metadata, hasMetadata, captured)
}

func blocksFromAST(source []byte, root ast.Node, fingerprint [32]byte, metadata markdownsyntax.FrontMatter, hasMetadata bool, captured map[ast.Node]InlineSpan) []Block {
	count := root.ChildCount()
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		if list, ok := node.(*ast.List); ok {
			count += countListBlocks(source, list, -1) - 1
		}
		if quote, ok := node.(*ast.Blockquote); ok {
			plain := quote.ChildCount() > 0
			for child := quote.FirstChild(); child != nil; child = child.NextSibling() {
				plain = plain && isTextBlock(child)
			}
			if plain {
				count += quote.ChildCount() - 1
			}
		}
	}
	if count == 0 && !hasMetadata {
		return nil
	}
	blocks := make([]Block, 0, count)
	if hasMetadata {
		headerEnd := metadata.BodyStart - len(lineEndingBefore(source, metadata.BodyStart))
		bodyEnd := metadata.BodyEnd - len(lineEndingBefore(source, metadata.BodyEnd))
		blocks = append(blocks, Block{Kind: FrontMatter, Start: metadata.Start, End: metadata.End, Editable: true, source: fingerprint,
			Visible: MetadataBody(string(source), metadata), cardBodyStart: metadata.BodyStart, cardBodyEnd: bodyEnd, cardHeaderEnd: headerEnd})
	}
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		switch typed := node.(type) {
		case *ast.Heading:
			blocks = append(blocks, simple(source, typed, Heading, fingerprint))
		case *ast.ThematicBreak:
			block := readOnly(source, typed, Raw, fingerprint)
			block.Start = bytes.LastIndexByte(source[:max(0, typed.Pos())], '\n') + 1
			if block.Start == 0 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
				block.Start = 3
			}
			block.End = nextLine(source, block.Start)
			block.End -= len(lineEndingBefore(source, block.End))
			blocks = append(blocks, block)
		case *ast.Paragraph:
			blocks = append(blocks, simple(source, typed, Paragraph, fingerprint))
		case *ast.List:
			blocks = appendList(blocks, source, typed, fingerprint, 0, -1)
		case *ast.Blockquote:
			plain := true
			for child := typed.FirstChild(); child != nil; child = child.NextSibling() {
				plain = plain && isTextBlock(child)
			}
			if plain {
				for child := typed.FirstChild(); child != nil; child = child.NextSibling() {
					blocks = append(blocks, simple(source, child, Quote, fingerprint))
				}
			} else {
				blocks = append(blocks, readOnly(source, node, Raw, fingerprint))
			}
		case *markdownsyntax.Callout:
			blocks = append(blocks, Block{Kind: Callout, Start: typed.Start, End: typed.End, Editable: true, source: fingerprint,
				Visible: CalloutBody(string(source), typed), cardBodyStart: typed.BodyStart, cardBodyEnd: typed.End, cardHeaderEnd: typed.HeaderEnd})
		case *markdownsyntax.DialectBlock:
			blocks = append(blocks, Block{Kind: Raw, Start: typed.Start, End: typed.End, source: fingerprint})
		case *ast.FencedCodeBlock:
			block := readOnly(source, node, FencedCode, fingerprint)
			block.Code = fencedCodeBody(source, typed)
			blocks = append(blocks, block)
		case *mathrender.Display:
			blocks = append(blocks, Block{Kind: FencedCode, Start: typed.Start, End: typed.End, source: fingerprint, Code: displayMathBody(source, typed)})
		case *extast.Table:
			block := tableBlock(source, typed, fingerprint)
			block.Cells = tableCells(source, typed, captured)
			blocks = append(blocks, block)
		case *ast.HTMLBlock:
			block := readOnly(source, typed, Raw, fingerprint)
			end := block.End
			if typed.HasClosure() {
				end = typed.ClosureLine.Stop
				block.End = max(block.End, end)
			}
			if typed.HTMLBlockType == ast.HTMLBlockType2 && end >= block.End && end <= len(source) {
				raw := bytes.TrimSpace(source[block.Start:end])
				if bytes.HasPrefix(raw, []byte("<!--")) && bytes.HasSuffix(raw, []byte("-->")) && bytes.Count(raw, []byte("-->")) == 1 {
					block.Comment, block.End = true, end
				}
			}
			blocks = append(blocks, block)
		default:
			blocks = append(blocks, readOnly(source, node, Raw, fingerprint))
		}
	}
	return blocks
}

func displayMathBody(source []byte, node *mathrender.Display) CodeBody {
	raw := node.Body(source)
	body := strings.ReplaceAll(raw, "\r\n", "\n")
	editable := !strings.ContainsRune(body, '\r')
	if !node.SingleLine {
		if bytes.HasSuffix(source[:node.BodyStart], []byte("\r\n")) {
			editable = editable && strings.Count(raw, "\r\n") == strings.Count(raw, "\n")
		} else {
			editable = editable && !strings.Contains(raw, "\r\n")
		}
		body = strings.TrimSuffix(body, "\n")
	}
	return CodeBody{Start: node.BodyStart, End: node.BodyEnd, Visible: body, Info: "LaTeX", Editable: editable, Math: true, SingleLine: node.SingleLine}
}

func fencedCodeBody(source []byte, node *ast.FencedCodeBlock) CodeBody {
	position := node.Pos()
	if position < 0 || position >= len(source) || position > 0 && source[position-1] != '\n' && !(position == 3 && bytes.Equal(source[:3], []byte{0xef, 0xbb, 0xbf})) {
		return CodeBody{}
	}
	marker := source[position]
	if marker != '`' && marker != '~' {
		return CodeBody{}
	}
	breakOffset := bytes.IndexByte(source[position:], '\n')
	if breakOffset < 0 {
		return CodeBody{}
	}
	lineEnd := position + breakOffset
	fenceLength := 0
	for position+fenceLength < lineEnd && source[position+fenceLength] == marker {
		fenceLength++
	}
	if fenceLength < 3 {
		return CodeBody{}
	}
	info := ""
	if node.Info != nil {
		segment := node.Info.Segment
		if segment.Start < position+fenceLength || segment.Stop > lineEnd || segment.Start > segment.Stop {
			return CodeBody{}
		}
		info = string(segment.Value(source))
	}
	newline := "\n"
	if lineEnd > position && source[lineEnd-1] == '\r' {
		newline = "\r\n"
	}
	start := lineEnd + 1
	for cursor := start; cursor < len(source); {
		end := len(source)
		hasBreak := false
		if offset := bytes.IndexByte(source[cursor:], '\n'); offset >= 0 {
			end, hasBreak = cursor+offset, true
		}
		line := source[cursor:end]
		if bytes.HasSuffix(line, []byte{'\r'}) {
			line = line[:len(line)-1]
			if newline != "\r\n" || !hasBreak {
				return CodeBody{}
			}
		} else if hasBreak && newline == "\r\n" {
			return CodeBody{}
		}
		closingLength := 0
		for closingLength < len(line) && line[closingLength] == marker {
			closingLength++
		}
		if closingLength >= fenceLength && len(bytes.Trim(line[closingLength:], " \t")) == 0 {
			body := source[start:cursor]
			if len(body) > 0 {
				if !bytes.HasSuffix(body, []byte(newline)) {
					return CodeBody{}
				}
				body = body[:len(body)-len(newline)]
			}
			for index := 0; index < node.Lines().Len(); index++ {
				segment := node.Lines().At(index)
				if segment.Start < start || segment.Stop > cursor || segment.Padding != 0 {
					return CodeBody{}
				}
			}
			return CodeBody{Start: start, End: cursor, Visible: strings.ReplaceAll(string(body), "\r\n", "\n"), Info: info, Editable: true}
		}
		if !hasBreak {
			break
		}
		cursor = end + 1
	}
	return CodeBody{}
}

func tableBlock(source []byte, table *extast.Table, fingerprint [32]byte) Block {
	block := readOnly(source, table, Table, fingerprint)
	first, last := table.FirstChild(), table.LastChild()
	if first == nil || last == nil {
		return block
	}
	start, end := first.Pos(), last.Pos()
	if start < 0 || end < start || end >= len(source) {
		return block
	}
	lineStart := bytes.LastIndexByte(source[:start], '\n') + 1
	if lineStart == 0 && start >= 3 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
		lineStart = 3
	}
	if start-lineStart <= 3 && len(bytes.Trim(source[lineStart:start], " ")) == 0 {
		start = lineStart
	}
	if first == last {
		separator := bytes.IndexByte(source[end:], '\n')
		if separator < 0 {
			return block
		}
		end += separator + 1
	}
	if newline := bytes.IndexByte(source[end:], '\n'); newline >= 0 {
		end += newline
	} else {
		end = len(source)
	}
	if end > start && source[end-1] == '\r' {
		end--
	}
	block.Start, block.End = start, end
	return block
}

func tableCells(source []byte, table *extast.Table, captured map[ast.Node]InlineSpan) []Cell {
	var cells []Cell
	row := 0
	for rowNode := table.FirstChild(); rowNode != nil; rowNode = rowNode.NextSibling() {
		column := 0
		for node := rowNode.FirstChild(); node != nil; node = node.NextSibling() {
			cell := Cell{Row: row, Column: column}
			column++
			if node.Lines().Len() != 1 {
				cells = append(cells, cell)
				continue
			}
			segment := node.Lines().At(0)
			if segment.Start < 0 || segment.Stop < segment.Start || segment.Stop > len(source) {
				cells = append(cells, cell)
				continue
			}
			cell.Start, cell.End = segment.Start, segment.Stop
			raw := source[cell.Start:cell.End]
			cell.Visible = decodeCell(string(raw))
			cell.Editable = true
			for child := node.FirstChild(); child != nil; child = child.NextSibling() {
				switch v := child.(type) {
				case *ast.Text:
					cell.Editable = cell.Editable && !v.SoftLineBreak() && !v.HardLineBreak() && v.Segment.Padding == 0
				case *ast.RawHTML:
					var tag strings.Builder
					for i := 0; i < v.Segments.Len(); i++ {
						seg := v.Segments.At(i)
						tag.Write(seg.Value(source))
					}
					cell.Editable = cell.Editable && (tag.String() == "<br>" || tag.String() == "<br/>" || tag.String() == "<br />")
				default:
					cell.Editable = false
				}
			}
			if !cell.Editable {
				cell.Editable = projectInlineCell(source, node, &cell, captured, false)
			}
			cells = append(cells, cell)
		}
		row++
	}
	return cells
}

func taskBlock(source []byte, node ast.Node, fingerprint [32]byte) (block Block) {
	block = readOnly(source, node, ListItem, fingerprint)
	defer func() {
		if !block.Task || block.Editable || node.Lines().Len() != 1 {
			return
		}
		start := block.TaskStart + 3
		for start < len(source) && (source[start] == ' ' || source[start] == '\t') {
			start++
		}
		candidate := block
		candidate.Start = start
		candidate = mixedInline(source, node, candidate)
		candidate = literalInlineBlock(source, node, candidate)
		if candidate.Editable {
			block = candidate
		}
	}()
	if node.Lines().Len() == 0 {
		return block
	}
	checkbox, ok := node.FirstChild().(*extast.TaskCheckBox)
	if !ok {
		return block
	}
	start := node.Lines().At(0).Start
	if start < 0 || start+3 > len(source) || source[start] != '[' || source[start+2] != ']' || !bytes.ContainsRune([]byte(" xX"), rune(source[start+1])) {
		return block
	}
	block.Task, block.Checked, block.TaskStart = true, checkbox.IsChecked, start
	if node.Lines().Len() != 1 {
		return block
	}
	if checkbox.NextSibling() == nil {
		end := nextLine(source, start)
		end -= len(lineEndingBefore(source, end))
		block.Start, block.End, block.Editable = end, end, true
		return block
	}
	label, ok := checkbox.NextSibling().(*ast.Text)
	if !ok || label.IsRaw() || label.SoftLineBreak() || label.HardLineBreak() || label.Segment.Padding != 0 {
		return block
	}
	segment := label.Segment
	for sibling := label.NextSibling(); sibling != nil; sibling = sibling.NextSibling() {
		literal, ok := sibling.(*ast.Text)
		if !ok || literal.IsRaw() || literal.SoftLineBreak() || literal.HardLineBreak() || literal.Segment.Padding != 0 || literal.Segment.Start != segment.Stop || literal.Segment.Stop <= literal.Segment.Start || literal.Segment.Stop > len(source) {
			return block
		}
		segment.Stop = literal.Segment.Stop
	}
	if segment.Start < 4 || segment.Stop > len(source) || segment.Start >= segment.Stop || bytes.ContainsAny(source[segment.Start:segment.Stop], "\\&\r\n") {
		return block
	}
	if start+3 >= segment.Start || len(bytes.Trim(source[start+3:segment.Start], " \t")) != 0 {
		return block
	}
	block.Start, block.End = segment.Start, segment.Stop
	block.Visible, block.Editable = string(source[block.Start:block.End]), true
	return withTrailingInlineSpaces(source, block)
}

func trailingInlineSpaces(source []byte, end int) int {
	position := end
	for position < len(source) && source[position] == ' ' {
		position++
	}
	if position == len(source) {
		return position
	}
	if source[position] == '\n' || source[position] == '\r' && position+1 < len(source) && source[position+1] == '\n' {
		return position
	}
	return end
}

func withTrailingInlineSpaces(source []byte, block Block) Block {
	if !block.Editable {
		return block
	}
	end := trailingInlineSpaces(source, block.End)
	if end == block.End {
		return block
	}
	visibleEnd := len(block.Visible)
	if block.styled && len(block.parts) == 0 {
		block.parts = []inlinePart{{visibleStart: 0, visibleEnd: visibleEnd, sourceStart: block.textFrom, sourceEnd: block.textTo}}
	}
	if block.styled {
		block.parts = append(block.parts, inlinePart{visibleStart: visibleEnd, visibleEnd: visibleEnd + end - block.End, sourceStart: block.End, sourceEnd: end})
	}
	block.Visible += string(source[block.End:end])
	block.End = end
	return block
}

func (block Block) Styled() bool { return block.styled }

func isTextBlock(node ast.Node) bool {
	switch node.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return true
	default:
		return false
	}
}

func simple(source []byte, node ast.Node, kind Kind, fingerprint [32]byte) (block Block) {
	block = readOnly(source, node, kind, fingerprint)
	defer func() { block = literalInlineBlock(source, node, block) }()
	if kind == Heading {
		lineEnd := block.Start
		for lineEnd < len(source) && source[lineEnd] != '\n' {
			lineEnd++
		}
		if a, _, ok := markdownsyntax.CenterHeadingMarkerRange(source, block.Start, lineEnd); ok && (node.Lines().Len() == 0 || block.Start >= a) {
			block.Start, block.End, block.Visible, block.Editable = a, a, "", true
			return block
		}
	}
	if node.Lines().Len() != 1 {
		if kind == Quote || kind == Paragraph {
			return multilineBlock(source, node, kind, block)
		}
		return block
	}
	if kind == Heading {
		lineStart := bytes.LastIndexByte(source[:block.Start], '\n') + 1
		if lineStart == 0 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
			lineStart = 3
		}
		prefix := bytes.TrimSpace(source[lineStart:block.Start])
		if len(prefix) == 0 || len(prefix) > 6 || len(bytes.Trim(prefix, "#")) != 0 {
			return block
		}
	}
	if kind == Paragraph {
		child := node.FirstChild()
		if child != nil && child.NextSibling() == nil {
			var label ast.Node
			standaloneLink := false
			switch typed := child.(type) {
			case *ast.Emphasis:
				if typed.Level == 1 || typed.Level == 2 {
					label = typed.FirstChild()
				}
			case *ast.Link:
				label = typed.FirstChild()
				standaloneLink = true
			case *ast.CodeSpan:
				if exactCodeSpan(source, block, typed) {
					label = typed.FirstChild()
				}
			}
			if inline, ok := label.(*ast.Text); ok && inline.NextSibling() == nil && !inline.IsRaw() && !inline.SoftLineBreak() && !inline.HardLineBreak() && inline.Segment.Padding == 0 {
				segment := inline.Segment
				if segment.Start >= block.Start && segment.Stop <= block.End && segment.Start < segment.Stop && !bytes.ContainsAny(source[segment.Start:segment.Stop], "\\&\r\n") {
					block.Visible = string(source[segment.Start:segment.Stop])
					block.Editable, block.styled, block.standaloneLink = true, true, standaloneLink
					block.textFrom, block.textTo = segment.Start, segment.Stop
					return withTrailingInlineSpaces(source, block)
				}
			}
		}
	}
	start, end := -1, -1
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		var segment text.Segment
		switch inline := child.(type) {
		case *ast.Text:
			if inline.SoftLineBreak() || inline.HardLineBreak() || inline.IsRaw() {
				return block
			}
			segment = inline.Segment
			if segment.Start >= 0 && segment.Stop <= len(source) && bytes.ContainsAny(source[segment.Start:segment.Stop], "\\&\r\n") {
				return block
			}
		case *mathrender.Inline:
			segment = inline.Range
		case *ast.AutoLink:
			in := autoLinkSpan(source, inline)
			if in.Kind == "" || in.Span != in.Content {
				return block
			}
			segment = text.NewSegment(in.Content.Start, in.Content.End)
		default:
			if kind == Paragraph || kind == Heading || kind == Quote || kind == ListItem {
				if kind == ListItem && node.NextSibling() != nil {
					return block
				}
				if kind == Quote || kind == ListItem {
					plain := false
					for sibling := node.FirstChild(); sibling != nil; sibling = sibling.NextSibling() {
						if leaf, ok := sibling.(*ast.Text); ok && !leaf.IsRaw() && !leaf.SoftLineBreak() && !leaf.HardLineBreak() &&
							leaf.Segment.Start >= 0 && leaf.Segment.Stop <= len(source) && leaf.Segment.Start < leaf.Segment.Stop &&
							len(bytes.TrimSpace(source[leaf.Segment.Start:leaf.Segment.Stop])) > 0 {
							plain = true
							break
						}
					}
					// An explicit link can be the entire body of a list item or
					// quote. Its label offsets are checked by mixedInline below.
					_, onlyLink := node.FirstChild().(*ast.Link)
					if !plain && !(onlyLink && node.FirstChild().NextSibling() == nil) {
						return block
					}
				}
				mixed := mixedInline(source, node, block)
				if kind == Heading {
					for _, part := range mixed.parts {
						if !part.crossSafe && !part.link {
							return block
						}
					}
				}
				return withTrailingInlineSpaces(source, mixed)
			}
			return block
		}
		if segment.Padding != 0 || segment.Start < 0 || segment.Stop > len(source) || segment.Start >= segment.Stop {
			return block
		}
		if start < 0 {
			start = segment.Start
		} else if segment.Start < end || len(bytes.Trim(source[end:segment.Start], " \t")) != 0 {
			return block
		}
		end = segment.Stop
	}
	if start < 0 {
		return block
	}
	visible := source[start:end]
	block.Start, block.End = start, end
	block.Visible, block.Editable = string(visible), true
	return withTrailingInlineSpaces(source, block)
}

func literalInlineBlock(source []byte, node ast.Node, block Block) Block {
	if block.Editable || block.Start < 0 || block.End > len(source) || !bytes.ContainsAny(source[block.Start:block.End], "\\&") {
		return block
	}
	cell := Cell{Start: block.Start, End: block.End}
	if !projectInlineCell(source, node, &cell, nil, true) {
		return block
	}
	for _, unit := range cell.inline.units {
		if !unit.atomic && utf8.RuneCountInString(cell.Visible[unit.visibleStart:unit.visibleEnd]) > 1 {
			return block
		}
	}
	block.End -= len(lineEndingBefore(source, block.End))
	block.Visible, block.Editable, block.literalInline = cell.Visible, true, cell.inline
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		switch child.(type) {
		case *ast.Text, *extast.TaskCheckBox:
		default:
			block.literalStyled = true
		}
	}
	return block
}

func mixedInline(source []byte, node ast.Node, block Block) Block {
	visible := make([]byte, 0, block.End-block.Start)
	var parts []inlinePart
	var collect func(ast.Node) bool
	collect = func(current ast.Node) bool {
		switch typed := current.(type) {
		case *ast.Text:
			segment := typed.Segment
			if typed.IsRaw() || typed.SoftLineBreak() || typed.HardLineBreak() || segment.Padding != 0 || segment.Start < block.Start || segment.Stop > block.End || segment.Start >= segment.Stop || bytes.ContainsAny(source[segment.Start:segment.Stop], "\\&\r\n") {
				return false
			}
			start := len(visible)
			visible = append(visible, source[segment.Start:segment.Stop]...)
			parts = append(parts, inlinePart{visibleStart: start, visibleEnd: len(visible), sourceStart: segment.Start, sourceEnd: segment.Stop})
			return true
		case *mathrender.Inline:
			segment := typed.Range
			if segment.Start < block.Start || segment.Stop > block.End {
				return false
			}
			start := len(visible)
			visible = append(visible, segment.Value(source)...)
			parts = append(parts, inlinePart{visibleStart: start, visibleEnd: len(visible), sourceStart: segment.Start, sourceEnd: segment.Stop})
			return true
		case *extast.TaskCheckBox:
			return block.Task
		case *ast.Emphasis:
			if typed.Level != 1 && typed.Level != 2 {
				return false
			}
		case *ast.AutoLink:
			in := autoLinkSpan(source, typed)
			if in.Kind == "" || in.Span != in.Content || in.Span.Start < block.Start || in.Span.End > block.End {
				return false
			}
			start := len(visible)
			visible = append(visible, source[in.Span.Start:in.Span.End]...)
			parts = append(parts, inlinePart{visibleStart: start, visibleEnd: len(visible), sourceStart: in.Span.Start, sourceEnd: in.Span.End})
			return true
		case *ast.Link:
		case *ast.CodeSpan:
			if !exactCodeSpan(source, block, typed) {
				return false
			}
			segment := typed.FirstChild().(*ast.Text).Segment
			start := len(visible)
			visible = append(visible, source[segment.Start:segment.Stop]...)
			parts = append(parts, inlinePart{visibleStart: start, visibleEnd: len(visible), sourceStart: segment.Start, sourceEnd: segment.Stop})
			return true
		case *extast.Strikethrough, *markdownsyntax.Inline:
		default:
			return false
		}
		for child := current.FirstChild(); child != nil; child = child.NextSibling() {
			if !collect(child) {
				return false
			}
		}
		return true
	}
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		first := len(parts)
		if !collect(child) {
			return block
		}
		if len(parts) == first+1 {
			markInlineGroup(source, block, child, &parts[first])
			_, parts[first].link = child.(*ast.Link)
		}
	}
	if len(parts) == 0 || len(visible) == 0 {
		return block
	}
	block.Visible, block.Editable, block.styled, block.parts = string(visible), true, true, parts
	block.trailingLink = parts[len(parts)-1].link
	return block
}

func exactCodeSpan(source []byte, block Block, code *ast.CodeSpan) bool {
	child, ok := code.FirstChild().(*ast.Text)
	if !ok || child.NextSibling() != nil {
		return false
	}
	start, end := child.Segment.Start, child.Segment.Stop
	return start > block.Start && end < block.End && start < end && source[start-1] == '`' && source[end] == '`' && !bytes.ContainsAny(source[start:end], "`\r\n") && bytes.Equal(bytes.TrimSpace(source[start:end]), source[start:end])
}

func markInlineGroup(source []byte, block Block, node ast.Node, part *inlinePart) {
	part.rawStart, part.rawEnd = part.sourceStart, part.sourceEnd
	switch typed := node.(type) {
	case *ast.Text, *mathrender.Inline, *ast.AutoLink:
		part.crossSafe = true
		return
	case *ast.Emphasis:
		if _, ok := typed.FirstChild().(*ast.Text); !ok || typed.FirstChild().NextSibling() != nil {
			return
		}
		marker := typed.Level
		if marker != 1 && marker != 2 {
			return
		}
		part.rawStart, part.rawEnd = part.sourceStart-marker, part.sourceEnd+marker
		if part.rawStart < block.Start || part.rawEnd > block.End {
			return
		}
		open := source[part.rawStart:part.sourceStart]
		close := source[part.sourceEnd:part.rawEnd]
		part.crossSafe = bytes.Equal(open, close) && (bytes.Equal(open, []byte("*")) || bytes.Equal(open, []byte("**")) || bytes.Equal(open, []byte("_")) || bytes.Equal(open, []byte("__")))
	case *extast.Strikethrough:
		if _, ok := typed.FirstChild().(*ast.Text); !ok || typed.FirstChild().NextSibling() != nil {
			return
		}
		part.rawStart, part.rawEnd = part.sourceStart-2, part.sourceEnd+2
		part.crossSafe = part.rawStart >= block.Start && part.rawEnd <= block.End && bytes.Equal(source[part.rawStart:part.sourceStart], []byte("~~")) && bytes.Equal(source[part.sourceEnd:part.rawEnd], []byte("~~"))
	case *ast.CodeSpan:
		if block.Kind == Paragraph && exactCodeSpan(source, block, typed) {
			part.rawStart, part.rawEnd, part.crossSafe = part.sourceStart-1, part.sourceEnd+1, true
		}
	case *markdownsyntax.Inline:
		part.rawStart, part.rawEnd = typed.Open.Start, typed.Close.Stop
		part.crossSafe = part.rawStart >= block.Start && part.rawEnd <= block.End && typed.Open.Stop == part.sourceStart && typed.Close.Start == part.sourceEnd
	}
}

func readOnly(source []byte, node ast.Node, kind Kind, fingerprint [32]byte) Block {
	start, end := len(source), 0
	hasRawInlineHTML := false
	var visit func(ast.Node)
	visit = func(current ast.Node) {
		if _, raw := current.(*ast.RawHTML); raw {
			hasRawInlineHTML = true
		}
		if current.Type() == ast.TypeBlock {
			for index := 0; index < current.Lines().Len(); index++ {
				segment := current.Lines().At(index)
				start = min(start, segment.Start)
				end = max(end, segment.Stop)
			}
		}
		for child := current.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child)
		}
	}
	visit(node)
	if start >= end {
		start = max(0, min(node.Pos(), len(source)-1))
		end = min(len(source), start+1)
	}
	return Block{Kind: kind, Start: start, End: end, HasRawInlineHTML: hasRawInlineHTML, source: fingerprint}
}

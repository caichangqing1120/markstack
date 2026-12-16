package markdownedit

import (
	"bytes"
	"html"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

type Span struct{ Start, End int }
type InlineSpan struct {
	Kind                                   string
	Destination                            string
	Span, MarkerOpen, Content, MarkerClose Span
	ColorHex, BgHex                        string
}
type locatorPart struct{ source, visible Span }

// Locator is an immutable projection of one source revision. Its blocks include
// read-only syntax: locating text never implies that it is safe to edit it.
type Locator struct {
	Blocks []Block
	Spans  []Span
	parts  [][]locatorPart
	source []byte
}

func NewLocator(source []byte) *Locator {
	source = bytes.Clone(source)
	var root ast.Node
	blocks := parseBlocks(source, func(node ast.Node) { root = node })
	if root == nil {
		root = ast.NewDocument()
	}
	l := &Locator{Blocks: blocks, source: source}
	l.Spans = make([]Span, len(l.Blocks))
	l.parts = make([][]locatorPart, len(l.Blocks))

	type leaf struct {
		from, to       int
		raw, linebreak bool
	}
	var leaves []leaf
	_ = ast.Walk(root, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		if link, ok := n.(*ast.AutoLink); ok {
			if in := autoLinkSpan(source, link); in.Kind != "" {
				leaves = append(leaves, leaf{from: in.Span.Start, to: in.Span.End, raw: true})
			}
			return ast.WalkSkipChildren, nil
		}
		if m, ok := n.(*mathrender.Inline); ok {
			leaves = append(leaves, leaf{from: m.Range.Start, to: m.Range.Stop, raw: true})
			return ast.WalkSkipChildren, nil
		}
		if s, ok := n.(*markdownsyntax.EmojiShortcode); ok {
			leaves = append(leaves, leaf{from: s.Range.Start, to: s.Range.Stop, raw: true})
			return ast.WalkSkipChildren, nil
		}
		if t, ok := n.(*ast.Text); ok {
			raw := false
			for parent := n.Parent(); parent != nil; parent = parent.Parent() {
				if parent.Kind() == ast.KindCodeSpan {
					raw = true
					break
				}
			}
			leaves = append(leaves, leaf{t.Segment.Start, t.Segment.Stop, raw, t.SoftLineBreak() || t.HardLineBreak()})
		}
		return ast.WalkContinue, nil
	})
	allInlines := locatorInlines(source, root)
	sort.SliceStable(allInlines, func(i, j int) bool { return allInlines[i].Span.Start < allInlines[j].Span.Start })

	for i := range l.Blocks {
		b := &l.Blocks[i]
		start := bytes.LastIndexByte(source[:b.Start], '\n') + 1
		if start == 0 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
			start = 3
		}
		if b.List != nil {
			start = b.List.Start
		}
		end := b.End
		if b.Kind == FencedCode && b.Code.Editable {
			start = bytes.LastIndexByte(source[:b.Code.Start-1], '\n') + 1
			end = b.Code.End
			if !b.Code.Math && end < len(source) {
				end = nextLine(source, end)
			} else if b.Code.Math {
				start, end = b.Start, b.End
			}
		}
		l.Spans[i] = Span{start, end}
		var visible strings.Builder
		appendText := func(from, to int, raw bool) {
			if from < 0 || to < from || to > len(source) {
				return
			}
			for p := from; p < to; {
				q := p
				var value string
				if !raw && source[p] == '\\' && p+1 < to && strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", rune(source[p+1])) {
					q = p + 2
					value = string(source[p+1 : q])
				} else if !raw && source[p] == '&' {
					if n := bytes.IndexByte(source[p:to], ';'); n >= 0 && n < 32 {
						candidate := string(source[p : p+n+1])
						value = html.UnescapeString(candidate)
						if value != candidate {
							q = p + n + 1
						}
					}
				}
				if q == p {
					_, size := utf8.DecodeRune(source[p:to])
					q = p + size
					value = string(source[p:q])
					if source[p] == '\r' && q < to && source[q] == '\n' {
						q++
						value = "\n"
					}
				}
				v := visible.Len()
				visible.WriteString(value)
				if utf8.RuneCountInString(value) > 1 {
					// Named entities can expand to several runes. Allocate distinct source
					// boundaries inside their spelling for a reversible display projection.
					sourceAt := p
					for offset, r := range value {
						next := sourceAt + 1
						if offset+utf8.RuneLen(r) == len(value) {
							next = q
						}
						l.parts[i] = append(l.parts[i], locatorPart{Span{sourceAt, next}, Span{v + offset, v + offset + utf8.RuneLen(r)}})
						sourceAt = next
					}
				} else {
					l.parts[i] = append(l.parts[i], locatorPart{Span{p, q}, Span{v, visible.Len()}})
				}
				p = q
			}
		}
		if b.Kind == FencedCode && b.Code.Editable {
			appendText(b.Code.Start, b.Code.End, true)
		} else if b.Kind == Table {
			for c, cell := range b.Cells {
				if c > 0 {
					previousEnd := b.Start
					if parts := l.parts[i]; len(parts) > 0 {
						previousEnd = parts[len(parts)-1].source.End
					}
					// Goldmark pads short rows with synthetic empty cells. Give their
					// separators positions in the remaining table syntax, without making
					// those synthetic cells editable.
					if cell.Start <= previousEnd && previousEnd >= b.End {
						continue
					}
					if cell.Start <= previousEnd {
						cell.Start = min(previousEnd+1, b.End)
						cell.End = cell.Start
					}
					separator := byte('\t')
					if cell.Row != b.Cells[c-1].Row {
						separator = '\n'
					}
					v := visible.Len()
					visible.WriteByte(separator)
					l.parts[i] = append(l.parts[i], locatorPart{Span{previousEnd, cell.Start}, Span{v, v + 1}})
				}
				first := sort.Search(len(leaves), func(j int) bool { return leaves[j].from >= cell.Start })
				for _, item := range leaves[first:] {
					if item.from >= cell.End {
						break
					}
					if item.to <= cell.End {
						appendText(item.from, item.to, item.raw)
					}
				}
			}
		} else if b.IsCard() {
			for position := b.cardBodyStart; position <= b.cardBodyEnd; {
				end := b.cardBodyEnd
				if n := bytes.IndexByte(source[position:b.cardBodyEnd], '\n'); n >= 0 {
					end = position + n
				}
				from, to := position, end
				if b.Kind == Callout {
					from += quotePrefix(string(source[position:end]))
				}
				if to > from && source[to-1] == '\r' {
					to--
				}
				appendText(from, to, true)
				if end == b.cardBodyEnd {
					break
				}
				appendText(end, end+1, true)
				position = end + 1
			}

		} else {
			first := sort.Search(len(leaves), func(j int) bool { return leaves[j].from >= b.Start })
			for _, item := range leaves[first:] {
				if item.from > b.End {
					break
				}
				if item.to > b.End {
					continue
				}
				appendText(item.from, item.to, item.raw)
				if item.linebreak {
					p := item.to
					for p < len(source) && source[p] != '\n' {
						p++
					}
					if p < len(source) {
						v := visible.Len()
						visible.WriteByte('\n')
						l.parts[i] = append(l.parts[i], locatorPart{Span{item.to, p + 1}, Span{v, v + 1}})
					}
				}
			}
		}

		// Goldmark leaves omit final spaces. Keep the exact editable suffix
		// added by withTrailingInlineSpaces, including after closing markers.
		if b.Editable && visible.Len() < len(b.Visible) && strings.HasPrefix(b.Visible, visible.String()) {
			tail := b.Visible[visible.Len():]
			if strings.Trim(tail, " ") == "" && bytes.HasSuffix(source[b.Start:b.End], []byte(tail)) {
				appendText(b.End-len(tail), b.End, true)
			}
		}

		// Raw/hidden blocks still have a source projection even without inline nodes.
		if len(l.parts[i]) == 0 && !(b.Kind == Heading && b.Editable && b.Visible == "") && !b.IsCard() && !(b.Kind == FencedCode && b.Code.Editable) {
			appendText(b.Start, b.End, true)
		}
		b.Visible = visible.String()
		first := sort.Search(len(allInlines), func(j int) bool { return allInlines[j].Span.Start >= b.Start })
		for _, item := range allInlines[first:] {
			if item.Span.Start >= b.End {
				break
			}
			if item.Span.End <= b.End {
				b.Inlines = append(b.Inlines, item)
			}
		}
		if l.Spans[i].Start < b.Start {
			b.Inlines = append(b.Inlines, InlineSpan{Kind: "block-marker", Span: Span{l.Spans[i].Start, b.Start}, MarkerOpen: Span{l.Spans[i].Start, b.Start}, Content: Span{b.Start, b.Start}, MarkerClose: Span{b.Start, b.Start}})
		}
	}
	return l
}

// Shift translates every block, span, and source coordinate in l by delta.
func (l *Locator) Shift(delta int) {
	if l == nil || delta == 0 {
		return
	}
	for i := range l.Blocks {
		shiftBlock(&l.Blocks[i], delta)
		l.Spans[i].Start += delta
		l.Spans[i].End += delta
		for j := range l.parts[i] {
			l.parts[i][j].source.Start += delta
			l.parts[i][j].source.End += delta
		}
	}
}

// BlockAt resolves structural prefixes and whitespace to the adjacent block.
// At a shared boundary the downstream block wins; EOF belongs to the last block.
func (l *Locator) BlockAt(offset int) int {
	if offset < 0 || offset > len(l.source) || len(l.Blocks) == 0 {
		return -1
	}
	previous := 0
	for i, s := range l.Spans {
		if offset < s.Start {
			return previous
		}
		previous = i
		if offset < s.End {
			return i
		}
	}
	return previous
}
func (l *Locator) VisibleToSource(block, offset int) int {
	return l.visibleToSource(block, offset, false)
}

// VisibleToSourceUpstream keeps a selection end before closing markers.
func (l *Locator) VisibleToSourceUpstream(block, offset int) int {
	return l.visibleToSource(block, offset, true)
}
func (l *Locator) visibleToSource(block, offset int, upstream bool) int {
	if block < 0 || block >= len(l.Blocks) {
		return -1
	}
	offset = max(0, min(offset, len(l.Blocks[block].Visible)))
	parts := l.parts[block]
	for _, p := range parts {
		if offset >= p.visible.Start && (offset < p.visible.End || upstream && offset == p.visible.End) {
			if p.source.End-p.source.Start == p.visible.End-p.visible.Start {
				return p.source.Start + offset - p.visible.Start
			}
			if offset == p.visible.End {
				return p.source.End
			}
			return p.source.Start
		}
	}
	if len(parts) > 0 {
		return parts[len(parts)-1].source.End
	}
	return l.Blocks[block].Start
}
func (l *Locator) SourceToVisible(block, offset int) int {
	if block < 0 || block >= len(l.Blocks) {
		return -1
	}
	previous := 0
	for _, p := range l.parts[block] {
		if offset < p.source.Start {
			return previous
		}
		if offset < p.source.End {
			if p.source.End-p.source.Start == p.visible.End-p.visible.Start {
				return p.visible.Start + offset - p.source.Start
			}
			return p.visible.Start
		}
		previous = p.visible.End
	}
	return previous
}

func locatorInlines(source []byte, root ast.Node) []InlineSpan {
	var spans []InlineSpan
	var visit func(ast.Node) Span
	visit = func(n ast.Node) Span {
		if link, ok := n.(*ast.AutoLink); ok {
			if in := autoLinkSpan(source, link); in.Kind != "" {
				spans = append(spans, in)
				return in.Span
			}
		}
		if t, ok := n.(*ast.Text); ok {
			return Span{t.Segment.Start, t.Segment.Stop}
		}
		if m, ok := n.(*mathrender.Inline); ok {
			return Span{m.Range.Start, m.Range.Stop}
		}
		if s, ok := n.(*markdownsyntax.EmojiShortcode); ok {
			return Span{s.Range.Start, s.Range.Stop}
		}
		a, b := len(source), 0
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			s := visit(child)
			a, b = min(a, s.Start), max(b, s.End)
		}
		if a >= b {
			return Span{a, b}
		}
		kind, width := "", 0
		switch t := n.(type) {
		case *ast.Emphasis:
			kind, width = "emphasis", t.Level
		case *extast.Strikethrough:
			kind, width = "strike", 2
		case *ast.CodeSpan:
			kind = "code"
		case *ast.Link:
			kind = "link"
		default:
			return Span{a, b}
		}
		from, to := a-width, b+width
		switch kind {
		case "link":
			from = a - 1
			for from >= 0 && source[from] != '[' {
				from--
			}
			to = b
			for to < len(source) && source[to] != ']' {
				to++
			}
			to++
			if to < len(source) && source[to] == '(' {
				depth := 1
				to++
				for to < len(source) && depth > 0 {
					if source[to] == '\\' {
						to += 2
						continue
					}
					if source[to] == '(' {
						depth++
					}
					if source[to] == ')' {
						depth--
					}
					to++
				}
			} else if to < len(source) && source[to] == '[' {
				to++
				for to < len(source) && source[to] != ']' {
					to++
				}
				to++
			}
		case "code":
			from = a
			for from > 0 && strings.ContainsRune(" \r\n", rune(source[from-1])) {
				from--
			}
			for from > 0 && source[from-1] == '`' {
				from--
			}
			to = b
			for to < len(source) && strings.ContainsRune(" \r\n", rune(source[to])) {
				to++
			}
			for to < len(source) && source[to] == '`' {
				to++
			}
		}
		if from < 0 || to > len(source) || from > a || to < b {
			return Span{a, b}
		}
		span := InlineSpan{Kind: kind, Span: Span{from, to}, MarkerOpen: Span{from, a}, Content: Span{a, b}, MarkerClose: Span{b, to}}
		spans = append(spans, span)
		return span.Span
	}
	visit(root)
	return spans
}

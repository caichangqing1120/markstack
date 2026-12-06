package mathrender

import (
	"bytes"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	gmparser "github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type Inline struct {
	ast.BaseInline
	Range text.Segment
}

var KindInline = ast.NewNodeKind("MarkStackInlineMath")

func (*Inline) Kind() ast.NodeKind                 { return KindInline }
func (node *Inline) Dump(source []byte, level int) { ast.DumpHelper(node, source, level, nil, nil) }
func (node *Inline) DelimiterWidth(source []byte) int {
	if node.Range.Stop-node.Range.Start >= 4 && source[node.Range.Start] == '\\' && source[node.Range.Start+1] == '(' {
		return 2
	}
	return 1
}
func (node *Inline) Body(source []byte) string {
	return InlineBody(string(source[node.Range.Start:node.Range.Stop]))
}

// InlineBody strips surrounding $...$ or \(...\) delimiters from an inline math token.
func InlineBody(raw string) string {
	if len(raw) >= 4 && raw[0] == '\\' && raw[1] == '(' && raw[len(raw)-2] == '\\' && raw[len(raw)-1] == ')' {
		return raw[2 : len(raw)-2]
	}
	if len(raw) >= 2 {
		return raw[1 : len(raw)-1]
	}
	return raw
}

type Display struct {
	ast.BaseBlock
	Start, End, BodyStart, BodyEnd int
	SingleLine                     bool
	closeStart                     int
}

var KindDisplay = ast.NewNodeKind("MarkStackDisplayMath")

func (*Display) Kind() ast.NodeKind                 { return KindDisplay }
func (*Display) IsRaw() bool                        { return true }
func (node *Display) Dump(source []byte, level int) { ast.DumpHelper(node, source, level, nil, nil) }
func (node *Display) Body(source []byte) string     { return string(source[node.BodyStart:node.BodyEnd]) }

type Markdown struct{}

func (Markdown) Extend(markdown goldmark.Markdown) {
	markdown.Parser().AddOptions(gmparser.WithBlockParsers(util.Prioritized(displayParser{}, 650)), gmparser.WithInlineParsers(util.Prioritized(inlineParser{}, 150)))
}

type inlineParser struct{}

func (inlineParser) Trigger() []byte { return []byte{'$', '\\'} }

func (inlineParser) Parse(_ ast.Node, reader text.Reader, _ gmparser.Context) ast.Node {
	line, rangeAt := reader.PeekLine()
	source := reader.Source()
	start := rangeAt.Start
	if len(line) < 3 || start > 0 && escaped(source, start) {
		return nil
	}
	if line[0] == '\\' {
		if len(line) < 4 || line[1] != '(' {
			return nil
		}
		end := inlineParenClose(line)
		if end < 0 {
			return nil
		}
		reader.Advance(end + 2)
		return &Inline{Range: text.NewSegment(start, start+end+2)}
	}
	if start > 0 && source[start-1] == '$' || line[0] != '$' || line[1] == '$' {
		return nil
	}
	end := inlineClose(line, 1, 1)
	if end < 0 {
		return nil
	}
	reader.Advance(end + 1)
	return &Inline{Range: text.NewSegment(start, start+end+1)}
}

func inlineParenClose(line []byte) int {
	limit := len(line)
	if breakAt := bytes.IndexAny(line, "\r\n"); breakAt >= 0 {
		limit = breakAt
	}
	for pos := 2; pos+1 < limit; pos++ {
		if line[pos] == '`' && !escaped(line, pos) {
			return -1
		}
		if line[pos] == '\\' && line[pos+1] == ')' && !escaped(line, pos) {
			if len(bytes.TrimSpace(line[2:pos])) == 0 {
				return -1
			}
			return pos
		}
	}
	return -1
}

func escaped(source []byte, position int) bool {
	end := position
	for position > 0 && source[position-1] == '\\' {
		position--
	}
	return (end-position)%2 != 0
}

func inlineClose(line []byte, offset, length int) int {
	remainder := line[offset:]
	first, _ := utf8.DecodeRune(remainder)
	if unicode.IsSpace(first) || first == '$' {
		return -1
	}
	if breakAt := bytes.IndexAny(remainder, "\r\n"); breakAt >= 0 {
		remainder = remainder[:breakAt]
	}
	for index, value := range remainder {
		position := offset + index
		if value == '`' && !escaped(line, position) {
			return -1
		}
		if value != '$' || escaped(line, position) {
			continue
		}
		end := position + length
		if index == 0 || end > len(line) || length == 2 && line[position+1] != '$' || end < len(line) && line[end] == '$' {
			return -1
		}
		last, _ := utf8.DecodeLastRune(remainder[:index])
		next, _ := utf8.DecodeRune(line[end:])
		if unicode.IsSpace(last) || unicode.IsDigit(next) || currencyLike(remainder[:index]) {
			return -1
		}
		return position
	}
	return -1
}

func currencyLike(body []byte) bool {
	first, _ := utf8.DecodeRune(body)
	if !unicode.IsDigit(first) {
		return false
	}
	return bytes.IndexAny(body, "\\^_={}+*/<>−") < 0 && bytes.ContainsAny(body, " \t")
}

type displayParser struct{}

func (displayParser) Trigger() []byte                               { return []byte{'$', '\\'} }
func (displayParser) CanInterruptParagraph() bool                   { return true }
func (displayParser) CanAcceptIndentedLine() bool                   { return false }
func (displayParser) Close(ast.Node, text.Reader, gmparser.Context) {}

var displayMathEnvs = [...]string{"equation*", "equation", "align*", "align", "aligned", "gather*", "gather"}

func matchDisplayMathEnv(trimmed []byte) string {
	if !bytes.HasPrefix(trimmed, []byte(`\begin{`)) {
		return ""
	}
	for _, env := range displayMathEnvs {
		if bytes.HasPrefix(trimmed, []byte(`\begin{`+env+`}`)) {
			return env
		}
	}
	return ""
}

func scanMultilineDisplayClose(source []byte, from int, closeToken []byte, inDialect bool) (int, int, bool) {
	for position := from; position < len(source); {
		offset := bytes.IndexByte(source[position:], '\n')
		end := len(source)
		if offset >= 0 {
			end = position + offset
		}
		candidate := bytes.TrimSuffix(source[position:end], []byte("\r"))
		check := bytes.TrimRight(candidate, " \t")
		if inDialect {
			check = bytes.TrimSpace(candidate)
		}
		if bytes.Equal(check, closeToken) {
			return position, position + len(candidate), true
		}
		fence := bytes.TrimLeft(candidate, " \t")
		if !inDialect && len(candidate)-len(bytes.TrimLeft(candidate, " ")) >= 4 {
			position = end + 1
			continue
		}
		if bytes.HasPrefix(fence, []byte("```")) || bytes.HasPrefix(fence, []byte("~~~")) {
			break
		}
		position = end + 1
	}
	return 0, 0, false
}

func (displayParser) Open(parent ast.Node, reader text.Reader, ctx gmparser.Context) (ast.Node, gmparser.State) {
	line, span := reader.PeekLine()
	inDialect := parent.Kind().String() == "MarkStackDialectBlock"
	if parent.Kind() != ast.KindDocument && !inDialect {
		return nil, gmparser.NoChildren
	}
	if !inDialect && ctx.BlockOffset() != 0 {
		return nil, gmparser.NoChildren
	}
	if inDialect {
		if w, _ := util.IndentWidth(line, reader.LineOffset()); w > 3 {
			return nil, gmparser.NoChildren
		}
	}
	trimmed := bytes.TrimRight(line, " \t\r\n")
	if bytes.HasPrefix(line, []byte("$$")) {
		if len(trimmed) != 2 {
			if end := inlineClose(trimmed, 2, 2); end >= 0 && end+2 == len(trimmed) {
				return &Display{Start: span.Start, End: span.Start + len(bytes.TrimRight(line, "\r\n")), BodyStart: span.Start + 2, BodyEnd: span.Start + end, SingleLine: true}, gmparser.NoChildren
			}
			return nil, gmparser.NoChildren
		}
		if len(line) == 0 || line[len(line)-1] != '\n' {
			return nil, gmparser.NoChildren
		}
		if closePos, closeEnd, ok := scanMultilineDisplayClose(reader.Source(), span.Stop, []byte("$$"), inDialect); ok {
			return &Display{Start: span.Start, End: closeEnd, BodyStart: span.Stop, BodyEnd: closePos, closeStart: closePos}, gmparser.NoChildren
		}
		return nil, gmparser.NoChildren
	}
	if bytes.HasPrefix(line, []byte(`\[`)) {
		if len(trimmed) > 4 {
			if bytes.HasSuffix(trimmed, []byte(`\]`)) && !escaped(trimmed, len(trimmed)-2) &&
				len(bytes.TrimSpace(trimmed[2:len(trimmed)-2])) > 0 &&
				!bytes.Contains(trimmed, []byte("](")) && !bytes.Contains(trimmed, []byte("][")) {
				return &Display{
					Start:      span.Start,
					End:        span.Start + len(bytes.TrimRight(line, "\r\n")),
					BodyStart:  span.Start + 2,
					BodyEnd:    span.Start + len(trimmed) - 2,
					SingleLine: true,
				}, gmparser.NoChildren
			}
			return nil, gmparser.NoChildren
		}
		if bytes.Equal(trimmed, []byte(`\[`)) && len(line) > 0 && line[len(line)-1] == '\n' {
			if closePos, closeEnd, ok := scanMultilineDisplayClose(reader.Source(), span.Stop, []byte(`\]`), inDialect); ok {
				return &Display{Start: span.Start, End: closeEnd, BodyStart: span.Stop, BodyEnd: closePos, closeStart: closePos}, gmparser.NoChildren
			}
		}
		return nil, gmparser.NoChildren
	}
	if env := matchDisplayMathEnv(trimmed); env != "" {
		openTag := `\begin{` + env + `}`
		closeTag := `\end{` + env + `}`
		if bytes.HasSuffix(trimmed, []byte(closeTag)) && len(trimmed) > len(openTag)+len(closeTag) {
			lineEnd := span.Start + len(bytes.TrimRight(line, "\r\n"))
			return &Display{
				Start:      span.Start,
				End:        lineEnd,
				BodyStart:  span.Start,
				BodyEnd:    span.Start + len(trimmed),
				SingleLine: true,
			}, gmparser.NoChildren
		}
		if bytes.Equal(trimmed, []byte(openTag)) && len(line) > 0 && line[len(line)-1] == '\n' {
			if closePos, closeEnd, ok := scanMultilineDisplayClose(reader.Source(), span.Stop, []byte(closeTag), inDialect); ok {
				return &Display{
					Start:      span.Start,
					End:        closeEnd,
					BodyStart:  span.Start,
					BodyEnd:    closeEnd,
					closeStart: closePos,
				}, gmparser.NoChildren
			}
		}
	}
	return nil, gmparser.NoChildren
}

func (displayParser) Continue(node ast.Node, reader text.Reader, _ gmparser.Context) gmparser.State {
	display := node.(*Display)
	closeAt := display.BodyEnd
	if display.closeStart > 0 {
		closeAt = display.closeStart
	}
	_, span := reader.PeekLine()
	if display.SingleLine || span.Start > closeAt {
		return gmparser.Close
	}
	reader.AdvanceToEOL()
	if span.Start == closeAt {
		return gmparser.Close
	}
	return gmparser.Continue | gmparser.NoChildren
}

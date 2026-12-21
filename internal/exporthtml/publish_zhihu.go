package exporthtml

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func sanitizeForZhihu(node *htmlnode.Node) {
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == htmlnode.ElementNode {
			switch child.DataAtom {
			case atom.Style, atom.Script:
				node.RemoveChild(child)
				child = next
				continue
			case atom.H1:
				child.DataAtom = atom.H2
				child.Data = "h2"
			case atom.H4, atom.H5, atom.H6:
				child.DataAtom = atom.H3
				child.Data = "h3"
			case atom.Mark:
				child.DataAtom = atom.Strong
				child.Data = "strong"
			}
			if !zhihuAllowedTags[child.DataAtom] {
				// Sanitize descendants before promoting them out of this wrapper.
				sanitizeForZhihu(child)
				for gc := child.FirstChild; gc != nil; {
					gcNext := gc.NextSibling
					child.RemoveChild(gc)
					node.InsertBefore(gc, child)
					gc = gcNext
				}
				node.RemoveChild(child)
				child = next
				continue
			}
			// Keep only clean semantic attributes accepted by Zhihu.
			kept := child.Attr[:0]
			for _, a := range child.Attr {
				switch a.Key {
				case "href", "src", "alt", "title", "data-formula", "eeimg", "lang":
					kept = append(kept, a)
				case "style":
					if child.DataAtom == atom.Span && strings.Contains(a.Val, "0.12em") {
						kept = append(kept, a)
					}
				}
			}
			child.Attr = kept
		}
		sanitizeForZhihu(child)
		child = next
	}
}

type zhihuEquation struct {
	key      string
	raw      string
	cleanTex string
	block    bool
}

func (eq zhihuEquation) imgNode() *htmlnode.Node {
	altVal := eq.cleanTex
	if eq.block {
		altVal += `\\`
	}
	return &htmlnode.Node{
		Type:     htmlnode.ElementNode,
		DataAtom: atom.Img,
		Data:     "img",
		Attr: []htmlnode.Attribute{
			{Key: "eeimg", Val: "1"},
			{Key: "src", Val: "https://www.zhihu.com/equation?tex=" + url.QueryEscape(eq.cleanTex)},
			{Key: "alt", Val: altVal},
			{Key: "data-formula", Val: eq.cleanTex},
		},
	}
}

func protectZhihuMath(src []byte) ([]byte, map[string]zhihuEquation) {
	tokens := map[string]zhihuEquation{}
	counter := 0
	makeEquation := func(raw, tex string, block bool) string {
		counter++
		key := fmt.Sprintf("MARKSTACKZHIHUMATH%04dEND", counter)
		tokens[key] = zhihuEquation{
			key:      key,
			raw:      raw,
			cleanTex: strings.TrimSpace(tex),
			block:    block,
		}
		return key
	}

	transformed := transformMarkdownOutsideCode(string(src), func(prose string) string {
		return replaceZhihuMathInProse(prose, makeEquation)
	})
	return []byte(transformed), tokens
}

// expandZhihuMathDOM expands protected math tokens into parsed *htmlnode.Node
// <img> elements ONLY inside prose htmlnode.TextNodes (outside code/pre/script/style),
// while restoring literal raw "$...$" text if a token landed inside an element
// attribute (such as href, src, alt, or title) or code element.
func expandZhihuMathDOM(root *htmlnode.Node, tokens map[string]zhihuEquation) {
	if root == nil || len(tokens) == 0 {
		return
	}
	const prefix = "MARKSTACKZHIHUMATH"
	const tokLen = len("MARKSTACKZHIHUMATH0001END")

	restoreLiteral := func(s string) string {
		if !strings.Contains(s, prefix) {
			return s
		}
		var b strings.Builder
		b.Grow(len(s))
		for i := 0; i < len(s); {
			idx := strings.Index(s[i:], prefix)
			if idx < 0 {
				b.WriteString(s[i:])
				break
			}
			b.WriteString(s[i : i+idx])
			pos := i + idx
			if pos+tokLen <= len(s) {
				if eq, ok := tokens[s[pos:pos+tokLen]]; ok {
					b.WriteString(eq.raw)
					i = pos + tokLen
					continue
				}
			}
			b.WriteString(prefix)
			i = pos + len(prefix)
		}
		return b.String()
	}

	var walk func(n *htmlnode.Node, inCode bool)
	walk = func(n *htmlnode.Node, inCode bool) {
		if n.Type == htmlnode.ElementNode {
			for i := range n.Attr {
				if strings.Contains(n.Attr[i].Val, prefix) {
					n.Attr[i].Val = restoreLiteral(n.Attr[i].Val)
				}
			}
			switch n.DataAtom {
			case atom.Pre, atom.Code, atom.Script, atom.Style, atom.Svg:
				inCode = true
			}
		}
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type == htmlnode.TextNode && strings.Contains(c.Data, prefix) {
				if inCode {
					c.Data = restoreLiteral(c.Data)
				} else {
					expandZhihuTextNode(n, c, tokens)
				}
			} else if c.Type == htmlnode.ElementNode {
				walk(c, inCode)
			}
			c = next
		}
	}
	walk(root, false)
}

func expandZhihuTextNode(parent, textNode *htmlnode.Node, tokens map[string]zhihuEquation) {
	const prefix = "MARKSTACKZHIHUMATH"
	const tokLen = len("MARKSTACKZHIHUMATH0001END")
	s := textNode.Data
	changed := false
	i := 0
	last := 0
	for i < len(s) {
		idx := strings.Index(s[i:], prefix)
		if idx < 0 {
			break
		}
		pos := i + idx
		if pos+tokLen <= len(s) {
			if eq, ok := tokens[s[pos:pos+tokLen]]; ok {
				if pos > last {
					parent.InsertBefore(&htmlnode.Node{Type: htmlnode.TextNode, Data: s[last:pos]}, textNode)
				}
				parent.InsertBefore(eq.imgNode(), textNode)
				i = pos + tokLen
				last = i
				changed = true
				continue
			}
		}
		i = pos + len(prefix)
	}
	if !changed {
		return
	}
	if last < len(s) {
		textNode.Data = s[last:]
	} else {
		parent.RemoveChild(textNode)
	}
}

// transformMarkdownOutsideCode applies fn only to prose segments outside fenced
// code blocks (properly matching backtick vs tilde markers and fence lengths)
// and outside inline backtick code spans.
func transformMarkdownOutsideCode(src string, fn func(prose string) string) string {
	var out strings.Builder
	out.Grow(len(src))
	var chunk strings.Builder
	inFence := false
	var fenceChar byte
	fenceLen := 0

	flushChunk := func() {
		if chunk.Len() == 0 {
			return
		}
		s := chunk.String()
		chunk.Reset()
		proseStart := 0
		for i := 0; i < len(s); {
			if s[i] == '`' && !isEscapedBackslash(s, i) {
				tickRun := 0
				for i+tickRun < len(s) && s[i+tickRun] == '`' {
					tickRun++
				}
				closePos := findInlineCodeClose(s, i+tickRun, tickRun)
				if closePos >= 0 {
					if i > proseStart {
						out.WriteString(fn(s[proseStart:i]))
					}
					end := closePos + tickRun
					out.WriteString(s[i:end])
					i = end
					proseStart = end
					continue
				}
				i += tickRun
				continue
			}
			i++
		}
		if proseStart < len(s) {
			out.WriteString(fn(s[proseStart:]))
		}
	}

	for pos := 0; pos < len(src); {
		nl := strings.IndexByte(src[pos:], '\n')
		lineEnd := len(src)
		if nl >= 0 {
			lineEnd = pos + nl + 1
		}
		rawLine := src[pos:lineEnd]
		body := strings.TrimRight(rawLine, "\r\n")
		ch, run, rest, isFence := parseCodeFenceLine(body)
		if isFence {
			if !inFence && (ch == '~' || !strings.ContainsRune(rest, '`')) {
				flushChunk()
				inFence, fenceChar, fenceLen = true, ch, run
				out.WriteString(rawLine)
				pos = lineEnd
				continue
			}
			if inFence && ch == fenceChar && run >= fenceLen && strings.Trim(rest, " \t") == "" {
				inFence = false
				fenceChar, fenceLen = 0, 0
				out.WriteString(rawLine)
				pos = lineEnd
				continue
			}
		}
		if inFence {
			out.WriteString(rawLine)
		} else {
			chunk.WriteString(rawLine)
		}
		pos = lineEnd
	}
	flushChunk()
	return out.String()
}

func parseCodeFenceLine(line string) (ch byte, run int, rest string, ok bool) {
	indent := 0
	for indent < len(line) && indent < 3 && line[indent] == ' ' {
		indent++
	}
	if indent >= len(line) || (line[indent] != '`' && line[indent] != '~') {
		return 0, 0, "", false
	}
	ch = line[indent]
	for indent+run < len(line) && line[indent+run] == ch {
		run++
	}
	if run < 3 {
		return 0, 0, "", false
	}
	return ch, run, line[indent+run:], true
}

func findInlineCodeClose(s string, from, tickRun int) int {
	for j := from; j < len(s); {
		if s[j] == '\n' {
			// CommonMark inline code spans do not cross blank lines (paragraph breaks).
			k := j + 1
			for k < len(s) && (s[k] == ' ' || s[k] == '\t' || s[k] == '\r') {
				k++
			}
			if k < len(s) && s[k] == '\n' {
				return -1
			}
			j++
			continue
		}
		if s[j] == '`' {
			endRun := 0
			for j+endRun < len(s) && s[j+endRun] == '`' {
				endRun++
			}
			if endRun == tickRun {
				return j
			}
			j += endRun
			continue
		}
		j++
	}
	return -1
}

func isEscapedBackslash(s string, pos int) bool {
	count := 0
	for i := pos - 1; i >= 0 && s[i] == '\\'; i-- {
		count++
	}
	return count%2 == 1
}

func replaceZhihuMathInProse(prose string, makeEquation func(raw, tex string, block bool) string) string {
	if !strings.ContainsRune(prose, '$') {
		return prose
	}
	var out strings.Builder
	out.Grow(len(prose))
	for i := 0; i < len(prose); {
		if prose[i] != '$' || isEscapedBackslash(prose, i) {
			out.WriteByte(prose[i])
			i++
			continue
		}
		count := 0
		for i+count < len(prose) && prose[i+count] == '$' {
			count++
		}
		if count == 2 {
			closeIdx := -1
			for j := i + 2; j+1 < len(prose); j++ {
				if prose[j] == '$' && prose[j+1] == '$' && !isEscapedBackslash(prose, j) {
					if j+2 < len(prose) && prose[j+2] == '$' {
						for j < len(prose) && prose[j] == '$' {
							j++
						}
						j--
						continue
					}
					closeIdx = j
					break
				}
			}
			if closeIdx > i+2 && strings.TrimSpace(prose[i+2:closeIdx]) != "" {
				out.WriteByte('\n')
				out.WriteString(makeEquation(prose[i:closeIdx+2], prose[i+2:closeIdx], true))
				out.WriteByte('\n')
				i = closeIdx + 2
				continue
			}
			out.WriteString("$$")
			i += 2
			continue
		}
		if count > 2 {
			out.WriteString(prose[i : i+count])
			i += count
			continue
		}
		// Single-$ inline math (matching mathrender currency & boundary rules).
		if i+1 < len(prose) {
			first, _ := utf8.DecodeRuneInString(prose[i+1:])
			if !unicode.IsSpace(first) && first != '$' {
				matched := false
				for j := i + 1; j < len(prose) && prose[j] != '\n' && prose[j] != '\r'; j++ {
					if prose[j] != '$' || isEscapedBackslash(prose, j) {
						continue
					}
					if j+1 < len(prose) && prose[j+1] == '$' {
						break
					}
					body := prose[i+1 : j]
					last, _ := utf8.DecodeLastRuneInString(body)
					var next rune
					if j+1 < len(prose) {
						next, _ = utf8.DecodeRuneInString(prose[j+1:])
					}
					if body != "" && !unicode.IsSpace(last) && !unicode.IsDigit(next) && !isZhihuCurrencyLike(body) {
						out.WriteString(makeEquation(prose[i:j+1], body, false))
						i = j + 1
						matched = true
					}
					break
				}
				if matched {
					continue
				}
			}
		}
		out.WriteByte('$')
		i++
	}
	return out.String()
}

func isZhihuCurrencyLike(body string) bool {
	first, _ := utf8.DecodeRuneInString(body)
	if !unicode.IsDigit(first) {
		return false
	}
	if strings.ContainsAny(body, `\^_={}+*/<>−`) {
		return false
	}
	return strings.ContainsAny(body, " \t，。、；：！？（）「」")
}

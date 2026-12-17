package exporthtml

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/editorcore"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
)

// PublishPreset identifies a target publishing platform preset (plan M27-C).
type PublishPreset string

const (
	PublishWeChat  PublishPreset = "wechat"  // 公众号 (versioned ruleset wechat-2026-12)
	PublishZhihu   PublishPreset = "zhihu"   // 知乎编辑器
	PublishGeneric PublishPreset = "generic" // 通用富文本 (Medium / Substack / Notion / Email)
)

// PublishOptions controls platform-tailored clipboard HTML generation.
type PublishOptions struct {
	Preset           PublishPreset
	Theme            ClipboardTheme
	CJKVisualSpacing bool
	CodeLineNumbers  bool
	LoadImage        func(relative string) ([]byte, error)
	// UploadImage optionally uploads local images during WeChat publishing and returns a remote URL.
	UploadImage func(relative string, data []byte) (string, error)
}

// PublishResult holds the rendered clipboard HTML, plain fallback, and local image diagnostics.
type PublishResult struct {
	HTML               string
	PlainText          string
	LinkNotes          string
	LocalImagesPending []string
	UploadedCount      int
	PresetVersion      string
}

// wechatRasterizeVectors defines the single unified vector output policy shared
// by RenderPublishHTML (PublishWeChat) and RenderClipboardHTMLWithTheme (wechat-blue).
// WeChat Official Accounts strips data:image/png URIs on paste while preserving
// clean inline <svg> elements with inline attributes.
const wechatRasterizeVectors = false

// zhihuAllowedTags matches the HTML subset accepted cleanly by Zhihu's rich-text editor.
var zhihuAllowedTags = map[atom.Atom]bool{
	atom.Div: true, atom.P: true, atom.H2: true, atom.H3: true,
	atom.Blockquote: true, atom.Pre: true, atom.Code: true,
	atom.Ul: true, atom.Ol: true, atom.Li: true,
	atom.Strong: true, atom.Em: true, atom.Del: true, atom.U: true,
	atom.A: true, atom.Img: true,
	atom.Table: true, atom.Thead: true, atom.Tbody: true, atom.Tr: true, atom.Th: true, atom.Td: true,
	atom.Hr: true, atom.Br: true, atom.Sup: true, atom.Sub: true, atom.Span: true,
	atom.Figure: true, atom.Figcaption: true,
}

// RenderPublishHTML transforms Markdown into platform-ready clipboard HTML with
// zero modification to the underlying Markdown bytes.
func RenderPublishHTML(source []byte, opts PublishOptions) (PublishResult, error) {
	preset := opts.Preset
	if preset == "" {
		preset = PublishGeneric
	}
	res := PublishResult{PresetVersion: string(preset) + "-2026-12"}
	working := source

	// For Zhihu, preserve LaTeX formulas so Zhihu's equation engine renders them natively.
	var zhihuTokens map[string]zhihuEquation
	if preset == PublishZhihu {
		working, zhihuTokens = protectZhihuMath(working)
	}

	theme := opts.Theme
	if theme == "" {
		switch preset {
		case PublishWeChat:
			theme = ClipboardThemeWechatBlue
		default:
			theme = ClipboardThemeClassic
		}
	}

	fragment, vectors, err := markdownFragmentWithVectors(working)
	if err != nil {
		return PublishResult{}, err
	}
	var boundedLoad func(string) ([]byte, error)
	if opts.LoadImage != nil {
		boundedLoad = func(relative string) ([]byte, error) {
			data, loadErr := opts.LoadImage(relative)
			if loadErr != nil {
				return nil, loadErr
			}
			if len(data) > maxClipboardImageBytes {
				return nil, errors.New("clipboard image too large")
			}
			return data, nil
		}
	}

	parseCtx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(fragment), parseCtx)
	if err != nil {
		return PublishResult{}, err
	}
	preLangs := collectPreLanguages(nodes)
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	filter := &sanitizer{
		load:     boundedLoad,
		cache:    make(map[string]imageValue),
		limit:    maxClipboardTotalBytes,
		vectors:  vectors,
		pdf:      false,
		markdown: true,
		// Keep clean inline <svg> in WeChat/Zhihu/Generic: WeChat strips data:image/png URIs
		// on paste while preserving inline <svg> elements with inline attributes.
		rasterizeVectors:  wechatRasterizeVectors,
		allowRemoteImages: true,
	}
	if preset == PublishWeChat {
		filter.resolveImage = publishImageResolver(opts, &res)
	}
	for _, node := range nodes {
		if err := filter.append(clean, node); err != nil {
			return PublishResult{}, err
		}
	}

	headings := collectHTMLHeadings(clean)
	expandInlineHTMLTOC(clean, headings)
	highlightClipboardCodeBlocks(clean, theme, preLangs)
	// Skip line-number gutter spans for Zhihu: sanitizeForZhihu strips inline styles,
	// which would flatten the gutter into literal "1\n2\n3" lines above the code block.
	if opts.CodeLineNumbers && preset != PublishZhihu {
		prependPreLineNumbers(clean)
	}
	if preset == PublishZhihu && len(zhihuTokens) > 0 {
		expandZhihuMathDOM(clean, zhihuTokens)
	}
	if opts.CJKVisualSpacing {
		InjectCJKLatinMicroSpacing(clean)
	}

	switch preset {
	case PublishWeChat:
		applyClipboardInlineStyles(clean, theme, false)
		if notes := appendWeChatLinkFootnotes(clean); notes != nil {
			res.LinkNotes = extractClipboardPlainText(notes)
		}
		renameFootnoteHeadingToReference(clean)
		clean.Attr = appendOrReplaceAttr(clean.Attr, "style", clipboardRootStyle(theme))
		stripClassesAndStyleTags(clean)
	case PublishZhihu:
		sanitizeForZhihu(clean)
	default:
		applyClipboardInlineStyles(clean, theme, false)
		clean.Attr = appendOrReplaceAttr(clean.Attr, "style", clipboardRootStyle(theme))
	}

	var out bytes.Buffer
	if err := htmlnode.Render(&out, clean); err != nil {
		return PublishResult{}, err
	}
	if out.Len() > maxClipboardTotalBytes {
		return PublishResult{}, ErrTooLarge
	}
	htmlStr := strings.ReplaceAll(out.String(), "\x00", "")
	plain := extractClipboardPlainText(clean)
	if plain == "" {
		plain = strings.TrimSpace(strings.ReplaceAll(string(source), "\x00", ""))
	}
	res.HTML = htmlStr
	res.PlainText = plain
	return res, nil
}

func publishImageResolver(opts PublishOptions, result *PublishResult) func(string) string {
	resolved := make(map[string]string)
	return func(destination string) string {
		if isRemoteImageURL(destination) {
			return destination
		}
		if image, ok := resolved[destination]; ok {
			return image
		}
		data, local, err := markdownmedia.ReadLocalImage(destination, opts.LoadImage)
		if opts.LoadImage == nil {
			local = strings.TrimPrefix(destination, "./")
			if decoded, decodeErr := url.PathUnescape(local); decodeErr == nil {
				local = strings.TrimPrefix(decoded, "./")
			}
		}
		if !safeImagePath(local) {
			return destination
		}
		if opts.UploadImage != nil && err == nil && len(data) > 0 {
			if remote, err := opts.UploadImage(local, data); err == nil && isRemoteImageURL(remote) {
				result.UploadedCount++
				resolved[destination] = remote
				return remote
			}
		}
		result.LocalImagesPending = append(result.LocalImagesPending, local)
		resolved[destination] = local
		return local
	}
}

// Promote only complete image tags from parsed raw HTML. The normal image renderer
// and sanitizer still handle the destination and drop all other HTML attributes.
func promotePublishHTMLImages(parent ast.Node, source []byte) {
	safeImages := make(map[int]bool)
	for _, reference := range markdownmedia.ImageReferences(source) {
		if reference.HTML {
			safeImages[reference.Start] = true
		}
	}
	promoteHTMLImageNodes(parent, source, safeImages)
}

func promoteHTMLImageNodes(parent ast.Node, source []byte, safeImages map[int]bool) {
	for node := parent.FirstChild(); node != nil; {
		next := node.NextSibling()
		var raw string
		start := -1
		switch typed := node.(type) {
		case *ast.RawHTML:
			raw = string(typed.Segments.Value(source))
			if typed.Segments.Len() > 0 {
				start = typed.Segments.At(0).Start
			}
		case *ast.HTMLBlock:
			raw, start, _ = htmlBlockSourceAndSpan(typed, source)
		}
		if prefix := strings.IndexByte(raw, '<'); prefix > 0 {
			start += prefix
		}
		if image := parsePublishHTMLImage(raw); safeImages[start] && image != nil {
			var replacement ast.Node = image
			if node.Type() == ast.TypeBlock {
				paragraph := ast.NewParagraph()
				paragraph.AppendChild(paragraph, image)
				replacement = paragraph
			}
			parent.ReplaceChild(parent, node, replacement)
		} else {
			promoteHTMLImageNodes(node, source, safeImages)
		}
		node = next
	}
}

func parsePublishHTMLImage(raw string) *ast.Image {
	raw = strings.TrimSpace(raw)
	if len(raw) < 4 || !strings.EqualFold(raw[:4], "<img") {
		return nil
	}
	_, _, widthPx, widthPercent, align, safe := markdownsyntax.ParseHTMLImgBlock(raw)
	if !safe {
		return nil
	}
	parseCtx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(strings.NewReader(raw), parseCtx)
	if err != nil || len(nodes) != 1 || nodes[0].DataAtom != atom.Img {
		return nil
	}
	destination := strings.TrimSpace(attribute(nodes[0], "src"))
	if destination == "" {
		return nil
	}
	link := ast.NewLink()
	link.Destination = []byte(html.EscapeString(destination))
	link.Title = []byte(attribute(nodes[0], "title"))
	alt := ast.NewString([]byte(attribute(nodes[0], "alt")))
	alt.SetRaw(true)
	link.AppendChild(link, alt)
	image := ast.NewImage(link)
	if widthPx > 0 {
		image.SetAttributeString("width", []byte(fmt.Sprint(widthPx)))
	} else if widthPercent > 0 {
		image.SetAttributeString("width", []byte(fmt.Sprintf("%d%%", widthPercent)))
	}
	if align != "" {
		image.SetAttributeString("align", []byte(align))
	}
	return image
}

// stripClassesAndStyleTags guarantees zero `class` attributes and zero `<style>` elements
// for WeChat Official Accounts editor compatibility.
func stripClassesAndStyleTags(node *htmlnode.Node) {
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == htmlnode.ElementNode && child.DataAtom == atom.Style {
			node.RemoveChild(child)
			child = next
			continue
		}
		if child.Type == htmlnode.ElementNode && len(child.Attr) > 0 {
			kept := child.Attr[:0]
			for _, a := range child.Attr {
				if strings.EqualFold(a.Key, "class") {
					continue
				}
				kept = append(kept, a)
			}
			child.Attr = kept
		}
		stripClassesAndStyleTags(child)
		child = next
	}
	if node.Type == htmlnode.ElementNode && len(node.Attr) > 0 {
		kept := node.Attr[:0]
		for _, a := range node.Attr {
			if strings.EqualFold(a.Key, "class") {
				continue
			}
			kept = append(kept, a)
		}
		node.Attr = kept
	}
}

func renameFootnoteHeadingToReference(root *htmlnode.Node) {
	var walk func(*htmlnode.Node)
	walk = func(n *htmlnode.Node) {
		if n.Type == htmlnode.ElementNode && n.DataAtom == atom.Div {
			isFoot := false
			for _, a := range n.Attr {
				if a.Key == "class" && strings.Contains(a.Val, "footnotes") {
					isFoot = true
					break
				}
			}
			if isFoot {
				title := &htmlnode.Node{
					Type:     htmlnode.ElementNode,
					DataAtom: atom.P,
					Data:     "p",
					Attr:     []htmlnode.Attribute{{Key: "style", Val: "font-weight:600;font-size:14px;color:#57606a;margin:18px 0 6px;"}},
				}
				title.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "参考"})
				n.InsertBefore(title, n.FirstChild)
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
}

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

func prependPreLineNumbers(root *htmlnode.Node) {
	var walk func(*htmlnode.Node)
	walk = func(n *htmlnode.Node) {
		if n.Type == htmlnode.ElementNode && n.DataAtom == atom.Pre {
			raw := extractClipboardPlainText(n)
			lineCount := strings.Count(strings.TrimRight(raw, "\n"), "\n") + 1
			if lineCount > 0 {
				var nums strings.Builder
				for i := 1; i <= lineCount; i++ {
					fmt.Fprintf(&nums, "%2d\n", i)
				}
				gutter := &htmlnode.Node{
					Type:     htmlnode.ElementNode,
					DataAtom: atom.Span,
					Data:     "span",
					Attr:     []htmlnode.Attribute{{Key: "style", Val: "user-select:none;opacity:0.45;margin-right:12px;display:inline-block;text-align:right;"}},
				}
				gutter.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: strings.TrimRight(nums.String(), "\n")})
				n.InsertBefore(gutter, n.FirstChild)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
}

// InjectCJKLatinMicroSpacing inserts non-intrusive 0.12em visual spacing spans at
// adjacent CJK <-> Latin/digit boundaries outside code/pre/style/script/svg blocks,
// matching canvas CJKVisualSpacing (plan M27-B).
func InjectCJKLatinMicroSpacing(root *htmlnode.Node) {
	var walk func(*htmlnode.Node)
	walk = func(n *htmlnode.Node) {
		if n.Type == htmlnode.ElementNode {
			switch n.DataAtom {
			case atom.Pre, atom.Code, atom.Style, atom.Script, atom.Svg:
				return
			}
		}
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type == htmlnode.TextNode && c.Data != "" {
				injectSpacingInTextNode(n, c)
			} else if c.Type == htmlnode.ElementNode {
				walk(c)
			}
			c = next
		}
	}
	walk(root)
}

func injectSpacingInTextNode(parent, textNode *htmlnode.Node) {
	s := textNode.Data
	var splits []int
	var prev rune
	for idx, r := range s {
		if prev != 0 && editorcore.NeedsCJKLatinGap(prev, r) {
			splits = append(splits, idx)
		}
		prev = r
	}
	if len(splits) == 0 {
		return
	}
	last := 0
	for _, pos := range splits {
		if pos > last && utf8.ValidString(s[last:pos]) {
			parent.InsertBefore(&htmlnode.Node{Type: htmlnode.TextNode, Data: s[last:pos]}, textNode)
		}
		gap := &htmlnode.Node{
			Type:     htmlnode.ElementNode,
			DataAtom: atom.Span,
			Data:     "span",
			Attr:     []htmlnode.Attribute{{Key: "style", Val: "display:inline-block;width:0.12em;"}},
		}
		parent.InsertBefore(gap, textNode)
		last = pos
	}
	if last < len(s) {
		textNode.Data = s[last:]
	} else {
		parent.RemoveChild(textNode)
	}
}

func cjkTypographyCSS(punctCompression string) string {
	// Per W3C CSS Text Module Level 4:
	//   space-all  -> full-width punctuation (disable compression)
	//   trim-start -> trim full-width opening punctuation at line start
	//   normal     -> default full-width edge & adjacent-pair compression
	switch punctCompression {
	case "off":
		return "\nhtml{line-break:strict;text-spacing-trim:space-all}\n"
	case "edges":
		return "\nhtml{line-break:strict;text-spacing-trim:trim-start}\n"
	default:
		return "\nhtml{line-break:strict;text-spacing-trim:normal;hanging-punctuation:allow-end}\n"
	}
}

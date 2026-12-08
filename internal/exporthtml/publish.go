package exporthtml

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/editorcore"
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
	LocalImagesPending []string
	UploadedCount      int
	PresetVersion      string
}

// wechatRasterizeVectors defines the single unified vector output policy shared
// by RenderPublishHTML (PublishWeChat) and RenderClipboardHTMLWithTheme (wechat-blue).
// WeChat Official Accounts strips data:image/png URIs on paste while preserving
// clean inline <svg> elements with inline attributes.
const wechatRasterizeVectors = false

var mdImageRe = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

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

	// Track / upload local images for WeChat (WeChat strips data: & file: relative paths).
	// Expand ![[...]] wiki embeds first and skip fenced/inline code blocks so example
	// Markdown inside code is never reported as a pending local image.
	if preset == PublishWeChat {
		working = normalizeWikiSyntaxForExport(working)
		var pending []string
		seenPending := map[string]bool{}
		replaced := transformMarkdownOutsideCode(string(working), func(prose string) string {
			return mdImageRe.ReplaceAllStringFunc(prose, func(m string) string {
				parts := mdImageRe.FindStringSubmatch(m)
				if len(parts) < 3 {
					return m
				}
				alt, target := parts[1], parts[2]
				low := strings.ToLower(strings.TrimSpace(target))
				if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "data:") {
					return m
				}
				if opts.UploadImage != nil && opts.LoadImage != nil {
					if raw, err := opts.LoadImage(target); err == nil && len(raw) > 0 {
						if remote, upErr := opts.UploadImage(target, raw); upErr == nil && (strings.HasPrefix(remote, "https://") || strings.HasPrefix(remote, "http://")) {
							res.UploadedCount++
							return fmt.Sprintf("![%s](%s)", alt, remote)
						}
					}
				}
				if !seenPending[target] {
					seenPending[target] = true
					pending = append(pending, target)
				}
				return m
			})
		})
		working = []byte(replaced)
		res.LocalImagesPending = pending
	}

	// For Zhihu, preserve LaTeX formulas so Zhihu's equation engine renders them natively.
	var zhihuTokens map[string]string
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

	fragment, vectors, err := MarkdownFragmentWithVectors(working)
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
	if opts.CJKVisualSpacing {
		InjectCJKLatinMicroSpacing(clean)
	}

	switch preset {
	case PublishWeChat:
		applyClipboardInlineStyles(clean, theme, false)
		appendWeChatLinkFootnotes(clean)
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
	if preset == PublishZhihu && len(zhihuTokens) > 0 {
		for tok, imgHTML := range zhihuTokens {
			htmlStr = strings.ReplaceAll(htmlStr, tok, imgHTML)
		}
	}
	plain := extractClipboardPlainText(clean)
	if plain == "" {
		plain = strings.TrimSpace(strings.ReplaceAll(string(source), "\x00", ""))
	}
	res.HTML = htmlStr
	res.PlainText = plain
	return res, nil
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
				// Unwrap unsupported element while preserving its child text/nodes.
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

func protectZhihuMath(src []byte) ([]byte, map[string]string) {
	tokens := map[string]string{}
	counter := 0
	makeEquation := func(tex string, block bool) string {
		counter++
		key := fmt.Sprintf("MARKSTACKZHIHUMATH%04dEND", counter)
		cleanTex := strings.TrimSpace(tex)
		enc := url.QueryEscape(cleanTex)
		if block {
			tokens[key] = fmt.Sprintf(`<img eeimg="1" src="https://www.zhihu.com/equation?tex=%s" alt="%s\\" data-formula="%s">`, enc, htmlEscapeAttr(cleanTex), htmlEscapeAttr(cleanTex))
		} else {
			tokens[key] = fmt.Sprintf(`<img eeimg="1" src="https://www.zhihu.com/equation?tex=%s" alt="%s" data-formula="%s">`, enc, htmlEscapeAttr(cleanTex), htmlEscapeAttr(cleanTex))
		}
		return key
	}

	transformed := transformMarkdownOutsideCode(string(src), func(prose string) string {
		return replaceZhihuMathInProse(prose, makeEquation)
	})
	return []byte(transformed), tokens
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

func replaceZhihuMathInProse(prose string, makeEquation func(tex string, block bool) string) string {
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
				out.WriteString(makeEquation(prose[i+2:closeIdx], true))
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
						out.WriteString(makeEquation(body, false))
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

func htmlEscapeAttr(s string) string {
	r := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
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

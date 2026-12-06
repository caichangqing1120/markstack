package exporthtml

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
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

var (
	inlineMathRe  = regexp.MustCompile(`\$([^$\n]+?)\$`)
	displayMathRe = regexp.MustCompile(`(?s)\$\$\s*\n?(.*?)\n?\s*\$\$`)
	mdImageRe     = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
)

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
	if preset == PublishWeChat {
		var pending []string
		seenPending := map[string]bool{}
		working = mdImageRe.ReplaceAllFunc(working, func(m []byte) []byte {
			parts := mdImageRe.FindSubmatch(m)
			if len(parts) < 3 {
				return m
			}
			alt, target := string(parts[1]), string(parts[2])
			low := strings.ToLower(strings.TrimSpace(target))
			if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "data:") {
				return m
			}
			if opts.UploadImage != nil && opts.LoadImage != nil {
				if raw, err := opts.LoadImage(target); err == nil && len(raw) > 0 {
					if remote, upErr := opts.UploadImage(target, raw); upErr == nil && (strings.HasPrefix(remote, "https://") || strings.HasPrefix(remote, "http://")) {
						res.UploadedCount++
						return []byte(fmt.Sprintf("![%s](%s)", alt, remote))
					}
				}
			}
			if !seenPending[target] {
				seenPending[target] = true
				pending = append(pending, target)
			}
			return m
		})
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
		rasterizeVectors:  false,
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
	if opts.CodeLineNumbers {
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

	// Split out fenced code blocks so $ inside code is untouched.
	lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	var out strings.Builder
	var prose strings.Builder
	inFence := false
	flushProse := func() {
		if prose.Len() == 0 {
			return
		}
		s := prose.String()
		prose.Reset()
		s = displayMathRe.ReplaceAllStringFunc(s, func(m string) string {
			sub := displayMathRe.FindStringSubmatch(m)
			if len(sub) < 2 {
				return m
			}
			return "\n" + makeEquation(sub[1], true) + "\n"
		})
		s = inlineMathRe.ReplaceAllStringFunc(s, func(m string) string {
			sub := inlineMathRe.FindStringSubmatch(m)
			if len(sub) < 2 || strings.HasPrefix(sub[1], " ") || strings.HasSuffix(sub[1], " ") {
				return m
			}
			return makeEquation(sub[1], false)
		})
		out.WriteString(s)
	}
	for i, line := range lines {
		tr := strings.TrimSpace(line)
		if strings.HasPrefix(tr, "```") || strings.HasPrefix(tr, "~~~") {
			if !inFence {
				flushProse()
				inFence = true
			} else {
				inFence = false
			}
			out.WriteString(line)
			if i+1 < len(lines) {
				out.WriteByte('\n')
			}
			continue
		}
		if inFence {
			out.WriteString(line)
			if i+1 < len(lines) {
				out.WriteByte('\n')
			}
			continue
		}
		prose.WriteString(line)
		if i+1 < len(lines) {
			prose.WriteByte('\n')
		}
	}
	flushProse()
	return []byte(out.String()), tokens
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
	switch punctCompression {
	case "off":
		return "\nhtml{line-break:strict;text-spacing-trim:normal}\n"
	case "edges":
		return "\nhtml{line-break:strict;text-spacing-trim:trim-start;font-variant-east-asian:proportional-width}\n"
	default:
		return "\nhtml{line-break:strict;text-spacing-trim:space-all;hanging-punctuation:allow-end}\n"
	}
}

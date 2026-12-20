package exporthtml

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	mdtext "github.com/yuin/goldmark/text"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
)

var ErrTooLarge = errors.New("HTML export is too large")

const maxImageBytes = 8 << 20

const documentStyle = `
html{color:#293238;background:#fff;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;font-size:16px;line-height:1.65;scroll-behavior:smooth}
body{max-width:840px;margin:48px auto;padding:0 28px;overflow-wrap:anywhere}
.markstack-anchor{display:block;position:relative;top:-20px;visibility:hidden}
.markstack-outline{margin:0 0 28px;border:1px solid #e5e8eb;border-radius:10px;background:#faf9f6;padding:12px 16px}
.markstack-outline summary,.markstack-outline strong{font-weight:600;font-size:14px;color:inherit;list-style:none;user-select:none}
.markstack-outline summary{cursor:pointer}
.markstack-outline summary::-webkit-details-marker{display:none}
.markstack-outline summary::before{content:"▸ ";color:#76828a;font-size:12px}
.markstack-outline details[open]>summary::before{content:"▾ "}
.markstack-toc-inline{margin:0 0 24px;border:1px solid #e5e8eb;border-radius:10px;background:#faf9f6;padding:14px 18px}
.markstack-toc-title{font-weight:600;font-size:14px;color:#293238;margin:0 0 8px;padding-bottom:6px;border-bottom:1px solid #e5e8eb}
.markstack-toc-list{display:flex;flex-direction:column;gap:3px;margin-top:8px}
.markstack-toc-link{display:block;color:#4a5860;text-decoration:none;font-size:13.5px;line-height:1.45;padding:2px 6px;border-radius:5px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.markstack-toc-link:hover{color:#1f2933;background:#eef1f3}
.markstack-toc-link.level-2{padding-left:16px}.markstack-toc-link.level-3{padding-left:28px}.markstack-toc-link.level-4{padding-left:40px}.markstack-toc-link.level-5{padding-left:52px}.markstack-toc-link.level-6{padding-left:64px}
.markstack-outline nav{scroll-target-group:auto;max-height:50vh;overflow-y:auto;overscroll-behavior:contain}
.markstack-outline .markstack-toc-link{color:inherit;flex-shrink:0}
.markstack-outline .markstack-toc-link:hover{background:color-mix(in srgb,currentColor 8%,transparent)}
.markstack-outline a:target-current{font-weight:600;background:color-mix(in srgb,currentColor 12%,transparent);box-shadow:inset 3px 0 currentColor;scroll-snap-align:center}
.markstack-top{display:block;width:max-content;margin:24px auto 0;font-size:14px}
@media(max-width:1199.98px){.markstack-outline strong,.markstack-outline details:not([open])+nav{display:none}}
@media(min-width:1200px){
body.has-outline{max-width:840px;padding-left:280px;padding-right:40px}
.markstack-outline{position:fixed;top:40px;left:max(20px,calc(50% - 570px));width:230px;margin:0;padding:14px 12px}
.markstack-outline details{display:none}
.markstack-outline nav{max-height:calc(100vh - 160px)}
.markstack-outline nav:not(:hover):not(:focus-within){scroll-snap-type:y mandatory}
.markstack-top{position:fixed;left:max(20px,calc(50% - 570px));bottom:20px}
}
@media(prefers-reduced-motion:reduce){html{scroll-behavior:auto}}
@media print{.markstack-top{display:none}}
h1,h2,h3,h4,h5,h6{line-height:1.3;margin:1.3em 0 .5em}
.markstack-centered-heading{text-align:center}
h1{font-size:2em;border-bottom:1px solid #dce2e6;padding-bottom:.25em}h2{font-size:1.5em;border-bottom:1px solid #e5e9ec;padding-bottom:.2em}
p,ul,ol,blockquote,pre,table{margin:0 0 1em}blockquote{border-left:3px solid #76a2b6;margin-left:0;padding-left:16px;color:#58646a}
pre{background:#f3f5f6;padding:16px;overflow-x:auto}code{font-family:ui-monospace,SFMono-Regular,monospace}p code,li code{background:#f3f5f6;padding:1px 3px}
table{border-collapse:collapse;width:100%}th,td{border:1px solid #dce2e6;padding:7px 10px;text-align:left}th{background:#f3f5f6}
img{display:block;max-width:100%;height:auto;margin:12px 0}.missing-image,.unsupported{color:#657179}.unsupported pre{white-space:pre-wrap}
a{color:#20779a}del{color:#69747a}
mark{background:#ffebaa;color:inherit;border-radius:.2em;padding:0 .12em}u{text-underline-offset:.14em}sub,sup{font-size:.78em;line-height:0}
kbd{display:inline-block;padding:1px 5px;font-family:ui-monospace,SFMono-Regular,monospace;font-size:.86em;line-height:1.3;color:#293238;background:#f3f5f6;border:1px solid #cbd3d8;border-bottom-width:2px;border-radius:4px}
main details{margin:0 0 1em;padding:8px 14px;border:1px solid #dce2e6;border-radius:8px;background:#fafbfc}
main details>summary{cursor:pointer;font-weight:600;margin:-2px 0;user-select:none}
main details[open]>summary{margin-bottom:8px}
.callout{border-left:4px solid var(--accent);border-radius:8px;background:var(--tint);padding:10px 16px;margin:0 0 1em}
.callout-title{color:var(--accent);margin:0 0 .4em}.callout>:last-child{margin-bottom:0}
.callout-note{--accent:#1e5fa6;--tint:#eff6ff}.callout-tip{--accent:#1a7344;--tint:#ecf8f0}
.callout-important{--accent:#7142a4;--tint:#f6f0ff}.callout-warning{--accent:#8e580a;--tint:#fff6e7}
.callout-caution{--accent:#ae3037;--tint:#fff0f0}
.footnotes{margin-top:2em;font-size:.9em;color:#58646a}.footnote-ref,.footnote-backref{text-decoration:none;font-weight:600}
.markstack-vector-block{display:block;max-width:100%;height:auto;margin:0 auto 1em}.markstack-vector-inline{max-width:100%}
@media print{body,body.has-outline{max-width:none;margin:0;padding:0}.markstack-outline{display:none}a{color:inherit}pre,blockquote,table,img{break-inside:avoid}}
@media(max-width:700px){body{margin:24px auto;padding:0 18px}}
`

var allowedTags = map[string]atom.Atom{
	"p": atom.P, "h1": atom.H1, "h2": atom.H2, "h3": atom.H3, "h4": atom.H4, "h5": atom.H5, "h6": atom.H6,
	"ul": atom.Ul, "ol": atom.Ol, "li": atom.Li, "blockquote": atom.Blockquote,
	"pre": atom.Pre, "code": atom.Code, "strong": atom.Strong, "em": atom.Em, "del": atom.Del,
	"a": atom.A, "table": atom.Table, "thead": atom.Thead, "tbody": atom.Tbody,
	"tr": atom.Tr, "th": atom.Th, "td": atom.Td, "hr": atom.Hr, "br": atom.Br,
	"u": atom.U, "mark": atom.Mark, "sub": atom.Sub, "sup": atom.Sup, "div": atom.Div, "span": atom.Span,
	"kbd": atom.Kbd, "details": atom.Details, "summary": atom.Summary,
}

type imageValue struct {
	uri   string
	ok    bool
	width int
}

type sanitizer struct {
	load              func(string) ([]byte, error)
	resolveImage      func(string) string
	cache             map[string]imageValue
	unsupported       []string
	limit             int
	used              int
	vectors           []Vector
	pdf, markdown     bool
	rasterizeVectors  bool
	allowRemoteImages bool
}

type Options struct {
	Template         PageTemplate
	BodyFont         string
	CJKVisualSpacing bool
	PunctCompression string // "", "all", "edges", "off"
	Language         string // "", "zh", "en"
	Theme            *ThemeSnapshot
	BodyFontFamily   string // explicit opt-in; never the application's UI font
	CodeFontFamily   string
}

func RenderMarkdown(source []byte, loadImage func(string) ([]byte, error)) ([]byte, error) {
	return renderMarkdown(source, loadImage, 32<<20)
}

func RenderMarkdownWithOptions(source []byte, loadImage func(string) ([]byte, error), opts Options) ([]byte, error) {
	return renderMarkdown(source, loadImage, 32<<20, opts)
}

func MarkdownForPDF(source []byte, loadImage func(string) ([]byte, error)) ([]byte, []Vector, error) {
	return MarkdownForPDFWithSources(source, loadImage, nil)
}

// MarkdownForPDFWithSources records source locations in the same parse that
// produces the PDF input. Generated content has no editable source location.
func MarkdownForPDFWithSources(source []byte, loadImage func(string) ([]byte, error), blocks *[]PDFBlock) ([]byte, []Vector, error) {
	return renderMarkdownDocument(source, loadImage, 32<<20, true, true, blocks)
}

// MarkdownForPDFSourcesOnly collects vector source metadata without laying out
// intermediate scenes so the PDF renderer lays out each vector once with
// embedded font metrics.
func MarkdownForPDFSourcesOnly(source []byte, loadImage func(string) ([]byte, error), blocks *[]PDFBlock) ([]byte, []Vector, error) {
	return renderMarkdownDocument(source, loadImage, 32<<20, true, false, blocks)
}

func RenderRichHTML(source []byte, loadImage func(string) ([]byte, error)) ([]byte, error) {
	return RenderRichHTMLWithOptions(source, loadImage, Options{})
}

func RenderRichHTMLWithOptions(source []byte, loadImage func(string) ([]byte, error), opts Options) ([]byte, error) {
	if !utf8.Valid(source) {
		return nil, errors.New("HTML export requires UTF-8")
	}
	if len(source) > 16<<20 {
		return nil, ErrTooLarge
	}
	return renderFragment(bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf}), nil, loadImage, 32<<20, nil, false, false, opts)
}

func renderMarkdown(source []byte, loadImage func(string) ([]byte, error), limit int, opts ...Options) ([]byte, error) {
	output, _, err := renderMarkdownDocument(source, loadImage, limit, false, true, nil, opts...)
	return output, err
}

func renderMarkdownDocument(source []byte, loadImage func(string) ([]byte, error), limit int, pdf, layoutVectors bool, blocks *[]PDFBlock, opts ...Options) ([]byte, []Vector, error) {
	if !utf8.Valid(source) {
		return nil, nil, errors.New("HTML export requires UTF-8")
	}
	if len(source) > 16<<20 || limit < 1 {
		return nil, nil, ErrTooLarge
	}
	originalSize := len(source)
	source = bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf})
	source = markdownsyntax.StripMetadata(source)
	body := source
	source = normalizeWikiSyntaxForExport(source)
	source, root := parseCenteredHeadings(source, markdownParser.Parser())
	markPDFContents(root, source)
	promoteSafeDetailsBlocks(root, source)
	promotePublishHTMLImages(root, source)
	if blocks != nil {
		*blocks = pdfSourceBlocks(root, source, body, originalSize-len(body))
	}
	raw := rawHTML(root, source)
	vectors, err := collectVectorsMode(root, source, limit, layoutVectors)
	if err != nil {
		return nil, nil, err
	}
	var fragment bytes.Buffer
	if err := markdownParser.Renderer().Render(&fragment, source, root); err != nil {
		return nil, nil, err
	}
	output, err := renderFragment(fragment.Bytes(), raw, loadImage, limit, vectors, pdf, true, opts...)
	return output, vectors, err
}

func parseCenteredHeadings(source []byte, markdownParser parser.Parser) ([]byte, ast.Node) {
	root := markdownParser.Parse(mdtext.NewReader(source))
	if bytes.Contains(source, []byte(markdownsyntax.CenterHeadingMarker)) {
		var masked []byte
		centered := make(map[int]bool)
		_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
			if !entering {
				return ast.WalkContinue, nil
			}
			heading, ok := node.(*ast.Heading)
			if !ok || heading.Lines().Len() != 1 {
				return ast.WalkContinue, nil
			}
			line := heading.Lines().At(0)
			start, end, found := markdownsyntax.CenterHeadingMarkerRange(source, line.Start, line.Stop)
			if found {
				centered[line.Start] = true
				if masked == nil {
					masked = bytes.Clone(source)
				}
				for offset := start; offset < end; offset++ {
					masked[offset] = ' '
				}
			}
			return ast.WalkContinue, nil
		})
		if masked != nil {
			source = masked
			root = markdownParser.Parse(mdtext.NewReader(source))
			_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
				if heading, ok := node.(*ast.Heading); entering && ok && heading.Lines().Len() == 1 && centered[heading.Lines().At(0).Start] {
					heading.SetAttributeString("class", []byte("markstack-centered-heading"))
				}
				return ast.WalkContinue, nil
			})
		}
	}
	return source, root
}

func renderFragment(fragment []byte, raw []string, loadImage func(string) ([]byte, error), limit int, vectors []Vector, pdf, markdown bool, opts ...Options) ([]byte, error) {
	context := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(fragment), context)
	if err != nil {
		return nil, err
	}
	preLangs := collectPreLanguages(nodes)
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	filter := &sanitizer{load: loadImage, cache: make(map[string]imageValue), limit: limit, vectors: vectors, pdf: pdf, markdown: markdown}
	for _, node := range nodes {
		if err := filter.append(clean, node); err != nil {
			return nil, err
		}
	}
	if pdf && markdown {
		NormalizePublicationFootnoteBacklinks(clean)
	}
	raw = append(raw, filter.unsupported...)
	var headings []htmlHeading
	if !pdf {
		headings = collectHTMLHeadings(clean)
		expandInlineHTMLTOC(clean, headings)
		highlightHTMLCodeBlocks(clean, preLangs)
		if len(opts) > 0 && opts[0].CJKVisualSpacing {
			InjectCJKLatinMicroSpacing(clean)
		}
	}
	title := extractHTMLTitle(headings)
	var templateCSS string
	if !pdf && len(opts) > 0 && opts[0].Template != (PageTemplate{}) {
		clean, templateCSS, err = opts[0].Template.apply(clean, title)
		if err != nil {
			return nil, err
		}
	}
	htmlLang := "zh-CN"
	if len(opts) > 0 && opts[0].Language == "en" {
		htmlLang = "en"
	}
	var output bytes.Buffer
	output.WriteString(`<!doctype html><html lang="` + htmlLang + `"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`)
	output.WriteString(html.EscapeString(title))
	output.WriteString(`</title><style>`)
	output.WriteString(documentStyle)
	if len(opts) == 0 || opts[0].Theme == nil {
		output.WriteString(darkDocumentStyle)
		output.WriteString(darkTokenCSSVars())
	} else {
		output.WriteString(opts[0].Theme.css())
	}
	if len(opts) > 0 {
		output.WriteString(bodyFontCSSOverride(opts[0].BodyFont))
		output.WriteString(explicitFontCSS(opts[0].BodyFontFamily, opts[0].CodeFontFamily))
		output.WriteString(cjkTypographyCSS(opts[0].PunctCompression))
	} else {
		output.WriteString(cjkTypographyCSS("all"))
	}
	output.WriteString(templateCSS)
	output.WriteString(printPaperCSS)
	if !pdf && len(headings) > 0 {
		output.WriteString(`</style></head><body class="has-outline">`)
		writeHTMLOutlineSidebar(&output, headings, htmlLang)
		output.WriteString(`<main>`)
	} else {
		output.WriteString(`</style></head><body><main>`)
	}
	if output.Len() > limit {
		return nil, ErrTooLarge
	}
	for child := clean.FirstChild; child != nil; child = child.NextSibling {
		if err := htmlnode.Render(&output, child); err != nil {
			return nil, err
		}
		if output.Len() > limit {
			return nil, ErrTooLarge
		}
	}
	output.WriteString(`</main>`)
	if len(raw) > 0 {
		output.WriteString(`<section class="unsupported"><h2>原始 HTML（未执行）</h2><pre>`)
		output.WriteString(html.EscapeString(strings.Join(raw, "\n")))
		output.WriteString(`</pre></section>`)
	}
	if !pdf && len(headings) > 0 {
		top := "返回顶部"
		if htmlLang == "en" {
			top = "Back to top"
		}
		fmt.Fprintf(&output, `<a class="markstack-top" href="#top">%s</a>`, top)
	}
	output.WriteString(`</body></html>`)
	if output.Len() > limit {
		return nil, ErrTooLarge
	}
	return output.Bytes(), nil
}

func bodyFontCSSOverride(bodyFont string) string {
	switch bodyFont {
	case "serif":
		return "\nhtml{font-family:'Songti SC','STSong','Source Han Serif SC','Noto Serif CJK SC','Noto Serif SC',Charter,Georgia,'Times New Roman',serif;line-height:1.8}\n"
	case "mono":
		return "\nhtml{font-family:ui-monospace,SFMono-Regular,'JetBrains Mono',Menlo,Consolas,'PingFang SC','Microsoft YaHei',monospace}\n"
	default:
		return ""
	}
}

func (filter *sanitizer) append(parent, source *htmlnode.Node) error {
	if source.Type == htmlnode.TextNode {
		parent.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: source.Data})
		return nil
	}
	if source.Type != htmlnode.ElementNode {
		return nil
	}
	tag := strings.ToLower(source.Data)
	if (filter.pdf || filter.markdown) && tag == "markstack-toc" {
		parent.AppendChild(&htmlnode.Node{Type: htmlnode.ElementNode, Data: tag})
		return nil
	}
	if tag == "markstack-vector" && len(filter.vectors) > 0 {
		index, err := strconv.Atoi(attribute(source, "data-index"))
		if err == nil && index >= 0 && index < len(filter.vectors) {
			return filter.vector(parent, index)
		}
	}
	if tag == "script" || tag == "style" || tag == "iframe" || tag == "object" || tag == "form" || tag == "svg" || tag == "math" {
		filter.recordUnsupported(source)
		return nil
	}
	if tag == "img" {
		alt, destination := attribute(source, "alt"), attribute(source, "src")
		if filter.resolveImage != nil {
			destination = filter.resolveImage(destination)
		}
		image := filter.image(destination)
		if !image.ok {
			fallback := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Span, Data: "span", Attr: []htmlnode.Attribute{{Key: "class", Val: "missing-image"}}}
			fallback.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "[图片不可用: " + alt + "]"})
			parent.AppendChild(fallback)
			return nil
		}
		clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Img, Data: "img", Attr: []htmlnode.Attribute{{Key: "src", Val: image.uri}, {Key: "alt", Val: alt}}}
		appendImageAttributes(clean, source, image.width)
		parent.AppendChild(clean)
		return nil
	}
	if tag == "input" && attribute(source, "type") == "checkbox" {
		glyph := "☐ "
		for _, entry := range source.Attr {
			if entry.Key == "checked" {
				glyph = "☑ "
			}
		}
		parent.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: glyph})
		return nil
	}
	kind, ok := allowedTags[tag]
	if !filter.markdown {
		switch kind {
		case atom.U, atom.Mark, atom.Sub, atom.Sup, atom.Div:
			ok = false
		case atom.Span:
			ok = sanitizeSpanStyle(attribute(source, "style")) != ""
		}
	}
	if !ok {
		filter.recordUnsupported(source)
		for child := source.FirstChild; child != nil; child = child.NextSibling {
			if err := filter.append(parent, child); err != nil {
				return err
			}
		}
		return nil
	}
	if tag == "a" && !safeMarkdownLink(attribute(source, "href"), filter.markdown) {
		kind, tag = atom.Span, "span"
	}
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: kind, Data: tag}
	class := attribute(source, "class")
	_, alert := markdownsyntax.AlertClass(class)
	_, inAlert := markdownsyntax.AlertClass(attribute(parent, "class"))
	if filter.markdown && (tag == "div" && alert || tag == "p" && inAlert && class == "callout-title" ||
		tag == "div" && class == "footnotes" || tag == "a" && (class == "footnote-ref" || class == "footnote-backref")) {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "class", Val: class})
	}
	if filter.pdf && filter.markdown && tag == "code" && parent.DataAtom == atom.Pre {
		if lang := codeLanguageFromClass(class); lang != "" {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "class", Val: "language-" + lang})
		}
	}
	if filter.markdown && (tag == "sup" || tag == "li") {
		if id := attribute(source, "id"); strings.HasPrefix(id, "fn:") || strings.HasPrefix(id, "fnref:") {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "id", Val: id})
		}
	}
	if filter.markdown && strings.HasPrefix(tag, "h") && len(tag) == 2 && tag[1] >= '1' && tag[1] <= '6' && class == "markstack-centered-heading" {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "class", Val: class})
	}
	if tag == "a" {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "href", Val: attribute(source, "href")})
	}
	if tag == "ol" {
		if start, err := strconv.Atoi(attribute(source, "start")); err == nil && start > 0 && start <= 100000 {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "start", Val: strconv.Itoa(start)})
		}
	}
	if tag == "span" && strings.EqualFold(source.Data, "span") {
		if safeStyle := sanitizeSpanStyle(attribute(source, "style")); safeStyle != "" {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "style", Val: safeStyle})
		}
	}
	if tag == "details" {
		for _, entry := range source.Attr {
			if strings.EqualFold(entry.Key, "open") {
				clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "open", Val: ""})
				break
			}
		}
	}
	if tag == "th" || tag == "td" {
		if align := sanitizeTableCellAlign(source); align != "" {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "style", Val: "text-align:" + align})
		}
	}
	parent.AppendChild(clean)
	for child := source.FirstChild; child != nil; child = child.NextSibling {
		if err := filter.append(clean, child); err != nil {
			return err
		}
	}
	return nil
}

func (filter *sanitizer) vector(parent *htmlnode.Node, index int) error {
	vector := filter.vectors[index]
	if filter.pdf && vector.Deferred {
		node := &htmlnode.Node{Type: htmlnode.ElementNode, Data: "markstack-vector", Attr: []htmlnode.Attribute{{Key: "data-index", Val: strconv.Itoa(index)}}}
		parent.AppendChild(node)
		return nil
	}
	if len(vector.Scene.Ops) == 0 {
		code := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Code, Data: "code"}
		code.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: vector.Label + " [不支持的公式]"})
		if !vector.Inline {
			pre := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Pre, Data: "pre"}
			pre.AppendChild(code)
			parent.AppendChild(pre)
		} else {
			parent.AppendChild(code)
		}
		return nil
	}
	if filter.pdf {
		node := &htmlnode.Node{Type: htmlnode.ElementNode, Data: "markstack-vector", Attr: []htmlnode.Attribute{{Key: "data-index", Val: strconv.Itoa(index)}}}
		parent.AppendChild(node)
		return nil
	}
	if filter.rasterizeVectors {
		return filter.rasterizedVector(parent, vector)
	}
	svg := vector.Scene.SVG(vector.Label, vector.Inline)
	if len(svg) > filter.limit-filter.used {
		return ErrTooLarge
	}
	filter.used += len(svg)
	context := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(strings.NewReader(svg), context)
	for _, node := range nodes {
		parent.AppendChild(node)
	}
	return err
}

func (filter *sanitizer) recordUnsupported(node *htmlnode.Node) {
	var output bytes.Buffer
	if htmlnode.Render(&output, node) == nil {
		filter.unsupported = append(filter.unsupported, output.String())
	}
}

func (filter *sanitizer) image(destination string) imageValue {
	trimmed := strings.TrimSpace(destination)
	if filter.allowRemoteImages && isRemoteImageURL(trimmed) {
		return imageValue{uri: trimmed, ok: true}
	}
	if filter.load == nil {
		return imageValue{}
	}
	if cached, ok := filter.cache[destination]; ok {
		return cached
	}
	filter.cache[destination] = imageValue{}
	data, _, err := markdownmedia.ReadLocalImage(destination, filter.load)
	if err != nil || len(data) > maxImageBytes {
		return imageValue{}
	}
	data, format, err := imagecodec.ForExport(data)
	if err != nil || len(data) > maxImageBytes {
		return imageValue{}
	}
	configuration, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return imageValue{}
	}
	encoded := base64.StdEncoding.EncodedLen(len(data))
	if filter.used+encoded > filter.limit {
		return imageValue{}
	}
	filter.used += encoded
	value := imageValue{uri: fmt.Sprintf("data:image/%s;base64,%s", format, base64.StdEncoding.EncodeToString(data)), ok: true, width: configuration.Width}
	filter.cache[destination] = value
	return value
}

func appendImageAttributes(clean, source *htmlnode.Node, naturalWidth int) {
	title := attribute(source, "title")
	if title != "" {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "title", Val: title})
	}
	attrs := markdownmedia.ReadAttributes(title, attribute(source, "width"), attribute(source, "align"))
	var styles []string
	if attrs.WidthPx > 0 {
		width := attrs.WidthPx
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "width", Val: strconv.Itoa(width)})
		styles = append(styles, fmt.Sprintf("width:%dpx", width))
	} else if attrs.WidthPercent > 0 {
		if attrs.LegacyWidth && naturalWidth > 0 {
			width := int(attrs.DisplayWidth(float64(naturalWidth), float64(naturalWidth)))
			styles = append(styles, fmt.Sprintf("width:%dpx;max-width:%d%%", width, attrs.WidthPercent))
		} else {
			width := strconv.Itoa(attrs.WidthPercent) + "%"
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "width", Val: width})
			styles = append(styles, "width:"+width)
		}
	}
	if attrs.Align != "" {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "align", Val: attrs.Align})
		switch attrs.Align {
		case "left":
			styles = append(styles, "margin-left:0;margin-right:auto")
		case "center":
			styles = append(styles, "margin-left:auto;margin-right:auto")
		case "right":
			styles = append(styles, "margin-left:auto;margin-right:0")
		}
	}
	if len(styles) > 0 {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "style", Val: strings.Join(styles, ";")})
	}
}

func isRemoteImageURL(destination string) bool {
	scheme, _, ok := strings.Cut(destination, "://")
	return ok && (strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")) && safeLink(destination)
}

func safeImagePath(destination string) bool {
	return destination != "" && !strings.HasPrefix(destination, "/") && !strings.ContainsAny(destination, "\\:\x00\r\n\t") && path.Clean(destination) == destination
}

func safeMarkdownLink(destination string, markdown bool) bool {
	trimmed := strings.TrimSpace(destination)
	if markdown && safeFragmentLink(trimmed) {
		return true
	}
	return safeLink(trimmed)
}

func safeFragmentLink(value string) bool {
	if !strings.HasPrefix(value, "#") {
		return false
	}
	frag := value[1:]
	if len(frag) == 0 || len(frag) > 256 {
		return false
	}
	check := func(s string) bool {
		for _, r := range s {
			if r < 0x20 || r == 0x7f || unicode.IsSpace(r) || r == '<' || r == '>' || r == '"' || r == '\'' {
				return false
			}
		}
		return true
	}
	if !check(frag) {
		return false
	}
	if unescaped, err := url.PathUnescape(frag); err == nil && unescaped != frag {
		if !check(unescaped) {
			return false
		}
	}
	return true
}

func safeLink(destination string) bool {
	parsed, err := url.Parse(strings.TrimSpace(destination))
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return parsed.Host != ""
	case "mailto":
		return parsed.Opaque != "" || parsed.Path != ""
	default:
		return false
	}
}

func attribute(node *htmlnode.Node, name string) string {
	for _, entry := range node.Attr {
		if entry.Key == name {
			return entry.Val
		}
	}
	return ""
}

// sanitizeSpanStyle allows strictly validated color and background-color CSS
// declarations on <span> elements, emitting only canonical #rrggbb values so
// url(), expression(), scripts, and arbitrary properties can never pass through.
func sanitizeSpanStyle(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 256 {
		return ""
	}
	lower := strings.ToLower(trimmed)
	for _, forbidden := range []string{"url(", "expression(", "javascript:", "vbscript:", "data:", "@import", "/*", "\\", "<", ">", `"`, "'", "behavior", "-moz-binding"} {
		if strings.Contains(lower, forbidden) {
			return ""
		}
	}
	var fg, bg string
	for decl := range strings.SplitSeq(trimmed, ";") {
		decl = strings.TrimSpace(decl)
		if decl == "" {
			continue
		}
		key, val, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(key))
		if prop != "color" && prop != "background-color" {
			continue
		}
		hex, valid := normalizeSafeSpanColor(val)
		if !valid {
			return ""
		}
		if prop == "color" {
			fg = hex
		} else {
			bg = hex
		}
	}
	switch {
	case fg != "" && bg != "":
		return "color:" + fg + ";background-color:" + bg
	case fg != "":
		return "color:" + fg
	case bg != "":
		return "background-color:" + bg
	default:
		return ""
	}
}

func normalizeSafeSpanColor(raw string) (string, bool) {
	if hex, ok := markdownsyntax.NormalizeSafeCSSColor(raw); ok {
		return hex, true
	}
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "black":
		return "#000000", true
	case "white":
		return "#ffffff", true
	}
	if strings.HasPrefix(s, "rgb(") && strings.HasSuffix(s, ")") {
		parts := strings.Split(s[4:len(s)-1], ",")
		if len(parts) != 3 {
			return "", false
		}
		var channels [3]int
		for i, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" || len(p) > 3 {
				return "", false
			}
			for j := 0; j < len(p); j++ {
				if p[j] < '0' || p[j] > '9' {
					return "", false
				}
			}
			v, err := strconv.Atoi(p)
			if err != nil || v < 0 || v > 255 {
				return "", false
			}
			channels[i] = v
		}
		return fmt.Sprintf("#%02x%02x%02x", channels[0], channels[1], channels[2]), true
	}
	return "", false
}

func sanitizeTableCellAlign(node *htmlnode.Node) string {
	normalize := func(v string) string {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "left", "center", "right":
			return strings.ToLower(strings.TrimSpace(v))
		default:
			return ""
		}
	}
	if style := attribute(node, "style"); style != "" {
		for decl := range strings.SplitSeq(style, ";") {
			k, v, ok := strings.Cut(decl, ":")
			if ok && strings.EqualFold(strings.TrimSpace(k), "text-align") {
				if align := normalize(v); align != "" {
					return align
				}
			}
		}
	}
	return normalize(attribute(node, "align"))
}

func rawHTML(root ast.Node, source []byte) []string {
	var raw []string
	var visit func(ast.Node)
	visit = func(node ast.Node) {
		switch typed := node.(type) {
		case *ast.RawHTML:
			raw = append(raw, string(typed.Segments.Value(source)))
		case *ast.HTMLBlock:
			var lines []string
			for index := range typed.Lines().Len() {
				segment := typed.Lines().At(index)
				lines = append(lines, string(segment.Value(source)))
			}
			if typed.HasClosure() {
				lines = append(lines, string(typed.ClosureLine.Value(source)))
			}
			raw = append(raw, strings.Join(lines, "\n"))
		}
		for child := node.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child)
		}
	}
	visit(root)
	return raw
}

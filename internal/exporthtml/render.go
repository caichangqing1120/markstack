package exporthtml

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	mdtext "github.com/yuin/goldmark/text"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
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
	var output bytes.Buffer
	if err := writeHTMLDocument(&output, clean, raw, headings, title, templateCSS, pdf, opts); err != nil {
		return nil, err
	}
	if output.Len() > limit {
		return nil, ErrTooLarge
	}
	return output.Bytes(), nil
}

// writeHTMLDocument serializes the sanitized document exactly as the legacy
// export path does. Callers enforce the byte quota against the written length.
func writeHTMLDocument(w io.Writer, clean *htmlnode.Node, raw []string, headings []htmlHeading, title, templateCSS string, pdf bool, opts []Options) error {
	htmlLang := "zh-CN"
	if len(opts) > 0 && opts[0].Language == "en" {
		htmlLang = "en"
	}
	var header bytes.Buffer
	header.WriteString(`<!doctype html><html lang="` + htmlLang + `"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`)
	header.WriteString(html.EscapeString(title))
	header.WriteString(`</title><style>`)
	header.WriteString(documentStyle)
	if len(opts) == 0 || opts[0].Theme == nil {
		header.WriteString(darkDocumentStyle)
		header.WriteString(darkTokenCSSVars())
	} else {
		header.WriteString(opts[0].Theme.css())
	}
	if len(opts) > 0 {
		header.WriteString(bodyFontCSSOverride(opts[0].BodyFont))
		header.WriteString(explicitFontCSS(opts[0].BodyFontFamily, opts[0].CodeFontFamily))
		header.WriteString(cjkTypographyCSS(opts[0].PunctCompression))
	} else {
		header.WriteString(cjkTypographyCSS("all"))
	}
	header.WriteString(templateCSS)
	header.WriteString(printPaperCSS)
	if !pdf && len(headings) > 0 {
		header.WriteString(`</style></head><body class="has-outline">`)
		writeHTMLOutlineSidebar(&header, headings, htmlLang)
		header.WriteString(`<main>`)
	} else {
		header.WriteString(`</style></head><body><main>`)
	}
	if _, err := w.Write(header.Bytes()); err != nil {
		return err
	}
	for child := clean.FirstChild; child != nil; child = child.NextSibling {
		if err := renderHTMLNode(w, child); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(w, `</main>`); err != nil {
		return err
	}
	if len(raw) > 0 {
		if _, err := io.WriteString(w, `<section class="unsupported"><h2>原始 HTML（未执行）</h2><pre>`); err != nil {
			return err
		}
		if _, err := io.WriteString(w, html.EscapeString(strings.Join(raw, "\n"))); err != nil {
			return err
		}
		if _, err := io.WriteString(w, `</pre></section>`); err != nil {
			return err
		}
	}
	if !pdf && len(headings) > 0 {
		top := "返回顶部"
		if htmlLang == "en" {
			top = "Back to top"
		}
		if _, err := fmt.Fprintf(w, `<a class="markstack-top" href="#top">%s</a>`, top); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, `</body></html>`)
	return err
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

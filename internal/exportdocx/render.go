package exportdocx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/exporthtml"
	"markstack/internal/markdownsyntax"
)

type docxHeading struct {
	id    int
	name  string
	title string
	level int
}

type document struct {
	body, rels            limitedBuffer
	loadImage             func(string) ([]byte, error)
	images                map[string]picture
	vectors               []exporthtml.Vector
	vectorPics            map[int]picture
	links                 map[string]int
	media                 []part
	lists                 []listNumber
	headings              []*docxHeading
	headingByNode         map[*html.Node]*docxHeading
	mediaSize             int
	drawingID, relationID int
	markdown              bool
	theme                 *exporthtml.ThemeSnapshot
	reference             *reference
}

type Options struct {
	Theme     *exporthtml.ThemeSnapshot
	Reference []byte
	Preview   *Preview
}

// Preview uses Word's page dimensions in twips and font size in half points.
// These are resolved alongside the output, without reopening a template.
type Preview struct {
	PageWidth, Left, Right, Top, Bottom int
	BodySize, LineSpacing               int
	Font, Ink                           string
}

func RenderMarkdown(source []byte, loadImage func(string) ([]byte, error)) ([]byte, error) {
	return RenderMarkdownWithOptions(source, loadImage, Options{})
}

func RenderMarkdownWithOptions(source []byte, loadImage func(string) ([]byte, error), opts Options) ([]byte, error) {
	fragment, vectors, err := exporthtml.MarkdownFragmentWithVectors(source)
	if errors.Is(err, exporthtml.ErrTooLarge) {
		return nil, ErrTooLarge
	}
	if err != nil {
		return nil, err
	}
	return renderWithVectors(fragment, loadImage, vectors, true, opts)
}

func RenderRichHTML(source []byte, loadImage func(string) ([]byte, error)) ([]byte, error) {
	return RenderRichHTMLWithOptions(source, loadImage, Options{})
}

func RenderRichHTMLWithOptions(source []byte, loadImage func(string) ([]byte, error), opts Options) ([]byte, error) {
	if len(source) > 16<<20 {
		return nil, ErrTooLarge
	}
	if !utf8.Valid(source) {
		return nil, errors.New("DOCX export requires UTF-8")
	}
	return renderWithVectors(bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf}), loadImage, nil, false, opts)
}

func renderWithVectors(source []byte, loadImage func(string) ([]byte, error), vectors []exporthtml.Vector, markdown bool, opts Options) ([]byte, error) {
	root := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := html.ParseFragment(bytes.NewReader(source), root)
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		root.AppendChild(node)
	}
	doc := document{loadImage: loadImage, images: make(map[string]picture), vectors: vectors, vectorPics: make(map[int]picture), links: make(map[string]int), headingByNode: make(map[*html.Node]*docxHeading), markdown: markdown, theme: copyTheme(opts.Theme)}
	if opts.Reference != nil {
		doc.reference, err = readReference(opts.Reference, renderStyles(doc.theme))
		if err != nil {
			return nil, err
		}
	}
	doc.indexHeadings(root)
	doc.body.write(xml.Header + `<w:document xmlns:w="` + wordNS + `" xmlns:r="` + relsNS + `" xmlns:wp="` + drawingNS + `wordprocessingDrawing" xmlns:a="` + drawingNS + `main" xmlns:pic="` + drawingNS + `picture">`)
	if doc.theme != nil {
		fmt.Fprintf(&doc.body, `<w:background w:color="%06X"/>`, doc.theme.Paper&0xffffff)
	}
	doc.body.write(`<w:body>`)
	doc.rels.write(xml.Header + `<Relationships xmlns="` + packageNS + `relationships">`)
	doc.relationship("styles", "styles.xml", false)
	doc.relationship("numbering", "numbering.xml", false)
	width := themedColumnWidth(doc.theme)
	if opts.Preview != nil {
		size, _, spacing := themedMetrics(doc.theme)
		margin := (11906 - width) / 2
		*opts.Preview = Preview{PageWidth: 11906, Left: margin, Right: margin, Top: 1440, Bottom: 1440, BodySize: size, LineSpacing: spacing}
	}
	if ref := doc.reference; ref != nil {
		width = ref.pageW - ref.left - ref.right - ref.gutter
		if p := opts.Preview; p != nil {
			p.PageWidth, p.Left, p.Right = ref.pageW, ref.left+ref.gutter, ref.right
			p.Top, p.Bottom = ref.top, ref.bottom
			p.Font, p.Ink = ref.normal.Font, ref.normal.Ink
			if ref.normal.BodySize > 0 {
				p.BodySize = ref.normal.BodySize
			}
			if ref.normal.LineSpacing > 0 {
				p.LineSpacing = ref.normal.LineSpacing
			}
		}
	}
	doc.blocks(root, blockContext{width: width})
	if doc.reference != nil {
		doc.reference.writeSection(&doc.body)
	} else {
		margin := (11906 - width) / 2
		fmt.Fprintf(&doc.body, `<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="%d" w:bottom="1440" w:left="%d" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr>`, margin, margin)
	}
	doc.body.write("</w:body></w:document>")
	doc.rels.write(`</Relationships>`)
	return doc.pack()
}

type blockContext struct {
	width      int
	quote      bool
	list       *listItem
	alert      string
	centered   bool
	imageAlign string
}

type listItem struct {
	numID, level int
	pending      bool
}

func (ctx blockContext) imageWidth() int {
	width := ctx.width
	if ctx.list != nil {
		width -= (ctx.list.level + 1) * listStep
	} else if ctx.quote {
		width -= 360
	}
	return max(1, width)
}

func (doc *document) startParagraph(ctx blockContext, style string, rule bool) *inlineWriter {
	if style == "" && ctx.quote {
		style = "Quote"
	}
	if ref := doc.reference; ref != nil {
		key := style
		if key == "" {
			key = "Normal"
		}
		if id := ref.paragraphs[key]; id != "" {
			style = id
		}
	}
	indent := 0
	if style != "" || ctx.list != nil || rule || ctx.alert != "" || ctx.centered || ctx.imageAlign != "" {
		doc.body.write(`<w:p><w:pPr>`)
		if style != "" {
			doc.body.write(`<w:pStyle w:val="`)
			doc.body.escape(style)
			doc.body.write(`"/>`)
		}
		if ctx.imageAlign != "" {
			fmt.Fprintf(&doc.body, `<w:jc w:val="%s"/>`, ctx.imageAlign)
		} else if ctx.centered {
			doc.body.write(`<w:jc w:val="center"/>`)
		}
		if ctx.list != nil {
			if ctx.list.pending {
				fmt.Fprintf(&doc.body, `<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, ctx.list.level, ctx.list.numID)
				ctx.list.pending = false
			} else {
				indent = (ctx.list.level + 1) * listStep
			}
		}
		if ctx.alert != "" {
			fmt.Fprintf(&doc.body, `<w:pBdr><w:left w:val="single" w:sz="18" w:space="8" w:color="%s"/></w:pBdr>`, ctx.alert)
			indent = max(indent, 360)
		} else if rule {
			fmt.Fprintf(&doc.body, `<w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="%s"/></w:pBdr>`, doc.ruleColor("B5BEC5"))
		}
		if indent != 0 {
			fmt.Fprintf(&doc.body, `<w:ind w:left="%d"/>`, indent)
		}
		doc.body.write(`</w:pPr>`)
	} else {
		doc.body.write(`<w:p>`)
	}
	return &inlineWriter{doc: doc, width: ctx.imageWidth()}
}

func (doc *document) blocks(parent *html.Node, ctx blockContext) {
	var paragraph *inlineWriter
	closeParagraph := func() {
		if paragraph != nil {
			doc.body.write(`</w:p>`)
			paragraph = nil
		}
	}
	for node := parent.FirstChild; node != nil && doc.body.err == nil && doc.rels.err == nil; node = node.NextSibling {
		if ignored(node) {
			continue
		}
		if node.Type == html.ElementNode {
			if node.Data == "markstack-toc" {
				closeParagraph()
				doc.renderTOC()
				continue
			}
			if node.Data == "markstack-vector" {
				if pic, vec, ok := doc.vectorByNode(node); ok && !vec.Inline {
					closeParagraph()
					doc.renderVectorParagraph(ctx, pic, vec)
					continue
				}
			}
			switch node.DataAtom {
			case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Pre, atom.Hr, atom.Summary:
				closeParagraph()
				if node.DataAtom == atom.P {
					if pic, vec, ok := doc.singleParagraphVector(node); ok {
						doc.renderVectorParagraph(ctx, pic, vec)
						continue
					}
				}
				style := ""
				if len(node.Data) == 2 && node.Data[0] == 'h' && node.DataAtom != atom.Hr {
					style = "Heading" + node.Data[1:]
				} else if node.DataAtom == atom.Pre {
					style = "CodeBlock"
				}
				paragraph := ctx
				if image := singleImageNode(node); image != nil {
					paragraph.imageAlign = docxImageAttrs(image).Align
				}
				if style != "" {
					for _, class := range strings.Fields(attribute(node, "class")) {
						if class == "markstack-centered-heading" {
							paragraph.centered = true
						}
					}
				}
				line := doc.startParagraph(paragraph, style, node.DataAtom == atom.Hr)
				bookmark := doc.headingByNode[node]
				if bookmark != nil {
					fmt.Fprintf(&doc.body, `<w:bookmarkStart w:id="%d" w:name="%s"/>`, bookmark.id, bookmark.name)
				}
				format := runFormat{preserve: node.DataAtom == atom.Pre}
				if node.DataAtom == atom.Pre && doc.renderHighlightedCode(node, line, format) {
					doc.body.write(`</w:p>`)
					continue
				}
				if ctx.alert != "" && attribute(node, "class") == "callout-title" {
					format.bold, format.color = true, ctx.alert
				} else if node.DataAtom == atom.Summary {
					format.bold = true
				}
				line.children(node, format)
				if bookmark != nil {
					fmt.Fprintf(&doc.body, `<w:bookmarkEnd w:id="%d"/>`, bookmark.id)
				}
				doc.body.write(`</w:p>`)
				continue
			case atom.Ul, atom.Ol, atom.Table, atom.Blockquote, atom.Div, atom.Section, atom.Article, atom.Main, atom.Figure, atom.Figcaption, atom.Details:
				closeParagraph()
				switch node.DataAtom {
				case atom.Ul, atom.Ol, atom.Table:
					doc.finishItem(ctx)
					if node.DataAtom == atom.Table {
						doc.table(node, ctx)
					} else {
						doc.list(node, ctx)
					}
				case atom.Blockquote:
					quote := ctx
					quote.quote = true
					doc.blocks(node, quote)
				default:
					inner := ctx
					if doc.markdown && node.DataAtom == atom.Div {
						if alert, ok := markdownsyntax.AlertClass(attribute(node, "class")); ok {
							inner.quote = true
							inner.alert = fmt.Sprintf("%02X%02X%02X", alert.RGB[0], alert.RGB[1], alert.RGB[2])
						}
					}
					doc.blocks(node, inner)
				}
				continue
			}
		}
		if paragraph == nil {
			if node.Type == html.TextNode && strings.Trim(node.Data, " \t\n\r\f") == "" {
				continue
			}
			paragraphContext := ctx
			if image := singleImageNode(node); image != nil {
				paragraphContext.imageAlign = docxImageAttrs(image).Align
			}
			paragraph = doc.startParagraph(paragraphContext, "", false)
		}
		paragraph.node(node, runFormat{})
	}
	closeParagraph()
}

func (doc *document) finishItem(ctx blockContext) {
	if ctx.list != nil && ctx.list.pending {
		doc.startParagraph(ctx, "", false)
		doc.body.write(`</w:p>`)
	}
}

func (doc *document) list(node *html.Node, ctx blockContext) {
	level := 0
	if ctx.list != nil {
		level = min(ctx.list.level+1, listLevels-1)
	}
	start := int32(1)
	if value, err := strconv.ParseInt(attribute(node, "start"), 10, 32); err == nil {
		start = int32(value)
	}
	doc.lists = append(doc.lists, listNumber{ordered: node.DataAtom == atom.Ol, level: level, start: start})
	numID := len(doc.lists)
	for item := node.FirstChild; item != nil && doc.body.err == nil && doc.rels.err == nil; item = item.NextSibling {
		if item.DataAtom == atom.Li {
			ctx.list = &listItem{numID: numID, level: level, pending: true}
			doc.blocks(item, ctx)
			doc.finishItem(ctx)
		}
	}
}

func attribute(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Namespace == "" && attr.Key == name {
			return attr.Val
		}
	}
	return ""
}

func (doc *document) indexHeadings(parent *html.Node) {
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode && len(child.Data) == 2 && child.Data[0] == 'h' && child.Data[1] >= '1' && child.Data[1] <= '6' {
				title := docxVisibleText(child)
				if title != "" {
					id := len(doc.headings) + 1
					entry := &docxHeading{id: id, name: fmt.Sprintf("_ms_h_%d", id), title: title, level: int(child.Data[1] - '0')}
					doc.headings = append(doc.headings, entry)
					doc.headingByNode[child] = entry
				}
				continue
			}
			if child.Type == html.ElementNode {
				walk(child)
			}
		}
	}
	walk(parent)
}

func docxVisibleText(node *html.Node) string {
	var parts strings.Builder
	var walk func(*html.Node)
	walk = func(current *html.Node) {
		if current.Type == html.TextNode {
			parts.WriteString(current.Data)
			return
		}
		if current.DataAtom == atom.Br {
			parts.WriteByte(' ')
			return
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return strings.Join(strings.Fields(parts.String()), " ")
}

func (doc *document) renderTOC() {
	fmt.Fprintf(&doc.body, `<w:p><w:pPr><w:spacing w:before="120" w:after="100"/><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="4" w:color="%s"/></w:pBdr></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="26"/></w:rPr><w:t>目录 / Table of Contents</w:t></w:r></w:p>`, doc.ruleColor("DCE2E6"))
	if len(doc.headings) == 0 {
		doc.body.write(`<w:p><w:r><w:t>无标题 / No headings</w:t></w:r></w:p>`)
		return
	}
	for _, entry := range doc.headings {
		indent := (entry.level - 1) * 320
		doc.body.write(`<w:p><w:pPr><w:spacing w:after="60"/>`)
		if indent > 0 {
			fmt.Fprintf(&doc.body, `<w:ind w:left="%d"/>`, indent)
		}
		doc.body.write(`</w:pPr>`)
		fmt.Fprintf(&doc.body, `<w:hyperlink w:anchor="%s" w:history="1"><w:r><w:rPr><w:rStyle w:val="Hyperlink"/></w:rPr><w:t xml:space="preserve">`, entry.name)
		_ = xml.EscapeText(&doc.body, []byte(entry.title))
		doc.body.write(`</w:t></w:r></w:hyperlink></w:p>`)
	}
}

func ignored(node *html.Node) bool {
	if node.Type == html.TextNode {
		return false
	}
	if node.Type != html.ElementNode || node.Namespace != "" {
		return true
	}
	switch node.DataAtom {
	case atom.Script, atom.Style, atom.Iframe, atom.Object, atom.Embed, atom.Form, atom.Template, atom.Noscript:
		return true
	}
	return false
}

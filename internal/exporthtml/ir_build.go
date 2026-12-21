package exporthtml

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/docir"
	"markstack/internal/markdownsyntax"
)

func vectorItems(vectors []Vector) []docir.VectorItem {
	if len(vectors) == 0 {
		return nil
	}
	items := make([]docir.VectorItem, len(vectors))
	for i, vector := range vectors {
		items[i] = docir.VectorItem{
			Label: vector.Label, Body: vector.Body, Scene: vector.Scene,
			Inline: vector.Inline, Math: vector.Math, Deferred: vector.Deferred,
		}
	}
	return items
}

func sourceBlocks(blocks []PDFBlock) []docir.SourceBlock {
	if len(blocks) == 0 {
		return nil
	}
	out := make([]docir.SourceBlock, len(blocks))
	for i, block := range blocks {
		out[i] = docir.SourceBlock{Tag: block.Tag, Start: block.Start}
	}
	return out
}

// TestBase64EncodeHook, when non-nil, counts legacy base64 image encoding calls.
var TestBase64EncodeHook func()

// legacyImageAttrDelta returns the byte difference between the legacy
// data-URI src attribute and the direct-asset attribute it replaces.
func legacyImageAttrDelta(id, format string, encoded int) int {
	legacy := len(` src="`) + len("data:image/") + len(format) + len(";base64,") + encoded + 1
	direct := len(` data-ms-asset="`) + len(id) + 1
	return legacy - direct
}

// survivingLegacyDelta accounts for the data-URI src attributes replaced by
// direct-asset references on image nodes that remain in the final DOM. It runs
// after every DOM transformation so images removed by later passes (for example
// code highlighting replacing a <code> subtree) no longer contribute quota.
// Each surviving image node contributes its own delta, even when several nodes
// reference the same asset.
func survivingLegacyDelta(root *htmlnode.Node, doc *docir.Document) int {
	if root == nil || doc == nil {
		return 0
	}
	delta := 0
	var walk func(*htmlnode.Node)
	walk = func(node *htmlnode.Node) {
		if node.Type == htmlnode.ElementNode && node.DataAtom == atom.Img {
			if id := attribute(node, "data-ms-asset"); id != "" {
				if asset, ok := doc.Images[id]; ok {
					encoded := base64.StdEncoding.EncodedLen(len(asset.Data))
					delta += legacyImageAttrDelta(id, asset.Format, encoded)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return delta
}

func documentRoot(main *htmlnode.Node) *htmlnode.Node {
	root := &htmlnode.Node{Type: htmlnode.DocumentNode}
	root.AppendChild(main)
	return root
}

func unsupportedSection(raw []string) *htmlnode.Node {
	section := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Section, Data: "section", Attr: []htmlnode.Attribute{{Key: "class", Val: "unsupported"}}}
	heading := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.H2, Data: "h2"}
	heading.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "原始 HTML（未执行）"})
	pre := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Pre, Data: "pre"}
	text := strings.Join(raw, "\n")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = strings.TrimPrefix(text, "\n")
	pre.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: text})
	section.AppendChild(heading)
	section.AppendChild(pre)
	return section
}

func domContains(node *htmlnode.Node, needle string) bool {
	if node == nil {
		return false
	}
	if node.Type == htmlnode.TextNode && strings.Contains(node.Data, needle) {
		return true
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if domContains(child, needle) {
			return true
		}
	}
	return false
}

func moveChildren(dst, src *htmlnode.Node) {
	for child := src.FirstChild; child != nil; {
		next := child.NextSibling
		src.RemoveChild(child)
		dst.AppendChild(child)
		child = next
	}
}

// ImageRetentionBudget bounds cumulative retained image payload bytes. Shared
// byte slices must be charged once; Charge returns false when the budget would
// be exceeded. It only accounts retention and never changes image selection.
type ImageRetentionBudget interface {
	Charge(data []byte) bool
}

// CompileOptions carries optional retention controls for IR compilation.
type CompileOptions struct {
	ImageBudget ImageRetentionBudget
}

func compileImageBudget(options []CompileOptions) ImageRetentionBudget {
	if len(options) == 0 {
		return nil
	}
	return options[0].ImageBudget
}

// CompileMarkdownForPDF compiles Markdown directly into a shared docir
// document for PDF rendering without base64 image round-trips or a second HTML
// parse.
func CompileMarkdownForPDF(source []byte, loadImage func(string) ([]byte, error), wantBlocks bool, options ...CompileOptions) (*docir.Document, error) {
	if !utf8.Valid(source) {
		return nil, errors.New("HTML export requires UTF-8")
	}
	if len(source) > 16<<20 {
		return nil, ErrTooLarge
	}
	originalSize := len(source)
	body := bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf})
	body = markdownsyntax.StripMetadata(body)
	expanded := normalizeWikiSyntaxForExport(body)
	expanded, root := parseCenteredHeadings(expanded, markdownParser.Parser())
	markPDFContents(root, expanded)
	promoteSafeDetailsBlocks(root, expanded)
	promotePublishHTMLImages(root, expanded)
	var blocks []PDFBlock
	if wantBlocks {
		blocks = pdfSourceBlocks(root, expanded, body, originalSize-len(body))
	}
	raw := rawHTML(root, expanded)
	vectors, err := collectVectorsMode(root, expanded, 32<<20, false)
	if err != nil {
		return nil, err
	}
	var fragment bytes.Buffer
	if err := markdownParser.Renderer().Render(&fragment, expanded, root); err != nil {
		return nil, err
	}
	doc := &docir.Document{
		Images:     make(map[string]docir.ImageAsset),
		Vectors:    vectorItems(vectors),
		PDFBlocks:  sourceBlocks(blocks),
		IsMarkdown: true,
	}
	context := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(fragment.Bytes()), context)
	if err != nil {
		return nil, err
	}
	preLangs := collectPreLanguages(nodes)
	_ = preLangs
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	filter := &sanitizer{load: loadImage, cache: make(map[string]imageValue), limit: 32 << 20, vectors: vectors, pdf: true, markdown: true, directAssets: true, doc: doc, budget: compileImageBudget(options)}
	for _, node := range nodes {
		if err := filter.append(clean, node); err != nil {
			return nil, err
		}
	}
	NormalizePublicationFootnoteBacklinks(clean)
	main := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Main, Data: "main"}
	moveChildren(main, clean)
	doc.Main = main
	doc.DocRoot = documentRoot(main)
	raw = append(raw, filter.unsupported...)
	if len(raw) > 0 {
		doc.DocRoot.AppendChild(unsupportedSection(raw))
	}
	if err := checkLegacyOutputSize(doc.Main, raw, nil, extractHTMLTitle(nil), "", true, nil, survivingLegacyDelta(doc.Main, doc)); err != nil {
		return nil, err
	}
	doc.ContainsPageAlias = bytes.Contains(source, []byte("{nb}")) || domContains(doc.Main, "{nb}")
	return doc, nil
}

// CompileRichHTMLForPDF compiles rich HTML (.mh) directly into a docir document
// for PDF rendering.
func CompileRichHTMLForPDF(source []byte, loadImage func(string) ([]byte, error), options ...CompileOptions) (*docir.Document, error) {
	if !utf8.Valid(source) {
		return nil, errors.New("HTML export requires UTF-8")
	}
	if len(source) > 16<<20 {
		return nil, ErrTooLarge
	}
	source = bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf})
	doc := &docir.Document{Images: make(map[string]docir.ImageAsset)}
	context := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(source), context)
	if err != nil {
		return nil, err
	}
	preLangs := collectPreLanguages(nodes)
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	filter := &sanitizer{load: loadImage, cache: make(map[string]imageValue), limit: 32 << 20, pdf: false, markdown: false, directAssets: true, doc: doc, budget: compileImageBudget(options)}
	for _, node := range nodes {
		if err := filter.append(clean, node); err != nil {
			return nil, err
		}
	}
	headings := collectHTMLHeadings(clean)
	expandInlineHTMLTOC(clean, headings)
	highlightHTMLCodeBlocks(clean, preLangs)
	title := extractHTMLTitle(headings)
	main := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Main, Data: "main"}
	moveChildren(main, clean)
	doc.Main = main
	doc.DocRoot = documentRoot(main)
	if len(filter.unsupported) > 0 {
		doc.DocRoot.AppendChild(unsupportedSection(filter.unsupported))
	}
	if err := checkLegacyOutputSize(doc.Main, filter.unsupported, headings, title, "", false, []Options{{}}, survivingLegacyDelta(doc.Main, doc)); err != nil {
		return nil, err
	}
	doc.ContainsPageAlias = bytes.Contains(source, []byte("{nb}")) || domContains(doc.Main, "{nb}")
	return doc, nil
}

// CompileFragmentIR compiles Markdown into a fragment IR for DOCX/PNG export.
// It keeps collectVectorsMode(..., true) and must not be mixed with PDF IR.
func CompileFragmentIR(source []byte, withVectors bool) (*docir.Document, error) {
	if !utf8.Valid(source) {
		return nil, errors.New("Markdown export requires UTF-8")
	}
	if len(source) > 16<<20 {
		return nil, ErrTooLarge
	}
	source = bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf})
	source = markdownsyntax.StripMetadata(source)
	source = normalizeWikiSyntaxForExport(source)
	source, root := parseCenteredHeadings(source, markdownParser.Parser())
	markPDFContents(root, source)
	promoteSafeDetailsBlocks(root, source)
	promotePublishHTMLImages(root, source)
	var vectors []Vector
	if withVectors {
		var err error
		vectors, err = collectVectorsMode(root, source, 32<<20, true)
		if err != nil {
			return nil, err
		}
	}
	var fragment fragmentBuffer
	if err := markdownParser.Renderer().Render(&fragment, source, root); err != nil {
		return nil, err
	}
	if err := appendRawHTMLSection(&fragment, rawHTML(root, source)); err != nil {
		return nil, err
	}
	parseCtx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(fragment.Bytes()), parseCtx)
	if err != nil {
		return nil, err
	}
	main := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Main, Data: "main"}
	for _, node := range nodes {
		main.AppendChild(node)
	}
	doc := &docir.Document{
		Main:       main,
		DocRoot:    documentRoot(main),
		Vectors:    vectorItems(vectors),
		IsMarkdown: true,
	}
	return doc, nil
}

// CompileRichHTMLFragmentIR compiles rich HTML (.mh) into a fragment IR for
// DOCX/PNG export. It preserves the legacy UTF-8, BOM, 16 MiB limit and HTML
// fragment parsing semantics without sanitizing the DOM.
func CompileRichHTMLFragmentIR(source []byte) (*docir.Document, error) {
	if !utf8.Valid(source) {
		return nil, errors.New("HTML export requires UTF-8")
	}
	if len(source) > 16<<20 {
		return nil, ErrTooLarge
	}
	source = bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf})
	parseCtx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(source), parseCtx)
	if err != nil {
		return nil, err
	}
	main := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, node := range nodes {
		main.AppendChild(node)
	}
	return &docir.Document{Main: main, DocRoot: documentRoot(main)}, nil
}

var _ = ast.NewNodeKind

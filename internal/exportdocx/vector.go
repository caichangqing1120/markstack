package exportdocx

import (
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"markstack/internal/bundledfont"
	"markstack/internal/codehighlight"
	"markstack/internal/exporthtml"
	"markstack/internal/vectorrender"
)

func init() {
	vectorrender.SetFallbackFontLoader(bundledfont.Load)
}

func (doc *document) renderHighlightedCode(pre *html.Node, line *inlineWriter, format runFormat) bool {
	var codeNode *html.Node
	for c := pre.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.DataAtom == atom.Code {
			codeNode = c
			break
		}
	}
	if codeNode == nil {
		return false
	}
	var lang string
	for _, cls := range strings.Fields(attribute(codeNode, "class")) {
		if strings.HasPrefix(cls, "language-") {
			lang = strings.TrimPrefix(cls, "language-")
			break
		}
	}
	if lang == "" {
		return false
	}
	var raw strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			raw.WriteString(n.Data)
			return
		}
		if n.DataAtom == atom.Br {
			raw.WriteByte('\n')
			return
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(codeNode)
	if raw.Len() == 0 {
		return false
	}
	spans := codehighlight.Highlight(raw.String(), lang)
	if len(spans) == 0 {
		return false
	}
	for _, sp := range spans {
		f := format
		f.color = sp.Hex
		line.text(sp.Text, f)
	}
	return true
}

func (doc *document) singleParagraphVector(parent *html.Node) (int, exporthtml.Vector, bool) {
	var target *html.Node
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode && strings.TrimSpace(child.Data) == "" {
			continue
		}
		if target != nil || child.Type != html.ElementNode || child.Data != "markstack-vector" {
			return 0, exporthtml.Vector{}, false
		}
		target = child
	}
	if target == nil {
		return 0, exporthtml.Vector{}, false
	}
	index, vec, ok := doc.vectorByNode(target)
	if !ok || vec.Inline {
		return 0, exporthtml.Vector{}, false
	}
	return index, vec, true
}

type vectorAsset struct {
	pngTarget, svgTarget string
	width, height        int
}

func (doc *document) vectorByNode(node *html.Node) (int, exporthtml.Vector, bool) {
	raw := attribute(node, "data-index")
	index, err := strconv.Atoi(raw)
	if err != nil || index < 0 || index >= len(doc.vectors) {
		return 0, exporthtml.Vector{}, false
	}
	return index, doc.vectors[index], true
}

// Resolve image relationships only after excluding editable Word equations.
func (doc *document) vectorPicture(index int) picture {
	asset, ok := doc.vectorAssets[index]
	if !ok {
		asset = doc.embedVector(doc.vectors[index])
		doc.vectorAssets[index] = asset
	}
	if asset.pngTarget == "" {
		return picture{}
	}
	return picture{
		id:     doc.imageRelID(asset.pngTarget),
		svgID:  doc.imageRelID(asset.svgTarget),
		width:  asset.width,
		height: asset.height,
	}
}

func (doc *document) embedVector(vec exporthtml.Vector) vectorAsset {
	if doc.theme != nil && doc.theme.DarkPaper() {
		vec.Scene = vec.Scene.WithBackground("#f8fafc")
	}
	pngBytes, pixW, pixH, err := vec.Scene.PNG(2)
	if err != nil || len(pngBytes) == 0 || pixW < 1 || pixH < 1 {
		return vectorAsset{}
	}
	svgStr := vec.Scene.SVG(vec.Label, vec.Inline)
	if svgStr == "" {
		return vectorAsset{}
	}
	svgBytes := []byte(svgStr)
	added := len(pngBytes) + len(svgBytes)
	if added > maxOutput-doc.mediaSize {
		return vectorAsset{}
	}

	pngIndex := len(doc.media) + 1
	pngTarget := fmt.Sprintf("media/image%d.png", pngIndex)
	doc.media = append(doc.media, part{name: "word/" + pngTarget, data: pngBytes})

	svgIndex := len(doc.media) + 1
	svgTarget := fmt.Sprintf("media/image%d.svg", svgIndex)
	doc.media = append(doc.media, part{name: "word/" + svgTarget, data: svgBytes})

	doc.mediaSize += added
	// 2x PNG pixels are stored for crisp fallback while extent uses 1x logical size.
	logicalW := max(1, (pixW+1)/2)
	logicalH := max(1, (pixH+1)/2)
	return vectorAsset{
		pngTarget: pngTarget,
		svgTarget: svgTarget,
		width:     logicalW,
		height:    logicalH,
	}
}

func (doc *document) renderVectorParagraph(ctx blockContext, index int, vec exporthtml.Vector) {
	centered := ctx
	centered.centered = true
	line := doc.startParagraph(centered, "", false)
	line.vector(index, vec, runFormat{})
	doc.out().write(`</w:p>`)
}

func (line *inlineWriter) vector(index int, vec exporthtml.Vector, format runFormat) {
	if vec.Math {
		if equation := wordEquation(vec.Body, vec.Inline); equation != "" {
			line.flushSpace(format)
			line.doc.out().write(equation)
			line.started = true
			return
		}
	}
	pic := line.doc.vectorPicture(index)
	if pic.id == 0 {
		line.text(vec.Label, format)
		return
	}
	line.flushSpace(format)
	line.doc.draw(pic, line.width, vec.Label)
	line.started = true
}

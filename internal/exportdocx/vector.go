package exportdocx

import (
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"markstack/internal/exporthtml"
)

func (doc *document) singleParagraphVector(parent *html.Node) (picture, exporthtml.Vector, bool) {
	var target *html.Node
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode && strings.TrimSpace(child.Data) == "" {
			continue
		}
		if target != nil || child.Type != html.ElementNode || child.Data != "markstack-vector" {
			return picture{}, exporthtml.Vector{}, false
		}
		target = child
	}
	if target == nil {
		return picture{}, exporthtml.Vector{}, false
	}
	pic, vec, ok := doc.vectorByNode(target)
	if !ok || vec.Inline {
		return picture{}, exporthtml.Vector{}, false
	}
	return pic, vec, true
}

func (doc *document) vectorByNode(node *html.Node) (picture, exporthtml.Vector, bool) {
	raw := attribute(node, "data-index")
	index, err := strconv.Atoi(raw)
	if err != nil || index < 0 || index >= len(doc.vectors) {
		return picture{}, exporthtml.Vector{}, false
	}
	vec := doc.vectors[index]
	if cached, ok := doc.vectorPics[index]; ok {
		return cached, vec, true
	}
	pic := doc.embedVector(index, vec)
	doc.vectorPics[index] = pic
	return pic, vec, true
}

func (doc *document) embedVector(index int, vec exporthtml.Vector) picture {
	pngBytes, pixW, pixH, err := vec.Scene.PNG(2)
	if err != nil || len(pngBytes) == 0 || pixW < 1 || pixH < 1 {
		return picture{}
	}
	svgStr := vec.Scene.SVG(vec.Label, vec.Inline)
	if svgStr == "" {
		return picture{}
	}
	svgBytes := []byte(svgStr)
	added := len(pngBytes) + len(svgBytes)
	if added > maxOutput-doc.mediaSize {
		return picture{}
	}

	pngIndex := len(doc.media) + 1
	pngTarget := fmt.Sprintf("media/image%d.png", pngIndex)
	doc.media = append(doc.media, part{name: "word/" + pngTarget, data: pngBytes})
	pngID := doc.relationship("image", pngTarget, false)

	svgIndex := len(doc.media) + 1
	svgTarget := fmt.Sprintf("media/image%d.svg", svgIndex)
	doc.media = append(doc.media, part{name: "word/" + svgTarget, data: svgBytes})
	svgID := doc.relationship("image", svgTarget, false)

	doc.mediaSize += added
	// 2x PNG pixels are stored for crisp fallback while extent uses 1x logical size.
	logicalW := max(1, (pixW+1)/2)
	logicalH := max(1, (pixH+1)/2)
	return picture{
		id:     pngID,
		svgID:  svgID,
		width:  logicalW,
		height: logicalH,
	}
}

func (doc *document) renderVectorParagraph(ctx blockContext, pic picture, vec exporthtml.Vector) {
	centered := ctx
	centered.centered = true
	line := doc.startParagraph(centered, "", false)
	if pic.id == 0 {
		line.text(vec.Label, runFormat{})
	} else {
		line.doc.draw(pic, centered.imageWidth(), vec.Label)
	}
	doc.body.write(`</w:p>`)
}

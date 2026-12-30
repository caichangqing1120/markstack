package exportdocx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type pendingFootnote struct {
	id   int
	node *html.Node
}

func hasClass(node *html.Node, name string) bool {
	for _, class := range strings.Fields(attribute(node, "class")) {
		if class == name {
			return true
		}
	}
	return false
}

func isFootnoteBackref(node *html.Node) bool {
	return node != nil && node.Type == html.ElementNode && node.DataAtom == atom.A && hasClass(node, "footnote-backref")
}

func precedesOnlyBackrefs(node *html.Node) bool {
	sawBackref := false
	for sib := node.NextSibling; sib != nil; sib = sib.NextSibling {
		if isFootnoteBackref(sib) {
			sawBackref = true
			continue
		}
		if sib.Type == html.TextNode && strings.Trim(sib.Data, "\u00a0 \t\r\n\f") == "" {
			continue
		}
		return false
	}
	return sawBackref
}

func isBackrefOnlyParagraph(node *html.Node) bool {
	if node == nil || node.Type != html.ElementNode || node.DataAtom != atom.P {
		return false
	}
	sawBackref := false
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if isFootnoteBackref(child) {
			sawBackref = true
			continue
		}
		if child.Type == html.TextNode && strings.Trim(child.Data, "\u00a0 \t\r\n\f") == "" {
			continue
		}
		return false
	}
	return sawBackref
}

func footnoteRefTarget(node *html.Node) (string, bool) {
	if node == nil || node.Type != html.ElementNode {
		return "", false
	}
	switch node.DataAtom {
	case atom.Sup:
		var link *html.Node
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.TextNode && strings.TrimSpace(child.Data) == "" {
				continue
			}
			if link != nil || child.Type != html.ElementNode || child.DataAtom != atom.A {
				return "", false
			}
			link = child
		}
		if link == nil {
			return "", false
		}
		return footnoteRefTarget(link)
	case atom.A:
		if !hasClass(node, "footnote-ref") {
			return "", false
		}
		href := strings.TrimSpace(attribute(node, "href"))
		if !strings.HasPrefix(href, "#fn:") || len(href) <= len("#fn:") {
			return "", false
		}
		return strings.TrimPrefix(href, "#"), true
	}
	return "", false
}

func (doc *document) extractFootnotes(root *html.Node) {
	var collectDefs func(*html.Node)
	collectDefs = func(parent *html.Node) {
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != html.ElementNode {
				continue
			}
			if child.DataAtom == atom.Li {
				if id := attribute(child, "id"); strings.HasPrefix(id, "fn:") && len(id) > len("fn:") {
					if _, exists := doc.footnoteDefs[id]; !exists {
						doc.footnoteDefs[id] = child
					}
					continue
				}
			}
			collectDefs(child)
		}
	}
	var walk func(*html.Node)
	walk = func(parent *html.Node) {
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != html.ElementNode {
				continue
			}
			if child.DataAtom == atom.Div && hasClass(child, "footnotes") {
				doc.footnoteContainers[child] = true
				collectDefs(child)
				continue
			}
			walk(child)
		}
	}
	walk(root)
}

func (doc *document) addFootnoteRef(targetID string) (int, bool) {
	if !doc.markdown || doc.inFootnote {
		return 0, false
	}
	def := doc.footnoteDefs[targetID]
	if def == nil {
		return 0, false
	}
	doc.footnoteCount++
	id := doc.footnoteCount
	doc.pendingFootnotes = append(doc.pendingFootnotes, pendingFootnote{id: id, node: def})
	return id, true
}

func (doc *document) writeFootnoteRef(id int) {
	out := doc.out()
	out.write(`<w:r><w:rPr><w:rStyle w:val="`)
	out.escape(doc.charStyle("FootnoteReference"))
	fmt.Fprintf(out, `"/></w:rPr><w:footnoteReference w:id="%d"/></w:r>`, id)
}

func (doc *document) writeFootnoteRefMark(out *limitedBuffer) {
	out.write(`<w:r><w:rPr><w:rStyle w:val="`)
	out.escape(doc.charStyle("FootnoteReference"))
	out.write(`"/></w:rPr><w:footnoteRef/></w:r>`)
}

func firstSignificantChild(parent *html.Node) *html.Node {
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		if ignored(child) {
			continue
		}
		if child.Type == html.TextNode && strings.Trim(child.Data, " \t\n\r\f") == "" {
			continue
		}
		return child
	}
	return nil
}

func (doc *document) renderFootnotes(width int) {
	if len(doc.pendingFootnotes) == 0 {
		return
	}
	doc.inFootnote = true
	defer func() {
		doc.inFootnote = false
		doc.footnoteRefPending = false
	}()

	doc.footnotesBody.write(xml.Header + `<w:footnotes xmlns:w="` + wordNS + `" xmlns:m="` + mathNS + `" xmlns:r="` + relsNS + `" xmlns:wp="` + drawingNS + `wordprocessingDrawing" xmlns:a="` + drawingNS + `main" xmlns:pic="` + drawingNS + `picture">`)
	doc.footnotesBody.write(`<w:footnote w:type="separator" w:id="-1"><w:p><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr><w:r><w:separator/></w:r></w:p></w:footnote>`)
	doc.footnotesBody.write(`<w:footnote w:type="continuationSeparator" w:id="0"><w:p><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr><w:r><w:continuationSeparator/></w:r></w:p></w:footnote>`)
	doc.footnotesRels.write(xml.Header + `<Relationships xmlns="` + packageNS + `relationships">`)

	for _, entry := range doc.pendingFootnotes {
		if doc.hasErr() {
			break
		}
		fmt.Fprintf(&doc.footnotesBody, `<w:footnote w:id="%d">`, entry.id)
		doc.footnoteRefPending = true
		if first := firstSignificantChild(entry.node); first != nil && first.Type == html.ElementNode {
			if first.DataAtom == atom.Table || first.DataAtom == atom.Pre || first.Data == "markstack-vector" {
				doc.writeEmptyFootnoteMarkerParagraph()
			} else if first.DataAtom == atom.P {
				if _, _, ok := doc.singleParagraphVector(first); ok {
					doc.writeEmptyFootnoteMarkerParagraph()
				}
			}
		}
		doc.blocks(entry.node, blockContext{width: width})
		if doc.footnoteRefPending {
			doc.writeEmptyFootnoteMarkerParagraph()
		}
		if !bytes.HasSuffix(doc.footnotesBody.data.Bytes(), []byte(`</w:p>`)) {
			doc.footnotesBody.write(`<w:p/>`)
		}
		doc.footnotesBody.write(`</w:footnote>`)
	}
	doc.footnotesBody.write(`</w:footnotes>`)
	doc.footnotesRels.write(`</Relationships>`)
}

func (doc *document) writeEmptyFootnoteMarkerParagraph() {
	out := &doc.footnotesBody
	doc.footnoteRefPending = false
	out.write(`<w:p><w:pPr><w:pStyle w:val="`)
	out.escape(doc.paragraphStyle("FootnoteText"))
	out.write(`"/></w:pPr>`)
	doc.writeFootnoteRefMark(out)
	out.write(`</w:p>`)
}

func (doc *document) renderFooter() *limitedBuffer {
	out := &limitedBuffer{}
	size := 18
	color := "58646A"
	if doc.theme != nil {
		bodySize, _, _ := themedMetrics(doc.theme)
		size = max(1, (18*bodySize+11)/22)
		color = rgbHex(doc.theme.Muted)
	}
	rPr := fmt.Sprintf(`<w:rPr><w:color w:val="%s"/><w:sz w:val="%d"/><w:szCs w:val="%d"/></w:rPr>`, color, size, size)
	out.write(xml.Header + `<w:ftr xmlns:w="` + wordNS + `" xmlns:r="` + relsNS + `"><w:p><w:pPr><w:jc w:val="center"/></w:pPr>`)
	writeComplexField(out, rPr, " PAGE ")
	out.write(`<w:r>` + rPr + `<w:t xml:space="preserve"> / </w:t></w:r>`)
	writeComplexField(out, rPr, " NUMPAGES ")
	out.write(`</w:p></w:ftr>`)
	return out
}

func writeComplexField(out *limitedBuffer, rPr, instruction string) {
	out.write(`<w:r>` + rPr + `<w:fldChar w:fldCharType="begin"/></w:r>`)
	out.write(`<w:r>` + rPr + `<w:instrText xml:space="preserve">`)
	out.escape(instruction)
	out.write(`</w:instrText></w:r>`)
	out.write(`<w:r>` + rPr + `<w:fldChar w:fldCharType="separate"/></w:r>`)
	out.write(`<w:r>` + rPr + `<w:t>1</w:t></w:r>`)
	out.write(`<w:r>` + rPr + `<w:fldChar w:fldCharType="end"/></w:r>`)
}

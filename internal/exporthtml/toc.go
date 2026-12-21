package exporthtml

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type pdfContentsNode struct{ ast.BaseBlock }

var kindPDFContents = ast.NewNodeKind("MarkStackPDFContents")

func (*pdfContentsNode) Kind() ast.NodeKind { return kindPDFContents }

func (node *pdfContentsNode) Dump(source []byte, level int) {
	ast.DumpHelper(node, source, level, nil, nil)
}

func markPDFContents(root ast.Node, source []byte) {
	for node := root.FirstChild(); node != nil; {
		next := node.NextSibling()
		if node.Kind() == ast.KindParagraph && node.Lines().Len() == 1 && bytes.EqualFold(bytes.TrimSpace(node.Lines().Value(source)), []byte("[TOC]")) {
			root.ReplaceChild(root, node, &pdfContentsNode{})
		}
		node = next
	}
}

func renderPDFContents(writer util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	_, err := writer.WriteString("<markstack-toc></markstack-toc>")
	return ast.WalkSkipChildren, err
}

type htmlHeading struct {
	id    string
	title string
	level int
}

func htmlHeadingLevel(node *htmlnode.Node) int {
	if node == nil || node.Type != htmlnode.ElementNode {
		return 0
	}
	switch node.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return int(node.Data[1] - '0')
	}
	return 0
}

func htmlVisibleText(node *htmlnode.Node) string {
	var parts strings.Builder
	var walk func(*htmlnode.Node)
	walk = func(current *htmlnode.Node) {
		if current.Type == htmlnode.TextNode {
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

func collectHTMLHeadings(container *htmlnode.Node) []htmlHeading {
	var headings []htmlHeading
	var walk func(*htmlnode.Node)
	walk = func(parent *htmlnode.Node) {
		for child := parent.FirstChild; child != nil; child = child.NextSibling {
			if level := htmlHeadingLevel(child); level > 0 {
				title := htmlVisibleText(child)
				if title != "" {
					id := fmt.Sprintf("ms-h-%d", len(headings)+1)
					headings = append(headings, htmlHeading{id: id, title: title, level: level})
					anchor := &htmlnode.Node{
						Type: htmlnode.ElementNode, DataAtom: atom.A, Data: "a",
						Attr: []htmlnode.Attribute{{Key: "class", Val: "markstack-anchor"}, {Key: "id", Val: id}},
					}
					parent.InsertBefore(anchor, child)
				}
				continue
			}
			if child.Type == htmlnode.ElementNode {
				walk(child)
			}
		}
	}
	walk(container)
	return headings
}

func expandInlineHTMLTOC(container *htmlnode.Node, headings []htmlHeading) {
	for child := container.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == htmlnode.ElementNode && child.Data == "markstack-toc" {
			nav := &htmlnode.Node{
				Type: htmlnode.ElementNode, DataAtom: atom.Nav, Data: "nav",
				Attr: []htmlnode.Attribute{{Key: "class", Val: "markstack-toc-inline"}, {Key: "aria-label", Val: "目录"}},
			}
			title := &htmlnode.Node{
				Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div",
				Attr: []htmlnode.Attribute{{Key: "class", Val: "markstack-toc-title"}},
			}
			title.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "目录"})
			nav.AppendChild(title)
			list := &htmlnode.Node{
				Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div",
				Attr: []htmlnode.Attribute{{Key: "class", Val: "markstack-toc-list"}},
			}
			if len(headings) == 0 {
				empty := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Span, Data: "span"}
				empty.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "无标题"})
				list.AppendChild(empty)
			} else {
				for _, entry := range headings {
					link := &htmlnode.Node{
						Type: htmlnode.ElementNode, DataAtom: atom.A, Data: "a",
						Attr: []htmlnode.Attribute{
							{Key: "class", Val: fmt.Sprintf("markstack-toc-link level-%d", entry.level)},
							{Key: "href", Val: "#" + entry.id},
						},
					}
					link.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: entry.title})
					list.AppendChild(link)
				}
			}
			nav.AppendChild(list)
			container.InsertBefore(nav, child)
			container.RemoveChild(child)
		}
		child = next
	}
}

func writeHTMLOutlineSidebar(output io.Writer, headings []htmlHeading, language string) {
	contents := "目录"
	if language == "en" {
		contents = "Contents"
	}
	fmt.Fprintf(output, `<aside class="markstack-outline" aria-label="%[1]s"><strong>%[1]s</strong><details><summary aria-controls="ms-outline-links">%[1]s</summary></details><nav id="ms-outline-links" class="markstack-toc-list" aria-label="%[1]s">`, contents)
	for _, entry := range headings {
		fmt.Fprintf(output, `<a class="markstack-toc-link level-%d" href="#%s">%s</a>`, entry.level, entry.id, html.EscapeString(entry.title))
	}
	io.WriteString(output, `</nav></aside>`)
}

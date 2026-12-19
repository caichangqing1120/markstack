package exportpdf

import (
	"net/url"
	"strings"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"markstack/internal/markdownsyntax"
)

type pdfAnchors struct {
	byID   map[string]int
	byNode map[*htmlnode.Node]int
	marked map[int]bool
}

func (printer *pageRenderer) indexAnchors(main *htmlnode.Node) {
	if main == nil {
		return
	}
	anchors := &pdfAnchors{
		byID:   make(map[string]int),
		byNode: make(map[*htmlnode.Node]int),
		marked: make(map[int]bool),
	}
	usedSlugs := make(map[string]int)

	var walk func(n *htmlnode.Node)
	walk = func(n *htmlnode.Node) {
		if n == nil {
			return
		}
		if n.Type == htmlnode.ElementNode {
			if n.Data == "markstack-toc" {
				return
			}
			if headingLevel(n) > 0 {
				title := printer.headingOutlineTitle(n)
				if title != "" || printer.hasVector(n) {
					var linkID int
					if printer.toc != nil {
						if entry := printer.toc.byNode[n]; entry != nil && entry.id > 0 {
							linkID = entry.id
						}
					}
					if linkID == 0 {
						linkID = printer.pdf.AddLink()
					}
					anchors.byNode[n] = linkID
					if slug := markdownsyntax.HeadingAnchor(title, usedSlugs); slug != "" {
						if _, exists := anchors.byID[slug]; !exists {
							anchors.byID[slug] = linkID
						}
					}
					if rawID := nodeAttr(n, "id"); rawID != "" {
						if _, exists := anchors.byID[rawID]; !exists {
							anchors.byID[rawID] = linkID
						}
					}
				}
			} else if n.DataAtom == atom.Sup || n.DataAtom == atom.Li {
				if id := nodeAttr(n, "id"); (strings.HasPrefix(id, "fn:") || strings.HasPrefix(id, "fnref:")) &&
					(strings.TrimSpace(visible(n)) != "" || printer.hasVector(n)) {
					linkID := printer.pdf.AddLink()
					anchors.byNode[n] = linkID
					if _, exists := anchors.byID[id]; !exists {
						anchors.byID[id] = linkID
					}
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(main)
	if len(anchors.byNode) > 0 {
		printer.anchors = anchors
	}
}

func nodeAttr(node *htmlnode.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func (printer *pageRenderer) nodeAnchorID(node *htmlnode.Node) int {
	if printer == nil || printer.anchors == nil || node == nil {
		return 0
	}
	return printer.anchors.byNode[node]
}

func (printer *pageRenderer) markAnchorNode(node *htmlnode.Node) {
	if id := printer.nodeAnchorID(node); id > 0 {
		printer.markAnchorID(id, printer.pdf.GetY(), printer.pdf.PageNo())
	}
}

func (printer *pageRenderer) markAnchorID(linkID int, y float64, page int) {
	if printer == nil || printer.anchors == nil || linkID <= 0 || page <= 0 {
		return
	}
	if printer.anchors.marked[linkID] {
		return
	}
	printer.pdf.SetLink(linkID, y, page)
	printer.anchors.marked[linkID] = true
}

func (printer *pageRenderer) resolveInternalLink(href string) int {
	if printer == nil || printer.anchors == nil || !strings.HasPrefix(href, "#") {
		return 0
	}
	frag := strings.TrimPrefix(href, "#")
	if frag == "" {
		return 0
	}
	if id := printer.anchors.byID[frag]; id > 0 {
		return id
	}
	if unescaped, err := url.PathUnescape(frag); err == nil && unescaped != "" && unescaped != frag {
		if id := printer.anchors.byID[unescaped]; id > 0 {
			return id
		}
		if slug := markdownsyntax.HeadingSlug(unescaped); slug != "" {
			if id := printer.anchors.byID[slug]; id > 0 {
				return id
			}
		}
	}
	if slug := markdownsyntax.HeadingSlug(frag); slug != "" {
		if id := printer.anchors.byID[slug]; id > 0 {
			return id
		}
	}
	return 0
}

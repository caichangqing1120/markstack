package exportpng

import (
	"image/color"
	"strconv"
	"strings"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Mixed paragraphs keep their source order by flushing the existing wrapped
// text renderer around each native image. Images get their own full-width flow
// box, so their width/alignment cannot cover or erase neighboring text.
func (r *pngRenderer) drawMixedMedia(parent *htmlnode.Node, x, width, size, lineHeight float64, ink color.NRGBA) bool {
	type run struct {
		text  string
		image *htmlnode.Node
	}
	var runs []run
	var text strings.Builder
	flush := func() {
		if value := strings.Join(strings.Fields(text.String()), " "); value != "" {
			runs = append(runs, run{text: value})
		}
		text.Reset()
	}
	var walk func(*htmlnode.Node)
	images := 0
	walk = func(node *htmlnode.Node) {
		if node.Type == htmlnode.TextNode {
			text.WriteString(node.Data)
			return
		}
		if node.Type == htmlnode.ElementNode && node.DataAtom == atom.Img {
			flush()
			runs = append(runs, run{image: node})
			images++
			return
		}
		if node.Type == htmlnode.ElementNode && node.DataAtom == atom.Input && strings.EqualFold(attrVal(node, "type"), "checkbox") {
			if hasAttr(node, "checked") {
				text.WriteString("[x] ")
			} else {
				text.WriteString("[ ] ")
			}
			return
		}
		if node.Data == "markstack-vector" {
			if index, err := strconv.Atoi(attrVal(node, "data-index")); err == nil && index >= 0 && index < len(r.vectors) {
				text.WriteString(r.vectors[index].Body)
			}
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(parent)
	if images == 0 {
		return false
	}
	flush()
	for _, part := range runs {
		if part.image != nil {
			r.drawImageNode(part.image, x, width)
		} else {
			r.drawWrappedParagraph(x, width, size, lineHeight, ink, part.text)
		}
	}
	r.y += 10
	return true
}

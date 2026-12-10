package exporthtml

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// NormalizePublicationFootnoteBacklinks keeps Goldmark's generated backlink
// targets but uses text covered by the bundled publication font. Callers apply
// this only to Markdown; author-written arrows and rich HTML stay untouched.
func NormalizePublicationFootnoteBacklinks(node *html.Node) {
	if node.DataAtom == atom.A && attribute(node, "class") == "footnote-backref" && strings.HasPrefix(attribute(node, "href"), "#fnref:") {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.TextNode && (child.Data == "↩︎" || child.Data == "↩") {
				child.Data = "[back]"
			}
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		NormalizePublicationFootnoteBacklinks(child)
	}
}

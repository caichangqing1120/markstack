package exporthtml

import (
	"html"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func h98PreText(node *htmlnode.Node) (string, bool) {
	if node.Type == htmlnode.ElementNode && node.DataAtom == atom.Pre {
		var b strings.Builder
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			b.WriteString(child.Data)
		}
		return b.String(), true
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if text, ok := h98PreText(child); ok {
			return text, true
		}
	}
	return "", false
}

func TestUnsupportedSectionPreLeadingNewlineMatchesHTMLParse(t *testing.T) {
	cases := []struct {
		name string
		raw  []string
	}{
		{"leading-lf", []string{"\nline1\nline2"}},
		{"leading-crlf", []string{"\r\nline1\r\nline2"}},
		{"leading-cr", []string{"\rline1\rline2"}},
		{"double-leading-lf", []string{"\n\nline1"}},
		{"embedded-crlf", []string{"line1\r\nline2"}},
		{"multi-entry-leading-lf", []string{"", "line1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			legacy := `<section class="unsupported"><h2>原始 HTML（未执行）</h2><pre>` +
				html.EscapeString(strings.Join(tc.raw, "\n")) + `</pre></section>`
			context := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
			nodes, err := htmlnode.ParseFragment(strings.NewReader(legacy), context)
			if err != nil {
				t.Fatal(err)
			}
			var legacyText string
			for _, node := range nodes {
				if text, ok := h98PreText(node); ok {
					legacyText = text
					break
				}
			}
			irText, ok := h98PreText(unsupportedSection(tc.raw))
			if !ok {
				t.Fatal("unsupportedSection did not contain a pre element")
			}
			if irText != legacyText {
				t.Fatalf("pre text mismatch:\n  IR=%q\nHTML=%q", irText, legacyText)
			}
		})
	}
}

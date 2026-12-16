package exporthtml

import (
	"strings"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/codehighlight"
)

const darkDocumentStyle = `@media(prefers-color-scheme:dark){` +
	`:root{color-scheme:dark}` +
	`body{background:#121518;color:#d6dee5}` +
	`main h1,main h2{border-bottom-color:#2b3238}` +
	`blockquote{color:#9ca7b0;border-left-color:#3a4b57}` +
	`code,pre{background:#1a1f24;color:#d6dee5}` +
	`th{background:#1d2228}th,td{border-color:#2b3238}` +
	`a{color:#58a6ff}` +
	`mark{background:#4f4112;color:#f4e3a3}` +
	`kbd{background:#1a1f24;color:#d6dee5;border-color:#3a434c}` +
	`main details{background:#192027;border-color:#2b3238}` +
	`.callout{background:#192027;border-color:#2b3540}` +
	`.callout-note,.callout-info{border-left-color:#3b82f6}` +
	`.callout-tip,.callout-success{border-left-color:#22c55e}` +
	`.callout-warning,.callout-caution{border-left-color:#eab308}` +
	`.callout-important{border-left-color:#a855f7}` +
	`.callout-danger,.callout-error{border-left-color:#ef4444}` +
	`.markstack-outline,.markstack-toc-inline{background:#192027;border-color:#2b3238}` +
	`.unsupported{border-top-color:#2b3238}` +
	`.outline a{color:#9ca7b0}.outline a:hover{background:#1c2228;color:#e6edf3}` +
	`}`

func extractHTMLTitle(headings []htmlHeading) string {
	for _, heading := range headings {
		if heading.level == 1 && strings.TrimSpace(heading.title) != "" {
			return strings.TrimSpace(heading.title)
		}
	}
	for _, heading := range headings {
		if strings.TrimSpace(heading.title) != "" {
			return strings.TrimSpace(heading.title)
		}
	}
	return "墨栈导出"
}

func darkSafeTokenHex(lightHex string) string {
	switch strings.ToUpper(lightHex) {
	case "6E7781":
		return "8B949E"
	case "0A3069":
		return "A5D6FF"
	case "0550AE":
		return "79C0FF"
	case "953800":
		return "FFA657"
	case "CF222E":
		return "FF7B72"
	case "8250DF":
		return "D2A8FF"
	default:
		return lightHex
	}
}

func tokenVarStyle(lightHex string) string {
	key := strings.ToLower(lightHex)
	return "color:var(--tok-" + key + ",#" + lightHex + ")"
}

func darkTokenCSSVars() string {
	pairs := [][2]string{
		{"6E7781", darkSafeTokenHex("6E7781")},
		{"0A3069", darkSafeTokenHex("0A3069")},
		{"0550AE", darkSafeTokenHex("0550AE")},
		{"953800", darkSafeTokenHex("953800")},
		{"CF222E", darkSafeTokenHex("CF222E")},
		{"8250DF", darkSafeTokenHex("8250DF")},
	}
	var b strings.Builder
	b.WriteString(`@media(prefers-color-scheme:dark){:root{`)
	for _, pair := range pairs {
		b.WriteString("--tok-")
		b.WriteString(strings.ToLower(pair[0]))
		b.WriteString(":#")
		b.WriteString(pair[1])
		b.WriteByte(';')
	}
	b.WriteString(`}}`)
	return b.String()
}

func highlightHTMLCodeBlocks(root *htmlnode.Node, langs []string) {
	highlightPreCodeBlocks(root, langs, tokenVarStyle)
}

func highlightPreCodeBlocks(root *htmlnode.Node, langs []string, spanStyle func(hex string) string) {
	idx := 0
	var walk func(*htmlnode.Node)
	walk = func(node *htmlnode.Node) {
		if node == nil || node.Type != htmlnode.ElementNode || node.Data == "svg" {
			return
		}
		if node.DataAtom == atom.Pre {
			lang := ""
			if idx < len(langs) {
				lang = langs[idx]
			}
			idx++
			var codeNode *htmlnode.Node
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == htmlnode.ElementNode && child.DataAtom == atom.Code {
					codeNode = child
					break
				}
			}
			if codeNode != nil {
				var raw strings.Builder
				collectNodePlainText(codeNode, &raw)
				if lang != "" && raw.Len() > 0 {
					if spans := codehighlight.Highlight(raw.String(), lang); len(spans) > 0 {
						for c := codeNode.FirstChild; c != nil; {
							next := c.NextSibling
							codeNode.RemoveChild(c)
							c = next
						}
						for _, sp := range spans {
							if sp.Hex == "" {
								codeNode.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: sp.Text})
								continue
							}
							spanNode := &htmlnode.Node{
								Type:     htmlnode.ElementNode,
								DataAtom: atom.Span,
								Data:     "span",
								Attr:     []htmlnode.Attribute{{Key: "style", Val: spanStyle(sp.Hex)}},
							}
							spanNode.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: sp.Text})
							codeNode.AppendChild(spanNode)
						}
					}
				}
			}
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
}

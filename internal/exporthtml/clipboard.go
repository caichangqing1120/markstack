package exporthtml

import (
	"bytes"
	"errors"
	"strings"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"markstack/internal/markdownsyntax"
)

const (
	maxClipboardImageBytes = 2 << 20
	maxClipboardTotalBytes = 8 << 20
)

// RenderClipboardHTML converts Markdown source into self-contained HTML with
// inline CSS styles and inline SVG/base64 assets suitable for pasting into
// rich-text editors (WeChat Official Account, Feishu, Notion, Word, Mail),
// alongside a clean plain-text fallback without NUL bytes.
func RenderClipboardHTML(source []byte, loadImage func(string) ([]byte, error)) (richHTML string, plainAlt string, err error) {
	fragment, vectors, err := MarkdownFragmentWithVectors(source)
	if err != nil {
		return "", "", err
	}
	var boundedLoad func(string) ([]byte, error)
	if loadImage != nil {
		boundedLoad = func(relative string) ([]byte, error) {
			data, loadErr := loadImage(relative)
			if loadErr != nil {
				return nil, loadErr
			}
			if len(data) > maxClipboardImageBytes {
				return nil, errors.New("clipboard image too large")
			}
			return data, nil
		}
	}

	parseCtx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(fragment), parseCtx)
	if err != nil {
		return "", "", err
	}
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	filter := &sanitizer{
		load:     boundedLoad,
		cache:    make(map[string]imageValue),
		limit:    maxClipboardTotalBytes,
		vectors:  vectors,
		pdf:      false,
		markdown: true,
	}
	for _, node := range nodes {
		if err := filter.append(clean, node); err != nil {
			return "", "", err
		}
	}

	headings := collectHTMLHeadings(clean)
	expandInlineHTMLTOC(clean, headings)

	applyClipboardInlineStyles(clean, false)
	clean.Attr = appendOrReplaceAttr(clean.Attr, "style",
		"font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,'PingFang SC','Microsoft YaHei',sans-serif;font-size:15px;line-height:1.7;color:#1f2329;")

	var out bytes.Buffer
	if err := htmlnode.Render(&out, clean); err != nil {
		return "", "", err
	}
	if out.Len() > maxClipboardTotalBytes {
		return "", "", ErrTooLarge
	}

	richHTML = strings.ReplaceAll(out.String(), "\x00", "")
	plainAlt = extractClipboardPlainText(clean)
	if plainAlt == "" {
		plainAlt = strings.TrimSpace(strings.ReplaceAll(string(source), "\x00", ""))
	}
	return richHTML, plainAlt, nil
}

func applyClipboardInlineStyles(node *htmlnode.Node, insidePre bool) {
	if node == nil || node.Type != htmlnode.ElementNode {
		return
	}
	if node.Data == "svg" {
		return
	}
	if style := clipboardNodeStyle(node, insidePre); style != "" {
		node.Attr = mergeInlineStyle(node.Attr, style)
	}
	nextPre := insidePre || node.DataAtom == atom.Pre
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		applyClipboardInlineStyles(child, nextPre)
	}
}

func clipboardNodeStyle(node *htmlnode.Node, insidePre bool) string {
	classes := strings.Fields(attribute(node, "class"))
	hasClass := func(name string) bool {
		for _, c := range classes {
			if c == name {
				return true
			}
		}
		return false
	}

	var extra string
	if hasClass("markstack-centered-heading") {
		extra = "text-align:center;"
	}
	if hasClass("markstack-math-block") || hasClass("markstack-diagram") {
		return "margin:14px 0;text-align:center;"
	}
	if hasClass("markstack-math-inline") {
		return "display:inline-block;vertical-align:middle;"
	}
	if node.DataAtom == atom.Div {
		if alert, ok := markdownsyntax.AlertClass(attribute(node, "class")); ok {
			hex := alertHexColor(alert.RGB)
			return "margin:0 0 12px;padding:10px 14px;border-left:4px solid " + hex + ";background:#f8fafc;border-radius:4px;"
		}
	}
	if node.DataAtom == atom.P && hasClass("callout-title") {
		return "margin:0 0 6px;font-weight:600;color:#1f2329;"
	}

	switch node.DataAtom {
	case atom.H1:
		return extra + "margin:20px 0 12px;font-size:24px;font-weight:600;line-height:1.3;color:#1f2329;"
	case atom.H2:
		return extra + "margin:18px 0 10px;font-size:20px;font-weight:600;line-height:1.35;color:#1f2329;"
	case atom.H3:
		return extra + "margin:16px 0 8px;font-size:17px;font-weight:600;line-height:1.4;color:#1f2329;"
	case atom.H4:
		return extra + "margin:14px 0 6px;font-size:15px;font-weight:600;line-height:1.45;color:#1f2329;"
	case atom.H5:
		return extra + "margin:12px 0 6px;font-size:14px;font-weight:600;line-height:1.45;color:#1f2329;"
	case atom.H6:
		return extra + "margin:12px 0 6px;font-size:13px;font-weight:600;line-height:1.45;color:#57606a;"
	case atom.P:
		return "margin:0 0 12px;"
	case atom.Blockquote:
		return "margin:0 0 12px;padding:4px 0 4px 14px;border-left:4px solid #d0d7de;color:#57606a;"
	case atom.Ul, atom.Ol:
		return "margin:0 0 12px;padding-left:24px;"
	case atom.Li:
		return "margin:4px 0;"
	case atom.Pre:
		return "margin:0 0 12px;padding:12px 14px;background:#f6f8fa;border:1px solid #e5e7eb;border-radius:6px;overflow-x:auto;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:13px;line-height:1.5;color:#1f2329;"
	case atom.Code:
		if insidePre {
			return "background:transparent;padding:0;font-family:inherit;font-size:inherit;"
		}
		return "background:#f3f4f6;padding:2px 5px;border-radius:4px;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:0.9em;color:#1f2329;"
	case atom.Table:
		return "border-collapse:collapse;margin:0 0 12px;width:100%;font-size:14px;"
	case atom.Th:
		return "border:1px solid #d0d7de;padding:6px 10px;background:#f6f8fa;font-weight:600;text-align:left;"
	case atom.Td:
		return "border:1px solid #d0d7de;padding:6px 10px;"
	case atom.A:
		return "color:#0969da;text-decoration:none;"
	case atom.Hr:
		return "border:none;border-top:1px solid #d0d7de;margin:16px 0;"
	case atom.Img:
		return "max-width:100%;height:auto;border-radius:4px;"
	case atom.Mark:
		return "background:#fff3a3;color:#1f2329;padding:0 2px;border-radius:2px;"
	case atom.Del, atom.S, atom.Strike:
		return "text-decoration:line-through;color:#6e7781;"
	default:
		return extra
	}
}

func alertHexColor(rgb [3]uint8) string {
	const hex = "0123456789ABCDEF"
	return "#" + string([]byte{
		hex[rgb[0]>>4], hex[rgb[0]&0xf],
		hex[rgb[1]>>4], hex[rgb[1]&0xf],
		hex[rgb[2]>>4], hex[rgb[2]&0xf],
	})
}

func mergeInlineStyle(attrs []htmlnode.Attribute, added string) []htmlnode.Attribute {
	for i, attr := range attrs {
		if attr.Key == "style" {
			existing := strings.TrimSpace(attr.Val)
			if existing != "" && !strings.HasSuffix(existing, ";") {
				existing += ";"
			}
			attrs[i].Val = existing + added
			return attrs
		}
	}
	return append(attrs, htmlnode.Attribute{Key: "style", Val: added})
}

func appendOrReplaceAttr(attrs []htmlnode.Attribute, key, val string) []htmlnode.Attribute {
	for i, attr := range attrs {
		if attr.Key == key {
			attrs[i].Val = val
			return attrs
		}
	}
	return append(attrs, htmlnode.Attribute{Key: key, Val: val})
}

func extractClipboardPlainText(root *htmlnode.Node) string {
	var parts []string
	var walk func(*htmlnode.Node)
	walk = func(node *htmlnode.Node) {
		if node == nil {
			return
		}
		if node.Type == htmlnode.TextNode {
			text := strings.ReplaceAll(node.Data, "\x00", "")
			if text != "" {
				parts = append(parts, text)
			}
			return
		}
		if node.Type == htmlnode.ElementNode && node.Data == "svg" {
			if aria := attribute(node, "aria-label"); aria != "" {
				parts = append(parts, aria)
			}
			return
		}
		if node.Type == htmlnode.ElementNode && node.DataAtom == atom.Img {
			if alt := attribute(node, "alt"); alt != "" {
				parts = append(parts, alt)
			}
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if node.Type == htmlnode.ElementNode {
			switch node.DataAtom {
			case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Li, atom.Blockquote, atom.Pre, atom.Tr, atom.Div:
				parts = append(parts, "\n")
			}
		}
	}
	walk(root)
	lines := strings.Split(strings.Join(parts, ""), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return strings.ReplaceAll(strings.Join(out, "\n"), "\x00", "")
}

package exporthtml

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"markstack/internal/markdownsyntax"
)

// ClipboardTheme identifies the visual preset applied to inline-styled Rich
// HTML clipboard output.
type ClipboardTheme string

const (
	ClipboardThemeClassic    ClipboardTheme = "classic"
	ClipboardThemeWechatBlue ClipboardTheme = "wechat-blue"
	ClipboardThemeEditorial  ClipboardTheme = "editorial"
	ClipboardThemeDarkCode   ClipboardTheme = "dark-code"
)

const (
	maxClipboardImageBytes = 2 << 20
	maxClipboardTotalBytes = 8 << 20
)

// RenderClipboardHTML converts Markdown source into self-contained HTML using
// the Classic theme alongside a clean plain-text fallback without NUL bytes.
func RenderClipboardHTML(source []byte, loadImage func(string) ([]byte, error)) (richHTML string, plainAlt string, err error) {
	return RenderClipboardHTMLWithTheme(source, ClipboardThemeClassic, loadImage)
}

// RenderClipboardHTMLWithTheme converts Markdown source into self-contained HTML
// with theme-aware inline CSS, syntax-highlighted code blocks, inline SVG
// vectors, and bounded base64 images.
func RenderClipboardHTMLWithTheme(source []byte, theme ClipboardTheme, loadImage func(string) ([]byte, error)) (richHTML string, plainAlt string, err error) {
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
	preLangs := collectPreLanguages(nodes)
	if theme == "" {
		theme = ClipboardThemeClassic
	}
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	filter := &sanitizer{
		load:     boundedLoad,
		cache:    make(map[string]imageValue),
		limit:    maxClipboardTotalBytes,
		vectors:  vectors,
		pdf:      false,
		markdown: true,
		// Match RenderPublishHTML: keep clean inline <svg> even for WeChat Blue,
		// because WeChat Official Accounts strips data:image/png URIs on paste
		// while preserving inline <svg> elements with inline attributes.
		rasterizeVectors: wechatRasterizeVectors,
	}
	for _, node := range nodes {
		if err := filter.append(clean, node); err != nil {
			return "", "", err
		}
	}

	headings := collectHTMLHeadings(clean)
	expandInlineHTMLTOC(clean, headings)

	highlightClipboardCodeBlocks(clean, theme, preLangs)
	applyClipboardInlineStyles(clean, theme, false)
	if theme == ClipboardThemeWechatBlue {
		appendWeChatLinkFootnotes(clean)
	}
	clean.Attr = appendOrReplaceAttr(clean.Attr, "style", clipboardRootStyle(theme))

	var out bytes.Buffer
	if err := renderHTMLNode(&out, clean); err != nil {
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

func clipboardRootStyle(theme ClipboardTheme) string {
	switch theme {
	case ClipboardThemeEditorial:
		return "font-family:'Songti SC','Noto Serif SC',Georgia,serif;font-size:16px;line-height:1.8;color:#222222;"
	case ClipboardThemeWechatBlue:
		return "font-family:-apple-system,BlinkMacSystemFont,'PingFang SC','Microsoft YaHei',sans-serif;font-size:15px;line-height:1.75;color:#1f2329;"
	default:
		return "font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,'PingFang SC','Microsoft YaHei',sans-serif;font-size:15px;line-height:1.7;color:#1f2329;"
	}
}

func collectPreLanguages(nodes []*htmlnode.Node) []string {
	var langs []string
	var walk func(*htmlnode.Node)
	walk = func(node *htmlnode.Node) {
		if node == nil || node.Type != htmlnode.ElementNode {
			return
		}
		if node.DataAtom == atom.Pre {
			lang := ""
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == htmlnode.ElementNode && child.DataAtom == atom.Code {
					lang = codeLanguageFromClass(attribute(child, "class"))
					break
				}
			}
			langs = append(langs, lang)
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	return langs
}

func highlightClipboardCodeBlocks(root *htmlnode.Node, theme ClipboardTheme, langs []string) {
	dark := theme == ClipboardThemeDarkCode
	highlightPreCodeBlocks(root, langs, func(hex string) string {
		return "color:#" + darkCodeHex(hex, dark) + ";"
	})
}

func darkCodeHex(hex string, dark bool) string {
	if !dark {
		return hex
	}
	switch hex {
	case "CF222E":
		return "FF7B72"
	case "0A3069":
		return "A5D6FF"
	case "6E7781":
		return "8B949E"
	case "0550AE":
		return "79C0FF"
	case "8250DF":
		return "D2A8FF"
	case "953800":
		return "FFA657"
	default:
		return hex
	}
}

func codeLanguageFromClass(classAttr string) string {
	for _, cls := range strings.Fields(classAttr) {
		if strings.HasPrefix(cls, "language-") {
			return strings.TrimPrefix(cls, "language-")
		}
	}
	return ""
}

func collectNodePlainText(node *htmlnode.Node, out *strings.Builder) {
	if node == nil {
		return
	}
	if node.Type == htmlnode.TextNode {
		out.WriteString(node.Data)
		return
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		collectNodePlainText(child, out)
	}
}

func applyClipboardInlineStyles(node *htmlnode.Node, theme ClipboardTheme, insidePre bool) {
	if !insidePre {
		wrapWideClipboardTables(node)
	}
	applyClipboardInlineStylesRec(node, theme, insidePre)
}

func applyClipboardInlineStylesRec(node *htmlnode.Node, theme ClipboardTheme, insidePre bool) {
	if node == nil || node.Type != htmlnode.ElementNode {
		return
	}
	if node.Data == "svg" {
		return
	}
	if style := clipboardNodeStyle(node, theme, insidePre); style != "" {
		node.Attr = mergeInlineStyle(node.Attr, style)
	}
	nextPre := insidePre || node.DataAtom == atom.Pre
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		applyClipboardInlineStylesRec(child, theme, nextPre)
	}
}

const wideTableWrapperStyle = "overflow-x:auto;-webkit-overflow-scrolling:touch;margin:0 0 12px;"

func isTableScrollWrapper(node *htmlnode.Node) bool {
	if node == nil || node.Type != htmlnode.ElementNode || node.DataAtom != atom.Section {
		return false
	}
	return strings.Contains(attribute(node, "style"), "overflow-x:auto")
}

func isInsideWrappedWideTable(node *htmlnode.Node) bool {
	for cur := node.Parent; cur != nil; cur = cur.Parent {
		if cur.Type == htmlnode.ElementNode && cur.DataAtom == atom.Table {
			return isTableScrollWrapper(cur.Parent)
		}
	}
	return false
}

func measureClipboardTable(table *htmlnode.Node) (cols int, totalDisplayWidth int) {
	var colWidths []int
	var walk func(*htmlnode.Node)
	walk = func(n *htmlnode.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != htmlnode.ElementNode {
				continue
			}
			if c.DataAtom == atom.Table {
				continue
			}
			if c.DataAtom == atom.Tr {
				idx := 0
				for cell := c.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.Type == htmlnode.ElementNode && (cell.DataAtom == atom.Th || cell.DataAtom == atom.Td) {
						var text strings.Builder
						collectNodePlainText(cell, &text)
						w := estimateTableCellWidth(strings.TrimSpace(text.String()))
						if idx >= len(colWidths) {
							colWidths = append(colWidths, w)
						} else if w > colWidths[idx] {
							colWidths[idx] = w
						}
						idx++
					}
				}
				if idx > cols {
					cols = idx
				}
				continue
			}
			walk(c)
		}
	}
	walk(table)
	for _, w := range colWidths {
		totalDisplayWidth += w
	}
	return cols, totalDisplayWidth
}

func estimateTableCellWidth(s string) int {
	width := 0
	for _, r := range s {
		if r > 0x7f {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func isWideClipboardTable(table *htmlnode.Node) bool {
	cols, totalWidth := measureClipboardTable(table)
	return cols >= 4 || totalWidth >= 48
}

func wideTableMinWidthPx(table *htmlnode.Node) int {
	cols, totalWidth := measureClipboardTable(table)
	minPx := max(560, cols*130)
	if est := totalWidth * 9; est > minPx {
		minPx = est
	}
	return min(minPx, 1400)
}

// wrapWideClipboardTables idempotently wraps wide <table> elements inside a
// horizontal-scroll <section> container for WeChat and generic clipboard output.
func wrapWideClipboardTables(root *htmlnode.Node) {
	if root == nil {
		return
	}
	var walk func(*htmlnode.Node)
	walk = func(node *htmlnode.Node) {
		for child := node.FirstChild; child != nil; {
			next := child.NextSibling
			if child.Type == htmlnode.ElementNode {
				if child.DataAtom == atom.Table {
					if isWideClipboardTable(child) && !isTableScrollWrapper(node) {
						wrapper := &htmlnode.Node{
							Type:     htmlnode.ElementNode,
							DataAtom: atom.Section,
							Data:     "section",
							Attr:     []htmlnode.Attribute{{Key: "style", Val: wideTableWrapperStyle}},
						}
						node.InsertBefore(wrapper, child)
						node.RemoveChild(child)
						wrapper.AppendChild(child)
					}
					child = next
					continue
				}
				if child.Data != "svg" {
					walk(child)
				}
			}
			child = next
		}
	}
	walk(root)
}

func clipboardNodeStyle(node *htmlnode.Node, theme ClipboardTheme, insidePre bool) string {
	classes := strings.Fields(attribute(node, "class"))
	hasClass := func(name string) bool {
		for _, c := range classes {
			if c == name {
				return true
			}
		}
		return false
	}

	accent := "#0969da"
	quoteBorder := "#d0d7de"
	quoteColor := "#57606a"
	headingAccent := ""
	preStyle := "margin:0 0 12px;padding:12px 14px;background:#f6f8fa;border:1px solid #e5e7eb;border-radius:6px;overflow-x:auto;-webkit-overflow-scrolling:touch;white-space:pre;word-wrap:normal;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:13px;line-height:1.5;color:#1f2329;"
	thBg := "#f6f8fa"

	switch theme {
	case ClipboardThemeWechatBlue:
		accent = "#1d4ed8"
		quoteBorder = "#3b82f6"
		headingAccent = "border-left:4px solid #2563eb;padding-left:10px;"
		thBg = "#eff6ff"
	case ClipboardThemeEditorial:
		accent = "#b91c1c"
		quoteBorder = "#dc2626"
		headingAccent = "border-bottom:1px solid #e5e7eb;padding-bottom:6px;"
		thBg = "#fef2f2"
	case ClipboardThemeDarkCode:
		accent = "#2563eb"
		preStyle = "margin:0 0 12px;padding:14px 16px;background:#0d1117;border:1px solid #30363d;border-radius:8px;overflow-x:auto;-webkit-overflow-scrolling:touch;white-space:pre;word-wrap:normal;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:13px;line-height:1.55;color:#e6edf3;"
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
		return extra + headingAccent + "margin:18px 0 10px;font-size:20px;font-weight:600;line-height:1.35;color:#1f2329;"
	case atom.H3:
		return extra + "margin:16px 0 8px;font-size:17px;font-weight:600;line-height:1.4;color:#1f2329;"
	case atom.H4:
		return extra + "margin:14px 0 6px;font-size:15px;font-weight:600;line-height:1.45;color:#1f2329;"
	case atom.H5:
		return extra + "margin:12px 0 6px;font-size:14px;font-weight:600;line-height:1.45;color:#1f2329;"
	case atom.H6:
		return extra + "margin:12px 0 6px;font-size:13px;font-weight:600;line-height:1.45;color:" + quoteColor + ";"
	case atom.P:
		return "margin:0 0 12px;"
	case atom.Blockquote:
		return "margin:0 0 12px;padding:4px 0 4px 14px;border-left:4px solid " + quoteBorder + ";color:" + quoteColor + ";"
	case atom.Ul, atom.Ol:
		return "margin:0 0 12px;padding-left:24px;"
	case atom.Li:
		return "margin:4px 0;"
	case atom.Pre:
		return preStyle
	case atom.Code:
		if insidePre {
			return "background:transparent;padding:0;white-space:pre;word-wrap:normal;overflow-x:auto;-webkit-overflow-scrolling:touch;font-family:inherit;font-size:inherit;color:inherit;"
		}
		return "background:#f3f4f6;padding:2px 5px;border-radius:4px;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:0.9em;color:#1f2329;"
	case atom.Table:
		if isTableScrollWrapper(node.Parent) {
			return fmt.Sprintf("border-collapse:collapse;margin:0;width:100%%;min-width:%dpx;font-size:14px;", wideTableMinWidthPx(node))
		}
		return "border-collapse:collapse;margin:0 0 12px;width:100%;font-size:14px;"
	case atom.Th:
		align := "text-align:left;"
		if strings.Contains(attribute(node, "style"), "text-align:") {
			align = ""
		}
		wrap := ""
		if isInsideWrappedWideTable(node) {
			wrap = "white-space:nowrap;"
		}
		return "border:1px solid #d0d7de;padding:6px 10px;background:" + thBg + ";font-weight:600;" + wrap + align
	case atom.Td:
		return "border:1px solid #d0d7de;padding:6px 10px;"
	case atom.A:
		return "color:" + accent + ";text-decoration:none;"
	case atom.Hr:
		return "border:none;border-top:1px solid #d0d7de;margin:16px 0;"
	case atom.Img:
		if hasClass("markstack-vector-inline-raster") || hasClass("markstack-vector-raster") {
			return ""
		}
		if strings.Contains(attribute(node, "style"), "max-width:") {
			return "display:block;height:auto;border-radius:4px;"
		}
		return "display:block;max-width:100%;height:auto;border-radius:4px;"
	case atom.Mark:
		return "background:#fff3a3;color:#1f2329;padding:0 2px;border-radius:2px;"
	case atom.Kbd:
		return "display:inline-block;padding:1px 5px;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:0.86em;color:#1f2329;background:#f3f4f6;border:1px solid #cbd5e1;border-bottom-width:2px;border-radius:4px;"
	case atom.Details:
		return "margin:0 0 12px;padding:8px 14px;border:1px solid #d0d7de;border-radius:6px;background:#f8fafc;"
	case atom.Summary:
		return "font-weight:600;color:#1f2329;"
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
			case atom.Br, atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Li, atom.Blockquote, atom.Pre, atom.Tr, atom.Div:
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

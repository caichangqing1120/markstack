package htmltomd

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const maxHTMLInputBytes = 4 << 20

var headingTagRe = regexp.MustCompile(`^h([1-6])$`)

// Convert translates HTML (including Windows CF_HTML headers) into
// clean GFM Markdown. ok is true only when meaningful rich structure or inline
// formatting is present and non-empty Markdown is produced. The explicit
// Markdown command and legacy document conversion preserve image references.
func Convert(rawHTML string) (string, bool) {
	return convert(rawHTML, converter{preserveImageURLs: true})
}

// ConvertAutomaticPaste preserves local images and omits remote references.
func ConvertAutomaticPaste(rawHTML string) (string, bool) {
	return convert(rawHTML, converter{})
}

// ConvertForPaste keeps semantic block structure. Matching the destination
// style discards inline presentation. Clipboard images remain text labels.
func ConvertForPaste(rawHTML string, matchStyle bool) (string, bool) {
	return convert(rawHTML, converter{explicit: true, matchStyle: matchStyle})
}

func convert(rawHTML string, c converter) (string, bool) {
	if rawHTML == "" || len(rawHTML) > maxHTMLInputBytes || strings.ContainsRune(rawHTML, '\x00') {
		return "", false
	}
	fragment := stripCFHTML(rawHTML)
	parseCtx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(strings.NewReader(fragment), parseCtx)
	if err != nil || len(nodes) == 0 {
		return "", false
	}
	root := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, n := range nodes {
		root.AppendChild(n)
	}

	out := c.blocks(root, 0)
	out = collapseBlankLines(strings.TrimSpace(out))
	if out == "" || !c.sawRich && !c.explicit {
		return "", false
	}
	return out, true
}

// ConvertTSV converts spreadsheet tab-separated rows (>=2 rows, >=2 uniform
// columns) into a GFM Markdown table.
func ConvertTSV(rawText string) (string, bool) {
	if rawText == "" || !strings.ContainsRune(rawText, '\t') || len(rawText) > maxHTMLInputBytes {
		return "", false
	}
	normalized := strings.ReplaceAll(rawText, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 2 || len(lines) > 1000 {
		return "", false
	}
	rows := make([][]string, len(lines))
	cols := 0
	for i, line := range lines {
		cells := strings.Split(line, "\t")
		if len(cells) < 2 || len(cells) > 32 {
			return "", false
		}
		if cols == 0 {
			cols = len(cells)
		} else if len(cells) != cols {
			return "", false
		}
		for j, cell := range cells {
			cells[j] = escapeTableCell(strings.TrimSpace(cell))
		}
		rows[i] = cells
	}
	var out strings.Builder
	writeTableRow(&out, rows[0])
	out.WriteString("|")
	for range cols {
		out.WriteString(" --- |")
	}
	out.WriteByte('\n')
	for _, row := range rows[1:] {
		writeTableRow(&out, row)
	}
	return strings.TrimRight(out.String(), "\n"), true
}

// ConvertCSV converts clean RFC 4180 comma-separated tabular data (>=2 rows and >=3
// uniform columns, or >=3 rows and >=2 uniform short columns) into a GFM Markdown table
// while avoiding false positives on ordinary prose containing commas.
func ConvertCSV(rawText string) (string, bool) {
	if rawText == "" || !strings.ContainsRune(rawText, ',') || len(rawText) > maxHTMLInputBytes {
		return "", false
	}
	normalized := strings.TrimSpace(strings.ReplaceAll(rawText, "\r\n", "\n"))
	if strings.Contains(normalized, "\n\n") || strings.HasPrefix(normalized, "|") || strings.HasPrefix(normalized, "#") || strings.HasPrefix(normalized, "```") {
		return "", false
	}
	rawLines := strings.Split(normalized, "\n")
	if len(rawLines) < 2 || len(rawLines) > 1000 {
		return "", false
	}
	for _, ln := range rawLines {
		if len(ln) > 360 {
			return "", false
		}
	}
	reader := csv.NewReader(strings.NewReader(normalized))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil || len(records) < 2 || len(records) > 1000 {
		return "", false
	}
	cols := len(records[0])
	if cols < 2 || cols > 32 {
		return "", false
	}
	if cols == 2 && len(records) < 3 {
		return "", false
	}
	for i := range records {
		if len(records[i]) != cols {
			return "", false
		}
		for j := range records[i] {
			val := strings.TrimSpace(records[i][j])
			if strings.ContainsAny(val, "\r\n") || len(val) > 120 {
				return "", false
			}
			records[i][j] = escapeTableCell(val)
		}
	}
	var out strings.Builder
	writeTableRow(&out, records[0])
	out.WriteString("|")
	for range cols {
		out.WriteString(" --- |")
	}
	out.WriteByte('\n')
	for _, row := range records[1:] {
		writeTableRow(&out, row)
	}
	return strings.TrimRight(out.String(), "\n"), true
}

func stripCFHTML(raw string) string {
	const startTag = "<!--StartFragment-->"
	const endTag = "<!--EndFragment-->"
	if s := strings.Index(raw, startTag); s >= 0 {
		rest := raw[s+len(startTag):]
		if e := strings.Index(rest, endTag); e >= 0 {
			return rest[:e]
		}
		return rest
	}
	if strings.HasPrefix(raw, "Version:") {
		if idx := strings.IndexByte(raw, '<'); idx >= 0 {
			return raw[idx:]
		}
	}
	return raw
}

type converter struct {
	sawRich, explicit, matchStyle bool
	preserveImageURLs             bool
}

func (c *converter) blocks(parent *htmlnode.Node, listDepth int) string {
	var out strings.Builder
	var inlineBuf bytes.Buffer
	flushInline := func() {
		if inlineBuf.Len() == 0 {
			return
		}
		text := c.paragraphText(inlineBuf.String())
		inlineBuf.Reset()
		if text != "" {
			out.WriteString(text)
			out.WriteString("\n\n")
		}
	}

	for n := parent.FirstChild; n != nil; n = n.NextSibling {
		if ignoredNode(n) {
			continue
		}
		if n.Type == htmlnode.ElementNode && isBlockAtom(n.DataAtom) {
			flushInline()
			out.WriteString(c.blockNode(n, listDepth))
			continue
		}
		c.writeInline(&inlineBuf, n)
	}
	flushInline()
	return out.String()
}

func (c *converter) blockNode(n *htmlnode.Node, listDepth int) string {
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		m := headingTagRe.FindStringSubmatch(n.Data)
		level := 1
		if len(m) == 2 {
			level = int(m[1][0] - '0')
		}
		title := c.paragraphText(c.inlineChildren(n))
		if title == "" {
			return ""
		}
		c.sawRich = true
		return strings.Repeat("#", level) + " " + title + "\n\n"
	case atom.P:
		text := c.paragraphText(c.inlineChildren(n))
		if text == "" {
			return ""
		}
		return text + "\n\n"
	case atom.Hr:
		c.sawRich = true
		return "---\n\n"
	case atom.Pre:
		c.sawRich = true
		return renderCodeFence(n) + "\n\n"
	case atom.Blockquote:
		c.sawRich = true
		inner := strings.TrimSpace(c.blocks(n, listDepth))
		if inner == "" {
			return ""
		}
		lines := strings.Split(inner, "\n")
		for i, line := range lines {
			if line == "" {
				lines[i] = ">"
			} else {
				lines[i] = "> " + line
			}
		}
		return strings.Join(lines, "\n") + "\n\n"
	case atom.Ul, atom.Ol:
		c.sawRich = true
		return c.renderList(n, listDepth) + "\n"
	case atom.Table:
		c.sawRich = true
		return c.renderTable(n)
	case atom.Div, atom.Section, atom.Article, atom.Main, atom.Header, atom.Footer, atom.Figure, atom.Figcaption:
		return c.blocks(n, listDepth)
	default:
		text := c.paragraphText(c.inlineChildren(n))
		if text == "" {
			return ""
		}
		return text + "\n\n"
	}
}

func (c *converter) renderList(list *htmlnode.Node, depth int) string {
	var out strings.Builder
	ordered := list.DataAtom == atom.Ol
	indent := strings.Repeat("  ", depth)
	index := 1
	for item := list.FirstChild; item != nil; item = item.NextSibling {
		if item.Type != htmlnode.ElementNode || item.DataAtom != atom.Li {
			continue
		}
		marker := "- "
		if ordered {
			marker = fmt.Sprintf("%d. ", index)
			index++
		}
		if taskPrefix, hasTask := liTaskPrefix(item); hasTask {
			marker = "- " + taskPrefix
		}
		var inlineParts bytes.Buffer
		var nested strings.Builder
		for ch := item.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type == htmlnode.ElementNode && (ch.DataAtom == atom.Ul || ch.DataAtom == atom.Ol) {
				nested.WriteString(c.renderList(ch, depth+1))
			} else if ch.Type == htmlnode.ElementNode && ch.DataAtom == atom.Input && attr(ch, "type") == "checkbox" {
				continue
			} else {
				c.writeInline(&inlineParts, ch)
			}
		}
		text := c.paragraphText(inlineParts.String())
		if text != "" {
			out.WriteString(indent + marker + text + "\n")
		} else if nested.Len() > 0 {
			out.WriteString(indent + marker + "\n")
		}
		if nested.Len() > 0 {
			out.WriteString(nested.String())
		}
	}
	return out.String()
}

func (c *converter) renderTable(tbl *htmlnode.Node) string {
	var rows [][]string
	var walk func(*htmlnode.Node)
	walk = func(n *htmlnode.Node) {
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type != htmlnode.ElementNode {
				continue
			}
			if ch.DataAtom == atom.Tr {
				var row []string
				for cell := ch.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.DataAtom == atom.Th || cell.DataAtom == atom.Td {
						txt := strings.Join(strings.Fields(c.inlineChildren(cell)), " ")
						if !c.explicit {
							txt = escapeTableCell(txt)
						}
						row = append(row, txt)
					}
				}
				if len(row) > 0 {
					rows = append(rows, row)
				}
				continue
			}
			walk(ch)
		}
	}
	walk(tbl)
	if len(rows) == 0 {
		return ""
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	var out strings.Builder
	padRow := func(r []string) []string {
		out := make([]string, cols)
		copy(out, r)
		return out
	}
	writeTableRow(&out, padRow(rows[0]))
	out.WriteString("|")
	for range cols {
		out.WriteString(" --- |")
	}
	out.WriteByte('\n')
	for _, r := range rows[1:] {
		writeTableRow(&out, padRow(r))
	}
	out.WriteByte('\n')
	return out.String()
}

func (c *converter) text(value string) string {
	value = normalizeInlineSpace(value)
	if !c.explicit {
		return value
	}
	return clipboardEscapes.Replace(value)
}

var clipboardDestination = strings.NewReplacer("(", "%28", ")", "%29", " ", "%20", "\\", "%5C", "<", "%3C", ">", "%3E", "|", "%7C")

var clipboardBlockMarker = regexp.MustCompile(`(?m)^ *(?:[0-9]{1,9}[.)](?: |$)|[#>+-]|= *$)`)

// Word and browsers may split a list marker, or a version number, across
// multiple spans. Only the completed visible line tells them apart.
func (c *converter) paragraphText(value string) string {
	value = strings.TrimSpace(value)
	if !c.explicit {
		return value
	}
	return clipboardBlockMarker.ReplaceAllStringFunc(value, func(prefix string) string {
		at := len(strings.TrimRight(prefix, " ")) - 1
		return prefix[:at] + "\\" + prefix[at:]
	})
}

var clipboardEscapes = strings.NewReplacer(
	"&", "&amp;", "<", "&lt;", "\\", "\\\\", "*", "\\*", "_", "\\_",
	"![", "\\!\\[", "[", "\\[", "]", "\\]", "`", "\\`", "~", "\\~", "$", "\\$", "^", "\\^",
	"==", "\\=\\=", "|", "\\|",
)

// Keep spaces outside emphasis delimiters, including whitespace between
// neighboring Word spans. An all-space span should still separate words.
func (c *converter) styledText(value, open, close string) string {
	body := strings.TrimSpace(value)
	if body == "" {
		return value
	}
	c.sawRich = true
	start := strings.Index(value, body)
	return value[:start] + open + body + close + value[start+len(body):]
}

func (c *converter) inlineChildren(parent *htmlnode.Node) string {
	var out bytes.Buffer
	for ch := parent.FirstChild; ch != nil; ch = ch.NextSibling {
		c.writeInline(&out, ch)
	}
	return out.String()
}

func (c *converter) writeInline(out *bytes.Buffer, n *htmlnode.Node) {
	value := c.inlineNode(n)
	if c.explicit && out.Len() > 0 && value != "" {
		// A literal ! followed by a generated link would turn it into an
		// image. Separate literal equals signs split between sibling spans.
		prev := out.Bytes()
		last := prev[len(prev)-1]
		splitEquals := last == '=' && value[0] == '='
		if last == '!' && value[0] == '[' || splitEquals && !bytes.HasSuffix(prev, []byte("==")) && !bytes.HasSuffix(prev, []byte("\\=")) {
			out.Truncate(out.Len() - 1)
			out.WriteByte('\\')
			out.WriteByte(last)
		}
		if splitEquals && !strings.HasPrefix(value, "==") {
			out.WriteByte('\\')
		}
	}
	out.WriteString(value)
}

func (c *converter) inlineNode(n *htmlnode.Node) string {
	if ignoredNode(n) {
		return ""
	}
	if n.Type == htmlnode.TextNode {
		return c.text(n.Data)
	}
	if n.Type != htmlnode.ElementNode {
		return ""
	}
	if c.matchStyle {
		switch n.DataAtom {
		case atom.Strong, atom.B, atom.Em, atom.I, atom.Del, atom.S, atom.Strike, atom.Mark, atom.U:
			return c.inlineChildren(n)
		}
	}
	switch n.DataAtom {
	case atom.Br:
		return "  \n"
	case atom.U, atom.Mark:
		inner := c.inlineChildren(n)
		if !c.explicit {
			return inner
		}
		if n.DataAtom == atom.U {
			return c.styledText(inner, "<u>", "</u>")
		}
		return c.styledText(inner, "==", "==")
	case atom.Strong, atom.B:
		return c.styledText(c.inlineChildren(n), "**", "**")
	case atom.Em, atom.I:
		return c.styledText(c.inlineChildren(n), "*", "*")
	case atom.Del, atom.S, atom.Strike:
		return c.styledText(c.inlineChildren(n), "~~", "~~")
	case atom.Code, atom.Kbd:
		text := collectRawText(n)
		if text == "" {
			return ""
		}
		c.sawRich = true
		if c.explicit && insideTableCell(n) {
			text = escapeTableCell(text)
		}
		return inlineCodeSpan(text)
	case atom.Span:
		value := c.inlineChildren(n)
		if !c.explicit || c.matchStyle || strings.TrimSpace(value) == "" {
			return value
		}
		bold, italic := false, false
		for decl := range strings.SplitSeq(strings.ToLower(attr(n, "style")), ";") {
			key, v, ok := strings.Cut(decl, ":")
			if !ok {
				continue
			}
			switch strings.TrimSpace(key) {
			case "font-weight":
				switch strings.TrimSpace(v) {
				case "bold", "bolder", "600", "700", "800", "900":
					bold = true
				}
			case "font-style":
				italic = strings.TrimSpace(v) == "italic"
			}
		}
		if italic {
			value = c.styledText(value, "*", "*")
		}
		if bold {
			value = c.styledText(value, "**", "**")
		}
		return value
	case atom.A:
		href := strings.TrimSpace(attr(n, "href"))
		label := strings.TrimSpace(c.inlineChildren(n))
		if label == "" {
			label = c.text(href)
		}
		if label == "" {
			return ""
		}
		if safeLinkURL(href) {
			c.sawRich = true
			if c.explicit {
				return "[" + label + "](" + clipboardDestination.Replace(href) + ")"
			}
			return "[" + escapeBracketText(label) + "](" + href + ")"
		}
		return label
	case atom.Img:
		src := strings.TrimSpace(attr(n, "src"))
		if strings.HasPrefix(src, ".\\") {
			src = strings.ReplaceAll(src, "\\", "/")
		}
		alt := strings.TrimSpace(attr(n, "alt"))
		if c.explicit || !c.preserveImageURLs && (strings.HasPrefix(src, "//") || strings.Contains(src, ":")) {
			return c.text(alt)
		}
		if !safeImageSource(src) {
			return alt
		}
		c.sawRich = true
		return "![" + escapeBracketText(alt) + "](" + clipboardDestination.Replace(src) + ")"
	case atom.P, atom.Div:
		inner := c.paragraphText(c.inlineChildren(n))
		if inner == "" {
			return ""
		}
		return inner + "\n\n"
	default:
		return c.inlineChildren(n)
	}
}

func insideTableCell(n *htmlnode.Node) bool {
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.DataAtom == atom.Td || parent.DataAtom == atom.Th {
			return true
		}
	}
	return false
}

func renderCodeFence(pre *htmlnode.Node) string {
	var codeNode *htmlnode.Node
	for ch := pre.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == htmlnode.ElementNode && ch.DataAtom == atom.Code {
			codeNode = ch
			break
		}
	}
	lang := ""
	if codeNode != nil {
		for _, cls := range strings.Fields(attr(codeNode, "class")) {
			if strings.HasPrefix(cls, "language-") {
				lang = strings.TrimPrefix(cls, "language-")
				break
			}
		}
	}
	body := strings.TrimRight(collectRawText(pre), "\r\n")
	fence := "```"
	if strings.Contains(body, "```") {
		fence = "~~~~"
	}
	return fence + lang + "\n" + body + "\n" + fence
}

func collectRawText(n *htmlnode.Node) string {
	var out strings.Builder
	var walk func(*htmlnode.Node)
	walk = func(cur *htmlnode.Node) {
		if cur.Type == htmlnode.TextNode {
			out.WriteString(cur.Data)
			return
		}
		if cur.DataAtom == atom.Br {
			out.WriteByte('\n')
			return
		}
		for ch := cur.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return out.String()
}

func inlineCodeSpan(text string) string {
	fence := "`"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		return fence + " " + text + " " + fence
	}
	return fence + text + fence
}

func liTaskPrefix(li *htmlnode.Node) (string, bool) {
	for ch := li.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == htmlnode.ElementNode && ch.DataAtom == atom.Input && attr(ch, "type") == "checkbox" {
			if hasAttr(ch, "checked") {
				return "[x] ", true
			}
			return "[ ] ", true
		}
	}
	return "", false
}

func isBlockAtom(a atom.Atom) bool {
	switch a {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6,
		atom.P, atom.Hr, atom.Pre, atom.Blockquote, atom.Ul, atom.Ol, atom.Table,
		atom.Div, atom.Section, atom.Article, atom.Main, atom.Header, atom.Footer, atom.Figure, atom.Figcaption:
		return true
	}
	return false
}

func ignoredNode(n *htmlnode.Node) bool {
	if n.Type == htmlnode.CommentNode || n.Type == htmlnode.DoctypeNode {
		return true
	}
	if n.Type != htmlnode.ElementNode {
		return false
	}
	switch n.DataAtom {
	case atom.Head, atom.Title, atom.Meta, atom.Link, atom.Script, atom.Style, atom.Noscript, atom.Template:
		return true
	}
	return false
}

func normalizeInlineSpace(s string) string {
	var out strings.Builder
	prevSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !prevSpace {
				out.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		out.WriteRune(r)
		prevSpace = false
	}
	return out.String()
}

func collapseBlankLines(s string) string {
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	return s
}

func escapeBracketText(s string) string {
	s = strings.ReplaceAll(s, "[", `\[`)
	return strings.ReplaceAll(s, "]", `\]`)
}

func escapeTableCell(s string) string {
	return strings.ReplaceAll(s, "|", `\|`)
}

func writeTableRow(out *strings.Builder, cells []string) {
	out.WriteString("|")
	for _, cell := range cells {
		out.WriteByte(' ')
		out.WriteString(cell)
		out.WriteString(" |")
	}
	out.WriteByte('\n')
}

func attr(n *htmlnode.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *htmlnode.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func safeLinkURL(target string) bool {
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "mailto":
		return target != ""
	}
	return false
}

func safeImageSource(src string) bool {
	if src == "" || strings.ContainsAny(src, "\r\n\x00") {
		return false
	}
	parsed, err := url.Parse(src)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "":
		return !strings.HasPrefix(src, "javascript:")
	}
	return false
}

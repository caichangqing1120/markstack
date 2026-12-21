package exportpdf

import (
	"encoding/binary"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"unicode/utf16"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/exporthtml"
	"markstack/internal/vectorrender"
)

func encodePDFUTF16BE(s string) string {
	units := utf16.Encode([]rune(strings.ToValidUTF8(s, "\uFFFD")))
	buf := make([]byte, 2+len(units)*2)
	buf[0], buf[1] = 0xFE, 0xFF
	for i, u := range units {
		binary.BigEndian.PutUint16(buf[2+i*2:], u)
	}
	return string(buf)
}

func callPDF(stage string, operation func() error) (err error) {
	defer func() {
		if value := recover(); value != nil {
			if runtimeErr, ok := value.(runtime.Error); ok {
				err = fmt.Errorf("%s: %w", stage, runtimeErr)
				return
			}
			panic(value)
		}
	}()
	if err := operation(); err != nil {
		return fmt.Errorf("%s: %w", stage, err)
	}
	return nil
}

func findElement(node *htmlnode.Node, kind atom.Atom) *htmlnode.Node {
	if node.Type == htmlnode.ElementNode && node.DataAtom == kind {
		return node
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if found := findElement(child, kind); found != nil {
			return found
		}
	}
	return nil
}

func visible(node *htmlnode.Node) string {
	if node.Type == htmlnode.TextNode {
		return node.Data
	}
	if node.DataAtom == atom.Br {
		return "\n"
	}
	var text strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		text.WriteString(visible(child))
	}
	return text.String()
}

type UnsupportedCharacter rune

func (character UnsupportedCharacter) Error() string {
	return fmt.Sprintf("PDF 导出不支持字符 U+%04X", rune(character))
}

func validatePDFText(value string) error {
	for _, character := range value {
		if character > 0xFFFF {
			return UnsupportedCharacter(character)
		}
	}
	return nil
}

func (printer *pageRenderer) validateOrResolveRune(r rune) (*vectorrender.GlyphOutline, error) {
	if r <= 0xFFFF {
		return nil, nil
	}
	if outline, ok := printer.resolveSupplementaryRune(r); ok {
		return outline, nil
	}
	return nil, UnsupportedCharacter(r)
}

func (printer *pageRenderer) validateText(value string) error {
	for _, r := range value {
		if _, err := printer.validateOrResolveRune(r); err != nil {
			return err
		}
	}
	return nil
}

func (printer *pageRenderer) validateTemplateRunningText(tpl PageTemplate, title string) error {
	for _, pattern := range []string{tpl.Header, tpl.Footer} {
		size := int64(len(pattern))
		size += int64(strings.Count(pattern, "{{author}}")) * int64(len(tpl.Author))
		size += int64(strings.Count(pattern, "{{title}}")) * int64(len(title))
		if size > 1<<20 {
			return ErrTooLarge
		}
	}
	return printer.validateText(tpl.Header + tpl.Footer + tpl.Author)
}

// Preserve the exact code point in printable ASCII. Never modify Markdown,
// HTML attributes (including link targets), or the user's font preferences.
func labelPDFCodepoints(value string) string {
	var out strings.Builder
	last := 0
	for pos, character := range value {
		if character > 0xFFFF {
			out.WriteString(value[last:pos])
			fmt.Fprintf(&out, "[U+%04X]", character)
			last = pos + 4 // Supplementary characters use four UTF-8 bytes.
		}
	}
	if last == 0 {
		return value
	}
	out.WriteString(value[last:])
	return out.String()
}

func mapPDFText(node *htmlnode.Node, transform func(string) string) {
	if node == nil {
		return
	}
	if node.Type == htmlnode.TextNode {
		node.Data = transform(node.Data)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		mapPDFText(child, transform)
	}
}

var pdfBundledFontReplacer = strings.NewReplacer(
	"\u25b8", "▶",
	"\u25be", "▼",
	"\u2610", "[ ]",
	"\u2611", "[x]",
)

// normalizePDFBundledFontGlyphs maps disclosure and checkbox glyphs absent from
// bundled NotoSansSC-Regular.ttf (U+25B8, U+25BE, U+2610, U+2611) to glyphs
// present in NotoSansSC so PDF exports never render .notdef tofu boxes.
func normalizePDFBundledFontGlyphs(node *htmlnode.Node) {
	if node == nil {
		return
	}
	if node.Type == htmlnode.TextNode && strings.ContainsAny(node.Data, "\u25b8\u25be\u2610\u2611") {
		node.Data = pdfBundledFontReplacer.Replace(node.Data)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		normalizePDFBundledFontGlyphs(child)
	}
}

func isPDFTaskListItem(li *htmlnode.Node) bool {
	for c := li.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == htmlnode.TextNode {
			trimmed := strings.TrimLeft(c.Data, " \t\r\n")
			if trimmed == "" {
				continue
			}
			return strings.HasPrefix(trimmed, "[ ] ") || strings.HasPrefix(trimmed, "[x] ") || trimmed == "[ ]" || trimmed == "[x]"
		}
		if c.Type == htmlnode.ElementNode && c.DataAtom == atom.P {
			return isPDFTaskListItem(c)
		}
		return false
	}
	return false
}

func sanitizePDFEmojiVectors(vectors []exporthtml.Vector) []exporthtml.Vector {
	if len(vectors) == 0 {
		return nil
	}
	cloned := make([]exporthtml.Vector, len(vectors))
	for i, vec := range vectors {
		vec.Label = replacePDFEmojis(vec.Label)
		vec.Body = replacePDFEmojis(vec.Body)
		if len(vec.Scene.Ops) > 0 {
			ops := make([]vectorrender.Op, len(vec.Scene.Ops))
			copy(ops, vec.Scene.Ops)
			for j := range ops {
				if ops[j].Text != "" {
					ops[j].Text = replacePDFEmojis(ops[j].Text)
				}
			}
			vec.Scene.Ops = ops
		}
		cloned[i] = vec
	}
	return cloned
}

// replacePDFEmojis maps supplementary-plane emoji pictographs (U+1F000..U+1FAFF)
// and common unmapped BMP dingbat emojis to crisp BMP glyphs present in NotoSansSC,
// while preserving supplementary CJK ideographs (U+20000+) so rare characters never silently vanish.
func replacePDFEmojis(value string) string {
	if value == "" {
		return ""
	}
	var out strings.Builder
	out.Grow(len(value))
	for _, r := range value {
		switch {
		case r == 0xFE0E || r == 0xFE0F || r == 0x200D || r == 0x20E3 ||
			(r >= 0x1F3FB && r <= 0x1F3FF) || (r >= 0xE0020 && r <= 0xE007F):
			continue
		case r >= 0x1F1E6 && r <= 0x1F1FF:
			out.WriteRune('A' + (r - 0x1F1E6))
		case r == 0x2705 || r == 0x2611 || r == 0x2714:
			out.WriteString("✓")
		case r == 0x274C || r == 0x274E || r == 0x2716 || r == 0x2717 || r == 0x2718:
			out.WriteString("×")
		case r == 0x26A1 || r == 0x2728 || r == 0x2B50 || r == 0x1F31F || r == 0x1F3C6 || r == 0x1F3C5 ||
			r == 0x1F947 || r == 0x1F525 || r == 0x1F389 || r == 0x1F38A || r == 0x1F4AF || r == 0x1F48E:
			out.WriteString("★")
		case r == 0x2764 || (r >= 0x1F499 && r <= 0x1F49F) || r == 0x1F9E1 || r == 0x1F5A4 || (r >= 0x1FA75 && r <= 0x1FA77):
			out.WriteString("♥")
		case r == 0x1F680 || r == 0x1F517 || r == 0x1F449 || r == 0x27A1:
			out.WriteString("→")
		case r == 0x1F4A1 || r == 0x2139 || r == 0x1F4CC || r == 0x1F4CD || r == 0x1F514 || r == 0x1F4E2 || r == 0x1F4E3:
			out.WriteString("※")
		case r == 0x1F4DD || r == 0x1F4DA || r == 0x1F4D6 || r == 0x1F4C4 || r == 0x1F4CB || r == 0x1F4E6 || r == 0x1F4C1 || r == 0x1F4C2:
			out.WriteString("§")
		case r == 0x1F6A8 || r == 0x1F6AB || r == 0x1F6D1 || r == 0x26D4 || r == 0x2757 || r == 0x2755:
			out.WriteString("⚠")
		case r >= 0x1F000 && r <= 0x1FAFF:
			out.WriteString("•")
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

func (printer *pageRenderer) multiCell(width, lineHeight float64, value string, fill bool) error {
	if err := printer.validateText(value); err != nil {
		return err
	}
	if containsSupplementaryRune(value) {
		size, _ := printer.pdf.GetFontSize()
		flow := inlineFlow{printer: printer, fontFamily: printer.activeFont, x: printer.pdf.GetX(), limit: max(1, width), size: size}
		for _, r := range value {
			flow.add(r, inlineStyle{})
		}
		flow.flush(false)
		return printer.pdf.Error()
	}
	printer.recordLines(value, width, lineHeight, fill)
	printer.pdf.MultiCell(width, lineHeight, value, "", "L", fill)
	return printer.pdf.Error()
}

func (printer *pageRenderer) text(value string, size, lineHeight, after float64) error {
	return printer.textWithFont(printer.bodyFontName(), value, size, lineHeight, after)
}

func (printer *pageRenderer) textWithFont(fontFamily, value string, size, lineHeight, after float64) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return printer.pdf.Error()
	}
	printer.ensureFont(fontFamily, size)
	r, g, b := printer.baseTextColor()
	printer.pdf.SetTextColor(r, g, b)
	printer.pdf.SetX(printer.contentX())
	if err := printer.multiCell(printer.contentWidth(), lineHeight, value, false); err != nil {
		return err
	}
	printer.pdf.Ln(after)
	return printer.pdf.Error()
}

func (printer *pageRenderer) segment(value string, style inlineStyle, size float64) {
	printer.segmentWithFont(printer.bodyFontName(), value, style, size)
}

func (printer *pageRenderer) segmentWithFont(fontFamily, value string, style inlineStyle, size float64) {
	printer.segmentWithFontStyle(fontFamily, "", style.bold, value, style, size)
}

func (printer *pageRenderer) segmentWithFontStyle(fontFamily, fontStyle string, fauxBold bool, value string, style inlineStyle, size float64) {
	originalX, originalY := printer.pdf.GetXY()
	fontSize := inlineSize(size, style)
	shift := 0.0
	if style.vertical != 0 {
		shift = size * .352778 * .17 * float64(style.vertical)
	}
	printer.pdf.SetXY(originalX, originalY-shift+(size-fontSize)*.13)
	printer.ensureFontStyle(fontFamily, fontStyle, fontSize)
	r, g, b := printer.baseTextColor()
	width := printer.pdf.GetStringWidth(value)
	up, down := printer.inlineMetrics(size)
	height := up + down
	if style.highlight {
		printer.pdf.SetFillColor(255, 235, 170)
		printer.rectangle(printer.pdf.GetX(), printer.pdf.GetY(), width, height, "F")
	} else if style.hasBgColor {
		printer.pdf.SetFillColor(int(style.bgColor[0]), int(style.bgColor[1]), int(style.bgColor[2]))
		printer.rectangle(printer.pdf.GetX(), printer.pdf.GetY(), width, height, "F")
	} else if style.code {
		r, g, b = 80, 90, 97
		if printer.theme != nil {
			r, g, b = rgb(printer.theme.Text)
		}
		printer.pdf.SetFillColor(printer.outputColor("code", 0xf3f5f6))
		printer.rectangle(printer.pdf.GetX(), printer.pdf.GetY(), width, height, "F")
	}
	if style.link != "" || style.internalLink > 0 {
		r, g, b = printer.outputColor("accent", 0x20779a)
	}
	if style.highlight && printer.theme != nil {
		r, g, b = 41, 50, 56
	}
	if style.hasColor || style.color != ([3]uint8{}) {
		r, g, b = int(style.color[0]), int(style.color[1]), int(style.color[2])
	}
	printer.pdf.SetTextColor(r, g, b)
	if fauxBold {
		printer.pdf.SetDrawColor(r, g, b)
		printer.pdf.SetLineWidth(0.1)
		printer.pdf.SetTextRenderingMode(2)
	}
	if style.italic {
		x, y := printer.pdf.GetXY()
		printer.pdf.TransformBegin()
		printer.pdf.TransformSkewX(10, x, y)
	}
	printer.cell(width, height, value, style)
	if style.italic {
		printer.pdf.TransformEnd()
	}
	if fauxBold {
		printer.pdf.SetTextRenderingMode(0)
	}
	if style.underline || style.strike {
		printer.pdf.SetDrawColor(r, g, b)
		printer.pdf.SetLineWidth(.22)
		underlineY := originalY - shift + height*.80
		if style.underline {
			printer.rule(originalX, underlineY, originalX+width, underlineY)
		}
		if style.strike {
			strikeY := originalY - shift + height*.57
			printer.rule(originalX, strikeY, originalX+width, strikeY)
		}
	}
	printer.pdf.SetXY(originalX+width, originalY)
}

func inlineSize(size float64, style inlineStyle) float64 {
	if style.vertical != 0 {
		return size * .78
	}
	return size
}

func applySpanInlineColors(node *htmlnode.Node, style *inlineStyle) {
	var raw string
	for _, attr := range node.Attr {
		if attr.Key == "style" {
			raw = attr.Val
			break
		}
	}
	if raw == "" {
		return
	}
	for decl := range strings.SplitSeq(raw, ";") {
		key, val, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if len(val) != 7 || val[0] != '#' {
			continue
		}
		rgb := parseHexRGB(val[1:])
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "color":
			style.color = rgb
			style.hasColor = true
		case "background-color":
			style.bgColor = rgb
			style.hasBgColor = true
		}
	}
}

func hasExtendedStyle(node *htmlnode.Node) bool {
	switch node.DataAtom {
	case atom.U, atom.Mark, atom.Sub, atom.Sup,
		atom.Strong, atom.B, atom.Em, atom.I,
		atom.Code, atom.Kbd, atom.A, atom.Del, atom.S, atom.Span:
		return true
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if hasExtendedStyle(child) {
			return true
		}
	}
	return false
}

func tableCellAlign(cell *htmlnode.Node) string {
	normalize := func(v string) string {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "left", "center", "right":
			return strings.ToLower(strings.TrimSpace(v))
		default:
			return ""
		}
	}
	for _, attr := range cell.Attr {
		if attr.Key == "style" {
			for decl := range strings.SplitSeq(attr.Val, ";") {
				k, v, ok := strings.Cut(decl, ":")
				if ok && strings.EqualFold(strings.TrimSpace(k), "text-align") {
					if align := normalize(v); align != "" {
						return align
					}
				}
			}
		}
	}
	for _, attr := range cell.Attr {
		if attr.Key == "align" {
			if align := normalize(attr.Val); align != "" {
				return align
			}
		}
	}
	return ""
}

func safePDFLink(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https", "http":
		return parsed.Host != ""
	case "mailto":
		return parsed.Opaque != "" || parsed.Path != ""
	default:
		return false
	}
}

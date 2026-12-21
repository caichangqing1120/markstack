package exporthtml

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/docir"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
)

type imageValue struct {
	uri     string
	assetID string
	ok      bool
	width   int
}

type sanitizer struct {
	load              func(string) ([]byte, error)
	resolveImage      func(string) string
	cache             map[string]imageValue
	unsupported       []string
	limit             int
	used              int
	vectors           []Vector
	pdf, markdown     bool
	rasterizeVectors  bool
	allowRemoteImages bool
	directAssets      bool
	doc               *docir.Document
	assetSeq          int
	budget            ImageRetentionBudget
}

func (filter *sanitizer) append(parent, source *htmlnode.Node) error {
	if source.Type == htmlnode.TextNode {
		parent.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: source.Data})
		return nil
	}
	if source.Type != htmlnode.ElementNode {
		return nil
	}
	tag := strings.ToLower(source.Data)
	if (filter.pdf || filter.markdown) && tag == "markstack-toc" {
		parent.AppendChild(&htmlnode.Node{Type: htmlnode.ElementNode, Data: tag})
		return nil
	}
	if tag == "markstack-vector" && len(filter.vectors) > 0 {
		index, err := strconv.Atoi(attribute(source, "data-index"))
		if err == nil && index >= 0 && index < len(filter.vectors) {
			return filter.vector(parent, index)
		}
	}
	if tag == "script" || tag == "style" || tag == "iframe" || tag == "object" || tag == "form" || tag == "svg" || tag == "math" {
		filter.recordUnsupported(source)
		return nil
	}
	if tag == "img" {
		alt, destination := attribute(source, "alt"), attribute(source, "src")
		if filter.resolveImage != nil {
			destination = filter.resolveImage(destination)
		}
		image := filter.image(destination)
		if !image.ok {
			fallback := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Span, Data: "span", Attr: []htmlnode.Attribute{{Key: "class", Val: "missing-image"}}}
			fallback.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "[图片不可用: " + alt + "]"})
			parent.AppendChild(fallback)
			return nil
		}
		attrs := []htmlnode.Attribute{{Key: "alt", Val: alt}}
		if image.assetID != "" {
			attrs = append(attrs, htmlnode.Attribute{Key: "data-ms-asset", Val: image.assetID})
		} else {
			attrs = append(attrs, htmlnode.Attribute{Key: "src", Val: image.uri})
		}
		clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Img, Data: "img", Attr: attrs}
		appendImageAttributes(clean, source, image.width)
		parent.AppendChild(clean)
		return nil
	}
	if tag == "input" && attribute(source, "type") == "checkbox" {
		glyph := "☐ "
		for _, entry := range source.Attr {
			if entry.Key == "checked" {
				glyph = "☑ "
			}
		}
		parent.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: glyph})
		return nil
	}
	kind, ok := allowedTags[tag]
	if !filter.markdown {
		switch kind {
		case atom.U, atom.Mark, atom.Sub, atom.Sup, atom.Div:
			ok = false
		case atom.Span:
			ok = sanitizeSpanStyle(attribute(source, "style")) != ""
		}
	}
	if !ok {
		filter.recordUnsupported(source)
		for child := source.FirstChild; child != nil; child = child.NextSibling {
			if err := filter.append(parent, child); err != nil {
				return err
			}
		}
		return nil
	}
	if tag == "a" && !safeMarkdownLink(attribute(source, "href"), filter.markdown) {
		kind, tag = atom.Span, "span"
	}
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: kind, Data: tag}
	class := attribute(source, "class")
	_, alert := markdownsyntax.AlertClass(class)
	_, inAlert := markdownsyntax.AlertClass(attribute(parent, "class"))
	if filter.markdown && (tag == "div" && alert || tag == "p" && inAlert && class == "callout-title" ||
		tag == "div" && class == "footnotes" || tag == "a" && (class == "footnote-ref" || class == "footnote-backref")) {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "class", Val: class})
	}
	if filter.pdf && filter.markdown && tag == "code" && parent.DataAtom == atom.Pre {
		if lang := codeLanguageFromClass(class); lang != "" {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "class", Val: "language-" + lang})
		}
	}
	if filter.markdown && (tag == "sup" || tag == "li") {
		if id := attribute(source, "id"); strings.HasPrefix(id, "fn:") || strings.HasPrefix(id, "fnref:") {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "id", Val: id})
		}
	}
	if filter.markdown && strings.HasPrefix(tag, "h") && len(tag) == 2 && tag[1] >= '1' && tag[1] <= '6' && class == "markstack-centered-heading" {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "class", Val: class})
	}
	if tag == "a" {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "href", Val: attribute(source, "href")})
	}
	if tag == "ol" {
		if start, err := strconv.Atoi(attribute(source, "start")); err == nil && start > 0 && start <= 100000 {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "start", Val: strconv.Itoa(start)})
		}
	}
	if tag == "span" && strings.EqualFold(source.Data, "span") {
		if safeStyle := sanitizeSpanStyle(attribute(source, "style")); safeStyle != "" {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "style", Val: safeStyle})
		}
	}
	if tag == "details" {
		for _, entry := range source.Attr {
			if strings.EqualFold(entry.Key, "open") {
				clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "open", Val: ""})
				break
			}
		}
	}
	if tag == "th" || tag == "td" {
		if align := sanitizeTableCellAlign(source); align != "" {
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "style", Val: "text-align:" + align})
		}
	}
	parent.AppendChild(clean)
	for child := source.FirstChild; child != nil; child = child.NextSibling {
		if err := filter.append(clean, child); err != nil {
			return err
		}
	}
	return nil
}

func (filter *sanitizer) vector(parent *htmlnode.Node, index int) error {
	vector := filter.vectors[index]
	if filter.pdf && vector.Deferred {
		node := &htmlnode.Node{Type: htmlnode.ElementNode, Data: "markstack-vector", Attr: []htmlnode.Attribute{{Key: "data-index", Val: strconv.Itoa(index)}}}
		parent.AppendChild(node)
		return nil
	}
	if len(vector.Scene.Ops) == 0 {
		code := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Code, Data: "code"}
		code.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: vector.Label + " [不支持的公式]"})
		if !vector.Inline {
			pre := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Pre, Data: "pre"}
			pre.AppendChild(code)
			parent.AppendChild(pre)
		} else {
			parent.AppendChild(code)
		}
		return nil
	}
	if filter.pdf {
		node := &htmlnode.Node{Type: htmlnode.ElementNode, Data: "markstack-vector", Attr: []htmlnode.Attribute{{Key: "data-index", Val: strconv.Itoa(index)}}}
		parent.AppendChild(node)
		return nil
	}
	if filter.rasterizeVectors {
		return filter.rasterizedVector(parent, vector)
	}
	svg := vector.Scene.SVG(vector.Label, vector.Inline)
	if len(svg) > filter.limit-filter.used {
		return ErrTooLarge
	}
	filter.used += len(svg)
	context := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(strings.NewReader(svg), context)
	for _, node := range nodes {
		parent.AppendChild(node)
	}
	return err
}

func (filter *sanitizer) recordUnsupported(node *htmlnode.Node) {
	if output, err := renderHTMLString(node); err == nil {
		filter.unsupported = append(filter.unsupported, output)
	}
}

func (filter *sanitizer) image(destination string) imageValue {
	trimmed := strings.TrimSpace(destination)
	if filter.allowRemoteImages && isRemoteImageURL(trimmed) {
		return imageValue{uri: trimmed, ok: true}
	}
	if filter.load == nil {
		return imageValue{}
	}
	if cached, ok := filter.cache[destination]; ok {
		return cached
	}
	filter.cache[destination] = imageValue{}
	data, _, err := markdownmedia.ReadLocalImage(destination, filter.load)
	if err != nil || len(data) > maxImageBytes {
		return imageValue{}
	}
	data, format, err := imagecodec.ForExport(data)
	if err != nil || len(data) > maxImageBytes {
		return imageValue{}
	}
	configuration, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return imageValue{}
	}
	encoded := base64.StdEncoding.EncodedLen(len(data))
	if filter.used+encoded > filter.limit {
		return imageValue{}
	}
	if filter.directAssets && filter.doc != nil && filter.budget != nil {
		filter.budget.Charge(data)
	}
	filter.used += encoded
	if filter.directAssets && filter.doc != nil {
		filter.assetSeq++
		id := fmt.Sprintf("ms-img-%d", filter.assetSeq)
		filter.doc.Images[id] = docir.ImageAsset{ID: id, Format: format, Width: configuration.Width, Height: configuration.Height, Data: data}
		value := imageValue{assetID: id, ok: true, width: configuration.Width}
		filter.cache[destination] = value
		return value
	}
	if TestBase64EncodeHook != nil {
		TestBase64EncodeHook()
	}
	value := imageValue{uri: fmt.Sprintf("data:image/%s;base64,%s", format, base64.StdEncoding.EncodeToString(data)), ok: true, width: configuration.Width}
	filter.cache[destination] = value
	return value
}

func appendImageAttributes(clean, source *htmlnode.Node, naturalWidth int) {
	title := attribute(source, "title")
	if title != "" {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "title", Val: title})
	}
	attrs := markdownmedia.ReadAttributes(title, attribute(source, "width"), attribute(source, "align"))
	var styles []string
	if attrs.WidthPx > 0 {
		width := attrs.WidthPx
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "width", Val: strconv.Itoa(width)})
		styles = append(styles, fmt.Sprintf("width:%dpx", width))
	} else if attrs.WidthPercent > 0 {
		if attrs.LegacyWidth && naturalWidth > 0 {
			width := int(attrs.DisplayWidth(float64(naturalWidth), float64(naturalWidth)))
			styles = append(styles, fmt.Sprintf("width:%dpx;max-width:%d%%", width, attrs.WidthPercent))
		} else {
			width := strconv.Itoa(attrs.WidthPercent) + "%"
			clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "width", Val: width})
			styles = append(styles, "width:"+width)
		}
	}
	if attrs.Align != "" {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "align", Val: attrs.Align})
		switch attrs.Align {
		case "left":
			styles = append(styles, "margin-left:0;margin-right:auto")
		case "center":
			styles = append(styles, "margin-left:auto;margin-right:auto")
		case "right":
			styles = append(styles, "margin-left:auto;margin-right:0")
		}
	}
	if len(styles) > 0 {
		clean.Attr = append(clean.Attr, htmlnode.Attribute{Key: "style", Val: strings.Join(styles, ";")})
	}
}

func isRemoteImageURL(destination string) bool {
	scheme, _, ok := strings.Cut(destination, "://")
	return ok && (strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")) && safeLink(destination)
}

func safeImagePath(destination string) bool {
	return destination != "" && !strings.HasPrefix(destination, "/") && !strings.ContainsAny(destination, "\\:\x00\r\n\t") && path.Clean(destination) == destination
}

func safeMarkdownLink(destination string, markdown bool) bool {
	trimmed := strings.TrimSpace(destination)
	if markdown && safeFragmentLink(trimmed) {
		return true
	}
	return safeLink(trimmed)
}

func safeFragmentLink(value string) bool {
	if !strings.HasPrefix(value, "#") {
		return false
	}
	frag := value[1:]
	if len(frag) == 0 || len(frag) > 256 {
		return false
	}
	check := func(s string) bool {
		for _, r := range s {
			if r < 0x20 || r == 0x7f || unicode.IsSpace(r) || r == '<' || r == '>' || r == '"' || r == '\'' {
				return false
			}
		}
		return true
	}
	if !check(frag) {
		return false
	}
	if unescaped, err := url.PathUnescape(frag); err == nil && unescaped != frag {
		if !check(unescaped) {
			return false
		}
	}
	return true
}

func safeLink(destination string) bool {
	parsed, err := url.Parse(strings.TrimSpace(destination))
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return parsed.Host != ""
	case "mailto":
		return parsed.Opaque != "" || parsed.Path != ""
	default:
		return false
	}
}

func attribute(node *htmlnode.Node, name string) string {
	for _, entry := range node.Attr {
		if entry.Key == name {
			return entry.Val
		}
	}
	return ""
}

// sanitizeSpanStyle allows strictly validated color and background-color CSS
// declarations on <span> elements, emitting only canonical #rrggbb values so
// url(), expression(), scripts, and arbitrary properties can never pass through.
func sanitizeSpanStyle(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 256 {
		return ""
	}
	lower := strings.ToLower(trimmed)
	for _, forbidden := range []string{"url(", "expression(", "javascript:", "vbscript:", "data:", "@import", "/*", "\\", "<", ">", `"`, "'", "behavior", "-moz-binding"} {
		if strings.Contains(lower, forbidden) {
			return ""
		}
	}
	var fg, bg string
	for decl := range strings.SplitSeq(trimmed, ";") {
		decl = strings.TrimSpace(decl)
		if decl == "" {
			continue
		}
		key, val, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(key))
		if prop != "color" && prop != "background-color" {
			continue
		}
		hex, valid := normalizeSafeSpanColor(val)
		if !valid {
			return ""
		}
		if prop == "color" {
			fg = hex
		} else {
			bg = hex
		}
	}
	switch {
	case fg != "" && bg != "":
		return "color:" + fg + ";background-color:" + bg
	case fg != "":
		return "color:" + fg
	case bg != "":
		return "background-color:" + bg
	default:
		return ""
	}
}

func normalizeSafeSpanColor(raw string) (string, bool) {
	if hex, ok := markdownsyntax.NormalizeSafeCSSColor(raw); ok {
		return hex, true
	}
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "black":
		return "#000000", true
	case "white":
		return "#ffffff", true
	}
	if strings.HasPrefix(s, "rgb(") && strings.HasSuffix(s, ")") {
		parts := strings.Split(s[4:len(s)-1], ",")
		if len(parts) != 3 {
			return "", false
		}
		var channels [3]int
		for i, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" || len(p) > 3 {
				return "", false
			}
			for j := 0; j < len(p); j++ {
				if p[j] < '0' || p[j] > '9' {
					return "", false
				}
			}
			v, err := strconv.Atoi(p)
			if err != nil || v < 0 || v > 255 {
				return "", false
			}
			channels[i] = v
		}
		return fmt.Sprintf("#%02x%02x%02x", channels[0], channels[1], channels[2]), true
	}
	return "", false
}

func sanitizeTableCellAlign(node *htmlnode.Node) string {
	normalize := func(v string) string {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "left", "center", "right":
			return strings.ToLower(strings.TrimSpace(v))
		default:
			return ""
		}
	}
	if style := attribute(node, "style"); style != "" {
		for decl := range strings.SplitSeq(style, ";") {
			k, v, ok := strings.Cut(decl, ":")
			if ok && strings.EqualFold(strings.TrimSpace(k), "text-align") {
				if align := normalize(v); align != "" {
					return align
				}
			}
		}
	}
	return normalize(attribute(node, "align"))
}

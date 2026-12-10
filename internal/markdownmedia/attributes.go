package markdownmedia

import (
	"errors"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"markstack/internal/markdownsyntax"
)

type ImageAttrs struct {
	WidthPx, WidthPercent int
	Align                 string
	LegacyWidth           bool
}

// ReadAttributes is shared by output renderers reading already-parsed img attributes.
// A zero width retains the image's natural size, bounded by the available column.
func ReadAttributes(title, width, align string) ImageAttrs {
	attrs := ImageAttrs{}
	if percent := WidthPercent(title); percent != 100 {
		attrs.WidthPercent = percent
		attrs.LegacyWidth = true
	}
	width = strings.TrimSpace(strings.ToLower(width))
	if strings.HasSuffix(width, "%") {
		if percent, err := strconv.Atoi(strings.TrimSuffix(width, "%")); err == nil && percent > 5 && percent <= 100 {
			attrs.WidthPx, attrs.WidthPercent = 0, percent
			attrs.LegacyWidth = false
		}
	} else if pixels, err := strconv.Atoi(strings.TrimSuffix(width, "px")); err == nil && pixels >= 16 && pixels <= 4096 {
		attrs.WidthPx, attrs.WidthPercent = pixels, 0
		attrs.LegacyWidth = false
	}
	if align = strings.TrimSpace(strings.ToLower(align)); align == "left" || align == "center" || align == "right" {
		attrs.Align = align
	}
	return attrs
}

// DisplayWidth uses CSS pixels for both dimensions; callers convert output units at the boundary.
func (attrs ImageAttrs) DisplayWidth(natural, available float64) float64 {
	if attrs.LegacyWidth {
		return min(natural, available) * float64(attrs.WidthPercent) / 100
	}
	if attrs.WidthPx > 0 {
		return min(available, float64(attrs.WidthPx))
	}
	if attrs.WidthPercent > 0 {
		return available * float64(attrs.WidthPercent) / 100
	}
	return min(natural, available)
}

func (ref ImageReference) Attributes(source string) ImageAttrs {
	if ref.HTML && ref.Start >= 0 && ref.End <= len(source) && ref.Start < ref.End {
		_, _, pixels, percent, align, ok := markdownsyntax.ParseHTMLImgBlock(source[ref.Start:ref.End])
		if ok {
			attrs := ReadAttributes(ref.Title, "", align)
			if pixels > 0 || percent > 0 {
				attrs.WidthPx, attrs.WidthPercent, attrs.LegacyWidth = pixels, percent, false
			}
			return attrs
		}
	}
	return ReadAttributes(ref.Title, "", "")
}

func (ref ImageReference) SetAttributes(source string, attrs ImageAttrs) (Patch, error) {
	if ref.Start < 0 || ref.End <= ref.Start || ref.End > len(source) || ref.Destination == "" {
		return Patch{}, errors.New("image reference changed")
	}
	if attrs.WidthPx != 0 && (attrs.WidthPx < 16 || attrs.WidthPx > 4096) || attrs.WidthPercent < 0 || attrs.WidthPercent > 100 || attrs.WidthPx != 0 && attrs.WidthPercent != 0 || attrs.Align != "" && attrs.Align != "left" && attrs.Align != "center" && attrs.Align != "right" {
		return Patch{}, errors.New("unsupported image width or alignment")
	}
	token := html.Token{Type: html.SelfClosingTagToken, Data: "img"}
	if ref.HTML {
		if src, _, _, _, _, ok := markdownsyntax.ParseHTMLImgBlock(source[ref.Start:ref.End]); !ok || src != ref.Destination {
			return Patch{}, errors.New("image reference changed")
		}
		reader := html.NewTokenizer(strings.NewReader(source[ref.Start:ref.End]))
		reader.Next()
		token = reader.Token()
		if token.Data != "img" || token.Type != html.StartTagToken && token.Type != html.SelfClosingTagToken {
			return Patch{}, errors.New("image reference changed")
		}
		token.Type = html.SelfClosingTagToken
		kept := token.Attr[:0]
		for _, attr := range token.Attr {
			if attr.Key != "width" && attr.Key != "align" {
				if attr.Key == "title" && !attrs.LegacyWidth {
					attr.Val = imageTitleWithoutWidth(attr.Val)
				}
				kept = append(kept, attr)
			}
		}
		token.Attr = kept
	} else {
		title := ref.Title
		if !attrs.LegacyWidth {
			title = imageTitleWithoutWidth(title)
		}
		token.Attr = []html.Attribute{{Key: "src", Val: ref.Destination}, {Key: "alt", Val: ref.Alt}}
		if title != "" {
			token.Attr = append(token.Attr, html.Attribute{Key: "title", Val: html.UnescapeString(title)})
		}
	}
	if attrs.WidthPx > 0 {
		token.Attr = append(token.Attr, html.Attribute{Key: "width", Val: strconv.Itoa(attrs.WidthPx)})
	} else if !attrs.LegacyWidth && attrs.WidthPercent > 0 {
		token.Attr = append(token.Attr, html.Attribute{Key: "width", Val: strconv.Itoa(attrs.WidthPercent) + "%"})
	}
	if attrs.Align != "" {
		token.Attr = append(token.Attr, html.Attribute{Key: "align", Val: attrs.Align})
	}
	return Patch{Start: ref.Start, End: ref.End, Text: token.String()}, nil
}

func imageTitleWithoutWidth(title string) string {
	for _, width := range []int{50, 75, 100} {
		marker := widthTitle + strconv.Itoa(width) + "%"
		if title == marker {
			return ""
		}
		if trimmed, ok := strings.CutSuffix(title, " "+marker); ok {
			return trimmed
		}
	}
	return title
}

func appendHTMLImageReferences(refs []ImageReference, source []byte, start, end int, inertHTML *[]string) []ImageReference {
	if start < 0 || end <= start || end > len(source) {
		return refs
	}
	reader := html.NewTokenizer(strings.NewReader(string(source[start:end])))
	position := start
	for {
		kind := reader.Next()
		if kind == html.ErrorToken {
			break
		}
		raw := string(reader.Raw())
		from := position
		position += len(raw)
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken && kind != html.EndTagToken {
			continue
		}
		token := reader.Token()
		// Goldmark splits inline raw-text containers into sibling HTML nodes.
		// Keep their state so an img-looking script/style string never becomes media.
		if len(*inertHTML) > 0 {
			current := (*inertHTML)[len(*inertHTML)-1]
			if kind == html.EndTagToken && token.Data == current {
				*inertHTML = (*inertHTML)[:len(*inertHTML)-1]
				continue
			}
			if current != "svg" && current != "math" && current != "template" && current != "object" {
				continue
			}
		}
		switch token.Data {
		case "script", "style", "iframe", "object", "svg", "math", "template", "textarea", "title", "xmp", "noembed", "noframes", "plaintext", "noscript":
			if kind == html.StartTagToken {
				*inertHTML = append(*inertHTML, token.Data)
			}
			continue
		}
		if len(*inertHTML) > 0 || kind == html.EndTagToken {
			continue
		}
		if token.Data != "img" {
			continue
		}
		src, alt, _, _, _, ok := markdownsyntax.ParseHTMLImgBlock(raw)
		if !ok {
			continue
		}
		ref := ImageReference{Start: from, End: position, Destination: src, Alt: alt, HTML: true, RawHTML: raw}
		for _, attr := range token.Attr {
			if attr.Key == "title" {
				ref.Title = attr.Val
			}
		}
		refs = append(refs, ref)
	}
	return refs
}

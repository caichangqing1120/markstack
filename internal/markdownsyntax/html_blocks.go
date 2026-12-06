package markdownsyntax

import (
	"bytes"
	"net/url"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var namedCSSColors = map[string]string{
	"red":     "#dc2626",
	"crimson": "#be123c",
	"orange":  "#ea580c",
	"amber":   "#d97706",
	"yellow":  "#ca8a04",
	"green":   "#16a34a",
	"emerald": "#059669",
	"teal":    "#0d9488",
	"cyan":    "#0891b2",
	"blue":    "#2563eb",
	"indigo":  "#4f46e5",
	"purple":  "#9333ea",
	"violet":  "#7c3aed",
	"pink":    "#db2777",
	"gray":    "#6b7280",
	"grey":    "#6b7280",
}

// NormalizeSafeCSSColor returns a canonical #rrggbb color string if raw is a safe CSS hex or named color.
func NormalizeSafeCSSColor(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if hex, ok := namedCSSColors[s]; ok {
		return hex, true
	}
	if len(s) == 4 && s[0] == '#' {
		for i := 1; i < 4; i++ {
			if !isHexByte(s[i]) {
				return "", false
			}
		}
		return "#" + string([]byte{s[1], s[1], s[2], s[2], s[3], s[3]}), true
	}
	if len(s) == 7 && s[0] == '#' {
		for i := 1; i < 7; i++ {
			if !isHexByte(s[i]) {
				return "", false
			}
		}
		return s, true
	}
	return "", false
}

func isHexByte(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func parseColorOpenTag(line []byte) (consumed int, fgHex, bgHex, tagKind string, ok bool) {
	end := bytes.IndexByte(line, '>')
	if end <= 5 || end > 160 {
		return 0, "", "", "", false
	}
	raw := string(line[:end+1])
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "on") && strings.Contains(lower, "=") && !strings.HasPrefix(lower, "<font ") && !strings.HasPrefix(lower, "<span ") {
		return 0, "", "", "", false
	}
	inner := strings.TrimSpace(raw[1:end])
	if len(inner) > 5 && strings.EqualFold(inner[:4], "font") && (inner[4] == ' ' || inner[4] == '\t') {
		attr := strings.TrimSpace(inner[5:])
		val, valid := parseSingleHTMLAttr(attr, "color")
		if !valid {
			return 0, "", "", "", false
		}
		hex, validColor := NormalizeSafeCSSColor(val)
		if !validColor {
			return 0, "", "", "", false
		}
		return end + 1, hex, "", "font", true
	}
	if len(inner) > 5 && strings.EqualFold(inner[:4], "span") && (inner[4] == ' ' || inner[4] == '\t') {
		attr := strings.TrimSpace(inner[5:])
		styleVal, valid := parseSingleHTMLAttr(attr, "style")
		if !valid {
			return 0, "", "", "", false
		}
		for decl := range strings.SplitSeq(styleVal, ";") {
			decl = strings.TrimSpace(decl)
			if decl == "" {
				continue
			}
			k, v, hasColon := strings.Cut(decl, ":")
			if !hasColon {
				return 0, "", "", "", false
			}
			prop := strings.ToLower(strings.TrimSpace(k))
			hex, validColor := NormalizeSafeCSSColor(v)
			if !validColor {
				return 0, "", "", "", false
			}
			switch prop {
			case "color":
				fgHex = hex
			case "background", "background-color":
				bgHex = hex
			default:
				return 0, "", "", "", false
			}
		}
		if fgHex == "" && bgHex == "" {
			return 0, "", "", "", false
		}
		return end + 1, fgHex, bgHex, "span", true
	}
	return 0, "", "", "", false
}

func parseSingleHTMLAttr(s, wantName string) (string, bool) {
	eq := strings.IndexByte(s, '=')
	if eq <= 0 {
		return "", false
	}
	name := strings.TrimSpace(s[:eq])
	if !strings.EqualFold(name, wantName) {
		return "", false
	}
	rest := strings.TrimSpace(s[eq+1:])
	if len(rest) < 2 {
		return "", false
	}
	q := rest[0]
	if q != '"' && q != '\'' {
		return "", false
	}
	if rest[len(rest)-1] != q || strings.IndexByte(rest[1:len(rest)-1], q) >= 0 {
		return "", false
	}
	return rest[1 : len(rest)-1], true
}

func containsUnsafeHTML(raw string) bool {
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "<script") || strings.Contains(lower, "<iframe") || strings.Contains(lower, "javascript:") {
		return true
	}
	for _, bad := range []string{" onclick=", " onload=", " onerror=", " onmouseover=", " onfocus="} {
		if strings.Contains(lower, bad) {
			return true
		}
	}
	return false
}

// ParseDetailsBlock parses a safe <details>...<summary>...</summary>...</details> HTML block.
func ParseDetailsBlock(raw string) (summary, body string, defaultOpen, ok bool) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "<details") || !strings.HasSuffix(lower, "</details>") || containsUnsafeHTML(trimmed) {
		return "", "", false, false
	}
	openClose := strings.IndexByte(trimmed, '>')
	if openClose < 8 {
		return "", "", false, false
	}
	openAttrs := strings.ToLower(strings.TrimSpace(trimmed[8:openClose]))
	if openAttrs != "" && openAttrs != "open" && openAttrs != `open=""` && openAttrs != "open='true'" && openAttrs != `open="open"` {
		return "", "", false, false
	}
	defaultOpen = openAttrs != ""
	inner := strings.TrimSpace(trimmed[openClose+1 : len(trimmed)-len("</details>")])
	// Reject nested <details> inside outer block to keep projection unambiguous
	if strings.Contains(strings.ToLower(inner), "<details") {
		return "", "", false, false
	}
	summaryText := "详情折叠块"
	bodyText := inner
	innerLower := strings.ToLower(inner)
	if strings.HasPrefix(innerLower, "<summary") {
		sumOpenEnd := strings.IndexByte(inner, '>')
		sumClose := strings.Index(innerLower, "</summary>")
		if sumOpenEnd > 0 && sumClose > sumOpenEnd {
			s := strings.TrimSpace(inner[sumOpenEnd+1 : sumClose])
			if s != "" {
				summaryText = s
			}
			bodyText = strings.TrimSpace(inner[sumClose+len("</summary>"):])
		}
	}
	return summaryText, bodyText, defaultOpen, true
}

// IsSafeHTMLTableBlock reports whether raw is a safe top-level <table>...</table> block.
func IsSafeHTMLTableBlock(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "<table") && strings.HasSuffix(lower, "</table>") && !containsUnsafeHTML(trimmed)
}

// ParseAlignedHTMLBlock parses <center>...</center>, <div/p/h1..h6 align="center|right">,
// or safe GitHub-style presentational HTML blocks (<picture>, <img>, badge <a><img></a>, <br>).
func ParseAlignedHTMLBlock(raw string) (align, body string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "<!--") || containsUnsafeHTML(trimmed) {
		return "", "", false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "<center>") && strings.HasSuffix(lower, "</center>") {
		inner := strings.TrimSpace(trimmed[len("<center>") : len(trimmed)-len("</center>")])
		if inner != "" && !strings.Contains(inner, "<") {
			return "center", inner, true
		}
	}
	for _, tag := range []string{"div", "p"} {
		openPrefix := "<" + tag + " "
		closeSuffix := "</" + tag + ">"
		if !strings.HasPrefix(lower, openPrefix) || !strings.HasSuffix(lower, closeSuffix) {
			continue
		}
		gt := strings.IndexByte(trimmed, '>')
		if gt < 0 {
			continue
		}
		attr := strings.TrimSpace(trimmed[len(openPrefix):gt])
		detected := ""
		if val, valid := parseSingleHTMLAttr(attr, "align"); valid {
			v := strings.ToLower(strings.TrimSpace(val))
			if v == "center" || v == "right" {
				detected = v
			}
		} else if styleVal, valid := parseSingleHTMLAttr(attr, "style"); valid {
			k, v, hasColon := strings.Cut(styleVal, ":")
			if hasColon && strings.EqualFold(strings.TrimSpace(k), "text-align") {
				av := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), ";")))
				if av == "center" || av == "right" {
					detected = av
				}
			}
		}
		if detected != "" {
			inner := strings.TrimSpace(trimmed[gt+1 : len(trimmed)-len(closeSuffix)])
			if inner != "" && !strings.Contains(inner, "<") {
				return detected, inner, true
			}
		}
	}
	return projectPresentationalHTMLBlock(trimmed)
}

func projectPresentationalHTMLBlock(trimmed string) (align, body string, ok bool) {
	tok := html.NewTokenizer(strings.NewReader(trimmed))
	detectedAlign := ""
	hasPresentationalTrigger := false
	var blocks []string
	var cur strings.Builder
	var linkHref, linkLabel string
	inLink := false
	linkHasImg := false
	lastWasBadge := false
	headingLevel := 0
	inBold, inItalic, inCode := 0, 0, 0

	flushBlock := func() {
		s := strings.TrimSpace(cur.String())
		cur.Reset()
		lastWasBadge = false
		if s == "" {
			return
		}
		if headingLevel > 0 {
			blocks = append(blocks, strings.Repeat("#", headingLevel)+" "+s)
		} else {
			blocks = append(blocks, s)
		}
	}

	extractAlign := func(attrs [][2]string) string {
		for _, kv := range attrs {
			switch kv[0] {
			case "align":
				v := strings.ToLower(strings.TrimSpace(kv[1]))
				if v == "center" || v == "right" || v == "left" {
					return v
				}
			case "style":
				for decl := range strings.SplitSeq(kv[1], ";") {
					k, v, ok := strings.Cut(decl, ":")
					if ok && strings.EqualFold(strings.TrimSpace(k), "text-align") {
						av := strings.ToLower(strings.TrimSpace(v))
						if av == "center" || av == "right" || av == "left" {
							return av
						}
					}
				}
			}
		}
		return ""
	}

	readAttrs := func() ([][2]string, bool) {
		var out [][2]string
		for {
			k, v, more := tok.TagAttr()
			key := strings.ToLower(string(k))
			val := strings.TrimSpace(string(v))
			if strings.HasPrefix(key, "on") {
				return nil, false
			}
			if (key == "href" || key == "src") && !isSafePresentationalURL(val) {
				return nil, false
			}
			if key != "" {
				out = append(out, [2]string{key, val})
			}
			if !more {
				break
			}
		}
		return out, true
	}

	attrVal := func(attrs [][2]string, name string) string {
		for _, kv := range attrs {
			if kv[0] == name {
				return kv[1]
			}
		}
		return ""
	}

	for {
		tt := tok.Next()
		switch tt {
		case html.ErrorToken:
			if inLink && linkHref != "" {
				lbl := strings.TrimSpace(linkLabel)
				if lbl == "" {
					lbl = fallbackBadgeLabel(linkHref)
				}
				cur.WriteString("[" + escapeMDLinkText(lbl) + "](" + linkHref + ")")
			}
			flushBlock()
			if !hasPresentationalTrigger {
				return "", "", false
			}
			if detectedAlign == "" {
				detectedAlign = "left"
			}
			return detectedAlign, strings.Join(blocks, "\n\n"), true

		case html.CommentToken, html.DoctypeToken:
			return "", "", false

		case html.TextToken:
			txt := collapseInlineWhitespace(string(tok.Text()))
			if txt == "" {
				continue
			}
			if inLink {
				if inBold > 0 {
					txt = "**" + strings.TrimSpace(txt) + "**"
				} else if inItalic > 0 {
					txt = "*" + strings.TrimSpace(txt) + "*"
				} else if inCode > 0 {
					txt = "`" + strings.TrimSpace(txt) + "`"
				}
				if linkLabel != "" && !strings.HasSuffix(linkLabel, " ") && !strings.HasPrefix(txt, " ") {
					linkLabel += " "
				}
				linkLabel += txt
			} else {
				lastWasBadge = false
				if inBold > 0 {
					txt = "**" + strings.TrimSpace(txt) + "**"
				} else if inItalic > 0 {
					txt = "*" + strings.TrimSpace(txt) + "*"
				} else if inCode > 0 {
					txt = "`" + strings.TrimSpace(txt) + "`"
				}
				if cur.Len() > 0 {
					s := cur.String()
					if !strings.HasSuffix(s, " ") && !strings.HasPrefix(txt, " ") {
						cur.WriteByte(' ')
					}
				}
				cur.WriteString(txt)
			}

		case html.StartTagToken, html.SelfClosingTagToken:
			rawName, hasAttr := tok.TagName()
			tag := strings.ToLower(string(rawName))
			var attrs [][2]string
			if hasAttr {
				var safe bool
				attrs, safe = readAttrs()
				if !safe {
					return "", "", false
				}
			}
			switch tag {
			case "center":
				flushBlock()
				detectedAlign = "center"
				hasPresentationalTrigger = true
			case "div", "p":
				flushBlock()
				if a := extractAlign(attrs); a != "" {
					if detectedAlign == "" || a == "center" {
						detectedAlign = a
					}
					hasPresentationalTrigger = true
				}
			case "h1", "h2", "h3", "h4", "h5", "h6":
				flushBlock()
				headingLevel = int(tag[1] - '0')
				hasPresentationalTrigger = true
				if a := extractAlign(attrs); a != "" {
					if detectedAlign == "" || a == "center" {
						detectedAlign = a
					}
				}
			case "br":
				hasPresentationalTrigger = true
				if !inLink {
					flushBlock()
				}
			case "picture", "source", "span":
				if tag == "picture" {
					hasPresentationalTrigger = true
				}
			case "a":
				href := attrVal(attrs, "href")
				if href == "" {
					return "", "", false
				}
				hasPresentationalTrigger = true
				inLink = true
				linkHref = href
				linkLabel = ""
				linkHasImg = false
			case "img":
				hasPresentationalTrigger = true
				src := attrVal(attrs, "src")
				alt := strings.TrimSpace(attrVal(attrs, "alt"))
				if inLink {
					linkHasImg = true
					if alt != "" && linkLabel == "" {
						linkLabel = alt
					}
				} else if src != "" {
					isRemote := strings.HasPrefix(strings.ToLower(src), "http://") || strings.HasPrefix(strings.ToLower(src), "https://")
					if !isRemote {
						if cur.Len() > 0 {
							flushBlock()
						}
						blocks = append(blocks, "!["+escapeMDLinkText(alt)+"]("+src+")")
					} else if alt != "" {
						if cur.Len() > 0 {
							cur.WriteString(" · ")
						}
						cur.WriteString("*[" + escapeMDLinkText(alt) + "]*")
					}
				}
			case "b", "strong":
				inBold++
			case "i", "em":
				inItalic++
			case "code", "kbd":
				inCode++
			default:
				return "", "", false
			}
			if tt == html.SelfClosingTagToken {
				switch tag {
				case "h1", "h2", "h3", "h4", "h5", "h6":
					flushBlock()
					headingLevel = 0
				case "a":
					inLink = false
				}
			}

		case html.EndTagToken:
			rawName, _ := tok.TagName()
			tag := strings.ToLower(string(rawName))
			switch tag {
			case "center", "div", "p":
				flushBlock()
			case "h1", "h2", "h3", "h4", "h5", "h6":
				flushBlock()
				headingLevel = 0
			case "a":
				if inLink && linkHref != "" {
					lbl := strings.TrimSpace(linkLabel)
					if lbl == "" {
						lbl = fallbackBadgeLabel(linkHref)
					}
					if linkHasImg && lastWasBadge {
						cur.WriteString(" · ")
					} else if cur.Len() > 0 && !strings.HasSuffix(cur.String(), " ") {
						cur.WriteByte(' ')
					}
					cur.WriteString("[" + escapeMDLinkText(lbl) + "](" + linkHref + ")")
					lastWasBadge = linkHasImg
				}
				inLink = false
				linkHref = ""
				linkLabel = ""
				linkHasImg = false
			case "b", "strong":
				inBold = max(0, inBold-1)
			case "i", "em":
				inItalic = max(0, inItalic-1)
			case "code", "kbd":
				inCode = max(0, inCode-1)
			case "picture", "source", "span":
			default:
				return "", "", false
			}
		}
	}
}

func isSafePresentationalURL(raw string) bool {
	if raw == "" {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(raw))
	return !strings.HasPrefix(lower, "javascript:") && !strings.HasPrefix(lower, "vbscript:") && !strings.HasPrefix(lower, "data:text/html")
}

func collapseInlineWhitespace(s string) string {
	var b strings.Builder
	inSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
		} else {
			b.WriteRune(r)
			inSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}

func escapeMDLinkText(s string) string {
	r := strings.NewReplacer("[", "\\[", "]", "\\]", "\n", " ", "\r", "")
	return strings.TrimSpace(r.Replace(s))
}

func fallbackBadgeLabel(href string) string {
	u, err := url.Parse(href)
	if err == nil && u.Host != "" {
		host := strings.TrimPrefix(u.Host, "www.")
		seg := strings.Trim(path.Base(strings.TrimSuffix(u.Path, "/")), "/")
		if seg != "" && seg != "." && seg != host {
			return host + "/" + seg
		}
		return host
	}
	cleaned := strings.Trim(strings.TrimPrefix(href, "./"), "/")
	if cleaned != "" {
		return path.Base(cleaned)
	}
	return "link"
}

// SetextHeadingSpan inspects a top-level Goldmark Heading text span [textStart..textEnd]
// and returns the full Setext block span [fullStart..fullEnd] (including its === or --- underline)
// along with an equivalent ATX Markdown heading string when the heading uses Setext syntax.
func SetextHeadingSpan(source []byte, textStart, textEnd, level int) (fullStart, fullEnd int, projected string, ok bool) {
	if (level != 1 && level != 2) || textStart < 0 || textEnd <= textStart || textEnd > len(source) {
		return 0, 0, "", false
	}
	lineStart := bytes.LastIndexByte(source[:textStart], '\n') + 1
	if lineStart == 0 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
		lineStart = 3
	}
	prefix := bytes.TrimSpace(source[lineStart:textStart])
	if len(prefix) > 0 && prefix[0] == '#' {
		return 0, 0, "", false
	}
	pos := textEnd
	if pos < len(source) && source[pos] == '\r' {
		pos++
	}
	if pos >= len(source) || source[pos] != '\n' {
		return 0, 0, "", false
	}
	pos++
	uEnd := pos
	for uEnd < len(source) && source[uEnd] != '\n' {
		uEnd++
	}
	uLine := bytes.TrimSpace(bytes.TrimRight(source[pos:uEnd], "\r"))
	wantChar := byte('=')
	if level == 2 {
		wantChar = '-'
	}
	if len(uLine) == 0 || len(bytes.Trim(uLine, string(wantChar))) != 0 {
		return 0, 0, "", false
	}
	if uEnd < len(source) && source[uEnd] == '\n' {
		uEnd++
	}
	rawTitle := strings.ReplaceAll(string(source[textStart:textEnd]), "\r\n", " ")
	rawTitle = strings.Join(strings.Fields(rawTitle), " ")
	if rawTitle == "" {
		return 0, 0, "", false
	}
	return lineStart, uEnd, strings.Repeat("#", level) + " " + rawTitle, true
}

// ParseSingleLineTransclusion parses a standalone ![[note]] or ![[note#Section]] block.
func ParseSingleLineTransclusion(raw string) (target, section string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "![[") || !strings.HasSuffix(trimmed, "]]") || strings.ContainsAny(trimmed, "\r\n") {
		return "", "", false
	}
	inner := strings.TrimSpace(trimmed[3 : len(trimmed)-2])
	if inner == "" || strings.Contains(inner, "]]") || strings.Contains(inner, "[[") {
		return "", "", false
	}
	// Ignore image embeds like ![[photo.png]] so standard image preview handles media
	notePart := inner
	if pipe := strings.IndexByte(notePart, '|'); pipe >= 0 {
		notePart = strings.TrimSpace(notePart[:pipe])
	}
	if hash := strings.IndexByte(notePart, '#'); hash >= 0 {
		target = strings.TrimSpace(notePart[:hash])
		section = strings.TrimSpace(notePart[hash+1:])
	} else {
		target = strings.TrimSpace(notePart)
	}
	if target == "" {
		return "", "", false
	}
	lowerExt := strings.ToLower(target)
	for _, imgExt := range []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp"} {
		if strings.HasSuffix(lowerExt, imgExt) {
			return "", "", false
		}
	}
	return target, section, true
}

// ParseHTMLImgBlock parses a standalone <img ...> HTML tag with optional width/align attributes.
func ParseHTMLImgBlock(raw string) (src, alt string, widthPx, widthPct int, align string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if containsUnsafeHTML(trimmed) || strings.ContainsAny(trimmed, "\r\n") {
		return "", "", 0, 0, "", false
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "<img ") || !strings.HasSuffix(lower, ">") {
		return "", "", 0, 0, "", false
	}
	body := strings.TrimSpace(trimmed[4 : len(trimmed)-1])
	body = strings.TrimSuffix(body, "/")
	for body != "" {
		body = strings.TrimSpace(body)
		eq := strings.IndexByte(body, '=')
		if eq <= 0 {
			break
		}
		key := strings.ToLower(strings.TrimSpace(body[:eq]))
		rest := strings.TrimSpace(body[eq+1:])
		if len(rest) == 0 {
			break
		}
		var val string
		if rest[0] == '"' || rest[0] == '\'' {
			q := rest[0]
			endQ := strings.IndexByte(rest[1:], q)
			if endQ < 0 {
				return "", "", 0, 0, "", false
			}
			val = rest[1 : 1+endQ]
			body = rest[1+endQ+1:]
		} else {
			sp := strings.IndexAny(rest, " \t")
			if sp < 0 {
				val = rest
				body = ""
			} else {
				val = rest[:sp]
				body = rest[sp+1:]
			}
		}
		switch key {
		case "src":
			src = strings.TrimSpace(val)
		case "alt":
			alt = val
		case "align":
			a := strings.ToLower(strings.TrimSpace(val))
			if a == "center" || a == "right" || a == "left" {
				align = a
			}
		case "width":
			w := strings.TrimSpace(val)
			if strings.HasSuffix(w, "%") {
				if n, err := strconv.Atoi(strings.TrimSuffix(w, "%")); err == nil && n > 5 && n <= 100 {
					widthPct = n
				}
			} else {
				w = strings.TrimSuffix(strings.ToLower(w), "px")
				if n, err := strconv.Atoi(w); err == nil && n >= 16 && n <= 4096 {
					widthPx = n
				}
			}
		}
	}
	if src == "" {
		return "", "", 0, 0, "", false
	}
	return src, alt, widthPx, widthPct, align, true
}

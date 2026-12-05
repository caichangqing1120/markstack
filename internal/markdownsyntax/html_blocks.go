package markdownsyntax

import (
	"bytes"
	"strconv"
	"strings"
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

// ParseAlignedHTMLBlock parses <center>...</center> or <div/p align="center|right">...</div/p>.
func ParseAlignedHTMLBlock(raw string) (align, body string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if containsUnsafeHTML(trimmed) {
		return "", "", false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "<center>") && strings.HasSuffix(lower, "</center>") {
		inner := strings.TrimSpace(trimmed[len("<center>") : len(trimmed)-len("</center>")])
		if inner != "" && !strings.Contains(strings.ToLower(inner), "<center") {
			return "center", inner, true
		}
		return "", "", false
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
			if inner != "" && !strings.Contains(strings.ToLower(inner), "<"+tag) {
				return detected, inner, true
			}
		}
	}
	return "", "", false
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

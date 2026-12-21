package markdownsyntax

import (
	"math"
	"net/url"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func projectPresentationalHTMLBlock(trimmed string, dark bool) (align, body string, ok bool) {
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
	var tags []string
	picture, pictureImage := false, false
	pictureURL := ""
	media := ""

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
			if key == "srcset" {
				if _, ok := presentationalSrcset(val); !ok {
					return nil, false
				}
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
			if len(tags) > 0 || picture || media != "" {
				return "", "", false
			}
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
			if media != "" {
				continue
			}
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
			if tag != "br" && tag != "img" && tag != "source" && tt != html.SelfClosingTagToken {
				if len(tags) >= 64 {
					return "", "", false
				}
				tags = append(tags, tag)
			}
			switch tag {
			case "center":
				flushBlock()
				detectedAlign = "center"
				hasPresentationalTrigger = true
			case "div", "p", "section", "article", "main", "header", "footer", "aside", "nav":
				flushBlock()
				if tag != "div" && tag != "p" {
					hasPresentationalTrigger = true
				}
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
			case "figure", "figcaption", "dl", "dt", "dd":
				flushBlock()
				hasPresentationalTrigger = true
				if tag == "dt" {
					inBold++
				}
				if tag == "figcaption" {
					inItalic++
				}
			case "picture":
				if picture {
					return "", "", false
				}
				picture, pictureImage, pictureURL = true, false, ""
				hasPresentationalTrigger = true
			case "source":
				if picture && !pictureImage && pictureURL == "" {
					condition := strings.Join(strings.Fields(strings.ToLower(attrVal(attrs, "media"))), "")
					matches := condition == "" || dark && condition == "(prefers-color-scheme:dark)" || !dark && condition == "(prefers-color-scheme:light)"
					if matches {
						pictureURL, _ = presentationalSrcset(attrVal(attrs, "srcset"))
					}
				}
			case "span":
			case "video", "audio", "iframe":
				if media != "" {
					return "", "", false
				}
				flushBlock()
				hasPresentationalTrigger = true
				label := attrVal(attrs, "title")
				if label == "" {
					if parsed, err := url.Parse(attrVal(attrs, "src")); err == nil {
						label = path.Base(parsed.Path)
					}
				}
				if label == "." || label == "/" {
					label = ""
				}
				kind := map[string]string{"video": "Video", "audio": "Audio", "iframe": "Frame"}[tag]
				if label != "" {
					kind += ": " + escapeMDLinkText(label)
				}
				blocks = append(blocks, "["+kind+"]")
				if tt != html.SelfClosingTagToken {
					media = tag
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
				if picture {
					if pictureImage {
						return "", "", false
					}
					pictureImage = true
					if pictureURL != "" {
						src = pictureURL
					}
				}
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
					} else if picture && pictureURL != "" {
						if alt == "" {
							alt = "Image"
						}
						cur.WriteString("[" + escapeMDLinkText(alt) + "](" + src + ")")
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
				case "dt":
					inBold--
				case "figcaption":
					inItalic--
				case "picture":
					return "", "", false
				}
			}

		case html.EndTagToken:
			rawName, _ := tok.TagName()
			tag := strings.ToLower(string(rawName))
			if len(tags) == 0 || tags[len(tags)-1] != tag {
				return "", "", false
			}
			tags = tags[:len(tags)-1]
			switch tag {
			case "center", "div", "p", "section", "article", "main", "header", "footer", "aside", "nav", "figure", "dl", "dd":
				flushBlock()
			case "dt":
				flushBlock()
				inBold = max(0, inBold-1)
			case "figcaption":
				flushBlock()
				inItalic = max(0, inItalic-1)
			case "video", "audio", "iframe":
				if media != tag {
					return "", "", false
				}
				media = ""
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
			case "picture":
				if !pictureImage {
					return "", "", false
				}
				picture, pictureURL = false, ""
			case "span":
			default:
				return "", "", false
			}
		}
	}
}
func presentationalSrcset(value string) (string, bool) {
	first := ""
	for candidate := range strings.SplitSeq(value, ",") {
		fields := strings.Fields(candidate)
		if len(fields) == 0 || len(fields) > 2 || strings.HasPrefix(strings.ToLower(fields[0]), "data:") || !isSafePresentationalURL(fields[0]) {
			return "", false
		}
		if len(fields) == 2 {
			descriptor := fields[1]
			if len(descriptor) < 2 || !strings.ContainsRune("wx", rune(descriptor[len(descriptor)-1])) {
				return "", false
			}
			if size, err := strconv.ParseFloat(descriptor[:len(descriptor)-1], 64); err != nil || size <= 0 || math.IsNaN(size) || math.IsInf(size, 0) {
				return "", false
			}
		}
		if first == "" {
			first = fields[0]
		}
	}
	return first, first != ""
}
func isSafePresentationalURL(raw string) bool {
	if raw == "" {
		return true
	}
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "", "http", "https", "mailto":
		return true
	}
	return false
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

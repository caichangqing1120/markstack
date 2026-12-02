package command

import (
	"bytes"
	"html"
	"strings"

	token "golang.org/x/net/html"
	"markstack/internal/editing"
	"markstack/internal/richedit"
)

type inlineToken struct {
	kind token.TokenType
	raw  string
	tag  string
}

func tokens(src []byte) []inlineToken {
	z := token.NewTokenizer(bytes.NewReader(src))
	var out []inlineToken
	for {
		k := z.Next()
		if k == token.ErrorToken {
			break
		}
		raw := string(z.Raw())
		t := z.Token()
		out = append(out, inlineToken{k, raw, strings.ToLower(t.Data)})
	}
	return out
}
func removeEmpty(body, original []byte) []byte {
	for {
		ts := tokens(body)
		changed := false
		var out strings.Builder
		for i := 0; i < len(ts); i++ {
			t := ts[i]
			if i+1 < len(ts) && t.kind == token.StartTagToken && ts[i+1].kind == token.EndTagToken && t.tag == ts[i+1].tag && inlineName(t.tag) && !bytes.Contains(original, []byte(t.raw+ts[i+1].raw)) {
				i++
				changed = true
				continue
			}
			out.WriteString(t.raw)
		}
		body = []byte(out.String())
		if !changed {
			return body
		}
	}
}
func inlineName(tag string) bool {
	switch tag {
	case "b", "strong", "i", "em", "u", "s", "code", "a":
		return true
	}
	return false
}
func matches(tag, style string) bool {
	switch style {
	case "b", "strong", "bold":
		return tag == "b" || tag == "strong"
	case "i", "em", "italic":
		return tag == "i" || tag == "em"
	case "underline":
		return tag == "u"
	case "strike":
		return tag == "s"
	case "mono":
		return tag == "code"
	}
	return tag == style
}
func canonical(style string) string {
	switch style {
	case "b", "bold":
		return "strong"
	case "i", "italic":
		return "em"
	case "underline":
		return "u"
	case "strike":
		return "s"
	case "mono":
		return "code"
	}
	return style
}
func slice(src []byte, b richedit.Block, start, end int) ([]byte, []byte, []byte, error) {
	left, tail, e := richedit.InlineParts(src, b, start)
	if e != nil {
		return nil, nil, nil, e
	}
	// Reparse only the balanced tail with the original block wrapper.
	// A list/cell wrapper needs its parent context; a paragraph isolates the balanced inline tail.
	wrapped := append(append([]byte("<p>"), tail...), []byte("</p>")...)
	doc := richedit.Parse(wrapped)
	if len(doc.Blocks) != 1 {
		return nil, nil, nil, richedit.ErrReadOnlyLeaf
	}
	middle, right, e := richedit.InlineParts(wrapped, doc.Blocks[0], end-start)
	return left, middle, right, e
}
func inlineResult(src []byte, index, start, end int, left, middle, right []byte, nl string) Result {
	b, e := blockAt(src, index)
	if e != nil {
		return fail(e)
	}
	next := splice(src, b.OpenEnd, b.CloseStart, string(left)+string(middle)+string(right))
	next = cleanChangedBlock(src, next, index)
	parsed := richedit.Parse(next)
	if len(parsed.Blocks) != len(richedit.Parse(src).Blocks) || parsed.Blocks[index].ReadOnly || parsed.Blocks[index].Visible != b.Visible {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	a, e := richedit.SourceOffset(next, parsed.Blocks[index], start)
	if e != nil {
		return fail(e)
	}
	z, e := richedit.SourceOffset(next, parsed.Blocks[index], end)
	if e != nil {
		return fail(e)
	}
	if nl != "\n" && nl != "\r\n" {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	return Result{Patches: Diff(src, next), Sel: editing.TextSelection(a, z)}
}
func ToggleHTMLInline(src []byte, index, start, end int, style, nl string) Result {
	b, e := blockAt(src, index)
	if e != nil {
		return fail(e)
	}
	tag := canonical(style)
	if start < 0 || end <= start || end > len(b.Visible) || !inlineName(tag) || tag == "a" {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	left, mid, right, e := slice(src, b, start, end)
	if e != nil {
		return fail(e)
	}
	all := true
	at := 0
	for _, l := range b.Leaves {
		tail := at + len(l.Visible)
		if at < end && tail > start {
			on := false
			switch tag {
			case "strong":
				on = l.Bold
			case "em":
				on = l.Italic
			case "u":
				on = l.Underline
			case "s":
				on = l.Strike
			case "code":
				on = l.Mono
			}
			all = all && on
		}
		at = tail
	}
	var out strings.Builder
	for _, t := range tokens(mid) {
		if (t.kind == token.StartTagToken || t.kind == token.EndTagToken) && matches(t.tag, tag) {
			continue
		}
		out.WriteString(t.raw)
	}
	middle := out.String()
	if !all {
		middle = "<" + tag + ">" + middle + "</" + tag + ">"
	}
	return inlineResult(src, index, start, end, left, []byte(middle), right, nl)
}

// setHref patches only the href value, retaining attribute spelling, quoting,
// order and all unrelated attributes on an existing link.
func setHref(raw, href string) string {
	i := 1
	for i < len(raw) && raw[i] != ' ' && raw[i] != '\t' && raw[i] != '>' {
		i++
	}
	for i < len(raw) {
		for i < len(raw) && strings.ContainsRune(" \t\r\n", rune(raw[i])) {
			i++
		}
		a := i
		for i < len(raw) && !strings.ContainsRune("= \t\r\n>", rune(raw[i])) {
			i++
		}
		name := raw[a:i]
		if name == "" {
			break
		}
		for i < len(raw) && strings.ContainsRune(" \t\r\n", rune(raw[i])) {
			i++
		}
		if i >= len(raw) || raw[i] != '=' {
			continue
		}
		i++
		for i < len(raw) && strings.ContainsRune(" \t\r\n", rune(raw[i])) {
			i++
		}
		a = i
		if i < len(raw) && (raw[i] == '\'' || raw[i] == '"') {
			q := raw[i]
			i++
			for i < len(raw) && raw[i] != q {
				i++
			}
			if i < len(raw) {
				i++
			}
		} else {
			for i < len(raw) && !strings.ContainsRune(" \t\r\n>", rune(raw[i])) {
				i++
			}
		}
		if strings.EqualFold(name, "href") {
			return raw[:a] + `"` + html.EscapeString(href) + `"` + raw[i:]
		}
	}
	return strings.TrimSuffix(raw, ">") + ` href="` + html.EscapeString(href) + `">`
}
func SetHTMLLink(src []byte, index, start, end int, href, nl string) Result {
	b, e := blockAt(src, index)
	if e != nil || start < 0 || end <= start || end > len(b.Visible) {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	// Let the engine's existing safe-link policy validate the prospective URL.
	probe := richedit.Parse([]byte(`<p><a href="` + html.EscapeString(href) + `">x</a></p>`))
	if href != "" && (len(probe.Blocks) != 1 || probe.Blocks[0].ReadOnly || !probe.Blocks[0].Leaves[0].SafeLink) {
		return fail(richedit.ErrReadOnlyLeaf)
	}
	left, mid, right, e := slice(src, b, start, end)
	if e != nil {
		return fail(e)
	}
	var out strings.Builder
	inside := false
	for _, t := range tokens(mid) {
		if t.tag == "a" && t.kind == token.StartTagToken {
			inside = true
			if href != "" {
				out.WriteString(setHref(t.raw, href))
			}
			continue
		}
		if t.tag == "a" && t.kind == token.EndTagToken {
			inside = false
			if href != "" {
				out.WriteString(t.raw)
			}
			continue
		}
		if t.kind == token.TextToken && !inside && href != "" {
			out.WriteString(`<a href="` + html.EscapeString(href) + `">` + t.raw + `</a>`)
		} else {
			out.WriteString(t.raw)
		}
	}
	return inlineResult(src, index, start, end, left, []byte(out.String()), right, nl)
}

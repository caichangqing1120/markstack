package exporthtml

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"path"
	"strconv"
	"strings"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// normalizeWikiSyntaxForExport converts ![[image|alt]] embeds into standard ![alt](image)
// and [[target|alias]] links into clean readable labels outside fenced/inline code blocks
// so HTML, PDF, DOCX, WeChat Rich Copy, and Share Card PNG exports render cleanly.
func normalizeWikiSyntaxForExport(source []byte) []byte {
	if !bytes.Contains(source, []byte("[[")) {
		return source
	}
	var out bytes.Buffer
	out.Grow(len(source))
	inFence := false
	var fenceChar byte
	fenceLen := 0
	lineStart := true

	for i := 0; i < len(source); {
		if lineStart {
			lineStart = false
			trimmed := i
			for trimmed < len(source) && source[trimmed] == ' ' && trimmed-i < 3 {
				trimmed++
			}
			if trimmed+3 <= len(source) && (source[trimmed] == '`' || source[trimmed] == '~') {
				ch := source[trimmed]
				run := 0
				for trimmed+run < len(source) && source[trimmed+run] == ch {
					run++
				}
				if run >= 3 {
					if !inFence {
						inFence, fenceChar, fenceLen = true, ch, run
					} else if ch == fenceChar && run >= fenceLen {
						inFence = false
					}
				}
			}
		}
		if source[i] == '\n' {
			lineStart = true
			out.WriteByte('\n')
			i++
			continue
		}
		if inFence {
			out.WriteByte(source[i])
			i++
			continue
		}
		if source[i] == '`' {
			tickRun := 0
			for i+tickRun < len(source) && source[i+tickRun] == '`' {
				tickRun++
			}
			out.Write(source[i : i+tickRun])
			i += tickRun
			for i < len(source) {
				if source[i] == '\n' {
					lineStart = true
				}
				if source[i] == '`' {
					endRun := 0
					for i+endRun < len(source) && source[i+endRun] == '`' {
						endRun++
					}
					out.Write(source[i : i+endRun])
					i += endRun
					if endRun == tickRun {
						break
					}
					continue
				}
				out.WriteByte(source[i])
				i++
			}
			continue
		}
		embed := source[i] == '!' && i+2 < len(source) && source[i+1] == '[' && source[i+2] == '['
		wiki := source[i] == '[' && i+1 < len(source) && source[i+1] == '['
		if embed || wiki {
			openLen := 2
			if embed {
				openLen = 3
			}
			closeIdx := -1
			for j := i + openLen; j+1 < len(source); j++ {
				if source[j] == '\n' || source[j] == '[' {
					break
				}
				if source[j] == ']' && source[j+1] == ']' {
					closeIdx = j
					break
				}
			}
			if closeIdx > i+openLen {
				inner := strings.TrimSpace(string(source[i+openLen : closeIdx]))
				targetPart, aliasPart := inner, ""
				if p := strings.IndexByte(inner, '|'); p >= 0 {
					targetPart = strings.TrimSpace(inner[:p])
					aliasPart = strings.TrimSpace(inner[p+1:])
				}
				if h := strings.IndexByte(targetPart, '#'); h >= 0 {
					targetPart = strings.TrimSpace(targetPart[:h])
				}
				if embed && targetPart != "" {
					alt := aliasPart
					if alt == "" {
						alt = path.Base(targetPart)
					}
					out.WriteString("![")
					out.WriteString(alt)
					out.WriteString("](")
					out.WriteString(strings.ReplaceAll(targetPart, "\\", "/"))
					out.WriteByte(')')
					i = closeIdx + 2
					continue
				}
				if !embed && (targetPart != "" || aliasPart != "") {
					label := aliasPart
					if label == "" {
						label = strings.TrimSuffix(path.Base(targetPart), path.Ext(targetPart))
					}
					out.WriteString(label)
					i = closeIdx + 2
					continue
				}
			}
		}
		out.WriteByte(source[i])
		i++
	}
	return out.Bytes()
}

type wechatRef struct {
	index int
	label string
	url   string
}

func (filter *sanitizer) rasterizedVector(parent *htmlnode.Node, vector Vector) error {
	pngBytes, pxW, pxH, err := vector.Scene.PNG(2.0)
	if err != nil || len(pngBytes) == 0 {
		svg := vector.Scene.SVG(vector.Label, vector.Inline)
		if len(svg) > filter.limit-filter.used {
			return ErrTooLarge
		}
		filter.used += len(svg)
		ctx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
		nodes, parseErr := htmlnode.ParseFragment(strings.NewReader(svg), ctx)
		for _, node := range nodes {
			parent.AppendChild(node)
		}
		return parseErr
	}
	encoded := base64.StdEncoding.EncodedLen(len(pngBytes))
	if filter.used+encoded > filter.limit {
		return ErrTooLarge
	}
	filter.used += encoded

	cssW := max(1, (pxW+1)/2)
	cssH := max(1, (pxH+1)/2)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	style := fmt.Sprintf("display:block;margin:14px auto;width:%dpx;max-width:100%%;height:auto;", cssW)
	className := "markstack-vector-raster"
	if vector.Inline {
		style = fmt.Sprintf("display:inline-block;vertical-align:-0.2em;margin:0 2px;width:%dpx;height:%dpx;max-width:100%%;", cssW, cssH)
		className = "markstack-vector-inline-raster"
	}
	img := &htmlnode.Node{
		Type:     htmlnode.ElementNode,
		DataAtom: atom.Img,
		Data:     "img",
		Attr: []htmlnode.Attribute{
			{Key: "src", Val: uri},
			{Key: "alt", Val: vector.Label},
			{Key: "width", Val: strconv.Itoa(cssW)},
			{Key: "class", Val: className},
			{Key: "style", Val: style},
		},
	}
	parent.AppendChild(img)
	return nil
}

// appendWeChatLinkFootnotes converts external HTTP(S) hyperlinks into numbered
// superscript citations and appends a WeChat-compatible "参考链接" endnote block
// so URLs survive paste into mp.weixin.qq.com.
func appendWeChatLinkFootnotes(root *htmlnode.Node) {
	if root == nil {
		return
	}
	var refs []wechatRef
	byURL := make(map[string]int)

	var walk func(*htmlnode.Node)
	walk = func(node *htmlnode.Node) {
		if node == nil || node.Type != htmlnode.ElementNode {
			return
		}
		if node.DataAtom == atom.A {
			href := strings.TrimSpace(attribute(node, "href"))
			lower := strings.ToLower(href)
			if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
				var textBuf strings.Builder
				collectNodePlainText(node, &textBuf)
				label := strings.TrimSpace(textBuf.String())
				idx, exists := byURL[href]
				if !exists {
					idx = len(refs) + 1
					byURL[href] = idx
					if label == "" || label == href {
						label = "外部链接"
					}
					refs = append(refs, wechatRef{index: idx, label: label, url: href})
				}
				sup := &htmlnode.Node{
					Type:     htmlnode.ElementNode,
					DataAtom: atom.Sup,
					Data:     "sup",
					Attr: []htmlnode.Attribute{
						{Key: "style", Val: "font-size:11px;line-height:0;color:#2563eb;margin-left:2px;"},
					},
				}
				sup.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: fmt.Sprintf("[%d]", idx)})
				node.AppendChild(sup)
			}
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)

	if len(refs) == 0 {
		return
	}

	section := &htmlnode.Node{
		Type:     htmlnode.ElementNode,
		DataAtom: atom.Section,
		Data:     "section",
		Attr: []htmlnode.Attribute{
			{Key: "class", Val: "markstack-wechat-refs"},
			{Key: "style", Val: "margin-top:24px;padding-top:14px;border-top:1px solid #e5e7eb;font-size:13px;line-height:1.65;color:#64748b;"},
		},
	}
	title := &htmlnode.Node{
		Type:     htmlnode.ElementNode,
		DataAtom: atom.P,
		Data:     "p",
		Attr: []htmlnode.Attribute{
			{Key: "style", Val: "margin:0 0 6px;font-weight:600;font-size:13px;color:#334155;"},
		},
	}
	title.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "参考链接"})
	section.AppendChild(title)

	for _, ref := range refs {
		item := &htmlnode.Node{
			Type:     htmlnode.ElementNode,
			DataAtom: atom.P,
			Data:     "p",
			Attr: []htmlnode.Attribute{
				{Key: "style", Val: "margin:3px 0;font-size:12px;line-height:1.6;color:#64748b;word-break:break-all;"},
			},
		}
		item.AppendChild(&htmlnode.Node{
			Type: htmlnode.TextNode,
			Data: fmt.Sprintf("[%d] %s: %s", ref.index, ref.label, ref.url),
		})
		section.AppendChild(item)
	}
	root.AppendChild(section)
}

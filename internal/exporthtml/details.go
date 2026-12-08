package exporthtml

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	mdtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type safeDetailsNode struct {
	ast.BaseBlock
	open        bool
	summaryHTML string
	bodyHTML    string
}

var kindSafeDetails = ast.NewNodeKind("MarkStackSafeDetails")

func (*safeDetailsNode) Kind() ast.NodeKind { return kindSafeDetails }
func (node *safeDetailsNode) Dump(source []byte, level int) {
	ast.DumpHelper(node, source, level, nil, nil)
}

func registerSafeDetailsRenderer(register renderer.NodeRendererFuncRegisterer) {
	register.Register(kindSafeDetails, renderSafeDetails)
}

func renderSafeDetails(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	details := node.(*safeDetailsNode)
	if entering {
		if details.open {
			if _, err := writer.WriteString("<details open>"); err != nil {
				return ast.WalkStop, err
			}
		} else {
			if _, err := writer.WriteString("<details>"); err != nil {
				return ast.WalkStop, err
			}
		}
		if details.summaryHTML != "" {
			if _, err := writer.WriteString("<summary>" + details.summaryHTML + "</summary>"); err != nil {
				return ast.WalkStop, err
			}
		}
		if details.bodyHTML != "" {
			if _, err := writer.WriteString(details.bodyHTML); err != nil {
				return ast.WalkStop, err
			}
		}
		return ast.WalkContinue, nil
	}
	if _, err := writer.WriteString("</details>\n"); err != nil {
		return ast.WalkStop, err
	}
	return ast.WalkContinue, nil
}

// promoteSafeDetailsBlocks converts strictly validated <details>/<summary> HTML
// blocks into safeDetailsNode AST blocks so they render natively in HTML/PDF/DOCX
// exports instead of being dumped into the raw HTML appendix. Any block carrying
// unexpected attributes or containing unsafe raw HTML stays untouched as an inert
// ast.HTMLBlock.
func promoteSafeDetailsBlocks(parent ast.Node, source []byte) {
	if parent == nil {
		return
	}
	for node := parent.FirstChild(); node != nil; {
		next := node.NextSibling()
		block, ok := node.(*ast.HTMLBlock)
		if !ok {
			promoteSafeDetailsBlocks(node, source)
			node = next
			continue
		}
		raw := strings.TrimSpace(htmlBlockSource(block, source))
		if promoted, ok := parseSingleSafeDetailsBlock(raw); ok {
			parent.ReplaceChild(parent, block, promoted)
			node = next
			continue
		}
		openFlag, summaryHTML, leadBodyHTML, ok := parseMultiBlockDetailsOpen(raw)
		if !ok {
			node = next
			continue
		}
		// Locate matching closing </details> HTMLBlock among siblings.
		depth := 1
		var closeNode ast.Node
		for scan := next; scan != nil; scan = scan.NextSibling() {
			if sb, isHB := scan.(*ast.HTMLBlock); isHB {
				sraw := strings.TrimSpace(htmlBlockSource(sb, source))
				if isSafeDetailsClose(sraw) {
					depth--
					if depth == 0 {
						closeNode = sb
						break
					}
				} else if isAnyDetailsOpenBlock(sraw) {
					depth++
				}
			}
		}
		if closeNode == nil {
			node = next
			continue
		}
		afterClose := closeNode.NextSibling()
		details := &safeDetailsNode{open: openFlag, summaryHTML: summaryHTML, bodyHTML: leadBodyHTML}
		parent.InsertBefore(parent, block, details)
		parent.RemoveChild(parent, block)
		for inner := next; inner != closeNode; {
			innerNext := inner.NextSibling()
			parent.RemoveChild(parent, inner)
			if details.summaryHTML == "" && details.FirstChild() == nil {
				if sb, isHB := inner.(*ast.HTMLBlock); isHB {
					sraw := strings.TrimSpace(htmlBlockSource(sb, source))
					if sumText, rest, hasSum := parseSafeSummaryPrefix(sraw); hasSum && strings.TrimSpace(rest) == "" {
						if rendered, safe := renderSafeInlineMarkdown(sumText); safe {
							details.summaryHTML = rendered
							inner = innerNext
							continue
						}
					}
				}
			}
			details.AppendChild(details, inner)
			inner = innerNext
		}
		parent.RemoveChild(parent, closeNode)
		promoteSafeDetailsBlocks(details, source)
		node = afterClose
	}
}

func htmlBlockSource(block *ast.HTMLBlock, source []byte) string {
	var lines []string
	for i := range block.Lines().Len() {
		seg := block.Lines().At(i)
		lines = append(lines, string(seg.Value(source)))
	}
	if block.HasClosure() {
		lines = append(lines, string(block.ClosureLine.Value(source)))
	}
	return strings.Join(lines, "")
}

func parseSafeDetailsOpenTag(tag string) (open bool, ok bool) {
	t := strings.TrimSpace(tag)
	if len(t) < len("<details>") || t[0] != '<' || t[len(t)-1] != '>' {
		return false, false
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if strings.ContainsAny(inner, "<>") {
		return false, false
	}
	if strings.EqualFold(inner, "details") {
		return false, true
	}
	if len(inner) > 7 && strings.EqualFold(inner[:7], "details") && (inner[7] == ' ' || inner[7] == '\t') {
		attr := strings.TrimSpace(inner[8:])
		switch strings.ToLower(attr) {
		case "open", `open=""`, `open=''`, `open="open"`, `open='open'`:
			return true, true
		}
	}
	return false, false
}

func isSafeDetailsClose(raw string) bool {
	return strings.EqualFold(strings.TrimSpace(raw), "</details>")
}

func asciiLower(s string) string {
	hasUpper := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			hasUpper = true
			break
		}
	}
	if !hasUpper {
		return s
	}
	b := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
}

func isAnyDetailsOpenBlock(raw string) bool {
	lower := asciiLower(strings.TrimSpace(raw))
	if !strings.HasPrefix(lower, "<details") {
		return false
	}
	if len(lower) > 8 {
		next := lower[8]
		if next != '>' && next != ' ' && next != '\t' && next != '\r' && next != '\n' && next != '/' {
			return false
		}
	}
	// Do not bump depth for a single self-contained <details>...</details> block.
	return !strings.Contains(lower, "</details>")
}

func parseSafeSummaryPrefix(raw string) (summary, rest string, ok bool) {
	trimmed := strings.TrimLeft(raw, " \t\r\n")
	if len(trimmed) < len("<summary></summary>") || asciiLower(trimmed[:9]) != "<summary>" {
		return "", "", false
	}
	afterOpen := trimmed[9:]
	lower := asciiLower(afterOpen)
	closeIdx := strings.Index(lower, "</summary>")
	if closeIdx < 0 || strings.Contains(lower[:closeIdx], "<summary") {
		return "", "", false
	}
	return strings.TrimSpace(afterOpen[:closeIdx]), afterOpen[closeIdx+len("</summary>"):], true
}

func parseMultiBlockDetailsOpen(raw string) (open bool, summaryHTML, bodyHTML string, ok bool) {
	gt := strings.IndexByte(raw, '>')
	if gt < 0 {
		return false, "", "", false
	}
	openFlag, validOpen := parseSafeDetailsOpenTag(raw[:gt+1])
	if !validOpen {
		return false, "", "", false
	}
	rest := strings.TrimSpace(raw[gt+1:])
	if rest == "" {
		return openFlag, "", "", true
	}
	if sumText, tail, hasSum := parseSafeSummaryPrefix(rest); hasSum {
		rendered, safe := renderSafeInlineMarkdown(sumText)
		if !safe {
			return false, "", "", false
		}
		tail = strings.TrimSpace(tail)
		if tail == "" {
			return openFlag, rendered, "", true
		}
		if strings.Contains(asciiLower(tail), "<details") || strings.Contains(asciiLower(tail), "</details>") {
			return false, "", "", false
		}
		renderedBody, bodySafe := renderSafeBlockMarkdown(unwrapBareParagraphTags(tail))
		if !bodySafe {
			return false, "", "", false
		}
		return openFlag, rendered, renderedBody, true
	}
	return false, "", "", false
}

func parseSingleSafeDetailsBlock(raw string) (*safeDetailsNode, bool) {
	gt := strings.IndexByte(raw, '>')
	if gt < 0 {
		return nil, false
	}
	openFlag, validOpen := parseSafeDetailsOpenTag(raw[:gt+1])
	if !validOpen {
		return nil, false
	}
	const closeTag = "</details>"
	if len(raw) < gt+1+len(closeTag) || !strings.EqualFold(raw[len(raw)-len(closeTag):], closeTag) {
		return nil, false
	}
	inner := strings.TrimSpace(raw[gt+1 : len(raw)-len(closeTag)])
	if strings.Contains(asciiLower(inner), "<details") || strings.Contains(asciiLower(inner), "</details>") {
		return nil, false
	}
	var summaryHTML string
	if sumText, rest, hasSum := parseSafeSummaryPrefix(inner); hasSum {
		rendered, safe := renderSafeInlineMarkdown(sumText)
		if !safe {
			return nil, false
		}
		summaryHTML = rendered
		inner = strings.TrimSpace(rest)
	}
	var bodyHTML string
	if inner != "" {
		normalized := unwrapBareParagraphTags(inner)
		rendered, safe := renderSafeBlockMarkdown(normalized)
		if !safe {
			return nil, false
		}
		bodyHTML = rendered
	}
	return &safeDetailsNode{open: openFlag, summaryHTML: summaryHTML, bodyHTML: bodyHTML}, true
}

func unwrapBareParagraphTags(s string) string {
	r := strings.NewReplacer(
		"<p>", "\n\n", "<P>", "\n\n",
		"</p>", "\n\n", "</P>", "\n\n",
	)
	return strings.TrimSpace(transformMarkdownOutsideCode(s, r.Replace))
}

func renderSafeInlineMarkdown(src string) (string, bool) {
	if strings.TrimSpace(src) == "" {
		return "", true
	}
	data := []byte(src)
	root := gfmFragment.Parser().Parse(mdtext.NewReader(data))
	if len(rawHTML(root, data)) > 0 {
		return "", false
	}
	var buf bytes.Buffer
	if err := gfmFragment.Renderer().Render(&buf, data, root); err != nil {
		return "", false
	}
	out := strings.TrimSpace(buf.String())
	if strings.HasPrefix(out, "<p>") && strings.HasSuffix(out, "</p>") && strings.Count(out, "<p>") == 1 {
		out = out[3 : len(out)-4]
	}
	return out, true
}

func renderSafeBlockMarkdown(src string) (string, bool) {
	data := []byte(src)
	root := gfmFragment.Parser().Parse(mdtext.NewReader(data))
	if len(rawHTML(root, data)) > 0 {
		return "", false
	}
	var buf bytes.Buffer
	if err := gfmFragment.Renderer().Render(&buf, data, root); err != nil {
		return "", false
	}
	return buf.String(), true
}

package exporthtml

import (
	"bytes"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	mdtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"markstack/internal/mathrender"
)

type safeDetailsNode struct {
	ast.BaseBlock
	open        bool
	summaryHTML string
	bodyHTML    string
}

type safeDetailsSlotNode struct {
	ast.BaseBlock
	placeholder string
	label       string
	blockMath   bool
}

type detailsMathSlot struct {
	placeholder string
	label       string
	start, stop int
	bodyStart   int
	bodyStop    int
	inline      bool
}

var (
	kindSafeDetails     = ast.NewNodeKind("MarkStackSafeDetails")
	kindSafeDetailsSlot = ast.NewNodeKind("MarkStackSafeDetailsSlot")
)

func (*safeDetailsNode) Kind() ast.NodeKind { return kindSafeDetails }
func (node *safeDetailsNode) Dump(source []byte, level int) {
	ast.DumpHelper(node, source, level, nil, nil)
}

func (*safeDetailsSlotNode) Kind() ast.NodeKind { return kindSafeDetailsSlot }
func (node *safeDetailsSlotNode) Dump(source []byte, level int) {
	ast.DumpHelper(node, source, level, nil, nil)
}

func registerSafeDetailsRenderer(register renderer.NodeRendererFuncRegisterer) {
	register.Register(kindSafeDetails, renderSafeDetails)
	register.Register(kindSafeDetailsSlot, renderSafeDetailsSlot)
}

func renderSafeDetailsSlot(_ util.BufWriter, _ []byte, _ ast.Node, _ bool) (ast.WalkStatus, error) {
	return ast.WalkSkipChildren, nil
}

func renderSafeDetails(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	details := node.(*safeDetailsNode)
	if entering {
		summaryHTML := details.summaryHTML
		bodyHTML := details.bodyHTML
		for child := details.FirstChild(); child != nil; child = child.NextSibling() {
			slot, ok := child.(*safeDetailsSlotNode)
			if !ok {
				continue
			}
			repl := html.EscapeString(slot.label)
			if vn, isVec := slot.FirstChild().(*vectorNode); isVec {
				vecTag := fmt.Sprintf(`<markstack-vector data-index="%d"></markstack-vector>`, vn.index)
				if slot.blockMath {
					repl = "<p>" + vecTag + "</p>"
				} else {
					repl = vecTag
				}
			} else if slot.blockMath {
				repl = "<p>" + repl + "</p>"
			}
			summaryHTML = strings.ReplaceAll(summaryHTML, slot.placeholder, repl)
			bodyHTML = strings.ReplaceAll(bodyHTML, slot.placeholder, repl)
		}
		if details.open {
			if _, err := writer.WriteString("<details open>"); err != nil {
				return ast.WalkStop, err
			}
		} else {
			if _, err := writer.WriteString("<details>"); err != nil {
				return ast.WalkStop, err
			}
		}
		if summaryHTML != "" {
			if _, err := writer.WriteString("<summary>" + summaryHTML + "</summary>"); err != nil {
				return ast.WalkStop, err
			}
		}
		if bodyHTML != "" {
			if _, err := writer.WriteString(bodyHTML); err != nil {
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

func attachDetailsMathSlots(details *safeDetailsNode, slots []detailsMathSlot) {
	for _, s := range slots {
		slotNode := &safeDetailsSlotNode{
			placeholder: s.placeholder,
			label:       s.label,
			blockMath:   !s.inline,
		}
		if s.inline {
			slotNode.AppendChild(slotNode, &mathrender.Inline{
				Range: mdtext.NewSegment(s.start, s.stop),
			})
		} else {
			slotNode.AppendChild(slotNode, &mathrender.Display{
				Start:     s.start,
				End:       s.stop,
				BodyStart: s.bodyStart,
				BodyEnd:   s.bodyStop,
			})
		}
		details.AppendChild(details, slotNode)
	}
}

type detailsChildEntry struct {
	node         ast.Node
	htmlBlock    *ast.HTMLBlock
	raw          string
	blockStart   int
	blockStop    int
	single       *safeDetailsNode
	isSafeOpen   bool
	openFlag     bool
	summaryHTML  string
	leadBodyHTML string
	openSlots    []detailsMathSlot
	isUnsafeOpen bool
	isClose      bool
	matchClose   int
}

// promoteSafeDetailsBlocks converts strictly validated <details>/<summary> HTML
// blocks into safeDetailsNode AST blocks in a single O(N) pass per parent using
// an opener stack, so documents with many unclosed <details> blocks never trigger
// quadratic sibling scans. Any block carrying unexpected attributes or containing
// unsafe raw HTML stays untouched as an inert ast.HTMLBlock.
func promoteSafeDetailsBlocks(parent ast.Node, source []byte) {
	if parent == nil || parent.FirstChild() == nil {
		return
	}
	var entries []detailsChildEntry
	hasHTMLBlock := false
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		hb, ok := node.(*ast.HTMLBlock)
		if !ok {
			entries = append(entries, detailsChildEntry{node: node, matchClose: -1})
			continue
		}
		hasHTMLBlock = true
		raw, bStart, bStop := htmlBlockSourceAndSpan(hb, source)
		trimmed := strings.TrimSpace(raw)
		entry := detailsChildEntry{
			node:       node,
			htmlBlock:  hb,
			raw:        trimmed,
			blockStart: bStart,
			blockStop:  bStop,
			matchClose: -1,
		}
		if promoted, ok := parseSingleSafeDetailsBlock(trimmed, source, bStart, bStop); ok {
			entry.single = promoted
		} else if openFlag, sumHTML, bodyHTML, slots, ok := parseMultiBlockDetailsOpen(trimmed, source, bStart, bStop); ok {
			entry.isSafeOpen = true
			entry.openFlag = openFlag
			entry.summaryHTML = sumHTML
			entry.leadBodyHTML = bodyHTML
			entry.openSlots = slots
		} else if isSafeDetailsClose(trimmed) {
			entry.isClose = true
		} else if isAnyDetailsOpenBlock(trimmed) {
			entry.isUnsafeOpen = true
		}
		entries = append(entries, entry)
	}
	if !hasHTMLBlock {
		for i := range entries {
			promoteSafeDetailsBlocks(entries[i].node, source)
		}
		return
	}

	// Single-pass O(N) stack matching of multi-block <details> ... </details> pairs.
	var stack []int
	for i := range entries {
		if entries[i].isSafeOpen || entries[i].isUnsafeOpen {
			stack = append(stack, i)
		} else if entries[i].isClose && len(stack) > 0 {
			openIdx := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if entries[openIdx].isSafeOpen {
				entries[openIdx].matchClose = i
			}
		}
	}

	var assembleRange func(targetParent ast.Node, from, to int)
	assembleRange = func(targetParent ast.Node, from, to int) {
		for i := from; i < to; {
			e := &entries[i]
			if e.single != nil {
				if targetParent == parent {
					parent.ReplaceChild(parent, e.node, e.single)
				} else {
					parent.RemoveChild(parent, e.node)
					targetParent.AppendChild(targetParent, e.single)
				}
				i++
				continue
			}
			if e.isSafeOpen && e.matchClose > i && e.matchClose < to {
				closeIdx := e.matchClose
				details := &safeDetailsNode{
					open:        e.openFlag,
					summaryHTML: e.summaryHTML,
					bodyHTML:    e.leadBodyHTML,
				}
				attachDetailsMathSlots(details, e.openSlots)
				if targetParent == parent {
					parent.InsertBefore(parent, e.node, details)
					parent.RemoveChild(parent, e.node)
				} else {
					parent.RemoveChild(parent, e.node)
					targetParent.AppendChild(targetParent, details)
				}
				innerStart := i + 1
				if details.summaryHTML == "" && innerStart < closeIdx {
					firstInner := &entries[innerStart]
					if firstInner.htmlBlock != nil && firstInner.single == nil && firstInner.matchClose < 0 && !firstInner.isClose {
						if sumText, rest, hasSum := parseSafeSummaryPrefix(firstInner.raw); hasSum && strings.TrimSpace(rest) == "" {
							if rendered, slots, safe := renderSafeInlineMarkdown(sumText, source, firstInner.blockStart, firstInner.blockStop, 0); safe {
								details.summaryHTML = rendered
								attachDetailsMathSlots(details, slots)
								parent.RemoveChild(parent, firstInner.node)
								innerStart++
							}
						}
					}
				}
				assembleRange(details, innerStart, closeIdx)
				parent.RemoveChild(parent, entries[closeIdx].node)
				i = closeIdx + 1
				continue
			}
			if targetParent != parent {
				parent.RemoveChild(parent, e.node)
				targetParent.AppendChild(targetParent, e.node)
			}
			if e.htmlBlock == nil {
				promoteSafeDetailsBlocks(e.node, source)
			}
			i++
		}
	}

	assembleRange(parent, 0, len(entries))
}

func htmlBlockSourceAndSpan(block *ast.HTMLBlock, source []byte) (string, int, int) {
	n := block.Lines().Len()
	start, stop := 0, 0
	totalBytes := 0
	if n > 0 {
		start = block.Lines().At(0).Start
		stop = block.Lines().At(n - 1).Stop
		for i := range n {
			seg := block.Lines().At(i)
			totalBytes += seg.Stop - seg.Start
		}
	}
	if block.HasClosure() {
		if n == 0 {
			start = block.ClosureLine.Start
		}
		stop = block.ClosureLine.Stop
		totalBytes += block.ClosureLine.Stop - block.ClosureLine.Start
	}
	var b strings.Builder
	b.Grow(totalBytes)
	for i := range n {
		seg := block.Lines().At(i)
		b.Write(seg.Value(source))
	}
	if block.HasClosure() {
		b.Write(block.ClosureLine.Value(source))
	}
	return b.String(), start, stop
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

func parseMultiBlockDetailsOpen(raw string, source []byte, blockStart, blockStop int) (open bool, summaryHTML, bodyHTML string, slots []detailsMathSlot, ok bool) {
	gt := strings.IndexByte(raw, '>')
	if gt < 0 {
		return false, "", "", nil, false
	}
	openFlag, validOpen := parseSafeDetailsOpenTag(raw[:gt+1])
	if !validOpen {
		return false, "", "", nil, false
	}
	rest := strings.TrimSpace(raw[gt+1:])
	if rest == "" {
		return openFlag, "", "", nil, true
	}
	if sumText, tail, hasSum := parseSafeSummaryPrefix(rest); hasSum {
		rendered, sumSlots, safe := renderSafeInlineMarkdown(sumText, source, blockStart, blockStop, 0)
		if !safe {
			return false, "", "", nil, false
		}
		slots = append(slots, sumSlots...)
		tail = strings.TrimSpace(tail)
		if tail == "" {
			return openFlag, rendered, "", slots, true
		}
		if strings.Contains(asciiLower(tail), "<details") || strings.Contains(asciiLower(tail), "</details>") {
			return false, "", "", nil, false
		}
		searchStart := blockStart
		if len(slots) > 0 {
			searchStart = slots[len(slots)-1].stop
		}
		renderedBody, bodySlots, bodySafe := renderSafeBlockMarkdown(unwrapBareParagraphTags(tail), source, searchStart, blockStop, len(slots))
		if !bodySafe {
			return false, "", "", nil, false
		}
		slots = append(slots, bodySlots...)
		return openFlag, rendered, renderedBody, slots, true
	}
	return false, "", "", nil, false
}

func parseSingleSafeDetailsBlock(raw string, source []byte, blockStart, blockStop int) (*safeDetailsNode, bool) {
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
	var (
		summaryHTML string
		slots       []detailsMathSlot
	)
	if sumText, rest, hasSum := parseSafeSummaryPrefix(inner); hasSum {
		rendered, sumSlots, safe := renderSafeInlineMarkdown(sumText, source, blockStart, blockStop, 0)
		if !safe {
			return nil, false
		}
		summaryHTML = rendered
		slots = append(slots, sumSlots...)
		inner = strings.TrimSpace(rest)
	}
	var bodyHTML string
	if inner != "" {
		searchStart := blockStart
		if len(slots) > 0 {
			searchStart = slots[len(slots)-1].stop
		}
		normalized := unwrapBareParagraphTags(inner)
		rendered, bodySlots, safe := renderSafeBlockMarkdown(normalized, source, searchStart, blockStop, len(slots))
		if !safe {
			return nil, false
		}
		bodyHTML = rendered
		slots = append(slots, bodySlots...)
	}
	details := &safeDetailsNode{open: openFlag, summaryHTML: summaryHTML, bodyHTML: bodyHTML}
	attachDetailsMathSlots(details, slots)
	return details, true
}

func unwrapBareParagraphTags(s string) string {
	r := strings.NewReplacer(
		"<p>", "\n\n", "<P>", "\n\n",
		"</p>", "\n\n", "</P>", "\n\n",
	)
	return strings.TrimSpace(transformMarkdownOutsideCode(s, r.Replace))
}

func renderSafeMarkdownFragment(src string, source []byte, searchStart, searchStop, slotBase int) (string, []detailsMathSlot, bool) {
	data := []byte(src)
	useMathParser := strings.ContainsRune(src, '$') || strings.Contains(src, `\(`)
	if !useMathParser {
		root := gfmFragment.Parser().Parse(mdtext.NewReader(data))
		if len(rawHTML(root, data)) > 0 {
			return "", nil, false
		}
		var buf bytes.Buffer
		if err := gfmFragment.Renderer().Render(&buf, data, root); err != nil {
			return "", nil, false
		}
		return buf.String(), nil, true
	}

	root := markdownParser.Parser().Parse(mdtext.NewReader(data))
	if len(rawHTML(root, data)) > 0 {
		return "", nil, false
	}
	var slots []detailsMathSlot
	cursor := max(0, min(len(source), searchStart))
	limit := max(cursor, min(len(source), searchStop))
	phPrefix := "MARKSTACKDETMATH"
	for strings.Contains(src, phPrefix) {
		phPrefix += "X"
	}

	var replaceMath func(parent ast.Node)
	replaceMath = func(parent ast.Node) {
		for n := parent.FirstChild(); n != nil; {
			next := n.NextSibling()
			switch typed := n.(type) {
			case *mathrender.Inline:
				labelBytes := typed.Range.Value(data)
				label := string(labelBytes)
				idx := bytes.Index(source[cursor:limit], labelBytes)
				if idx >= 0 {
					absStart := cursor + idx
					absStop := absStart + len(labelBytes)
					cursor = absStop
					ph := phPrefix + "_" + strconv.Itoa(slotBase+len(slots)) + "_END"
					slots = append(slots, detailsMathSlot{
						placeholder: ph,
						label:       label,
						start:       absStart,
						stop:        absStop,
						inline:      true,
					})
					parent.ReplaceChild(parent, n, ast.NewString([]byte(ph)))
				} else {
					str := ast.NewString(labelBytes)
					str.SetRaw(false)
					parent.ReplaceChild(parent, n, str)
				}
				n = next
				continue
			case *mathrender.Display:
				labelBytes := data[typed.Start:typed.End]
				bodyBytes := data[typed.BodyStart:typed.BodyEnd]
				idx := bytes.Index(source[cursor:limit], labelBytes)
				if idx >= 0 {
					absStart := cursor + idx
					absStop := absStart + len(labelBytes)
					bodyRel := typed.BodyStart - typed.Start
					cursor = absStop
					ph := phPrefix + "_" + strconv.Itoa(slotBase+len(slots)) + "_END"
					slots = append(slots, detailsMathSlot{
						placeholder: ph,
						label:       string(labelBytes),
						start:       absStart,
						stop:        absStop,
						bodyStart:   absStart + bodyRel,
						bodyStop:    absStart + bodyRel + len(bodyBytes),
						inline:      false,
					})
					para := ast.NewParagraph()
					para.AppendChild(para, ast.NewString([]byte(ph)))
					parent.ReplaceChild(parent, n, para)
				} else {
					para := ast.NewParagraph()
					para.AppendChild(para, ast.NewString(labelBytes))
					parent.ReplaceChild(parent, n, para)
				}
				n = next
				continue
			}
			replaceMath(n)
			n = next
		}
	}
	replaceMath(root)

	var buf bytes.Buffer
	if err := markdownParser.Renderer().Render(&buf, data, root); err != nil {
		return "", nil, false
	}
	out := buf.String()
	for _, s := range slots {
		if !s.inline {
			out = strings.ReplaceAll(out, "<p>"+s.placeholder+"</p>", s.placeholder)
		}
	}
	return out, slots, true
}

func renderSafeInlineMarkdown(src string, source []byte, searchStart, searchStop, slotBase int) (string, []detailsMathSlot, bool) {
	if strings.TrimSpace(src) == "" {
		return "", nil, true
	}
	rendered, slots, ok := renderSafeMarkdownFragment(src, source, searchStart, searchStop, slotBase)
	if !ok {
		return "", nil, false
	}
	out := strings.TrimSpace(rendered)
	if strings.HasPrefix(out, "<p>") && strings.HasSuffix(out, "</p>") && strings.Count(out, "<p>") == 1 {
		out = out[3 : len(out)-4]
	}
	return out, slots, true
}

func renderSafeBlockMarkdown(src string, source []byte, searchStart, searchStop, slotBase int) (string, []detailsMathSlot, bool) {
	return renderSafeMarkdownFragment(src, source, searchStart, searchStop, slotBase)
}

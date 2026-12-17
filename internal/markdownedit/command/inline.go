package command

import (
	"errors"
	"sort"
	"strings"
	"unicode"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
)

// InlineKind names parser-proven inline syntax. Newline is explicit even for
// single-line commands, so source coordinates never depend on commit encoding.
type InlineKind string

const (
	Strong      InlineKind = "strong"
	Emphasis    InlineKind = "emphasis"
	Strike      InlineKind = "strike"
	Highlight   InlineKind = "highlight"
	Code        InlineKind = "code"
	Math        InlineKind = "math"
	Subscript   InlineKind = "subscript"
	Superscript InlineKind = "superscript"
	Underline   InlineKind = "underline"
)

var inlineDelimiters = map[InlineKind][2]string{
	Strong: {"**", "**"}, Emphasis: {"*", "*"}, Strike: {"~~", "~~"}, Highlight: {"==", "=="},
	Code: {"`", "`"}, Math: {"$", "$"}, Subscript: {"<sub>", "</sub>"}, Superscript: {"<sup>", "</sup>"}, Underline: {"<u>", "</u>"},
}
var ErrInlineBoundary = errors.New("此语法边界暂不支持此格式操作，原文未改")
var ErrInvalidInlineColor = errors.New("颜色值无效，原文未改")
var ErrUnsafeLink = errors.New("链接地址不安全，原文未改")

type inlineStyle struct{ kind, open, close, fg, bg string }
type inlineRun struct {
	start, end       int
	styles           []inlineStyle
	selected         bool
	outStart, outEnd int
}

func ToggleInline(src []byte, sel Selection, kind InlineKind, newline string) Result {
	pair, ok := inlineDelimiters[kind]
	if !ok {
		return failure(sel, ErrInlineBoundary)
	}
	return changeInline(src, sel, inlineStyle{kind: string(kind), open: pair[0], close: pair[1]}, false, nil, newline)
}

type ColorProperty uint8

const (
	ForegroundColor ColorProperty = iota
	BackgroundColor
)

type inlineColorChange struct {
	property  ColorProperty
	value     string
	clearBoth bool
}

// SetInlineColor changes one effective color property while retaining the
// other property, links and inline styles. An empty value removes this property.
func SetInlineColor(src []byte, sel Selection, property ColorProperty, value, newline string) Result {
	if property != ForegroundColor && property != BackgroundColor {
		return failure(sel, ErrInlineBoundary)
	}
	if value != "" {
		var ok bool
		value, ok = markdownsyntax.NormalizeSafeCSSColor(value)
		if !ok {
			return failure(sel, ErrInvalidInlineColor)
		}
	}
	return changeInline(src, sel, inlineStyle{kind: "colorspan"}, true, &inlineColorChange{property: property, value: value}, newline)
}

func ClearInlineColors(src []byte, sel Selection, newline string) Result {
	return changeInline(src, sel, inlineStyle{kind: "colorspan"}, true, &inlineColorChange{clearBoth: true}, newline)
}

func ClearInlineFormatting(src []byte, sel Selection, newline string) Result {
	return changeInline(src, sel, inlineStyle{kind: "clear"}, true, nil, newline)
}

// SetLink replaces the link over the selection, splitting an old link at either
// edge. Existing emphasis inside the label is preserved. Reapplying the same
// URL to the returned selection is a byte-for-byte no-op.
func SetLink(src []byte, sel Selection, destination, newline string) Result {
	if !markdownedit.SafeLinkURL(destination) {
		return failure(sel, ErrUnsafeLink)
	}
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	sel = centeredSelection(src, sel)
	a, b := sel.Range()
	for _, in := range markdownedit.ParseInlines(src) {
		if in.Kind != "link" || a < in.Content.Start || b > in.Content.End {
			continue
		}
		close := string(src[in.MarkerClose.Start:in.MarkerClose.End])
		prefix := "](" + destination
		if strings.HasPrefix(close, prefix) && len(close) > len(prefix) && strings.ContainsRune(" )\t\r\n", rune(close[len(prefix)])) {
			return Result{Sel: sel}
		}
	}
	return changeInline(src, sel, inlineStyle{kind: "link", open: "[", close: "](" + destination + ")"}, true, nil, newline)
}

func changeInlineSingle(src []byte, sel Selection, target inlineStyle, set bool, color *inlineColorChange, nl string) Result {
	if err := valid(src, sel, nl); err != nil {
		return failure(sel, err)
	}
	sel = centeredSelection(src, sel)
	a, b := sel.Range()
	if sel.Card >= 0 || sel.IsGap() {
		return failure(sel, ErrInlineBoundary)
	}
	if a == b {
		return Result{Sel: sel}
	}
	// Commands operate on text in one editable block. Cards and block markers are
	// deliberately excluded, including code fences and unknown HTML interiors.
	locator := markdownedit.NewLocator(src)
	bi := locator.BlockAt(a)
	if bi < 0 {
		return failure(sel, ErrInlineBoundary)
	}
	block := locator.Blocks[bi]
	if block.Kind != markdownedit.Paragraph && block.Kind != markdownedit.Heading && block.Kind != markdownedit.ListItem && block.Kind != markdownedit.Quote || block.IsCard() || a < block.Start || b > block.End || strings.ContainsAny(string(src[a:b]), "\r\n") {
		return failure(sel, ErrInlineBoundary)
	}
	if block.HasRawInlineHTML {
		return failure(sel, ErrInlineBoundary)
	}
	inlines := markdownedit.ParseInlines(src)
	lo, hi := a, b
	for changed := true; changed; {
		changed = false
		for _, in := range inlines {
			if in.Span.Start <= hi && in.Span.End >= lo {
				x, y := min(lo, in.Span.Start), max(hi, in.Span.End)
				if x != lo || y != hi {
					lo, hi, changed = x, y, true
				}
			}
		}
	}
	if lo < block.Start || hi > block.End {
		return failure(sel, ErrInlineBoundary)
	}
	var spans []markdownedit.InlineSpan
	var edges = []int{lo, hi, a, b}
	for _, in := range inlines {
		if in.Span.Start < lo || in.Span.End > hi {
			continue
		}
		// Image contents are atomic; formatting them as label text would silently
		// drop the object. Leave that editor surface on its established path.
		if in.Kind == "image" || color != nil && (in.Kind == "code" || in.Kind == "math") && in.Content.Start < b && in.Content.End > a {
			return failure(sel, ErrInlineBoundary)
		}
		spans = append(spans, in)
		edges = append(edges, in.MarkerOpen.Start, in.MarkerOpen.End, in.Content.Start, in.Content.End, in.MarkerClose.Start, in.MarkerClose.End)
	}
	sort.Ints(edges)
	var runs []inlineRun
	allStyled := true
	for i := 1; i < len(edges); i++ {
		x, y := edges[i-1], edges[i]
		if x == y {
			continue
		}
		marker := false
		run := inlineRun{start: x, end: y, selected: x >= a && y <= b}
		for _, in := range spans {
			if x >= in.MarkerOpen.Start && y <= in.MarkerOpen.End || x >= in.MarkerClose.Start && y <= in.MarkerClose.End {
				marker = true
				break
			}
			if x >= in.Content.Start && y <= in.Content.End {
				run.styles = append(run.styles, inlineStyle{kind: in.Kind, open: string(src[in.MarkerOpen.Start:in.MarkerOpen.End]), close: string(src[in.MarkerClose.Start:in.MarkerClose.End]), fg: in.ColorHex, bg: in.BgHex})
			}
		}
		if marker {
			continue
		}
		has := false
		for _, s := range run.styles {
			has = has || s.kind == target.kind
		}
		if run.selected && !has {
			allStyled = false
		}
		runs = append(runs, run)
	}
	if color != nil {
		unchanged := true
		for _, r := range runs {
			if r.selected {
				fg, bg := effectiveInlineColors(r.styles)
				nextFG, nextBG := changedInlineColors(fg, bg, color)
				unchanged = unchanged && fg == nextFG && bg == nextBG
			}
		}
		if unchanged {
			return Result{Sel: sel}
		}
	}
	// Trim whitespace at selected outer edges: Markdown emphasis delimiters must
	// be flanking. Preserve these bytes and the original source selection.
	first, last := -1, -1
	for i := range runs {
		if runs[i].selected {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return failure(sel, ErrInlineBoundary)
	}
	for color == nil && first <= last && strings.TrimSpace(string(src[runs[first].start:runs[first].end])) == "" {
		runs[first].selected = false
		first++
	}
	for color == nil && last >= first && strings.TrimSpace(string(src[runs[last].start:runs[last].end])) == "" {
		runs[last].selected = false
		last--
	}
	if first > last {
		return Result{Sel: sel}
	}
	// Split edge text runs rather than swallowing user whitespace into markers.
	if s := string(src[runs[first].start:runs[first].end]); color == nil && strings.TrimLeftFunc(s, unicode.IsSpace) != s {
		r := runs[first]
		n := len(s) - len(strings.TrimLeftFunc(s, unicode.IsSpace))
		left := r
		left.end = r.start + n
		left.selected = false
		r.start += n
		runs = append(runs[:first], append([]inlineRun{left, r}, runs[first+1:]...)...)
		first++
		last++
	}
	if s := string(src[runs[last].start:runs[last].end]); color == nil && strings.TrimRightFunc(s, unicode.IsSpace) != s {
		r := runs[last]
		n := len(strings.TrimRightFunc(s, unicode.IsSpace))
		right := r
		right.start = r.start + n
		right.selected = false
		r.end = right.start
		runs = append(runs[:last], append([]inlineRun{r, right}, runs[last+1:]...)...)
	}
	allStyled = true
	for _, r := range runs {
		if r.selected {
			has := false
			for _, st := range r.styles {
				has = has || st.kind == target.kind
			}
			allStyled = allStyled && has
		}
	}
	if target.kind == "code" {
		raw := string(src[runs[first].start:runs[last].end])
		longest, current := 0, 0
		for _, r := range raw {
			if r == '`' {
				current++
				longest = max(longest, current)
			} else {
				current = 0
			}
		}
		target.open = strings.Repeat("`", longest+1)
		target.close = target.open
		if strings.HasPrefix(raw, "`") || strings.HasSuffix(raw, "`") {
			target.open += " "
			target.close = " " + target.close
		}
	}
	outerKinds := map[string]bool{}
	if target.kind == "link" {
		for _, in := range spans {
			if in.Kind != "link" && in.Kind != "code" && in.Kind != "math" && in.Content.Start <= a && in.Content.End >= b {
				outerKinds[in.Kind] = true
			}
		}
	}
	// Keep an existing italic wrapper intact when only part becomes bold.
	// Underscores cannot open or close between adjacent Chinese letters.
	if target.kind == "strong" && len(runs) > 1 {
		for _, in := range spans {
			if in.Kind == "emphasis" && in.Content.Start <= a && b <= in.Content.End {
				outerKinds["emphasis"] = true
			}
		}
	}
	for i := range runs {
		r := &runs[i]
		if target.kind != "link" && color == nil {
			for j := range r.styles {
				if r.styles[j].kind == target.kind {
					r.styles[j] = target
				}
			}
		}
		if target.kind == "strong" && len(runs) > 1 && !outerKinds["emphasis"] {
			for j := range r.styles {
				if r.styles[j].kind == "emphasis" {
					r.styles[j].open = "_"
					r.styles[j].close = "_"
				}
			}
		}
		if r.selected {
			fg, bg := effectiveInlineColors(r.styles)
			filtered := r.styles[:0]
			for _, s := range r.styles {
				if target.kind != "clear" && s.kind != target.kind {
					filtered = append(filtered, s)
				}
			}
			r.styles = filtered
			if color != nil {
				fg, bg = changedInlineColors(fg, bg, color)
				if fg != "" || bg != "" {
					r.styles = append(r.styles, colorInlineStyle(fg, bg))
				}
			} else if target.kind != "clear" && (set || !allStyled) {
				r.styles = append(r.styles, target)
			}
		}
		// Stable canonical nesting makes crossing styles a set of balanced ranges.
		// Links stay outermost and literal code/math stay innermost.
		sort.SliceStable(r.styles, func(i, j int) bool {
			left, right := inlinePriority(r.styles[i].kind), inlinePriority(r.styles[j].kind)
			if outerKinds[r.styles[i].kind] {
				left = -1
			}
			if outerKinds[r.styles[j].kind] {
				right = -1
			}
			return left < right
		})
	}
	var out strings.Builder
	var stack []inlineStyle
	selectedStart, selectedEnd := -1, -1
	for i := range runs {
		r := &runs[i]
		common := 0
		for common < len(stack) && common < len(r.styles) && stack[common] == r.styles[common] {
			common++
		}
		for n := len(stack) - 1; n >= common; n-- {
			out.WriteString(stack[n].close)
		}
		for n := common; n < len(r.styles); n++ {
			out.WriteString(r.styles[n].open)
		}
		r.outStart = lo + out.Len()
		if target.kind == "link" && runHasLinkOutsideLiteral(r.styles) {
			out.WriteString(escapeLinkLabelBytes(src[r.start:r.end]))
		} else {
			out.Write(src[r.start:r.end])
		}
		r.outEnd = lo + out.Len()
		if r.selected {
			if selectedStart < 0 {
				selectedStart = r.outStart
			}
			selectedEnd = r.outEnd
		}
		stack = r.styles
	}
	for n := len(stack) - 1; n >= 0; n-- {
		out.WriteString(stack[n].close)
	}
	next := replacement(src, lo, hi, out.String())
	// Reparse the actual bytes and prove every run still has its intended styles.
	// This catches delimiter collisions, nested links and code swallowing markup
	// before the document or its Undo stack is touched.
	parsed := markdownedit.ParseInlines(next)
	for _, r := range runs {
		fg, bg := effectiveInlineColors(r.styles)
		actualFG, actualBG := "", ""
		for _, in := range parsed {
			if in.Kind == "colorspan" && in.Content.Start <= r.outStart && in.Content.End >= r.outEnd {
				if in.ColorHex != "" {
					actualFG = in.ColorHex
				}
				if in.BgHex != "" {
					actualBG = in.BgHex
				}
			}
		}
		if fg != actualFG || bg != actualBG {
			return failure(sel, ErrInlineBoundary)
		}
		expectedTarget := false
		for _, s := range r.styles {
			expectedTarget = expectedTarget || s.kind == target.kind
		}
		actualTarget := false
		for _, in := range parsed {
			if in.Kind == target.kind && in.Content.Start <= r.outStart && in.Content.End >= r.outEnd {
				actualTarget = true
			}
		}
		if expectedTarget != actualTarget {
			return failure(sel, ErrInlineBoundary)
		}
		for _, s := range r.styles {
			if s.open == "" && s.close == "" {
				continue
			}
			found := false
			for _, in := range parsed {
				if in.Kind == s.kind && in.Content.Start <= r.outStart && in.Content.End >= r.outEnd {
					found = true
					break
				}
			}
			if !found {
				return failure(sel, ErrInlineBoundary)
			}
		}
	}
	// Code-span padding and soft-break normalization can change visible text
	// when a formerly single token is split. Style coverage alone cannot prove
	// losslessness. Compare the locator's decoded text, including read-only
	// inline leaves, before accepting any non-math formatting rewrite.
	if target.kind != "math" {
		candidate := markdownedit.NewLocator(next)
		if len(candidate.Blocks) != len(locator.Blocks) || bi >= len(candidate.Blocks) || candidate.Blocks[bi].Visible != block.Visible {
			return failure(sel, ErrInlineBoundary)
		}
	}
	resultSel := editing.TextSelection(selectedStart, selectedEnd)
	resultSel.Affinity = sel.Affinity
	if sel.Anchor > sel.Head {
		resultSel.Anchor, resultSel.Head = resultSel.Head, resultSel.Anchor
	}
	return finish(markdownedit.ParseSnapshot(src), sel, next, resultSel, false)
}

func effectiveInlineColors(styles []inlineStyle) (fg, bg string) {
	for _, style := range styles {
		if style.kind == "colorspan" {
			if style.fg != "" {
				fg = style.fg
			}
			if style.bg != "" {
				bg = style.bg
			}
		}
	}
	return
}

func changedInlineColors(fg, bg string, change *inlineColorChange) (string, string) {
	if change.clearBoth {
		return "", ""
	}
	if change.property == ForegroundColor {
		fg = change.value
	} else {
		bg = change.value
	}
	return fg, bg
}

func colorInlineStyle(fg, bg string) inlineStyle {
	var declarations []string
	if fg != "" {
		declarations = append(declarations, "color:"+fg)
	}
	if bg != "" {
		declarations = append(declarations, "background-color:"+bg)
	}
	return inlineStyle{kind: "colorspan", open: `<span style="` + strings.Join(declarations, ";") + `">`, close: "</span>", fg: fg, bg: bg}
}
func runHasLinkOutsideLiteral(styles []inlineStyle) bool {
	hasLink := false
	for _, s := range styles {
		switch s.kind {
		case "code", "math":
			return false
		case "link":
			hasLink = true
		}
	}
	return hasLink
}

func escapeLinkLabelBytes(raw []byte) string {
	var b strings.Builder
	b.Grow(len(raw) + 4)
	backslashes := 0
	for i := range len(raw) {
		ch := raw[i]
		if ch == '\\' {
			backslashes++
			b.WriteByte(ch)
			continue
		}
		if (ch == '[' || ch == ']') && backslashes%2 == 0 {
			b.WriteByte('\\')
		}
		backslashes = 0
		b.WriteByte(ch)
	}
	return b.String()
}

func inlinePriority(kind string) int {
	switch kind {
	case "link":
		return 0
	case "underline":
		return 1
	case "highlight":
		return 2
	case "strong":
		return 3
	case "emphasis":
		return 4
	case "code", "math":
		return 6
	default:
		return 5
	}
}

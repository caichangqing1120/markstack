// Package markdownview builds a non-graphical projection of Markdown and
// maps headings, inline formulas, and folded sections to source byte offsets.
// It uses the standalone Viva Markdown parser without a window or canvas.
package markdownview

import (
	"crypto/rand"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

const (
	DetailsCardInfo    = "markstack:details:"
	HTMLTableCardInfo  = "markstack:htmltable"
	AlignedCardInfo    = "markstack:align:"
	TranscludeCardInfo = "markstack:transclude:"
	CodeGroupCardInfo  = "markstack:codegroup"
	MetadataCardInfo   = "markstack:frontmatter"
	CalloutCardInfo    = "markstack:callout:"
)

// Project renders syntax already parsed for the editable source. The returned
// inline formula keys are valid only for this document's current spans.
func Project(document *markdown.Document, source string, spans []markdownedit.TechnicalSpan) (map[*markdown.Span][]InlineFormula, map[int]bool) {
	return applyTechnicalProjection(document, MaskCenteredHeadingMarkers(source), true, technicalRanges(spans))
}

type technicalProjection struct {
	start, end         int
	projectedEnd       int
	literal            bool
	display            *mathrender.Display
	cardInfo, cardText string
	replacement        string
	colorHex, bgHex    string
	style              uint8
}

type InlineFormula struct {
	Tail, Length    int
	Body            string
	Replacement     string
	ColorHex, BGHex string
	Style           uint8
}

func RestoreHeadingLeadingSpaces(document *markdown.Document, source string) {
	for index := range document.Blocks {
		block := &document.Blocks[index]
		if block.Kind != markdown.Heading || block.Start < 0 || block.End > len(source) || block.Start >= block.End {
			continue
		}
		line := strings.TrimLeft(source[block.Start:block.End], " ")
		marker := len(line) - len(strings.TrimLeft(line, "#"))
		if marker == 0 || marker > 6 || marker >= len(line) || line[marker] != ' ' && line[marker] != '\t' {
			continue
		}
		content := strings.TrimLeft(line[marker:], " \t")
		leading := len(content) - len(strings.TrimLeft(content, "\u00a0"))
		if leading == 0 {
			continue
		}
		spans := document.Spans(block)
		if len(spans) > 0 && !strings.HasPrefix(spans[0].Text, content[:leading]) {
			spans[0].Text = content[:leading] + spans[0].Text
		}
	}
}

func Parse(document *markdown.Document, source string, trackFormulas bool) (map[*markdown.Span][]InlineFormula, map[int]bool) {
	formulas, display := ParseProjection(document, MaskCenteredHeadingMarkers(source), trackFormulas, true)
	RestoreHeadingLeadingSpaces(document, source)
	return formulas, display
}

func MaskCenteredHeadingMarkers(source string) string {
	if strings.Contains(source, markdownsyntax.CenterHeadingMarker) {
		var original markdown.Document
		original.Parse(source)
		var masked []byte
		for index := range original.Blocks {
			block := &original.Blocks[index]
			if block.Kind != markdown.Heading {
				continue
			}
			start, end, ok := markdownsyntax.CenterHeadingMarkerRange([]byte(source), block.Start, block.End)
			if !ok {
				continue
			}
			if masked == nil {
				masked = []byte(source)
			}
			for offset := start; offset < end; offset++ {
				masked[offset] = ' '
			}
		}
		if masked != nil {
			source = string(masked)
		}
	}
	return source
}

func HasTechnicalSyntax(source string) bool {
	return strings.ContainsAny(source, "$~^<") ||
		strings.Contains(source, `\(`) ||
		strings.Contains(source, `\[`) ||
		strings.Contains(source, `\begin{`) ||
		strings.Contains(source, "[!") ||
		strings.Contains(source, "![[") ||
		strings.Contains(source, "==") ||
		hasSetextUnderline(source) ||
		markdownsyntax.HasDialectOrShortcode(source)
}

func hasSetextUnderline(source string) bool {
	for i := 0; i < len(source); {
		nl := strings.IndexByte(source[i:], '\n')
		if nl < 0 {
			return false
		}
		lineStart := i + nl + 1
		i = lineStart
		if lineStart >= len(source) {
			return false
		}
		spaces := 0
		for lineStart+spaces < len(source) && source[lineStart+spaces] == ' ' && spaces < 3 {
			spaces++
		}
		pos := lineStart + spaces
		if pos >= len(source) {
			return false
		}
		ch := source[pos]
		if ch != '=' && ch != '-' {
			continue
		}
		for pos < len(source) && source[pos] == ch {
			pos++
		}
		for pos < len(source) && (source[pos] == ' ' || source[pos] == '\t') {
			pos++
		}
		if pos == len(source) || source[pos] == '\n' || (source[pos] == '\r' && (pos+1 == len(source) || source[pos+1] == '\n')) {
			return true
		}
	}
	return false
}

func ParseFresh(document *markdown.Document, src string) {
	document.Parse("")
	document.Parse(src)
	separateEmptyItems(document, src)
	renumberOrderedItems(document, src)
}

// renumberOrderedItems numbers ordered items the way they are read: a list
// counts up from its first marker, whatever the later markers say, and each
// nested level keeps its own count. Viva reports the literal marker, so
// "1. 2. 3. 3." would otherwise show two 3s. Only Block.Number changes; the
// source keeps its markers.
func renumberOrderedItems(document *markdown.Document, src string) {
	type counter struct {
		delimiter byte
		next      int
	}
	var levels []counter
	quote := -1
	for index := range document.Blocks {
		block := &document.Blocks[index]
		if block.Quote != quote {
			levels, quote = levels[:0], block.Quote
		}
		switch {
		case block.Kind == markdown.Item:
			level := block.Level
			for len(levels) <= level {
				levels = append(levels, counter{})
			}
			levels = levels[:level+1]
			// Viva reports zero for both bullets and "0.". The source also
			// distinguishes adjacent lists introduced by '.' and ')'.
			marker := strings.TrimLeft(src[block.Start:block.End], " \t>0123456789")
			if len(marker) == 0 || marker[0] != '.' && marker[0] != ')' {
				levels[level] = counter{}
				continue
			}
			if levels[level].delimiter == marker[0] {
				block.Number = levels[level].next
			}
			levels[level] = counter{delimiter: marker[0], next: block.Number + 1}
		case block.Kind == markdown.Paragraph && block.Level > 0:
			// Text indented under an item belongs to it; deeper lists end.
			levels = levels[:min(len(levels), block.Level)]
		default:
			levels = levels[:0]
		}
	}
}

func ParseProjection(document *markdown.Document, source string, trackFormulas, allowMetadata bool) (map[*markdown.Span][]InlineFormula, map[int]bool) {
	hasMetadata := false
	if allowMetadata {
		_, hasMetadata = markdownsyntax.Metadata(source)
	}
	if !hasMetadata && !HasTechnicalSyntax(source) {
		ParseFresh(document, source)
		return nil, nil
	}
	spans := markdownedit.ParseTechnicalSpans([]byte(source), allowMetadata)
	return applyTechnicalProjection(document, source, trackFormulas, technicalRanges(spans))
}

func technicalRanges(spans []markdownedit.TechnicalSpan) []technicalProjection {
	if len(spans) == 0 {
		return nil
	}
	ranges := make([]technicalProjection, len(spans))
	for index, span := range spans {
		item := &ranges[index]
		item.start, item.end, item.style, item.display = span.Start, span.End, span.Style, span.Display
		item.colorHex, item.bgHex = span.ColorHex, span.BgHex
		if span.Card == "" {
			item.replacement = span.Text
		}
		switch span.Card {
		case markdownedit.Raw:
			item.literal = true
		case markdownedit.FrontMatter:
			item.cardInfo, item.cardText = MetadataCardInfo, span.Text
		case markdownedit.Callout:
			item.cardInfo, item.cardText = CalloutCardInfo+span.Name+":"+span.Title, span.Text
		case markdownedit.DetailsCard:
			item.cardInfo, item.cardText = DetailsCardInfo+span.Name+":"+span.Title, span.Text
		case markdownedit.HTMLTableCard:
			item.cardInfo, item.cardText = HTMLTableCardInfo, span.Text
		case markdownedit.AlignedHTMLCard:
			item.cardInfo, item.cardText = AlignedCardInfo+span.Name, span.Text
		case markdownedit.TransclusionCard:
			item.cardInfo, item.cardText = TranscludeCardInfo+span.Name+"\x1f"+span.Title, span.Text
		case markdownedit.CodeGroupCard:
			item.cardInfo, item.cardText = CodeGroupCardInfo, span.Text
		}
	}
	return ranges
}

func applyTechnicalProjection(document *markdown.Document, source string, trackFormulas bool, ranges []technicalProjection) (map[*markdown.Span][]InlineFormula, map[int]bool) {
	if len(ranges) == 0 {
		ParseFresh(document, source)
		return nil, nil
	}
	sort.Slice(ranges, func(a, b int) bool { return ranges[a].start < ranges[b].start })
	// Bare URLs may consume '$' but always stop before a non-ASCII marker.
	marker := "\ue000" + rand.Text() + "\ue000"
	var projected strings.Builder
	var projectedStarts []int
	position := 0
	for index := range ranges {
		item := &ranges[index]
		projected.WriteString(source[position:item.start])
		if item.cardInfo != "" {
			projected.WriteString("\n\n")
		}
		projectedStarts = append(projectedStarts, projected.Len())
		if item.cardInfo != "" {
			projected.WriteString("markstack-card\n\n")
		} else if item.display != nil {
			projected.WriteString("~~~\n~~~")
		} else {
			projected.WriteString(marker + strconv.Itoa(index) + "$")
		}
		item.projectedEnd = projected.Len()
		position = item.end
	}
	projected.WriteString(source[position:])
	ParseFresh(document, projected.String())
	var formulaSpans map[*markdown.Span][]InlineFormula
	var displayBlocks map[int]bool
	if trackFormulas {
		formulaSpans = make(map[*markdown.Span][]InlineFormula)
		displayBlocks = make(map[int]bool)
	}
	mapOffset := func(offset int) int {
		previous := sort.Search(len(ranges), func(index int) bool { return ranges[index].projectedEnd > offset }) - 1
		if previous < 0 {
			return offset
		}
		return offset + ranges[previous].end - ranges[previous].projectedEnd
	}
	restore := func(spans []markdown.Span) {
		var active uint8
		var activeFG, activeBG string
		for index := range spans {
			span := &spans[index]
			if !strings.Contains(span.Text, marker) {
				if active != 0 && trackFormulas && span.Text != "" {
					formulaSpans[span] = []InlineFormula{{Tail: len(span.Text), Length: len(span.Text), Style: active, ColorHex: activeFG, BGHex: activeBG}}
				}
				continue
			}
			var value strings.Builder
			var formulas []InlineFormula
			remaining := span.Text
			writeText := func(valueText string) {
				if active != 0 && valueText != "" && trackFormulas {
					formulas = append(formulas, InlineFormula{Tail: value.Len(), Length: len(valueText), Style: active, ColorHex: activeFG, BGHex: activeBG})
				}
				value.WriteString(valueText)
			}
			for {
				prefix, rest, found := strings.Cut(remaining, marker)
				writeText(prefix)
				if !found {
					break
				}
				digits, tail, found := strings.Cut(rest, "$")
				itemIndex, err := strconv.Atoi(digits)
				if !found || err != nil || itemIndex < 0 || itemIndex >= len(ranges) || ranges[itemIndex].display != nil || ranges[itemIndex].cardInfo != "" {
					writeText(marker + rest)
					break
				}
				item := ranges[itemIndex]
				if item.style != 0 {
					wasOn := active&item.style != 0
					active ^= item.style
					if item.style&(1<<markdownsyntax.ColorSpan) != 0 {
						if !wasOn {
							activeFG, activeBG = item.colorHex, item.bgHex
						} else {
							activeFG, activeBG = "", ""
						}
					}
					remaining = tail
					continue
				}
				// A break is a single editable byte in the native display.
				// Its full source extent stays in the editor's locator.
				if item.replacement == "\n" {
					writeText("\n")
					remaining = tail
					continue
				}
				raw := source[item.start:item.end]
				if item.literal {
					writeText(raw)
					remaining = tail
					continue
				}
				if trackFormulas {
					if item.replacement != "" {
						formulas = append(formulas, InlineFormula{Tail: value.Len(), Length: len(raw), Replacement: item.replacement})
					} else {
						formulas = append(formulas, InlineFormula{Tail: value.Len(), Length: len(raw), Body: mathrender.InlineBody(raw)})
					}
				}
				value.WriteString(raw)
				remaining = tail
			}
			span.Text = value.String()
			for index := range formulas {
				formulas[index].Tail = len(span.Text) - formulas[index].Tail
			}
			if len(formulas) > 0 {
				formulaSpans[span] = formulas
			}
		}
	}
	for index := range document.Blocks {
		block := &document.Blocks[index]
		start := sort.SearchInts(projectedStarts, block.Start)
		if start < len(ranges) && block.Start == projectedStarts[start] && block.Kind == markdown.Paragraph && ranges[start].cardInfo != "" {
			block.Info, block.Text = ranges[start].cardInfo, ranges[start].cardText
			block.Start, block.End = ranges[start].start, ranges[start].end
			document.Spans(block)[0].Text = block.Text
			continue
		} else if start < len(ranges) && block.Start == projectedStarts[start] && ranges[start].display != nil && block.Kind == markdown.Code {
			item := ranges[start].display
			value := strings.ReplaceAll(item.Body([]byte(source)), "\r\n", "\n")
			if !item.SingleLine {
				value = strings.TrimSuffix(value, "\n")
			}
			block.Text, block.Info = value, "LaTeX"
			if trackFormulas {
				displayBlocks[index] = true
			}
		}
		block.Start, block.End = mapOffset(block.Start), mapOffset(block.End)
		restore(document.Spans(block))
		for _, cell := range document.Cells(block) {
			restore(document.CellSpans(cell))
		}
	}
	return formulaSpans, displayBlocks
}

// CenteredHeadings decorates the native projection using the unmasked source.
func CenteredHeadings(document *markdown.Document, source string) []bool {
	raw := []byte(source)
	centered := make([]bool, len(document.Blocks))
	for index := range document.Blocks {
		block := &document.Blocks[index]
		if block.Kind == markdown.Heading {
			_, _, centered[index] = markdownsyntax.CenterHeadingMarkerRange(raw, block.Start, block.End)
		}
	}
	return centered
}

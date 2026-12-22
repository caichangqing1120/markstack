package main

import (
	"crypto/rand"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

type technicalProjection struct {
	start, end         int
	projectedEnd       int
	display            *mathrender.Display
	cardInfo, cardText string
	replacement        string
	colorHex, bgHex    string
	style              uint8
}

type inlineFormula struct {
	tail, length    int
	body            string
	replacement     string
	colorHex, bgHex string
	style           uint8
}

func (state *model) parseMarkdownProjection(source string) {
	state.preview.formulas, state.preview.displayMath = parseTechnicalMarkdown(&state.parsed, source, true)
	state.refreshHeadingPreview(source)
}

func (state *model) refreshHeadingPreview(source string) {
	restoreHeadingLeadingSpaces(&state.parsed, source)
	state.preview.centeredHeadings = make([]bool, len(state.parsed.Blocks))
	for index := range state.parsed.Blocks {
		block := &state.parsed.Blocks[index]
		if block.Kind == markdown.Heading {
			_, _, state.preview.centeredHeadings[index] = markdownsyntax.CenterHeadingMarkerRange([]byte(source), block.Start, block.End)
		}
	}
}

func restoreHeadingLeadingSpaces(document *markdown.Document, source string) {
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

func parseTechnicalMarkdown(document *markdown.Document, source string, trackFormulas bool) (map[*markdown.Span][]inlineFormula, map[int]bool) {
	formulas, display := parseTechnicalProjection(document, maskCenteredHeadingMarkers(source), trackFormulas, true)
	restoreHeadingLeadingSpaces(document, source)
	return formulas, display
}

func maskCenteredHeadingMarkers(source string) string {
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

func hasTechnicalSyntax(source string) bool {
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

func parseFreshMarkdown(document *markdown.Document, src string) {
	document.Parse("")
	document.Parse(src)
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

func parseTechnicalProjection(document *markdown.Document, source string, trackFormulas, allowMetadata bool) (map[*markdown.Span][]inlineFormula, map[int]bool) {
	hasMetadata := false
	if allowMetadata {
		_, hasMetadata = markdownsyntax.Metadata(source)
	}
	if !hasMetadata && !hasTechnicalSyntax(source) {
		parseFreshMarkdown(document, source)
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
		case markdownedit.FrontMatter:
			item.cardInfo, item.cardText = metadataCardInfo, span.Text
		case markdownedit.Callout:
			item.cardInfo, item.cardText = calloutCardInfo+span.Name+":"+span.Title, span.Text
		case markdownedit.DetailsCard:
			item.cardInfo, item.cardText = detailsCardInfo+span.Name+":"+span.Title, span.Text
		case markdownedit.HTMLTableCard:
			item.cardInfo, item.cardText = htmlTableCardInfo, span.Text
		case markdownedit.AlignedHTMLCard:
			item.cardInfo, item.cardText = alignedCardInfo+span.Name, span.Text
		case markdownedit.TransclusionCard:
			item.cardInfo, item.cardText = transcludeCardInfo+span.Name+"\x1f"+span.Title, span.Text
		case markdownedit.CodeGroupCard:
			item.cardInfo, item.cardText = codeGroupCardInfo, span.Text
		}
	}
	return ranges
}

// Only the source metadata is shared. Viva still owns span creation and the
// formula pointer map is rebuilt after each Parse, preserving card lifetimes.
func (state *model) parseMarkdownProjectionWithBlocks(source string) []markdownedit.Block {
	previous := state.preview.sourceSnapshot
	state.preview.sourceSnapshot = nil
	state.preview.typingBuffer = markdownedit.TypingBuffer{}
	_, hasMetadata := markdownsyntax.Metadata(source)
	if !hasMetadata && !hasTechnicalSyntax(source) {
		state.preview.inlineSource, state.preview.sourceInlines = "", nil
		parseFreshMarkdown(&state.parsed, source)
		state.preview.formulas, state.preview.displayMath = nil, nil
		state.refreshHeadingPreview(source)
		if (state.mode == splitMode || state.mode == renderedMode) && len(source) >= editorcore.LocalIncrementalThreshold {
			d := state.session.Current()
			if d != nil && !d.ReadOnly() && !d.Composing() && source == d.CommittedText() {
				if previous == nil || state.preview.documentID != d.ID || !bytesEqualString(previous.Source, source) {
					previous = markdownedit.ParseSnapshot([]byte(source))
				}
				state.preview.sourceSnapshot = previous
				if state.mode == splitMode {
					state.preview.splitRevision = d.Editor.TrackEdits()
				}
				return previous.Blocks
			}
		}
		return markdownedit.Parse([]byte(source))
	}
	projection := markdownedit.ParseProjection([]byte(source))
	state.preview.inlineSource, state.preview.sourceInlines = source, projection.Inlines
	state.preview.formulas, state.preview.displayMath = applyTechnicalProjection(&state.parsed, maskCenteredHeadingMarkers(source), true, technicalRanges(projection.Technical))
	state.refreshHeadingPreview(source)
	return projection.Blocks
}

func (state *model) parseMarkdownInlines(source string) []markdownedit.InlineSpan {
	if source != "" && state.preview.inlineSource == source {
		return state.preview.sourceInlines
	}
	return markdownedit.ParseInlines([]byte(source))
}

func applyTechnicalProjection(document *markdown.Document, source string, trackFormulas bool, ranges []technicalProjection) (map[*markdown.Span][]inlineFormula, map[int]bool) {
	if len(ranges) == 0 {
		parseFreshMarkdown(document, source)
		return nil, nil
	}
	sort.Slice(ranges, func(a, b int) bool { return ranges[a].start < ranges[b].start })
	marker := "$\ue000" + rand.Text() + "\ue000"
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
	parseFreshMarkdown(document, projected.String())
	var formulaSpans map[*markdown.Span][]inlineFormula
	var displayBlocks map[int]bool
	if trackFormulas {
		formulaSpans = make(map[*markdown.Span][]inlineFormula)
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
					formulaSpans[span] = []inlineFormula{{tail: len(span.Text), length: len(span.Text), style: active, colorHex: activeFG, bgHex: activeBG}}
				}
				continue
			}
			var value strings.Builder
			var formulas []inlineFormula
			remaining := span.Text
			writeText := func(valueText string) {
				if active != 0 && valueText != "" && trackFormulas {
					formulas = append(formulas, inlineFormula{tail: value.Len(), length: len(valueText), style: active, colorHex: activeFG, bgHex: activeBG})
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
				raw := source[item.start:item.end]
				if trackFormulas {
					if item.replacement != "" {
						formulas = append(formulas, inlineFormula{tail: value.Len(), length: len(raw), replacement: item.replacement})
					} else {
						formulas = append(formulas, inlineFormula{tail: value.Len(), length: len(raw), body: mathrender.InlineBody(raw)})
					}
				}
				value.WriteString(raw)
				remaining = tail
			}
			span.Text = value.String()
			for index := range formulas {
				formulas[index].tail = len(span.Text) - formulas[index].tail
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

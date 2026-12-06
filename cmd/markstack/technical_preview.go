package main

import (
	"crypto/rand"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/markdown"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	mdtext "github.com/yuin/goldmark/text"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

var technicalParser = goldmark.New(goldmark.WithExtensions(extension.GFM, mathrender.Markdown{}, markdownsyntax.Markdown{}))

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
		strings.Contains(source, "\n--") ||
		markdownsyntax.HasDialectOrShortcode(source)
}

func parseTechnicalProjection(document *markdown.Document, source string, trackFormulas, allowMetadata bool) (map[*markdown.Span][]inlineFormula, map[int]bool) {
	var metadata markdownsyntax.FrontMatter
	var hasMetadata bool
	if allowMetadata {
		metadata, hasMetadata = markdownsyntax.Metadata(source)
	}
	if !hasMetadata && !hasTechnicalSyntax(source) {
		document.Parse(source)
		return nil, nil
	}
	reader := mdtext.NewReader([]byte(source))
	var ranges []technicalProjection
	if hasMetadata {
		ranges = append(ranges, technicalProjection{start: 0, end: metadata.End, cardInfo: metadataCardInfo, cardText: markdownedit.MetadataBody(source, metadata)})
		reader.Advance(metadata.End)
	} else if strings.HasPrefix(source, "\xef\xbb\xbf") {
		reader.Advance(3)
	}
	_ = ast.Walk(technicalParser.Parser().Parse(reader), func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch typed := node.(type) {
			case *markdownsyntax.Callout:
				if node.Parent().Kind() == ast.KindDocument {
					ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, cardInfo: calloutCardInfo + typed.Alert.Name + ":" + typed.Title, cardText: markdownedit.CalloutBody(source, typed)})
					return ast.WalkSkipChildren, nil
				}
			case *markdownsyntax.DialectBlock:
				if node.Parent().Kind() == ast.KindDocument {
					if typed.MergedFollowup {
						return ast.WalkSkipChildren, nil
					}
					switch typed.Dialect {
					case markdownsyntax.DialectCallout:
						ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, cardInfo: calloutCardInfo + typed.Alert.Name + ":" + typed.Title, cardText: typed.BodyText})
					case markdownsyntax.DialectDetails:
						openFlag := "0"
						if typed.OpenByDefault {
							openFlag = "1"
						}
						ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, cardInfo: detailsCardInfo + openFlag + ":" + typed.Title, cardText: typed.BodyText})
					case markdownsyntax.DialectCodeGroup:
						ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, cardInfo: codeGroupCardInfo, cardText: markdownsyntax.EncodeCodeGroupTabs(typed.Tabs)})
					case markdownsyntax.DialectTab:
						if len(typed.Tabs) >= 2 && typed.GroupEnd > typed.Start {
							ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.GroupEnd, cardInfo: codeGroupCardInfo, cardText: markdownsyntax.EncodeCodeGroupTabs(typed.Tabs)})
						} else {
							ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, cardInfo: codeGroupCardInfo, cardText: markdownsyntax.EncodeCodeGroupTabs([]markdownsyntax.CodeGroupTab{{Label: typed.Title, BodyMarkdown: typed.BodyText}})})
						}
					case markdownsyntax.DialectTransparent:
						ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, cardInfo: alignedCardInfo + "left", cardText: typed.BodyText})
					}
					return ast.WalkSkipChildren, nil
				}
			case *markdownsyntax.EmojiShortcode:
				if node.Parent().Kind() != ast.KindImage {
					rep := typed.Emoji
					if typed.Hidden {
						rep = "\x00"
					}
					ranges = append(ranges, technicalProjection{start: typed.Range.Start, end: typed.Range.Stop, replacement: rep})
				}
			case *markdownsyntax.Inline:
				if node.Parent().Kind() != ast.KindImage {
					flag := uint8(1 << typed.Style)
					ranges = append(ranges,
						technicalProjection{start: typed.Open.Start, end: typed.Open.Stop, style: flag, colorHex: typed.ColorHex, bgHex: typed.BgHex},
						technicalProjection{start: typed.Close.Start, end: typed.Close.Stop, style: flag},
					)
				}
			case *ast.Heading:
				if node.Parent() != nil && node.Parent().Kind() == ast.KindDocument && typed.Lines().Len() > 0 {
					tStart, tEnd := len(source), 0
					for li := 0; li < typed.Lines().Len(); li++ {
						seg := typed.Lines().At(li)
						tStart = min(tStart, seg.Start)
						tEnd = max(tEnd, seg.Stop)
					}
					if sStart, sEnd, proj, ok := markdownsyntax.SetextHeadingSpan([]byte(source), tStart, tEnd, typed.Level); ok {
						ranges = append(ranges, technicalProjection{start: sStart, end: sEnd, cardInfo: alignedCardInfo + "left", cardText: proj})
						return ast.WalkSkipChildren, nil
					}
				}
			case *ast.HTMLBlock:
				if node.Parent() != nil && node.Parent().Kind() == ast.KindDocument {
					start, end := len(source), 0
					for li := 0; li < typed.Lines().Len(); li++ {
						seg := typed.Lines().At(li)
						start = min(start, seg.Start)
						end = max(end, seg.Stop)
					}
					if typed.HasClosure() {
						end = max(end, typed.ClosureLine.Stop)
					}
					if start >= 0 && end > start && end <= len(source) {
						raw := source[start:end]
						if summary, body, defOpen, ok := markdownsyntax.ParseDetailsBlock(raw); ok {
							openFlag := "0"
							if defOpen {
								openFlag = "1"
							}
							ranges = append(ranges, technicalProjection{start: start, end: end, cardInfo: detailsCardInfo + openFlag + ":" + summary, cardText: body})
							return ast.WalkSkipChildren, nil
						}
						if markdownsyntax.IsSafeHTMLTableBlock(raw) {
							ranges = append(ranges, technicalProjection{start: start, end: end, cardInfo: htmlTableCardInfo, cardText: raw})
							return ast.WalkSkipChildren, nil
						}
						if align, body, ok := markdownsyntax.ParseAlignedHTMLBlock(raw); ok {
							ranges = append(ranges, technicalProjection{start: start, end: end, cardInfo: alignedCardInfo + align, cardText: body})
							return ast.WalkSkipChildren, nil
						}
					}
				}
			case *ast.Paragraph:
				if node.Parent() != nil && node.Parent().Kind() == ast.KindDocument && typed.Lines().Len() == 1 {
					seg := typed.Lines().At(0)
					if seg.Start >= 0 && seg.Stop > seg.Start && seg.Stop <= len(source) {
						raw := source[seg.Start:seg.Stop]
						if target, section, ok := markdownsyntax.ParseSingleLineTransclusion(raw); ok {
							ranges = append(ranges, technicalProjection{start: seg.Start, end: seg.Stop, cardInfo: transcludeCardInfo + target + "\x1f" + section, cardText: raw})
							return ast.WalkSkipChildren, nil
						}
					}
				}
			case *mathrender.Inline:
				if node.Parent().Kind() != ast.KindImage {
					ranges = append(ranges, technicalProjection{start: typed.Range.Start, end: typed.Range.Stop})
				}
			case *mathrender.Display:
				ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, display: typed})
			}
		}
		return ast.WalkContinue, nil
	})
	return applyTechnicalProjection(document, source, trackFormulas, ranges)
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
	_, hasMetadata := markdownsyntax.Metadata(source)
	if !hasMetadata && !hasTechnicalSyntax(source) {
		state.preview.inlineSource, state.preview.sourceInlines = "", nil
		state.parsed.Parse(source)
		state.preview.formulas, state.preview.displayMath = nil, nil
		state.refreshHeadingPreview(source)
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
		document.Parse(source)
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
	document.Parse(projected.String())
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

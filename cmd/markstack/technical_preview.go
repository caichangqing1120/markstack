package main

import (
	"crypto/rand"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	mdtext "github.com/yuin/goldmark/text"
	"markstack/internal/cjktype"
	"markstack/internal/diagramrender"
	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
	"markstack/internal/vectorrender"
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
					switch typed.Dialect {
					case markdownsyntax.DialectCallout:
						ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, cardInfo: calloutCardInfo + typed.Alert.Name + ":" + typed.Title, cardText: typed.BodyText})
					case markdownsyntax.DialectDetails:
						openFlag := "0"
						if typed.OpenByDefault {
							openFlag = "1"
						}
						ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, cardInfo: detailsCardInfo + openFlag + ":" + typed.Title, cardText: typed.BodyText})
					case markdownsyntax.DialectTab:
						ranges = append(ranges, technicalProjection{start: typed.Start, end: typed.End, cardInfo: alignedCardInfo + "left", cardText: "**" + typed.Title + "**\n\n" + typed.BodyText})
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

func nativeMeasure(canvas *gfx.Canvas) vectorrender.Measure {
	return func(value string, size float64) float64 { return float64(canvas.TextWidth(value, float32(size))) }
}

func technicalScene(canvas *gfx.Canvas, value string, math bool, size float32) (vectorrender.Scene, error) {
	if math {
		return mathrender.Layout(value, float64(size)*1.3, nativeMeasure(canvas))
	}
	return diagramrender.Layout(value, nativeMeasure(canvas))
}

func technicalBlock(block *markdown.Block, math bool) bool {
	return math || block.Kind == markdown.Code && strings.EqualFold(markdownedit.FenceLanguage(block.Info), "mermaid")
}

func vectorFit(scene vectorrender.Scene, width float32) float32 {
	return min(1, max(1, width)/float32(scene.Width))
}

func vectorVisible(bounds, clip ui.Rect) bool {
	return clip == (ui.Rect{}) || bounds.Right() >= clip.X && bounds.X <= clip.Right() && bounds.Bottom() >= clip.Y && bounds.Y <= clip.Bottom()
}

func paintAxisAlignedLine(canvas *gfx.Canvas, x, y, scale float32, stroke ui.Color, thickness float32, dashed bool, points []vectorrender.Point, clip ui.Rect) bool {
	if len(points) < 2 {
		return true
	}
	for index := 1; index < len(points); index++ {
		a, b := points[index-1], points[index]
		if a.X != b.X && a.Y != b.Y {
			return false
		}
	}
	if thickness < 0.75 {
		thickness = 0.75
	}
	half := thickness * 0.5
	const dashLen, gapLen = float32(5), float32(4)
	dashScaled, period := dashLen*scale, (dashLen+gapLen)*scale
	if period < 2 {
		dashScaled, period = 2, 3.6
	}
	hasClip := clip != (ui.Rect{})
	for index := 1; index < len(points); index++ {
		a, b := points[index-1], points[index]
		ax, ay := x+float32(a.X)*scale, y+float32(a.Y)*scale
		bx, by := x+float32(b.X)*scale, y+float32(b.Y)*scale
		if a.X == b.X {
			lo, hi := min(ay, by), max(ay, by)
			if hi <= lo {
				continue
			}
			if hasClip && (ax+half < clip.X || ax-half > clip.Right() || hi < clip.Y || lo > clip.Bottom()) {
				continue
			}
			if !dashed {
				if hasClip {
					lo = max(lo, clip.Y-half)
					hi = min(hi, clip.Bottom()+half)
				}
				if hi > lo {
					canvas.Fill(ui.Rect{X: ax - half, Y: lo, Width: thickness, Height: hi - lo}, stroke)
				}
				continue
			}
			start := lo
			end := hi
			if hasClip {
				if clip.Y > lo {
					step := float32(int((clip.Y - lo) / period))
					start = lo + step*period
				}
				end = min(hi, clip.Bottom()+period)
			}
			for pos := start; pos < end; pos += period {
				dashEnd := min(pos+dashScaled, hi)
				if dashEnd > pos {
					canvas.Fill(ui.Rect{X: ax - half, Y: pos, Width: thickness, Height: dashEnd - pos}, stroke)
				}
			}
		} else {
			lo, hi := min(ax, bx), max(ax, bx)
			if hi <= lo {
				continue
			}
			if hasClip && (ay+half < clip.Y || ay-half > clip.Bottom() || hi < clip.X || lo > clip.Right()) {
				continue
			}
			if !dashed {
				if hasClip {
					lo = max(lo, clip.X-half)
					hi = min(hi, clip.Right()+half)
				}
				if hi > lo {
					canvas.Fill(ui.Rect{X: lo, Y: ay - half, Width: hi - lo, Height: thickness}, stroke)
				}
				continue
			}
			start := lo
			end := hi
			if hasClip {
				if clip.X > lo {
					step := float32(int((clip.X - lo) / period))
					start = lo + step*period
				}
				end = min(hi, clip.Right()+period)
			}
			for pos := start; pos < end; pos += period {
				dashEnd := min(pos+dashScaled, hi)
				if dashEnd > pos {
					canvas.Fill(ui.Rect{X: pos, Y: ay - half, Width: dashEnd - pos, Height: thickness}, stroke)
				}
			}
		}
	}
	return true
}

func paintVector(canvas *gfx.Canvas, scene vectorrender.Scene, x, y, scale float32, clip ui.Rect, appearance markdownAppearance, textColor ui.Color) {
	palette := appearance.palette
	connectorStroke := palette.muted.Mix(palette.ink, 0.16)
	nodeStroke := palette.border.Mix(appearance.link, 0.38)
	nodeFill := palette.background.Mix(appearance.link, 0.065)
	if palette.background.Red < 0.25 {
		nodeFill = palette.background.Mix(appearance.link, 0.12)
		nodeStroke = palette.border.Mix(appearance.link, 0.44)
	}
	for _, op := range scene.Ops {
		left, baseline := x+float32(op.At.X)*scale, y+float32(op.At.Y)*scale
		bounds := ui.Rect{X: left, Y: baseline, Width: float32(op.Width) * scale, Height: float32(op.Height) * scale}
		size := float32(op.Size) * scale
		switch op.Kind {
		case vectorrender.Text:
			weight := float32(gfx.WeightRegular)
			if op.Bold {
				weight = gfx.WeightSemibold
			}
			style := gfx.TextStyle{Size: size, Weight: weight, Italic: op.Italic, Mono: op.Mono, Color: textColor}
			actualW := canvas.TextWidthStyle(op.Text, style)
			drawW := max(bounds.Width, actualW) + 4
			drawX := left
			if !op.AlignLeft {
				drawX = left + (bounds.Width-drawW)/2
			}
			textHeight := max(size*1.25, size+4*scale)
			if op.Label {
				background := ui.Rect{X: drawX - 3*scale, Y: baseline - size, Width: drawW + 6*scale, Height: textHeight}
				if vectorVisible(background, clip) {
					canvas.Rounded(background, 3*scale, palette.background)
				}
			}
			textBounds := ui.Rect{X: drawX, Y: baseline - size*.89, Width: drawW, Height: max(size*1.2, size*1.15)}
			if vectorVisible(textBounds, clip) && textBounds.Y+textBounds.Height*0.5 < clip.Bottom() {
				canvas.Label(op.Text, textBounds, style)
			}
		case vectorrender.Rect:
			if vectorVisible(bounds, clip) {
				rectFill, rectStroke := nodeFill, nodeStroke
				radius := float32(op.Radius) * scale
				if op.Group {
					rectFill = palette.background.Mix(appearance.codeFill, 0.52)
					rectStroke = palette.border.Mix(palette.muted, 0.42)
				} else {
					if radius == 0 {
						radius = 4 * scale
					}
					if custom, ok := vectorFillUIColor(op.Fill); ok {
						if palette.background.Red < 0.25 {
							rectFill = palette.background.Mix(custom, 0.28)
							rectStroke = palette.border.Mix(custom, 0.52)
						} else {
							rectFill = custom
						}
					}
				}
				borderW := max(1, min(size, 1.35*scale))
				canvas.RoundedBorder(bounds, radius, borderW, rectStroke, rectFill)
			}
		case vectorrender.Line, vectorrender.Polygon:
			if len(op.Points) == 0 {
				continue
			}
			if op.Kind == vectorrender.Line && paintAxisAlignedLine(canvas, x, y, scale, connectorStroke, float32(op.Size), op.Dashed, op.Points, clip) {
				continue
			}
			first := op.Points[0]
			minX, maxX, minY, maxY := first.X, first.X, first.Y, first.Y
			for _, point := range op.Points[1:] {
				minX, maxX = min(minX, point.X), max(maxX, point.X)
				minY, maxY = min(minY, point.Y), max(maxY, point.Y)
			}
			pad := max(2, op.Size*2)
			localX, localY := minX-pad, minY-pad
			width, height := float32(maxX+pad-localX), float32(maxY+pad-localY)
			pathBounds := ui.Rect{X: x + float32(localX)*scale, Y: y + float32(localY)*scale, Width: width * scale, Height: height * scale}
			strokeOverhang := float32(pad) * max(0, 1-scale)
			if !vectorVisible(pathBounds.Inset(gfx.All(-strokeOverhang)), clip) {
				continue
			}
			builder := canvas.PathBuilder()
			builder.MoveTo(float32(first.X-localX), float32(first.Y-localY))
			for _, point := range op.Points[1:] {
				builder.LineTo(float32(point.X-localX), float32(point.Y-localY))
			}
			style := gfx.PathStyle{Stroke: connectorStroke, StrokeWidth: float32(op.Size), Dashed: op.Dashed}
			if op.Kind == vectorrender.Polygon {
				builder.Close()
				style.Fill = nodeFill
				style.Stroke = nodeStroke
				if op.Size == 0 {
					style.Fill = connectorStroke
					style.Stroke = ui.Color{}
				}
				if custom, ok := vectorFillUIColor(op.Fill); ok {
					style.Fill = custom
				}
			}
			canvas.DrawPath(builder.Path(width, height), pathBounds, style)
		}
	}
}

func vectorFillUIColor(hex string) (ui.Color, bool) {
	if len(hex) != 7 || hex[0] != '#' {
		return ui.Color{}, false
	}
	nibble := func(b byte) (uint8, bool) {
		switch {
		case b >= '0' && b <= '9':
			return b - '0', true
		case b >= 'a' && b <= 'f':
			return b - 'a' + 10, true
		case b >= 'A' && b <= 'F':
			return b - 'A' + 10, true
		default:
			return 0, false
		}
	}
	pair := func(hi, lo byte) (uint8, bool) {
		a, ok1 := nibble(hi)
		b, ok2 := nibble(lo)
		return a*16 + b, ok1 && ok2
	}
	r, ok1 := pair(hex[1], hex[2])
	g, ok2 := pair(hex[3], hex[4])
	b, ok3 := pair(hex[5], hex[6])
	if !ok1 || !ok2 || !ok3 {
		return ui.Color{}, false
	}
	return ui.RGBA(r, g, b, 1), true
}

type technicalRun struct {
	text, link             string
	linkIndex              int
	style                  gfx.TextStyle
	bounds                 ui.Rect
	scene                  vectorrender.Scene
	scale                  float32
	strike, mono, fallback bool
	extended               uint8
	colorHex, bgHex        string
	start, length          int
	rowTop, rowHeight      float32
}

func (run technicalRun) visibleLength() int {
	if run.scene.Width > 0 {
		return run.length
	}
	return len(run.text)
}

func (view *previewView) editableTechnical(spans []markdown.Span) bool {
	styled := false
	for index := range spans {
		for _, run := range view.formulas[&spans[index]] {
			if run.style == 0 {
				return false
			}
			styled = true
		}
	}
	return styled
}

func hasAdjacentCJKLatinSpans(spans []markdown.Span) bool {
	var prev rune
	for i := range spans {
		for _, r := range spans[i].Text {
			if prev != 0 && editorcore.NeedsCJKLatinGap(prev, r) {
				return true
			}
			prev = r
		}
	}
	return false
}

func (view *previewView) layoutTechnicalInline(canvas *gfx.Canvas, spans []markdown.Span, style components.MarkdownStyle, width, inset float32, plain ...gfx.TextStyle) ([]technicalRun, float32) {
	hasMath := false
	for index := range spans {
		hasMath = hasMath || len(view.formulas[&spans[index]]) > 0
	}
	applyCJKSpacing := view.cjkVisualSpacing && len(plain) == 0 && hasAdjacentCJKLatinSpans(spans)
	if !hasMath && len(plain) == 0 && !applyCJKSpacing {
		return nil, 0
	}
	width = max(inset+1, width)
	lineLimit := max(inset+1, width-2)
	var runs []technicalRun
	x, y := inset, float32(0)
	start := 0
	var prevLastRune rune
	baseline, descent := style.LineHeight*.69, style.LineHeight*.31
	flush := func() {
		for index := start; index < len(runs); index++ {
			runs[index].bounds.Y += y + baseline
			runs[index].rowTop, runs[index].rowHeight = y, baseline+descent
		}
		start, x, y = len(runs), inset, y+baseline+descent
		prevLastRune = 0
		baseline, descent = style.LineHeight*.69, style.LineHeight*.31
	}
	push := func(run technicalRun, up, down float32) {
		var firstR, lastR rune
		if run.text != "" {
			firstR, _ = utf8.DecodeRuneInString(run.text)
			lastR, _ = utf8.DecodeLastRuneInString(run.text)
		}
		cjkGap := float32(0)
		if applyCJKSpacing && x > inset && prevLastRune != 0 && firstR != 0 && editorcore.NeedsCJKLatinGap(prevLastRune, firstR) {
			cjkGap = style.Size * editorcore.MicroGapEM
		}
		if x > inset && x+cjkGap+run.bounds.Width > lineLimit {
			if firstR != 0 && cjktype.IsLineStartForbidden(firstR) && len(runs) > start {
				prevRun := runs[len(runs)-1]
				if prevRun.text != "" {
					pr, _ := utf8.DecodeRuneInString(prevRun.text)
					if !cjktype.IsLineStartForbidden(pr) && len(runs)-1 > start {
						runs = runs[:len(runs)-1]
						flush()
						prevRun.bounds.X = inset
						x = inset + prevRun.bounds.Width
						runs = append(runs, prevRun)
						prevLastRune, _ = utf8.DecodeLastRuneInString(prevRun.text)
						cjkGap = 0
					} else {
						flush()
						cjkGap = 0
					}
				} else {
					flush()
					cjkGap = 0
				}
			} else {
				flush()
				cjkGap = 0
			}
		}
		if x == inset && run.text != "" && strings.TrimSpace(run.text) == "" {
			return
		}
		x += cjkGap
		run.bounds.X, run.bounds.Y = x, -up
		baseline, descent = max(baseline, up), max(descent, down)
		x += run.bounds.Width
		prevLastRune = lastR
		runs = append(runs, run)
	}
	spanOffset := 0
	for index := range spans {
		span := &spans[index]
		font := renderedSpanStyle(*span, style.Size)
		if len(plain) > 0 {
			font.Weight = max(font.Weight, plain[0].Weight)
		}
		if span.Style&markdown.Mono != 0 {
			font = gfx.TextStyle{Size: style.Size, Mono: true, MonoFace: style.MonoFace}
		}
		base := technicalRun{style: font, link: span.Link, strike: span.Style&markdown.Strike != 0, mono: span.Style&markdown.Mono != 0}
		addText := func(value string, offset int, fallback bool, extended uint8, fgHex, bgHex string) {
			for value != "" {
				character, length := utf8.DecodeRuneInString(value)
				if character == '\n' {
					flush()
					value = value[length:]
					offset += length
					continue
				}
				if !unicode.IsSpace(character) && !unicode.Is(unicode.Han, character) {
					for length < len(value) {
						next, bytes := utf8.DecodeRuneInString(value[length:])
						if unicode.IsSpace(next) || unicode.Is(unicode.Han, next) {
							break
						}
						length += bytes
					}
				}
				piece := value[:length]
				run := base
				run.fallback = fallback
				run.extended = extended
				run.colorHex = fgHex
				run.bgHex = bgHex
				up, down := style.LineHeight*.69, style.LineHeight*.31
				height := style.LineHeight
				if extended&(1<<markdownsyntax.Subscript|1<<markdownsyntax.Superscript) != 0 {
					run.style.Size *= .78
					height *= .78
					up = height * .69
					if extended&(1<<markdownsyntax.Superscript) != 0 {
						up += style.Size * .23
					} else {
						up -= style.Size * .17
					}
					down = height - up
				}
				if fallback {
					run.style = gfx.TextStyle{Size: style.Size, Mono: true, MonoFace: style.MonoFace}
					run.mono = true
				}
				for _, row := range canvas.WrapRows(nil, piece, run.style.Size, run.style.Weight, max(1, lineLimit-inset)) {
					run.text = piece[row.Start:row.End]
					run.start = spanOffset + offset + row.Start
					run.bounds = ui.Rect{Width: canvas.TextWidthStyle(run.text, run.style), Height: height}
					push(run, up, down)
				}
				value = value[length:]
				offset += length
			}
		}
		position := 0
		for _, formula := range view.formulas[span] {
			from := len(span.Text) - formula.tail
			if from < position || from+formula.length > len(span.Text) {
				continue
			}
			addText(span.Text[position:from], position, false, 0, "", "")
			position = from + formula.length
			if formula.style != 0 {
				addText(span.Text[from:position], from, false, formula.style, formula.colorHex, formula.bgHex)
				continue
			}
			if formula.replacement != "" {
				if formula.replacement != "\x00" {
					addText(formula.replacement, from, false, 0, "", "")
				}
				continue
			}
			scene, err := mathrender.Layout(formula.body, float64(style.Size), nativeMeasure(canvas))
			if err != nil {
				addText(span.Text[from:position]+" [不支持的公式]", from, true, 0, "", "")
				continue
			}
			scale := vectorFit(scene, width-inset)
			run := technicalRun{scene: scene, scale: scale, link: span.Link, start: spanOffset + from, length: formula.length,
				bounds: ui.Rect{Width: float32(scene.Width) * scale, Height: float32(scene.Height) * scale}}
			push(run, float32(scene.Baseline)*scale, float32(scene.Height-scene.Baseline)*scale)
		}
		addText(span.Text[position:], position, false, 0, "", "")
		spanOffset += len(span.Text)
	}
	flush()
	return runs, y
}

func (view *previewView) registerTechnicalLinks(runs []technicalRun) {
	for index := range runs {
		if runs[index].link != "" {
			runs[index].linkIndex = len(view.links)
			view.links = append(view.links, runs[index].link)
		}
	}
}

func paintTechnicalInline(canvas *gfx.Canvas, runs []technicalRun, paint components.MarkdownPaint, appearance markdownAppearance, linkOffset int, selectText bool, tight ...bool) {
	for _, run := range runs {
		bounds := run.bounds
		bounds.X, bounds.Y = bounds.X+paint.X, bounds.Y+paint.Y
		color := paint.Look.Text
		if run.link != "" {
			color = paint.Look.Link
			if !paint.Links.IsZero() {
				canvas.HitWithOptions(paint.Links.At(linkOffset+run.linkIndex), bounds, run.link, gfx.HitOptions{Role: gfx.RoleLink})
			}
		}
		if run.scene.Width > 0 {
			paintVector(canvas, run.scene, bounds.X, bounds.Y, run.scale, paint.Clip, appearance, color)
			if selectText && paint.Look.Selection.Alpha > 0 && min(paint.Selection.Anchor, paint.Selection.Focus) < run.start+run.visibleLength() &&
				max(paint.Selection.Anchor, paint.Selection.Focus) > run.start {
				canvas.Fill(bounds, paint.Look.Selection)
			}
			continue
		}
		if run.mono {
			canvas.Rounded(bounds, 2, paint.Look.InlineCodeFill)
		}
		if run.extended&(1<<markdownsyntax.Highlight) != 0 {
			fill := gfx.Color{Red: 1, Green: .91, Blue: .60, Alpha: 1}
			if appearance.palette.background.Red < .5 {
				fill = gfx.Color{Red: .79, Green: .55, Blue: .15, Alpha: .33}
			}
			canvas.Rounded(ui.Rect{X: bounds.X - 1, Y: bounds.Y + 2, Width: bounds.Width + 2, Height: bounds.Height - 4}, 3, fill)
		}
		if run.extended&(1<<markdownsyntax.Keyboard) != 0 {
			kbdBox := ui.Rect{X: bounds.X - 2, Y: bounds.Y + 2, Width: bounds.Width + 4, Height: max(16, bounds.Height-4)}
			shadowBox := ui.Rect{X: kbdBox.X, Y: kbdBox.Y + 1.5, Width: kbdBox.Width, Height: kbdBox.Height}
			canvas.Rounded(shadowBox, 4, appearance.palette.borderControl)
			canvas.RoundedBorder(kbdBox, 4, 1, appearance.palette.borderControl, appearance.palette.sidebar)
		}
		var parsedFG ui.Color
		hasCustomFG := false
		if run.colorHex != "" {
			if customFG, ok := vectorFillUIColor(run.colorHex); ok {
				parsedFG = customFG
				hasCustomFG = true
				if appearance.palette.background.Red < .3 {
					customFG = customFG.Mix(ui.RGB(255, 255, 255), 0.42)
				}
				color = customFG
			}
		}
		if run.bgHex != "" {
			if customBG, ok := vectorFillUIColor(run.bgHex); ok {
				if appearance.palette.background.Red < .3 {
					if hasCustomFG {
						customBG = appearance.palette.background.Mix(parsedFG, 0.22)
					} else {
						customBG = appearance.palette.background.Mix(customBG, 0.18)
					}
				}
				canvas.Rounded(ui.Rect{X: bounds.X - 1, Y: bounds.Y + 2, Width: bounds.Width + 2, Height: bounds.Height - 4}, 3, customBG)
			}
		}
		if selectText && paint.Look.Selection.Alpha > 0 {
			from := max(0, min(paint.Selection.Anchor, paint.Selection.Focus)-run.start)
			to := min(len(run.text), max(paint.Selection.Anchor, paint.Selection.Focus)-run.start)
			if from < to {
				for _, span := range canvas.TextSelectionStyle(nil, run.text, run.style, from, to) {
					canvas.Fill(ui.Rect{X: bounds.X + span.X, Y: paint.Y + run.rowTop, Width: span.Width, Height: run.rowHeight}, paint.Look.Selection)
				}
			}
		}
		if run.fallback {
			color = paint.Look.Muted
		}
		run.style.Color = color
		if len(tight) == 0 || !tight[0] {
			bounds.Width += 2
		}
		canvas.Label(run.text, bounds, run.style)
		if run.strike {
			canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + bounds.Height*.5, Width: run.bounds.Width, Height: 1}, color)
		}
		if run.extended&(1<<markdownsyntax.Underline) != 0 {
			canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + bounds.Height*.82, Width: run.bounds.Width, Height: 1}, color)
		}
	}
}

var technicalPreviewRows = controlTree.Sub(page, controlTree.Name("technical-preview-rows"))

func (state *model) activateTechnicalPreview(index int) gfx.EventResult {
	if state.mode != readMode && state.mode != splitMode || index < 0 || index >= len(state.preview.blocks) || state.preview.blocks[index].vector.Width == 0 && !state.preview.displayMath[index] {
		return gfx.EventResult{}
	}
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	state.mode = renderedMode
	return state.activateCodeBlock(index)
}

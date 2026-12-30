package main

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/cjktype"
	"markstack/internal/editorcore"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
	"markstack/internal/vectorrender"
)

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
	if run.length > 0 {
		return run.length
	}
	return len(run.text)
}

func inlineHasBreak(spans []markdown.Span) bool {
	for _, span := range spans {
		if strings.ContainsRune(span.Text, '\n') {
			return true
		}
	}
	return false
}

func (view *previewView) editableTechnical(spans []markdown.Span) bool {
	styled := len(spans) > 1 && inlineHasBreak(spans)
	for index := range spans {
		for _, run := range view.formulas[&spans[index]] {
			if run.Style == 0 {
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
	return view.layoutTechnicalInlineInto(nil, canvas, spans, style, width, inset, plain...)
}

// layoutTechnicalInlineInto lays out the spans into dst's backing storage when
// it has room, so hot per-frame marker layouts do not regrow the run slice.
func (view *previewView) layoutTechnicalInlineInto(dst []technicalRun, canvas *gfx.Canvas, spans []markdown.Span, style components.MarkdownStyle, width, inset float32, plain ...gfx.TextStyle) ([]technicalRun, float32) {
	hasMath := false
	for index := range spans {
		hasMath = hasMath || len(view.formulas[&spans[index]]) > 0
	}
	applyCJKSpacing := view.cjkVisualSpacing && len(plain) == 0 && hasAdjacentCJKLatinSpans(spans)
	hasBreak := inlineHasBreak(spans)
	if !hasBreak && !hasMath && len(plain) == 0 && !applyCJKSpacing {
		return nil, 0
	}
	if !hasBreak && !hasMath && len(plain) == 0 && applyCJKSpacing && len(spans) == 1 && spans[0].Style == 0 && spans[0].Link == "" && spans[0].Image == "" {
		return layoutUnifiedPlainCJKLatin(canvas, spans[0], style, width, inset)
	}
	width = max(inset+1, width)
	lineLimit := max(inset+1, width-2)
	var runs []technicalRun
	if cap(dst) > 0 {
		runs = dst[:0]
	}
	x, y := inset, float32(0)
	start := 0
	var prevLastRune rune
	baseline, descent := style.LineHeight*.69, style.LineHeight*.31
	flush := func() {
		// Merge adjacent same-style text runs on the same row when there is no
		// inter-run gap (e.g. consecutive CJK hanzi), keeping exact measured advance.
		// Skip when plain != nil (rendered_marker_view tracks per-span marker boundaries).
		if len(plain) == 0 && len(runs)-start > 1 {
			out := start
			for index := start + 1; index < len(runs); index++ {
				prev := &runs[out]
				cur := runs[index]
				if canMergeTechnicalRuns(prev, &cur) {
					combined := prev.text + cur.text
					sumW := prev.bounds.Width + cur.bounds.Width
					measured := canvas.TextWidthStyle(combined, prev.style)
					if math.Abs(float64(measured-sumW)) <= 0.1 {
						prev.text = combined
						prev.bounds.Width = measured
						continue
					}
				}
				out++
				if out != index {
					runs[out] = cur
				}
			}
			runs = runs[:out+1]
		}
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
		font := renderedSpanStyle(*span, style.Size, style.Face)
		if len(plain) > 0 {
			font.Weight = max(font.Weight, plain[0].Weight)
		}
		if span.Style&markdown.Mono != 0 {
			font = gfx.TextStyle{Size: style.Size, Mono: true, MonoFace: style.MonoFace}
			if style.CodeSize > 0 {
				font.Size = style.CodeSize
			}
		}
		base := technicalRun{style: font, link: span.Link, strike: span.Style&markdown.Strike != 0, mono: span.Style&markdown.Mono != 0}
		addText := func(value string, offset int, fallback bool, extended uint8, fgHex, bgHex string, objectLength ...int) {
			objectStart := offset
			for value != "" {
				character, length := utf8.DecodeRuneInString(value)
				if character == '\n' {
					if len(runs) == start {
						push(technicalRun{start: spanOffset + offset, style: font}, baseline, descent)
					}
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
					if style.CodeSize > 0 {
						run.style.Size = style.CodeSize
					}
					run.mono = true
				}
				for _, row := range canvas.WrapRowsStyle(nil, piece, run.style, max(1, lineLimit-inset)) {
					run.text = piece[row.Start:row.End]
					run.start = spanOffset + offset + row.Start
					if len(objectLength) > 0 {
						run.start, run.length = spanOffset+objectStart, objectLength[0]
					}
					run.bounds = ui.Rect{Width: canvas.TextWidthStyle(run.text, run.style), Height: height}
					push(run, up, down)
				}
				value = value[length:]
				offset += length
			}
		}
		position := 0
		for _, formula := range view.formulas[span] {
			from := len(span.Text) - formula.Tail
			if from < position || from+formula.Length > len(span.Text) {
				continue
			}
			addText(span.Text[position:from], position, false, 0, "", "")
			position = from + formula.Length
			if formula.Style != 0 {
				addText(span.Text[from:position], from, false, formula.Style, formula.ColorHex, formula.BGHex)
				continue
			}
			if formula.Replacement != "" {
				if formula.Replacement != "\x00" {
					addText(formula.Replacement, from, false, 0, "", "")
				}
				continue
			}
			scene, err := mathrender.Layout(formula.Body, float64(style.Size), nativeMeasure(canvas, style.Face))
			if err != nil {
				addText(span.Text[from:position]+" [不支持的公式]", from, true, 0, "", "", formula.Length)
				continue
			}
			scale := vectorFit(scene, width-inset)
			run := technicalRun{scene: scene, scale: scale, link: span.Link, start: spanOffset + from, length: formula.Length,
				bounds: ui.Rect{Width: float32(scene.Width) * scale, Height: float32(scene.Height) * scale}}
			push(run, float32(scene.Baseline)*scale, float32(scene.Height-scene.Baseline)*scale)
		}
		addText(span.Text[position:], position, false, 0, "", "")
		spanOffset += len(span.Text)
	}
	if hasBreak && len(runs) == start {
		push(technicalRun{start: spanOffset, style: gfx.TextStyle{Size: style.Size, Face: style.Face}}, baseline, descent)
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
			if run.length > 0 && min(paint.Selection.Anchor, paint.Selection.Focus) < run.start+run.length && max(paint.Selection.Anchor, paint.Selection.Focus) > run.start {
				canvas.Fill(bounds, paint.Look.Selection)
			} else if run.length == 0 && from < to {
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

func canMergeTechnicalRuns(prev, cur *technicalRun) bool {
	if prev.length > 0 || cur.length > 0 || prev.text == "" || cur.text == "" {
		return false
	}
	if prev.start+len(prev.text) != cur.start {
		return false
	}
	if math.Abs(float64((prev.bounds.X+prev.bounds.Width)-cur.bounds.X)) > 0.01 {
		return false
	}
	return prev.style == cur.style &&
		prev.link == cur.link &&
		prev.strike == cur.strike &&
		prev.mono == cur.mono &&
		prev.fallback == cur.fallback &&
		prev.extended == cur.extended &&
		prev.colorHex == cur.colorHex &&
		prev.bgHex == cur.bgHex &&
		prev.bounds.Y == cur.bounds.Y &&
		prev.bounds.Height == cur.bounds.Height
}

type cjkPlainSegment struct {
	start int
	end   int
	width float32
}

// layoutUnifiedPlainCJKLatin breaks an ordinary single-span CJK+Latin block with
// the exact same WrapRowsStyle geometry used by the active plain editor so entering
// or leaving editing never jumps lines or changes block height, while applying
// 0.12em CJK-Latin visual micro-spacing within each row's available slack.
func layoutUnifiedPlainCJKLatin(canvas *gfx.Canvas, span markdown.Span, style components.MarkdownStyle, width, inset float32) ([]technicalRun, float32) {
	available := max(1, width-inset)
	font := renderedSpanStyle(span, style.Size, style.Face)
	rows := canvas.WrapRowsStyle(nil, span.Text, font, available)
	if len(rows) == 0 {
		return nil, style.LineHeight
	}
	idealGap := style.Size * editorcore.MicroGapEM
	runs := make([]technicalRun, 0, len(rows)*2)
	var segments []cjkPlainSegment
	for rowIndex, row := range rows {
		lineText := span.Text[row.Start:row.End]
		rowTop := float32(rowIndex) * style.LineHeight
		if lineText == "" {
			continue
		}
		segments = segments[:0]
		segStart := 0
		var prevR rune
		var sumW float32
		for pos, r := range lineText {
			if pos > segStart && prevR != 0 && editorcore.NeedsCJKLatinGap(prevR, r) {
				seg := lineText[segStart:pos]
				w := canvas.TextWidthStyle(seg, font)
				segments = append(segments, cjkPlainSegment{start: segStart, end: pos, width: w})
				sumW += w
				segStart = pos
			}
			prevR = r
		}
		if segStart < len(lineText) {
			seg := lineText[segStart:]
			w := canvas.TextWidthStyle(seg, font)
			segments = append(segments, cjkPlainSegment{start: segStart, end: len(lineText), width: w})
			sumW += w
		}
		gaps := len(segments) - 1
		effectiveGap := float32(0)
		if gaps > 0 {
			if slack := available - sumW; slack > 0 {
				effectiveGap = min(idealGap, slack/float32(gaps))
			}
		}
		if effectiveGap <= 0 {
			w := sumW
			if len(segments) > 1 {
				w = canvas.TextWidthStyle(lineText, font)
			}
			runs = append(runs, technicalRun{
				text:      lineText,
				style:     font,
				bounds:    ui.Rect{X: inset, Y: rowTop, Width: w, Height: style.LineHeight},
				start:     row.Start,
				rowTop:    rowTop,
				rowHeight: style.LineHeight,
			})
			continue
		}
		x := inset
		for i, seg := range segments {
			if i > 0 {
				x += effectiveGap
			}
			runs = append(runs, technicalRun{
				text:      lineText[seg.start:seg.end],
				style:     font,
				bounds:    ui.Rect{X: x, Y: rowTop, Width: seg.width, Height: style.LineHeight},
				start:     row.Start + seg.start,
				rowTop:    rowTop,
				rowHeight: style.LineHeight,
			})
			x += seg.width
		}
	}
	return runs, float32(len(rows)) * style.LineHeight
}

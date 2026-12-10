package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	presentationScope      = controlTree.ID(page, "presentation-scope")
	presentationBackdropID = controlTree.ID(page, "presentation-backdrop")
	presentationPrevID     = controlTree.ID(page, "presentation-prev")
	presentationNextID     = controlTree.ID(page, "presentation-next")
	presentationCloseID    = controlTree.ID(page, "presentation-close")
	presentationLinks      = controlTree.Sub(page, controlTree.Name("presentation-links"))
)

type presentationState struct {
	open        bool
	slides      []string
	index       int
	scroll      float32
	extent      float32
	stageRect   ui.Rect
	bodyRect    ui.Rect
	returnFocus gfx.ID
	parsed      markdown.Document
	preview     previewView
	images      map[int]markdownPreviewImage
	layoutSlide string
	layoutW     float32
	layoutSize  float32
	layoutDark  bool
	layoutThm   string
	layoutFonts fontLayoutIdentity
}

// splitMarkdownSlides splits Markdown source into presentation slides by top-level
// "---" thematic breaks outside fenced code blocks, falling back to H1/H2 heading
// sections when no explicit thematic break is present.
func splitMarkdownSlides(raw string) []string {
	stripped := string(markdownsyntax.StripMetadata([]byte(raw)))
	normalized := strings.ReplaceAll(stripped, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var slides []string
	var cur []string
	inFence := false
	var fenceMarker byte
	fenceLen := 0
	foundHR := false

	flush := func() {
		chunk := strings.TrimSpace(strings.Join(cur, "\n"))
		cur = cur[:0]
		if chunk != "" {
			slides = append(slides, chunk)
		}
	}

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if marker, n, ok := detectFenceDelimiter(trimmed); ok {
			if !inFence {
				inFence = true
				fenceMarker = marker
				fenceLen = n
			} else if marker == fenceMarker && n >= fenceLen && strings.TrimLeft(trimmed, string(marker)) == "" {
				inFence = false
			}
			cur = append(cur, line)
			continue
		}
		if !inFence && isSlideBreakRule(lines, i) {
			foundHR = true
			flush()
			continue
		}
		cur = append(cur, line)
	}
	flush()

	if foundHR && len(slides) > 0 {
		return slides
	}

	// Fallback: split on top-level "# " or "## " headings when >= 2 sections exist.
	var byHeading []string
	cur = cur[:0]
	inFence = false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if marker, n, ok := detectFenceDelimiter(trimmed); ok {
			if !inFence {
				inFence = true
				fenceMarker = marker
				fenceLen = n
			} else if marker == fenceMarker && n >= fenceLen && strings.TrimLeft(trimmed, string(marker)) == "" {
				inFence = false
			}
			cur = append(cur, line)
			continue
		}
		if !inFence && (strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ")) && len(cur) > 0 {
			chunk := strings.TrimSpace(strings.Join(cur, "\n"))
			if chunk != "" {
				byHeading = append(byHeading, chunk)
			}
			cur = cur[:0]
		}
		cur = append(cur, line)
	}
	if chunk := strings.TrimSpace(strings.Join(cur, "\n")); chunk != "" {
		byHeading = append(byHeading, chunk)
	}
	if len(byHeading) >= 2 {
		return byHeading
	}
	if len(slides) > 0 {
		return slides
	}
	return []string{strings.TrimSpace(normalized)}
}

func detectFenceDelimiter(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}

func isSlideBreakRule(lines []string, idx int) bool {
	trimmed := strings.TrimSpace(lines[idx])
	if len(trimmed) < 3 {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != '-' && trimmed[i] != ' ' {
			return false
		}
	}
	if strings.Count(trimmed, "-") < 3 {
		return false
	}
	// Avoid treating Setext H2 underline ("Title\n---") as a slide break unless preceded by a blank line.
	if idx > 0 && strings.TrimSpace(lines[idx-1]) != "" {
		return false
	}
	return true
}

func (state *model) startPresentation() {
	cur := state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind {
		msg := state.local("当前文档不支持演示放映", "Current document does not support presentation mode")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	slides := splitMarkdownSlides(state.expandDocumentTransclusions(cur, cur.Text()))
	if len(slides) == 0 {
		slides = []string{""}
	}
	state.panels.presentation.open = true
	state.panels.presentation.slides = slides
	state.panels.presentation.index = 0
	state.panels.presentation.scroll = 0
	state.panels.presentation.layoutSlide = "\x00"
	state.focusRequest = presentationNextID
	state.invalidator.Invalidate()
}

func (state *model) closePresentation() {
	if !state.panels.presentation.open {
		return
	}
	state.panels.presentation.open = false
	state.panels.presentation.slides = nil
	state.deferEditingFocus()
	state.invalidator.Invalidate()
}

func (state *model) stepPresentation(delta int) bool {
	p := &state.panels.presentation
	if !p.open || len(p.slides) == 0 {
		return false
	}
	next := max(0, min(len(p.slides)-1, p.index+delta))
	if next == p.index {
		return false
	}
	p.index = next
	p.scroll = 0
	p.layoutSlide = "\x00"
	state.invalidator.Invalidate()
	return true
}

func (state *model) onPresentationKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	p := &state.panels.presentation
	if !p.open {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	switch event.Key {
	case gfx.KeyEscape:
		state.closePresentation()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyRight, gfx.KeyDown, gfx.KeyPageDown, gfx.KeySpace, gfx.KeyEnter:
		return gfx.EventResult{Handled: true, Repaint: state.stepPresentation(1)}, true
	case gfx.KeyLeft, gfx.KeyUp, gfx.KeyPageUp, gfx.KeyBackspace:
		return gfx.EventResult{Handled: true, Repaint: state.stepPresentation(-1)}, true
	case gfx.KeyHome:
		if p.index != 0 {
			p.index = 0
			p.scroll = 0
			p.layoutSlide = "\x00"
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		return gfx.EventResult{Handled: true}, true
	case gfx.KeyEnd:
		last := max(0, len(p.slides)-1)
		if p.index != last {
			p.index = last
			p.scroll = 0
			p.layoutSlide = "\x00"
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		return gfx.EventResult{Handled: true}, true
	}
	return gfx.EventResult{Handled: true}, true
}

func (state *studioPanelsState) onPresentationScroll(event gfx.ScrollEvent) gfx.EventResult {
	p := &state.presentation
	if !p.open {
		return gfx.EventResult{}
	}
	if p.extent <= 0 {
		return gfx.EventResult{Handled: true}
	}
	next := max(0, min(p.extent, p.scroll+event.StepY(32)))
	changed := next != p.scroll
	p.scroll = next
	return gfx.EventResult{Handled: true, Repaint: changed}
}

func loadSlidePreviewImages(state *model, cur *session.Document, doc *markdown.Document, slideSrc string) map[int]markdownPreviewImage {
	if cur == nil || (!strings.Contains(slideSrc, "![") && !containsASCIIFold(slideSrc, "<img")) {
		return nil
	}
	out := make(map[int]markdownPreviewImage)
	for _, reference := range markdownmedia.ImageReferences([]byte(slideSrc)) {
		pos := sort.Search(len(doc.Blocks), func(i int) bool { return doc.Blocks[i].End >= reference.End })
		for index := pos; index < len(doc.Blocks) && doc.Blocks[index].Start <= reference.Start; index++ {
			block := doc.Blocks[index]
			if block.Kind != markdown.Paragraph || block.Start > reference.Start || block.End < reference.End || block.Start < 0 || block.End > len(slideSrc) || strings.TrimSpace(slideSrc[block.Start:reference.Start]) != "" || strings.TrimSpace(slideSrc[reference.End:block.End]) != "" {
				continue
			}
			bitmap, ok := previewImageBitmap(state, cur, reference.Destination)
			if ok {
				attrs := reference.Attributes(slideSrc)
				image := markdownPreviewImage{bitmap: bitmap, alt: reference.Alt, ref: reference, align: attrs.Align}
				if reference.HTML {
					image.widthPx, image.widthPct = attrs.WidthPx, attrs.WidthPercent
				}
				out[index] = image
			}
			break
		}
	}
	return out
}

func (state *model) paintPresentationOverlay(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	if owner := state.media.remote; owner != nil && owner.seen != owner.version.Load() {
		state.panels.presentation.layoutSlide = "\x00"
		syncRemoteImageResults(state)
	}
	p := &state.panels.presentation
	if !p.open || len(p.slides) == 0 {
		return
	}
	p.index = max(0, min(len(p.slides)-1, p.index))
	slideSrc := p.slides[p.index]
	local := state.local

	canvas.PushLayer(layerPresentation)
	canvas.PushFocusScope(presentationScope)
	defer func() {
		canvas.PopFocusScope()
		canvas.PopLayer()
	}()

	backdropColor := ui.RGB(236, 233, 226)
	if state.dark {
		backdropColor = ui.RGB(14, 17, 23)
	}
	canvas.Fill(viewport, backdropColor)
	canvas.HitWithOptions(presentationBackdropID, viewport, local("演示背景", "Presentation backdrop"), gfx.HitOptions{})
	canvas.SetEscapeTarget(presentationCloseID)
	canvas.TrapFocus(presentationScope)

	marginX := max(24, min(72, viewport.Width*0.06))
	topY := max(18, min(36, viewport.Height*0.045))
	barH := float32(36)
	stageH := max(180, viewport.Height-topY-barH-26)
	stageRect := ui.Rect{
		X:      viewport.X + marginX,
		Y:      viewport.Y + topY,
		Width:  max(280, viewport.Width-2*marginX),
		Height: stageH,
	}
	p.stageRect = stageRect

	appearance := state.markdownAppearance(palette)
	p.preview.appearance = appearance
	pagePal := appearance.palette

	canvas.Elevate(stageRect, 16, gfx.ShadowLG)
	canvas.RoundedBorder(stageRect, 16, 1, palette.border, pagePal.background)

	// Top subtle slide progress ribbon inside card top edge
	progressRatio := float32(p.index+1) / float32(max(1, len(p.slides)))
	track := ui.Rect{X: stageRect.X + 16, Y: stageRect.Y + 6, Width: max(40, stageRect.Width-32), Height: 3}
	canvas.Rounded(track, 1.5, palette.border)
	canvas.Rounded(ui.Rect{X: track.X, Y: track.Y, Width: track.Width * progressRatio, Height: track.Height}, 1.5, palette.accent)

	padX := max(28, min(68, stageRect.Width*0.075))
	padY := max(22, min(44, stageRect.Height*0.07))
	body := ui.Rect{
		X:      stageRect.X + padX,
		Y:      stageRect.Y + padY + 6,
		Width:  max(120, stageRect.Width-2*padX),
		Height: max(80, stageRect.Height-2*padY-6),
	}
	p.bodyRect = body

	slideSize := min(float32(22), max(float32(18), state.readingSize()*1.28))
	lineH := slideSize * 1.62
	fonts := state.fontLayoutIdentity(canvas)
	if p.layoutSlide != slideSrc || p.layoutW != body.Width || p.layoutSize != slideSize || p.layoutDark != state.dark || p.layoutThm != state.preferences.ReadingTheme || p.layoutFonts != fonts || p.preview.hooks.locale != string(state.effectiveLocale()) {
		p.preview.formulas, p.preview.displayMath = parseTechnicalMarkdown(&p.parsed, slideSrc, true)
		p.images = loadSlidePreviewImages(state, state.session.Current(), &p.parsed, slideSrc)
		p.preview.night = state.dark
		p.preview.readingTheme = state.preferences.ReadingTheme
		p.preview.mode = readMode
		p.preview.source = slideSrc
		p.preview.topOffset = 0
		p.preview.hooks.local, p.preview.hooks.locale = state.local, string(state.effectiveLocale())
		p.preview.Layout(canvas, state.markdownStyle(slideSize, lineH), &p.parsed, body.Width, p.images, nil, nil)
		p.layoutSlide = slideSrc
		p.layoutW = body.Width
		p.layoutSize = slideSize
		p.layoutDark = state.dark
		p.layoutThm = state.preferences.ReadingTheme
		p.layoutFonts = fonts
	}

	contentH := p.preview.Height()
	p.extent = max(0, contentH+16-body.Height)
	p.scroll = min(p.scroll, p.extent)

	verticalCenterOffset := float32(0)
	if contentH+16 < body.Height {
		verticalCenterOffset = (body.Height - contentH) * 0.36
	}

	canvas.Clip(body)
	p.preview.ensureVisibleLaidOut(canvas, p.scroll, body.Height)
	look := components.MarkdownLookFor(theme)
	look.Text = pagePal.ink
	look.Muted = pagePal.muted
	look.Link = appearance.link
	look.CodeFill = appearance.codeFill
	look.InlineCodeFill = appearance.inlineCodeBackground
	look.Line = pagePal.border
	appearance.applyCodeLook(&look, state.dark)
	p.preview.Paint(canvas, components.MarkdownPaint{
		X: body.X, Y: body.Y + verticalCenterOffset - p.scroll, Clip: body, Look: look, Links: presentationLinks,
	})
	canvas.Unclip()

	// Floating bottom presenter control bar
	barW := min(stageRect.Width, 384)
	barRect := ui.Rect{
		X:      stageRect.X + (stageRect.Width-barW)/2,
		Y:      stageRect.Bottom() + 8,
		Width:  barW,
		Height: barH,
	}
	canvas.Elevate(barRect, 18, gfx.ShadowSM)
	canvas.RoundedBorder(barRect, 18, 1, palette.border, palette.elevated)

	prevRect := ui.Rect{X: barRect.X + 8, Y: barRect.Y + 5, Width: 72, Height: 26}
	paintStyledButton(canvas, presentationPrevID, local("‹ 上一页", "‹ Prev"), local("上一页幻灯片", "Previous slide"), gfx.Icon{}, prevRect, btnSecondary, false, p.index <= 0, palette, func() {
		state.stepPresentation(-1)
	})

	counterRect := ui.Rect{X: barRect.X + 86, Y: barRect.Y + 5, Width: max(48, barRect.Width-254), Height: 26}
	counterText := fmt.Sprintf("%d / %d", p.index+1, len(p.slides))
	canvas.LabelCenter(counterText, counterRect, gfx.TextStyle{
		Size: palette.textSize(12), Weight: gfx.WeightSemibold, Color: palette.inkSecondary,
	})

	nextRect := ui.Rect{X: barRect.Right() - 162, Y: barRect.Y + 5, Width: 72, Height: 26}
	paintStyledButton(canvas, presentationNextID, local("下一页 ›", "Next ›"), local("下一页幻灯片", "Next slide"), gfx.Icon{}, nextRect, btnSecondary, false, p.index+1 >= len(p.slides), palette, func() {
		state.stepPresentation(1)
	})

	exitRect := ui.Rect{X: barRect.Right() - 82, Y: barRect.Y + 5, Width: 74, Height: 26}
	paintStyledButton(canvas, presentationCloseID, local("退出", "Exit"), local("退出演示放映 (Esc)", "Exit presentation (Esc)"), gfx.Icon{}, exitRect, btnPrimary, false, false, palette, state.closePresentation)
}

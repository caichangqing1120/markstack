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
	"markstack/internal/markdownview"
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
func (state *model) startPresentation() {
	cur := state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind {
		msg := state.local("当前文档不支持演示放映", "Current document does not support presentation mode")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	slides := markdownsyntax.SplitSlides(state.session.ExpandDocumentTransclusions(cur, cur.Text()))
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

func (p *presentationState) close() bool {
	if !p.open {
		return false
	}
	p.open = false
	p.slides = nil
	return true
}

func (p *presentationState) step(delta int) bool {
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
	return true
}

func (p *presentationState) onKey(event gfx.KeyEvent) (gfx.EventResult, bool, bool) {
	if !p.open {
		return gfx.EventResult{}, false, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true, false
	}
	switch event.Key {
	case gfx.KeyEscape:
		p.close()
		return gfx.EventResult{Handled: true, Repaint: true}, true, true
	case gfx.KeyRight, gfx.KeyDown, gfx.KeyPageDown, gfx.KeySpace, gfx.KeyEnter:
		return gfx.EventResult{Handled: true, Repaint: p.step(1)}, true, false
	case gfx.KeyLeft, gfx.KeyUp, gfx.KeyPageUp, gfx.KeyBackspace:
		return gfx.EventResult{Handled: true, Repaint: p.step(-1)}, true, false
	case gfx.KeyHome:
		if p.index != 0 {
			p.index = 0
			p.scroll = 0
			p.layoutSlide = "\x00"
			return gfx.EventResult{Handled: true, Repaint: true}, true, false
		}
		return gfx.EventResult{Handled: true}, true, false
	case gfx.KeyEnd:
		last := max(0, len(p.slides)-1)
		if p.index != last {
			p.index = last
			p.scroll = 0
			p.layoutSlide = "\x00"
			return gfx.EventResult{Handled: true, Repaint: true}, true, false
		}
		return gfx.EventResult{Handled: true}, true, false
	}
	return gfx.EventResult{Handled: true}, true, false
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
	if cur == nil || !markdownmedia.ContainsImageSyntax(slideSrc) {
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

	slideSize := min(float32(22), max(float32(18), float32(state.preferences.ReadingSize)*1.28))
	lineH := slideSize * 1.62
	fonts := state.fontLayoutIdentity(canvas)
	if p.layoutSlide != slideSrc || p.layoutW != body.Width || p.layoutSize != slideSize || p.layoutDark != state.dark || p.layoutThm != state.preferences.ReadingTheme || p.layoutFonts != fonts || p.preview.hooks.locale != string(state.effectiveLocale()) {
		p.preview.formulas, p.preview.displayMath = markdownview.Parse(&p.parsed, slideSrc, true)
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
		if p.step(-1) {
			state.invalidator.Invalidate()
		}
	})

	counterRect := ui.Rect{X: barRect.X + 86, Y: barRect.Y + 5, Width: max(48, barRect.Width-254), Height: 26}
	counterText := fmt.Sprintf("%d / %d", p.index+1, len(p.slides))
	canvas.LabelCenter(counterText, counterRect, gfx.TextStyle{
		Size: palette.textSize(12), Weight: gfx.WeightSemibold, Color: palette.inkSecondary,
	})

	nextRect := ui.Rect{X: barRect.Right() - 162, Y: barRect.Y + 5, Width: 72, Height: 26}
	paintStyledButton(canvas, presentationNextID, local("下一页 ›", "Next ›"), local("下一页幻灯片", "Next slide"), gfx.Icon{}, nextRect, btnSecondary, false, p.index+1 >= len(p.slides), palette, func() {
		if p.step(1) {
			state.invalidator.Invalidate()
		}
	})

	exitRect := ui.Rect{X: barRect.Right() - 82, Y: barRect.Y + 5, Width: 74, Height: 26}
	paintStyledButton(canvas, presentationCloseID, local("退出", "Exit"), local("退出演示放映 (Esc)", "Exit presentation (Esc)"), gfx.Icon{}, exitRect, btnPrimary, false, false, palette, func() {
		if p.close() {
			state.deferEditingFocus()
			state.invalidator.Invalidate()
		}
	})
}

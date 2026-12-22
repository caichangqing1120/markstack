package main

import (
	"sort"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/themepack"
)

var publicationPreviewLinks = controlTree.Sub(page, controlTree.Name("publication-links"))

func (p *publicationPanel) paintPDF(s *model, c *gfx.Canvas, pal colors, box ui.Rect) {
	proof := &p.result.Proof
	if proof.Width <= 0 || proof.Height <= 0 || len(proof.Pages) == 0 {
		return
	}
	p.page = max(0, min(p.page, len(proof.Pages)-1))
	if p.options.Mode == 2 {
		p.paintContinuousPDF(s, c, box)
		return
	}
	p.extent, p.scroll = 0, 0
	p.previousPage = -1
	columns := 1
	if p.options.Mode == 1 {
		columns = 2
	}
	slot := (box.Width - 32 - float32(columns-1)*12) / float32(columns)
	for i := p.page; i < min(len(proof.Pages), p.page+columns); i++ {
		width, height := proof.PageSize(i)
		scale := min(slot/float32(width), (box.Height-24)/float32(height))
		if scale <= 0 {
			return
		}
		w, h := float32(width)*scale, float32(height)*scale
		left := box.X + 16 + float32(i-p.page)*(slot+12)
		pageBox := ui.Rect{X: left + (slot-w)/2, Y: box.Y + (box.Height-h)/2, Width: w, Height: h}
		p.paintProofPage(s, c, box, pageBox, &p.result, i, 0, ui.Color{})
		if !p.open {
			return
		}
	}
}

// A proof may contain both portrait and landscape sheets. Cache their
// offsets per proof and width so scrolling only visits the visible sheets.
func (p *publicationPanel) paintContinuousPDF(s *model, c *gfx.Canvas, box ui.Rect) {
	proof := &p.result.Proof
	width := max(1, box.Width-32)
	if p.result.sheetWidth != width || len(p.result.sheetStarts) != len(proof.Pages)+1 {
		p.result.sheetWidth = width
		starts := make([]float32, len(proof.Pages)+1)
		for i := range proof.Pages {
			pw, ph := proof.PageSize(i)
			starts[i+1] = starts[i] + width*float32(ph/pw) + 16
		}
		p.result.sheetStarts = starts
		p.previousPage = -1
	}
	starts := p.result.sheetStarts
	p.extent = max(0, starts[len(proof.Pages)]+12-box.Height)
	if p.page != p.previousPage {
		p.scroll = starts[p.page]
	}
	p.scroll = max(0, min(p.scroll, p.extent))
	first := sort.Search(len(proof.Pages), func(i int) bool { return starts[i+1] > p.scroll })
	p.page = min(first, len(proof.Pages)-1)
	p.previousPage = p.page
	for i := p.page; i < len(proof.Pages); i++ {
		y := box.Y + 12 + starts[i] - p.scroll
		if y >= box.Bottom() {
			break
		}
		sheet := ui.Rect{X: box.X + 16, Y: y, Width: width, Height: starts[i+1] - starts[i] - 16}
		p.paintProofPage(s, c, box, sheet, &p.result, i, 0, ui.Color{})
		if !p.open {
			return
		}
	}
}

// The publication and comparison screens share the PDF writer's display list.
func (p *publicationPanel) paintProofPage(s *model, c *gfx.Canvas, box, pageBox ui.Rect, result *publicationResult, i, highlight int, tint ui.Color) {
	proof := &result.Proof
	left, y := pageBox.X, pageBox.Y
	width, _ := proof.PageSize(i)
	scale := pageBox.Width / float32(width)
	spec, _ := themepack.LookupFamily("paper")
	appearance := markdownAppearanceFor(false, workbenchPaletteForSpec(spec, false))
	serif := gfx.FontFamily(session.ResolveBodyFontFamily("serif", s.aux.fontFamilies))
	c.Elevate(pageBox, 1, gfx.ShadowXS)
	paper := ui.RGB(255, 255, 255)
	if proof.Paper != 0 {
		paper = hexRGB(proof.Paper)
	}
	c.Fill(pageBox, paper)
	c.Clip(pageBox)
	for j, op := range proof.Pages[i] {
		x, top := left+float32(op.X)*scale, y+float32(op.Y)*scale
		rect := ui.Rect{X: x, Y: top, Width: float32(op.W) * scale, Height: float32(op.H) * scale}
		if top+rect.Height < box.Y-12 || top > box.Bottom()+72 {
			continue
		}
		switch {
		case op.Text != "":
			size := float32(op.Size*25.4/72) * scale
			style := gfx.TextStyle{Size: size, Color: hexRGB(op.Ink), Italic: op.Italic}
			if op.Bold || op.Heading {
				style.Weight = gfx.WeightSemibold
			}
			if op.Serif {
				style.Face = serif
			}
			if op.Mono {
				style.Mono = true
				style.Face = gfx.FontFamily(session.BundledCodeFamily)
				style.MonoFace = markdownCodeFace
			}
			rect.Height = max(size*1.4, rect.Height)
			rect.Y = top - size
			if actual := c.TextWidthStyle(op.Text, style); rect.Width > 0 && actual > rect.Width+1 {
				style.Size *= rect.Width / actual
			}
			rect.Width += 2
			if op.Block == highlight && highlight > 0 && !op.Running {
				c.Rounded(rect, 2, tint.WithAlpha(.19))
			}
			c.LabelOnBaseline(op.Text, rect, top, style)
		case op.Scene != nil && op.Scene.Width > 0:
			paintVector(c, *op.Scene, x, top, rect.Width/float32(op.Scene.Width), box, appearance, ui.RGB(35, 41, 49))
		case op.Image != "":
			if bitmap, ok := result.Images[op.Image]; ok {
				c.DrawBitmap(previewBitmap(bitmap), rect)
			}
		default:
			if op.Fill != 0 {
				c.Fill(rect, hexRGB(op.Fill))
			}
			if op.Ink != 0 {
				c.RoundedBorder(rect, 0, max(.5, float32(op.Size)*scale), hexRGB(op.Ink), ui.Color{})
			}
			continue
		}
		if p.repair == nil && op.Block > 0 && op.Block <= len(result.Starts) && !op.Running && !p.request.Rich {
			index := i*300001 + j
			p.jumpHit(s, c, publicationBlocks.At(index), rect, result.Starts[op.Block-1])
			if !p.open {
				break
			}
		}
	}
	c.Unclip()
}

func (p *publicationPanel) jumpHit(s *model, c *gfx.Canvas, id gfx.ID, r ui.Rect, offset int) {
	if p.request.Offset < 0 || offset < 0 || r.Height <= 0 || r.Width <= 0 {
		return
	}
	c.HitWithOptions(id, r, s.local("返回原文", "Go to source"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if c.Clicked(id) {
		p.jump(s, offset)
	}
}

func (p *publicationPanel) paintArticle(s *model, c *gfx.Canvas, box ui.Rect) {
	src := p.result.Source
	if src == "" {
		return
	}
	st := p.articleStyle(s, box.Width-32)
	appearance := st.appearance
	pagePal := appearance.palette
	paperWidth := st.width
	column := max(40, paperWidth-st.left-st.right)
	left := box.X + (box.Width-paperWidth)/2
	pv := &p.proofView
	if p.width != column || pv.source != src {
		*pv = previewView{mode: readMode, source: src, appearance: appearance, passiveImages: true, readingTheme: "paper", editingInline: -1, cjkVisualSpacing: p.request.Prefs.CJKVisualSpacing}
		pv.hooks.local, pv.hooks.locale = s.local, string(s.effectiveLocale())
		pv.hooks.resolveLocalImage = func(dest string) (gfx.Bitmap, bool) { img, ok := p.result.Images[dest]; return previewBitmap(img), ok }
		pv.formulas, pv.displayMath = parseTechnicalMarkdown(&p.parsed, src, true)
		images := map[int]markdownPreviewImage{}
		for i := range p.parsed.Blocks {
			b := &p.parsed.Blocks[i]
			if p.options.Target == publication.Zhihu && b.Kind == markdown.Heading {
				b.Level = max(2, min(3, b.Level))
			}
			spans := p.parsed.Spans(b)
			if b.Kind == markdown.Paragraph && len(spans) == 1 && spans[0].Image != "" {
				if bitmap, ok := p.result.Images[spans[0].Image]; ok {
					images[i] = markdownPreviewImage{bitmap: previewBitmap(bitmap), alt: spans[0].Text}
				}
			}
		}
		style := st.textStyle(s)
		pv.Layout(c, style, &p.parsed, column, images, nil, nil)
		p.width = column
	}
	pv.ensureVisibleLaidOut(c, p.scroll, box.Height)
	height := max(box.Height-24, pv.Height()+st.top+st.bottom)
	p.extent = max(0, height+24-box.Height)
	p.scroll = min(p.scroll, p.extent)
	paper := ui.Rect{X: left, Y: box.Y + 12 - p.scroll, Width: paperWidth, Height: height}
	c.Elevate(paper, 2, gfx.ShadowXS)
	c.Fill(paper, pagePal.background)
	look := components.MarkdownLookFor(ui.LightTheme())
	look.Text, look.Muted, look.Link = pagePal.ink, pagePal.muted, pagePal.accent
	look.CodeFill, look.InlineCodeFill, look.Line = appearance.codeFill, appearance.inlineCodeBackground, pagePal.border
	darkCode := wcagContrastRatio(appearance.codeFill, hexRGB(0xffffff)) > wcagContrastRatio(appearance.codeFill, hexRGB(0))
	if darkCode {
		darkPalette := appearance.palette
		darkPalette.muted = hexRGB(0x9eabb8)
		markdownCodeLook(&look, true, darkPalette)
	} else {
		markdownCodeLook(&look, false, appearance.palette)
	}
	origin := paper.Y + st.top
	pv.Paint(c, components.MarkdownPaint{X: left + st.left, Y: origin, Clip: box, Look: look, Links: publicationPreviewLinks})
	if p.result.RawStart < 0 {
		return
	}
	for i := pv.firstVisible(box.Y - origin); i < len(pv.blocks) && i >= 0; i++ {
		b := pv.blocks[i]
		if origin+b.top > box.Bottom() {
			break
		}
		start := p.parsed.Blocks[i].Start
		if start < p.result.BodyFrom || start >= p.result.BodyTo {
			continue
		}
		off, _ := p.result.SourceOffset(p.result.RawStart + start - p.result.BodyFrom)
		r := ui.Rect{X: left + st.left, Y: origin + b.top, Width: column, Height: b.height}
		p.jumpHit(s, c, publicationBlocks.At(i), r, off)
		if !p.open {
			return
		}
	}
}

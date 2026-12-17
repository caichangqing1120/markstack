package main

import (
	"math"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"markstack/internal/exporthtml"
	"markstack/internal/publication"
)

var publicationPreviewLinks = controlTree.Sub(page, controlTree.Name("publication-links"))

func (p *publicationPanel) paintPDF(s *model, c *gfx.Canvas, pal colors, box ui.Rect) {
	proof := &p.result.proof
	if proof.Width <= 0 || proof.Height <= 0 || len(proof.Pages) == 0 {
		return
	}
	columns := 1
	if p.options.Mode == 1 {
		columns = 2
	}
	scale := (box.Width - 32 - float32(columns-1)*12) / float32(columns) / float32(proof.Width)
	if p.options.Mode != 2 {
		scale = min(scale, (box.Height-24)/float32(proof.Height))
	}
	scale = max(.1, scale)
	w, h := float32(proof.Width)*scale, float32(proof.Height)*scale
	left := box.X + (box.Width-float32(columns)*w-float32(columns-1)*12)/2
	first, last := p.page, min(len(proof.Pages), p.page+columns)
	y := box.Y + (box.Height-h)/2
	if p.options.Mode == 2 {
		stride := h + 16
		p.extent = max(0, stride*float32(len(proof.Pages))+12-box.Height)
		if p.page != p.previousPage {
			p.scroll = stride * float32(p.page)
		}
		p.scroll = max(0, min(p.scroll, p.extent))
		first = int(p.scroll / stride)
		p.page = first
		last = min(len(proof.Pages), first+2+int(box.Height/stride))
		y = box.Y + 12 - p.scroll + float32(first)*stride
	} else {
		p.extent, p.scroll = 0, 0
	}
	p.previousPage = p.page
	spec, _ := lookupThemeFamily("paper")
	appearance := markdownAppearanceFor(false, workbenchPaletteForSpec(spec, false))
	serif := gfx.FontFamily(resolveBodyFontFamily("serif", s.aux.fontFamilies))
	for i := first; i < last; i++ {
		pageBox := ui.Rect{X: left, Y: y, Width: w, Height: h}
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
				rect.Height = max(size*1.4, rect.Height)
				rect.Y = top - size
				if actual := c.TextWidthStyle(op.Text, style); rect.Width > 0 && actual > rect.Width+1 {
					style.Size *= rect.Width / actual
				}
				rect.Width += 2
				c.LabelOnBaseline(op.Text, rect, top, style)
			case op.Scene != nil && op.Scene.Width > 0:
				paintVector(c, *op.Scene, x, top, rect.Width/float32(op.Scene.Width), box, appearance, ui.RGB(35, 41, 49))
			case op.Image != "":
				if bitmap, ok := p.result.images[op.Image]; ok {
					c.DrawBitmap(bitmap, rect)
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
			if op.Block > 0 && op.Block <= len(p.result.starts) && !op.Running && !p.request.rich {
				index := i*300001 + j
				p.jumpHit(s, c, publicationBlocks.At(index), rect, p.result.starts[op.Block-1])
				if !p.open {
					break
				}
			}
		}
		c.Unclip()
		if !p.open {
			return
		}
		if columns == 2 {
			left += w + 12
		} else {
			y += h + 16
		}
	}
}

func (p *publicationPanel) jumpHit(s *model, c *gfx.Canvas, id gfx.ID, r ui.Rect, offset int) {
	if p.request.offset < 0 || offset < 0 || r.Height <= 0 || r.Width <= 0 {
		return
	}
	c.HitWithOptions(id, r, s.local("返回原文", "Go to source"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
	if c.Clicked(id) {
		p.jump(s, offset)
	}
}

func (p *publicationPanel) paintArticle(s *model, c *gfx.Canvas, theme ui.Theme, pal colors, box ui.Rect) {
	src := p.result.source
	if src == "" {
		return
	}
	target := p.options.Target
	paperWidth := min(float32(840), box.Width-32)
	readSize := float32(16)
	if p.options.channel() {
		paperWidth = min(float32(p.options.Width), box.Width-32)
		readSize *= max(.65, paperWidth/float32(p.options.Width))
	}
	pad := min(float32(34), paperWidth*.065)
	column := max(40, paperWidth-pad*2)
	left := box.X + (box.Width-paperWidth)/2
	spec, _ := lookupThemeFamily("paper")
	pagePal := workbenchPaletteForSpec(spec, false)
	pagePal.background = ui.RGB(255, 255, 255)
	if p.options.Theme == exporthtml.ClipboardThemeWechatBlue && target == publication.WeChat {
		pagePal.accent = hexRGB(0x245fa6)
	}
	if target == publication.HTML || target == publication.DOCX {
		if t := p.request.html.Theme; t != nil {
			pagePal.ink = hexRGB(t.Text)
			pagePal.background = hexRGB(t.Paper)
			pagePal.accent = hexRGB(t.Accent)
			if t.BodySize > 0 {
				readSize = float32(t.BodySize)
			}
		}
	}
	pv := &p.proofView
	appearance := markdownAppearanceFor(false, pagePal)
	if p.width != column || pv.source != src {
		*pv = previewView{mode: readMode, source: src, appearance: appearance, passiveImages: true, readingTheme: "paper", editingInline: -1, cjkVisualSpacing: p.request.prefs.CJKVisualSpacing}
		pv.hooks.local, pv.hooks.locale = s.local, string(s.effectiveLocale())
		pv.hooks.resolveLocalImage = func(dest string) (gfx.Bitmap, bool) { img, ok := p.result.images[dest]; return img, ok }
		pv.formulas, pv.displayMath = parseTechnicalMarkdown(&p.parsed, src, true)
		images := map[int]markdownPreviewImage{}
		for i := range p.parsed.Blocks {
			b := &p.parsed.Blocks[i]
			spans := p.parsed.Spans(b)
			if b.Kind == markdown.Paragraph && len(spans) == 1 && spans[0].Image != "" {
				if bitmap, ok := p.result.images[spans[0].Image]; ok {
					images[i] = markdownPreviewImage{bitmap: bitmap, alt: spans[0].Text}
				}
			}
		}
		style := s.markdownStyle(readSize, float32(math.Round(float64(readSize)*1.65)))
		if target == publication.HTML && p.options.BodyFont != "" || target == publication.WeChat && p.options.Theme == exporthtml.ClipboardThemeEditorial {
			font := p.options.BodyFont
			if target == publication.WeChat {
				font = "serif"
			}
			style.Face = gfx.FontFamily(resolveBodyFontFamily(font, s.aux.fontFamilies))
		}
		pv.Layout(c, style, &p.parsed, column, images, nil, nil)
		p.width = column
	}
	pv.ensureVisibleLaidOut(c, p.scroll, box.Height)
	height := max(box.Height-24, pv.Height()+pad*2)
	p.extent = max(0, height+24-box.Height)
	p.scroll = min(p.scroll, p.extent)
	paper := ui.Rect{X: left, Y: box.Y + 12 - p.scroll, Width: paperWidth, Height: height}
	c.Elevate(paper, 2, gfx.ShadowXS)
	c.Fill(paper, pagePal.background)
	look := components.MarkdownLookFor(ui.LightTheme())
	look.Text, look.Muted, look.Link = pagePal.ink, pagePal.muted, pagePal.accent
	look.CodeFill, look.InlineCodeFill, look.Line = appearance.codeFill, appearance.inlineCodeBackground, pagePal.border
	appearance.applyCodeLook(&look, false)
	origin := paper.Y + pad
	pv.Paint(c, components.MarkdownPaint{X: left + pad, Y: origin, Clip: box, Look: look, Links: publicationPreviewLinks})
	if p.request.rich {
		return
	}
	prefix := strings.Index(src, p.request.source)
	if prefix < 0 {
		return
	}
	for i := pv.firstVisible(box.Y - origin); i < len(pv.blocks) && i >= 0; i++ {
		b := pv.blocks[i]
		if origin+b.top > box.Bottom() {
			break
		}
		off := p.parsed.Blocks[i].Start - prefix
		if off < 0 || off > len(p.request.source) {
			continue
		}
		r := ui.Rect{X: left + pad, Y: origin + b.top, Width: column, Height: b.height}
		p.jumpHit(s, c, publicationBlocks.At(i), r, off)
		if !p.open {
			return
		}
	}
}

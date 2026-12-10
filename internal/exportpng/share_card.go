package exportpng

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"unicode"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/exporthtml"
	"markstack/internal/vectorrender"
)

const (
	ShareThemePaper     = "paper"
	ShareThemeParchment = "parchment"
	ShareThemeDark      = "dark"
)

// ShareCardOptions configures multi-theme social long-image card rendering.
type ShareCardOptions struct {
	Snapshot   *exporthtml.ThemeSnapshot
	Theme      string
	Title      string
	ShowFooter bool
}

func shareCardPalette(theme string) cardPalette {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case ShareThemeParchment:
		return cardPalette{
			backdrop:   color.NRGBA{R: 0xe9, G: 0xe0, B: 0xcf, A: 0xff},
			cardBg:     color.NRGBA{R: 0xf7, G: 0xf1, B: 0xe5, A: 0xff},
			cardBorder: color.NRGBA{R: 0xdd, G: 0xd1, B: 0xbb, A: 0xff},
			ink:        color.NRGBA{R: 0x2c, G: 0x24, B: 0x1b, A: 0xff},
			muted:      color.NRGBA{R: 0x78, G: 0x6b, B: 0x58, A: 0xff},
			quoteBar:   color.NRGBA{R: 0xb4, G: 0x53, B: 0x09, A: 0xff},
			quoteBg:    color.NRGBA{R: 0xf1, G: 0xe9, B: 0xd8, A: 0xff},
			codeBg:     color.NRGBA{R: 0xf0, G: 0xe8, B: 0xd7, A: 0xff},
			tableHead:  color.NRGBA{R: 0xed, G: 0xe3, B: 0xcf, A: 0xff},
			rule:       color.NRGBA{R: 0xd6, G: 0xc8, B: 0xb0, A: 0xff},
			accent:     color.NRGBA{R: 0x9a, G: 0x34, B: 0x12, A: 0xff},
		}
	case ShareThemeDark:
		return cardPalette{
			backdrop:   color.NRGBA{R: 0x0d, G: 0x10, B: 0x17, A: 0xff},
			cardBg:     color.NRGBA{R: 0x16, G: 0x1b, B: 0x22, A: 0xff},
			cardBorder: color.NRGBA{R: 0x30, G: 0x36, B: 0x3d, A: 0xff},
			ink:        color.NRGBA{R: 0xe6, G: 0xed, B: 0xf3, A: 0xff},
			muted:      color.NRGBA{R: 0x8b, G: 0x94, B: 0x9e, A: 0xff},
			quoteBar:   color.NRGBA{R: 0x58, G: 0xa6, B: 0xff, A: 0xff},
			quoteBg:    color.NRGBA{R: 0x1f, G: 0x24, B: 0x2d, A: 0xff},
			codeBg:     color.NRGBA{R: 0x0d, G: 0x11, B: 0x17, A: 0xff},
			tableHead:  color.NRGBA{R: 0x21, G: 0x26, B: 0x2d, A: 0xff},
			rule:       color.NRGBA{R: 0x30, G: 0x36, B: 0x3d, A: 0xff},
			accent:     color.NRGBA{R: 0x58, G: 0xa6, B: 0xff, A: 0xff},
			dark:       true,
		}
	default: // ShareThemePaper
		return cardPalette{
			backdrop:   color.NRGBA{R: 0xf3, G: 0xf0, B: 0xe8, A: 0xff},
			cardBg:     color.NRGBA{R: 0xfc, G: 0xfb, B: 0xf8, A: 0xff},
			cardBorder: color.NRGBA{R: 0xe5, G: 0xe0, B: 0xd5, A: 0xff},
			ink:        color.NRGBA{R: 0x1f, G: 0x23, B: 0x28, A: 0xff},
			muted:      color.NRGBA{R: 0x6b, G: 0x72, B: 0x80, A: 0xff},
			quoteBar:   color.NRGBA{R: 0x4f, G: 0x46, B: 0xe5, A: 0xff},
			quoteBg:    color.NRGBA{R: 0xf6, G: 0xf4, B: 0xee, A: 0xff},
			codeBg:     color.NRGBA{R: 0xf4, G: 0xf2, B: 0xec, A: 0xff},
			tableHead:  color.NRGBA{R: 0xf1, G: 0xee, B: 0xe6, A: 0xff},
			rule:       color.NRGBA{R: 0xdc, G: 0xd6, B: 0xc9, A: 0xff},
			accent:     color.NRGBA{R: 0x43, G: 0x38, B: 0xca, A: 0xff},
		}
	}
}

func darkSyntaxHex(hex string) string {
	switch hex {
	case "CF222E":
		return "FF7B72"
	case "0A3069":
		return "A5D6FF"
	case "6E7781":
		return "8B949E"
	case "0550AE":
		return "79C0FF"
	case "8250DF":
		return "D2A8FF"
	case "953800":
		return "FFA657"
	default:
		return hex
	}
}

// RenderShareCard renders Markdown into a curated 2x Retina social share card
// with Paper / Parchment / Studio Dark editorial styling and optional colophon.
func RenderShareCard(source []byte, loadImage func(string) ([]byte, error), opts ShareCardOptions) ([]byte, error) {
	res, err := RenderShareCardResult(source, loadImage, opts)
	if err != nil {
		return nil, err
	}
	return res.PNG, nil
}

// RenderShareCardResult behaves like RenderShareCard and additionally reports
// unclamped/rendered logical heights and whether output was clamped at MaxLogicalHeight.
func RenderShareCardResult(source []byte, loadImage func(string) ([]byte, error), opts ShareCardOptions) (RenderResult, error) {
	fragment, vectors, err := exporthtml.MarkdownFragmentWithVectors(source)
	if err != nil {
		return RenderResult{}, err
	}
	parseCtx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(fragment), parseCtx)
	if err != nil {
		return RenderResult{}, err
	}
	root := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	exporthtml.NormalizePublicationFootnoteBacklinks(root)

	pal := snapshotPalette(opts.Snapshot, shareCardPalette(opts.Theme))
	const (
		shareOuterPad = 36.0
		shareCardPad  = 44.0
	)
	shareContentW, bodySize, lineHeight, err := snapshotGeometry(opts.Snapshot, 660)
	if err != nil {
		return RenderResult{}, err
	}
	shareWidth := shareContentW + 2*shareOuterPad + 2*shareCardPad

	r := &pngRenderer{
		vectors:   vectors,
		loadImage: loadImage,
		images:    make(map[string]image.Image),
		pal:       pal,
		bodySize:  bodySize, bodyLineHeight: lineHeight,
		y: shareOuterPad + shareCardPad,
	}

	r.renderBlocks(root, shareOuterPad+shareCardPad, shareContentW, "", color.NRGBA{}, 0)
	footerExtra := 0.0
	if opts.ShowFooter {
		footerExtra = 42.0
	}
	cardBottom := max(r.y+footerExtra+shareCardPad, shareOuterPad+shareCardPad*2+56)
	unclampedLogicalH := cardBottom + shareOuterPad
	truncated := unclampedLogicalH > MaxLogicalHeight
	totalLogicalH := min(unclampedLogicalH, MaxLogicalHeight)

	pxW := int(math.Ceil(shareWidth * pngScale))
	pxH := min(maxPNGHeight, max(160, int(math.Ceil(totalLogicalH*pngScale))))
	img := image.NewNRGBA(image.Rect(0, 0, pxW, pxH))
	fillSolid(img, pal.backdrop)

	cardX := shareOuterPad * pngScale
	cardY := shareOuterPad * pngScale
	cardW := (shareWidth - 2*shareOuterPad) * pngScale
	cardH := float64(pxH) - 2*shareOuterPad*pngScale
	vectorrender.FillRoundedRect(img, cardX-1, cardY-1, cardW+2, cardH+2, 18*pngScale, pal.cardBorder)
	vectorrender.FillRoundedRect(img, cardX, cardY, cardW, cardH, 17*pngScale, pal.cardBg)
	// Subtle editorial top accent bar inside card
	vectorrender.FillRoundedRect(img, (shareOuterPad+shareCardPad)*pngScale, (shareOuterPad+20)*pngScale, 36*pngScale, 3*pngScale, 1.5*pngScale, pal.quoteBar)

	r.img = img
	r.y = shareOuterPad + shareCardPad
	r.renderBlocks(root, shareOuterPad+shareCardPad, shareContentW, "", color.NRGBA{}, 0)

	if opts.ShowFooter {
		footerY := (float64(pxH)/pngScale - shareOuterPad - 24)
		r.fillRect(shareOuterPad+shareCardPad, footerY-16, shareContentW, 1, pal.rule)
		colophon := fmt.Sprintf("墨栈 MarkStack  ·  %d 字", countShareCharacters(source))
		if t := strings.TrimSpace(opts.Title); t != "" {
			colophon = t + "  ·  " + colophon
		}
		r.drawText(shareOuterPad+shareCardPad, footerY, 11.5, pal.muted, colophon)
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return RenderResult{}, err
	}
	if out.Len() > maxOutput {
		return RenderResult{}, ErrTooLarge
	}
	return RenderResult{
		PNG:            out.Bytes(),
		LogicalHeight:  unclampedLogicalH,
		RenderedHeight: totalLogicalH,
		Truncated:      truncated,
	}, nil
}

func countShareCharacters(source []byte) int {
	n := 0
	for _, ch := range string(source) {
		if unicode.IsLetter(ch) || unicode.IsNumber(ch) {
			n++
		}
	}
	return n
}

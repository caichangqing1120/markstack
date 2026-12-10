package exportpng

import (
	"errors"
	"image/color"
	"math"

	"markstack/internal/exporthtml"
)

type Options struct{ Theme *exporthtml.ThemeSnapshot }

func snapshotPalette(snapshot *exporthtml.ThemeSnapshot, fallback cardPalette) cardPalette {
	if snapshot == nil {
		return fallback
	}
	rgb := func(value uint32) color.NRGBA {
		return color.NRGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: 255}
	}
	paper := rgb(snapshot.Paper)
	return cardPalette{backdrop: paper, cardBg: paper, cardBorder: rgb(snapshot.Rule), ink: rgb(snapshot.Text), muted: rgb(snapshot.Muted), quoteBar: rgb(snapshot.QuoteBar), quoteBg: rgb(snapshot.Quote), codeBg: rgb(snapshot.Code), tableHead: rgb(snapshot.TableHead), rule: rgb(snapshot.Rule), accent: rgb(snapshot.Accent), dark: 0.2126*float64(paper.R)+0.7152*float64(paper.G)+0.0722*float64(paper.B) < 128}
}

// The snapshot crosses an allocation boundary, so invalid geometry is rejected
// before creating a potentially unbounded PNG surface. Zero fields keep the
// format's established geometry and typography defaults.
func snapshotGeometry(snapshot *exporthtml.ThemeSnapshot, defaultWidth float64) (width, bodySize, lineHeight float64, err error) {
	width, bodySize, lineHeight = defaultWidth, 14.5, 23
	if snapshot == nil {
		return
	}
	for _, value := range []float64{snapshot.ColumnWidth, snapshot.BodySize, snapshot.LineHeight} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, 0, 0, errors.New("invalid PNG export dimensions")
		}
	}
	if snapshot.ColumnWidth != 0 {
		if snapshot.ColumnWidth < 160 || snapshot.ColumnWidth > 1920 {
			return 0, 0, 0, ErrTooLarge
		}
		width = snapshot.ColumnWidth
	}
	if snapshot.BodySize != 0 {
		if snapshot.BodySize < 8 || snapshot.BodySize > 72 {
			return 0, 0, 0, errors.New("invalid PNG export font size")
		}
		bodySize = snapshot.BodySize
	}
	if snapshot.LineHeight != 0 {
		if snapshot.LineHeight < 1 || snapshot.LineHeight > 3 {
			return 0, 0, 0, errors.New("invalid PNG export line height")
		}
		lineHeight = bodySize * snapshot.LineHeight
	} else if snapshot.BodySize != 0 {
		lineHeight = bodySize * 23 / 14.5
	}
	return
}

package markdownview

import (
	"math"
	"unicode"

	"github.com/vivaui/viva/markdown"
)

func HeadingMetrics(level int, night bool) (size, lineHeight, readerScale float32) {
	if night {
		switch level {
		case 1:
			return 40, 44, 1.4
		case 2:
			return 26.08, 30, 1.25
		case 3:
			return 18.72, 24, 1.1
		case 4:
			return 17.92, 22, 1
		case 5:
			return 15.52, 20, 1
		case 6:
			return 14.88, 16, 1
		}
	}
	switch level {
	case 1:
		return 36, 43, 1.4
	case 2:
		return 28, 34, 1.25
	case 3:
		return 24, 34, 1.1
	case 4:
		return 20, 28, 1
	case 5, 6:
		return 16, 22, 1
	default:
		return 16, 26, 1
	}
}

func HeadingStyle(level int, night bool, baseSize float32) (size, lineHeight, readerScale float32) {
	size, lineHeight, readerScale = HeadingMetrics(level, night)
	scale := baseSize / 16
	return size / readerScale * scale, lineHeight / readerScale * scale, readerScale
}

func HeadingGeometry(level int, night bool, baseSize float32) (size, lineHeight float32) {
	size, lineHeight, readerScale := HeadingStyle(level, night, baseSize)
	return size * readerScale, float32(int(lineHeight*readerScale + 0.5))
}

func ListInset(block *markdown.Block, baseSize, width float32) (native, extra float32) {
	switch {
	case block.Kind == markdown.Item:
		native = 24 + float32(block.Level)*20
	case block.Kind == markdown.Paragraph && block.Level > 0:
		native = 24 + float32(block.Level-1)*20
	}
	available := max(0, width-float32(block.Quote*14)-max(2*baseSize, width/3))
	return native, min(native*baseSize/16, available) - native
}

func EstimateBlockHeight(document *markdown.Document, block *markdown.Block, sizePx, lineHeight, codeHeaderHeight float32, width float32, night bool) float32 {
	lineH := max(18, lineHeight)
	if block.Kind == markdown.Heading {
		_, headingLH := HeadingGeometry(block.Level, night, sizePx)
		h := headingLH
		if !night && block.Level <= 2 {
			h += 6
		}
		return h
	}
	if block.Kind == markdown.Table {
		rows := max(2, len(document.Cells(block))/max(1, block.Columns))
		return float32(rows) * max(28, lineH+10)
	}
	avail := max(120, width)
	if block.Kind == markdown.Item {
		avail -= 24 + float32(block.Level)*20
	}
	avail = max(80, avail-float32(block.Quote*14))
	size := max(1, sizePx)
	lines := 0
	curW := float32(0)
	for _, r := range block.Text {
		if r == '\n' {
			lines += max(1, int(math.Ceil(float64(curW/avail))))
			curW = 0
			continue
		}
		if r == '\r' {
			continue
		}
		if r >= 0x1100 && (unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana) ||
			(r >= 0x3000 && r <= 0x303f) || (r >= 0xff00 && r <= 0xffef)) {
			curW += size
		} else {
			curW += size * 0.55
		}
	}
	lines += max(1, int(math.Ceil(float64(curW/avail))))
	h := float32(lines) * lineH
	if block.Kind == markdown.Code {
		h += codeHeaderHeight + 16
	}
	return h
}

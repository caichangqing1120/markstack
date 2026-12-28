package main

import (
	"strconv"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type listStyle string

const (
	listStyleDisc         listStyle = "disc"
	listStyleCircle       listStyle = "circle"
	listStyleSquare       listStyle = "square"
	listStyleDiamond      listStyle = "diamond"
	listStyleStar         listStyle = "star"
	listStyleDash         listStyle = "dash"
	listStyleTriangle     listStyle = "triangle"
	listStyleCheck        listStyle = "check"
	listStyleOrderedDot   listStyle = "ordered-dot"
	listStyleOrderedParen listStyle = "ordered-paren"
	listStyleLowerDot     listStyle = "lower-dot"
	listStyleLowerParen   listStyle = "lower-paren"
	listStyleUpperDot     listStyle = "upper-dot"
	listStyleUpperParen   listStyle = "upper-paren"
	listStyleChinese      listStyle = "chinese"
	listStyleChineseParen listStyle = "chinese-paren"
)

func unorderedMarker(style listStyle, depth int) string {
	switch style {
	case listStyleCircle:
		return "◦"
	case listStyleSquare:
		return "▪"
	case listStyleDiamond:
		return "◆"
	case listStyleStar:
		return "✦"
	case listStyleDash:
		return "—"
	case listStyleTriangle:
		if depth%2 == 1 {
			return "▹"
		}
		return "▸"
	case listStyleCheck:
		return "✓"
	default:
		if depth%2 == 1 {
			return "◦"
		}
		return "•"
	}
}

func orderedMarker(style listStyle, number, depth int) string {
	if number < 1 {
		number = 1
	}
	suffix := "."
	if style == listStyleOrderedParen || style == listStyleLowerParen || style == listStyleUpperParen {
		suffix = ")"
	}
	switch style {
	case listStyleLowerDot, listStyleLowerParen:
		return string(rune('a'+(number-1)%26)) + suffix
	case listStyleUpperDot, listStyleUpperParen:
		return string(rune('A'+(number-1)%26)) + suffix
	case listStyleChinese:
		return strconv.Itoa(number) + "、"
	case listStyleChineseParen:
		return strconv.Itoa(number) + ")"
	default:
		return strconv.Itoa(number) + suffix
	}
}

func listMarkerStyle(state *model, ordered bool) listStyle {
	if ordered {
		if state.preferences.OrderedListStyle != "" {
			return listStyle(state.preferences.OrderedListStyle)
		}
		return listStyleOrderedDot
	}
	if state.preferences.UnorderedListStyle != "" {
		return listStyle(state.preferences.UnorderedListStyle)
	}
	return listStyleDisc
}

func paintListMarker(canvas *gfx.Canvas, marker string, textX, y, size, lineHeight float32, color gfx.Color, face gfx.FontFace) {
	style := gfx.TextStyle{Size: size, Color: color, Face: face}
	width := canvas.TextWidthStyle(marker, style)
	canvas.Label(marker, ui.Rect{X: textX - 6 - width, Y: y, Width: width + 2, Height: lineHeight}, style)
}

func paintMarkdownListMarkerWithStyles(canvas *gfx.Canvas, number, depth int, unordered, ordered listStyle, textX, y, size, lineHeight float32, color gfx.Color, face gfx.FontFace) {
	marker := unorderedMarker(unordered, depth)
	if number > 0 {
		marker = orderedMarker(ordered, number, depth)
	}
	paintListMarker(canvas, marker, textX, y, size, lineHeight, color, face)
}

// Package liststyle describes local list presentation without embedding
// display glyphs or editor-specific metadata in Markdown.
package liststyle

import (
	"strconv"
	"strings"
)

const (
	Decimal = "ordered-dot"
	Disc    = "disc"
)

type Template struct{ ID, ZH, EN string }

var numbers = [...]Template{
	{Decimal, "多级编号", "Outline"},
	{"chinese", "中文提纲", "Chinese"},
	{"chinese-paren", "中文括号", "Chinese ( )"},
	{"ordered-alpha", "数字字母", "Number + a"},
	{"ordered-paren", "半括号", "Parenthesis"},
	{"upper-dot", "字母提纲", "Letters"},
	{"ordered-padded", "两位数字", "Two digits"},
	{"ordered-points", "编号要点", "Steps + dots"},
}
var bullets = [...]Template{
	{Disc, "圆点", "Circles"}, {"triangle", "三角", "Triangles"}, {"diamond", "菱形", "Diamonds"}, {"star", "星标", "Stars"},
	{"dash", "短横", "Dashes"}, {"pin", "图钉", "Pins"}, {"rocket", "启程", "Launch"}, {"idea", "灵感", "Ideas"},
}

func Gallery(ordered bool) [8]Template {
	if ordered {
		return numbers
	}
	return bullets
}
func (card Template) Example() [4]string {
	return [4]string{Marker(card.ID, 1), Marker(card.ID, 1, 1), Marker(card.ID, 1, 2), Marker(card.ID, 2)}
}
func Valid(id string, ordered bool) bool {
	if id == "" {
		return true
	}
	for _, c := range Gallery(ordered) {
		if c.ID == id {
			return true
		}
	}
	// Users who chose a flat style in an earlier release keep it.
	switch id {
	case "circle", "check", "square":
		return !ordered
	case "lower-dot", "lower-paren", "upper-paren":
		return ordered
	}
	return false
}
func Default(ordered bool, id string) string {
	if id != "" && Valid(id, ordered) {
		return id
	}
	if ordered {
		return Decimal
	}
	return Disc
}

var shapes = map[string][3]string{
	Disc: {"•", "◦", "▪"}, "triangle": {"▸", "▹", "•"}, "diamond": {"◆", "◇", "▪"}, "star": {"✦", "✧", "·"},
	"dash": {"—", "–", "·"}, "pin": {"📌", "💬", "·"}, "rocket": {"🚀", "✈️", "·"}, "idea": {"💡", "✦", "◦"},
	"circle": {"◦", "◦", "◦"}, "square": {"▪", "▪", "▪"}, "check": {"✓", "✓", "✓"},
}

func letters(n int, first byte) string {
	if n <= 0 {
		return "0"
	}
	var b [16]byte
	at := len(b)
	for n > 0 {
		n--
		at--
		b[at] = first + byte(n%26)
		n /= 26
	}
	return string(b[at:])
}

func chinese(n int) string {
	if n < 0 || n >= 10000 {
		return strconv.Itoa(n)
	}
	if n == 0 {
		return "零"
	}
	digits := [...]string{"零", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
	var b strings.Builder
	zero := false
	divisor := 1000
	for _, unit := range [...]string{"千", "百", "十", ""} {
		d := n / divisor % 10
		divisor /= 10
		if d == 0 {
			zero = b.Len() > 0
			continue
		}
		if zero {
			b.WriteString(digits[0])
			zero = false
		}
		if !(unit == "十" && d == 1 && b.Len() == 0) {
			b.WriteString(digits[d])
		}
		b.WriteString(unit)
	}
	return b.String()
}
func circled(n int) string {
	if n >= 1 && n <= 20 {
		return string(rune('①' + n - 1))
	}
	return "(" + strconv.Itoa(n) + ")"
}

// Marker accepts the complete counter path. Each component is the semantic
// position among siblings, independent of repeated Markdown "1." prefixes.
func Marker(id string, path ...int) string {
	if len(path) == 0 {
		return ""
	}
	depth := len(path) - 1
	if set, ok := shapes[id]; ok {
		return set[depth%len(set)]
	}
	n := path[depth]
	s := strconv.Itoa(n)
	switch id {
	case "chinese", "chinese-paren":
		if id == "chinese-paren" {
			depth = 1 + depth%4
		}
		switch depth % 5 {
		case 0:
			return chinese(n) + "、"
		case 1:
			return "（" + chinese(n) + "）"
		case 2:
			return s + "."
		case 3:
			return "（" + s + "）"
		default:
			return circled(n)
		}
	case "ordered-alpha":
		if depth%3 == 1 {
			return letters(n, 'a') + "."
		}
		if depth%3 == 2 {
			return circled(n)
		}
	case "ordered-paren":
		switch depth % 3 {
		case 0:
			return s + ")"
		case 1:
			return letters(n, 'a') + ")"
		default:
			return "(" + s + ")"
		}
	case "upper-dot", "ordered-padded":
		switch depth % 3 {
		case 0:
			if id == "upper-dot" {
				return letters(n, 'A') + "."
			}
			if n < 10 {
				return "0" + s + "."
			}
		case 1:
			return letters(n, 'a') + "."
		case 2:
			return s + ")"
		}
	case "ordered-points":
		if depth%2 == 1 {
			return "○"
		}
		if depth > 0 {
			return "▪"
		}
	case "upper-paren":
		return letters(n, 'A') + ")"
	case "lower-dot":
		return letters(n, 'a') + "."
	case "lower-paren":
		return letters(n, 'a') + ")"
	case Decimal:
		if depth > 0 {
			var b strings.Builder
			for i, v := range path {
				if i > 0 {
					b.WriteByte('.')
				}
				b.WriteString(strconv.Itoa(v))
			}
			return b.String()
		}
	}
	return s + "."
}

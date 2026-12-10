package diagramrender

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"markstack/internal/vectorrender"
)

func chartLabel(value string) (string, bool) {
	value, ok := labelValue(value)
	return singleLineLabel(value), ok && value != ""
}

func chartWord(value string) (word, rest string, ok bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", "", false
	}
	if value[0] == '"' {
		quoted, err := strconv.QuotedPrefix(value)
		if err != nil {
			return "", "", false
		}
		word, err = strconv.Unquote(quoted)
		return word, strings.TrimSpace(value[len(quoted):]), err == nil && vectorrender.ValidLabel(word) && word != ""
	}
	end := strings.IndexFunc(value, unicode.IsSpace)
	if end < 0 {
		end = len(value)
	}
	word = value[:end]
	return word, strings.TrimSpace(value[end:]), vectorrender.ValidLabel(word) && word != ""
}

func chartList(value string) ([]string, bool) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
		return nil, false
	}
	value = strings.TrimSpace(value[1 : len(value)-1])
	var values []string
	for value != "" {
		var item string
		if value[0] == '"' {
			quoted, err := strconv.QuotedPrefix(value)
			if err != nil {
				return nil, false
			}
			item, err = strconv.Unquote(quoted)
			if err != nil {
				return nil, false
			}
			value = strings.TrimSpace(value[len(quoted):])
			if value != "" && value[0] != ',' {
				return nil, false
			}
		} else {
			var comma bool
			item, value, comma = strings.Cut(value, ",")
			item = strings.TrimSpace(item)
			if strings.ContainsAny(item, "[]\"") {
				return nil, false
			}
			if comma {
				value = "," + value
			}
		}
		if !vectorrender.ValidLabel(item) || item == "" || len(values) >= maxNodes {
			return nil, false
		}
		values = append(values, item)
		if strings.HasPrefix(value, ",") {
			value = strings.TrimSpace(value[1:])
			if value == "" {
				return nil, false
			}
		}
	}
	return values, len(values) != 0
}

func chartNumber(value string) (float64, bool) {
	number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
}

func chartLabelOp(value string, x, y, size float64, measure vectorrender.Measure) vectorrender.Op {
	return vectorrender.Op{Kind: vectorrender.Text, At: point{X: x, Y: y}, Text: value, Width: measure(value, size), Size: size, AlignLeft: true}
}

func chartCircle(x, y, radius float64, fill string) vectorrender.Op {
	op := vectorrender.Op{Kind: vectorrender.Polygon, Size: 1, Fill: fill}
	for i := range 24 {
		angle := float64(i) * math.Pi / 12
		op.Points = append(op.Points, point{X: x + radius*math.Cos(angle), Y: y + radius*math.Sin(angle)})
	}
	return op
}

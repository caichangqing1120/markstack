package markdownedit

import (
	"github.com/yuin/goldmark/util"
	"strings"
	"unicode/utf8"
)

// CellText encodes the cell's literal editing surface. Newlines and pipes are
// structural in GFM tables; never write them directly into a row.
func CellText(value string) string {
	value = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n").Replace(value)
	var b strings.Builder
	for i, r := range value {
		switch {
		case r == '\n':
			b.WriteString("<br>")
		case r == ' ' && (i == 0 || i == len(value)-1):
			b.WriteString("&#32;")
		case r == '\t':
			b.WriteString("&#9;")
		case r == '\\':
			b.WriteString("&#92;")
		case r == '&':
			b.WriteString("&amp;")
		case r == '(':
			b.WriteString("&#40;")
		case r == ')':
			b.WriteString("&#41;")
		case r == '[':
			b.WriteString("&#91;")
		case r == ']':
			b.WriteString("&#93;")
		case r >= 33 && r <= 126 && strings.ContainsRune("\\|`*_{}<>#+-.!~=$^:", r):
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// cellUnit keeps source and visible offsets paired, including entities and br.
func cellUnit(raw string) (int, string) {
	if strings.HasPrefix(raw, "<br>") {
		return 4, "\n"
	}
	if strings.HasPrefix(raw, "<br/>") {
		return 5, "\n"
	}
	if strings.HasPrefix(raw, "<br />") {
		return 6, "\n"
	}
	if len(raw) > 1 && raw[0] == '\\' && raw[1] >= 33 && raw[1] <= 126 && !((raw[1] >= 'a' && raw[1] <= 'z') || (raw[1] >= 'A' && raw[1] <= 'Z') || (raw[1] >= '0' && raw[1] <= '9')) {
		return 2, raw[1:2]
	}
	if strings.HasPrefix(raw, "&") {
		if end := strings.IndexByte(raw, ';'); end > 0 && end < 40 {
			s := raw[:end+1]
			if strings.HasPrefix(s, "&#") {
				if v := string(util.ResolveNumericReferences([]byte(s))); v != s {
					return len(s), v
				}
			} else if entity, ok := util.LookUpHTML5EntityByName(s[1 : len(s)-1]); ok {
				return len(s), string(entity.Characters)
			}
		}
	}
	_, n := utf8.DecodeRuneInString(raw)
	return n, raw[:n]
}
func decodeCell(raw string) string {
	if !strings.ContainsAny(raw, "\\&<") {
		return raw
	}
	var b strings.Builder
	for len(raw) > 0 {
		n, s := cellUnit(raw)
		b.WriteString(s)
		raw = raw[n:]
	}
	return b.String()
}
func CellSourceOffset(source string, cell Cell, visible int) int {
	if cell.inline != nil {
		units := cell.inline.units
		for _, u := range units {
			if visible <= u.visibleStart {
				return u.start
			}
			if visible <= u.visibleEnd {
				return u.end
			}
		}
		return units[len(units)-1].end
	}
	raw := source[cell.Start:cell.End]
	offset, pos := 0, 0
	for offset < len(raw) && pos < visible {
		n, s := cellUnit(raw[offset:])
		if pos+len(s) > visible {
			break
		}
		offset += n
		pos += len(s)
	}
	return cell.Start + offset
}

// CellEditRange keeps caret affinity, but a replacement starts inside its first
// selected unit rather than before the preceding unit's closing inline marker.
func CellEditRange(source string, cell Cell, start, end int) (from, to int, code bool) {
	from, to = CellSourceOffset(source, cell, start), CellSourceOffset(source, cell, end)
	code = CellCodeAt(cell, start)
	if cell.inline != nil && start < end {
		for _, unit := range cell.inline.units {
			if start >= unit.visibleStart && start < unit.visibleEnd {
				from, code = unit.start, unit.code
				break
			}
		}
	}
	return
}

func CellVisibleOffset(source string, cell Cell, at int) int {
	if cell.inline != nil {
		units := cell.inline.units
		for _, u := range units {
			if at <= u.start {
				return u.visibleStart
			}
			if at < u.end {
				return u.visibleStart
			}
			if at == u.end {
				return u.visibleEnd
			}
		}
		return len(cell.Visible)
	}
	raw := source[cell.Start:cell.End]
	offset, pos := 0, 0
	for offset < len(raw) && cell.Start+offset < at {
		n, s := cellUnit(raw[offset:])
		if cell.Start+offset+n > at {
			break
		}
		offset += n
		pos += len(s)
	}
	return pos
}

package markdownedit

import (
	"html"
	"strings"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/markdownsyntax"
)

func FormatLineStart(source string, offset int) int {
	return strings.LastIndexByte(source[:max(0, min(offset, len(source)))], '\n') + 1
}

type RevealPiece struct {
	Source, View Span
	Marker       bool
}

type InlineReveal struct {
	Value  string
	Pieces []RevealPiece
	Active Span
	Prefix bool
}

func (p *InlineReveal) SourceAt(at int, upstream bool) int {
	previous := 0
	for _, part := range p.Pieces {
		if at < part.View.Start {
			return part.Source.Start
		}
		if at < part.View.End || upstream && at == part.View.End {
			if part.View.End-part.View.Start == part.Source.End-part.Source.Start {
				return part.Source.Start + at - part.View.Start
			}
			if at == part.View.End {
				return part.Source.End
			}
			return part.Source.Start
		}
		previous = part.Source.End
	}
	return previous
}

func (p *InlineReveal) ViewAt(at int) int {
	previous := 0
	for _, part := range p.Pieces {
		if at < part.Source.Start {
			return part.View.Start
		}
		if at <= part.Source.End {
			if part.View.End-part.View.Start == part.Source.End-part.Source.Start {
				return part.View.Start + at - part.Source.Start
			}
			if at == part.Source.End {
				return part.View.End
			}
			return part.View.Start
		}
		previous = part.View.End
	}
	return previous
}

// BuildInlineReveal is a view only projection. Source slices are never changed.
// Opaque/multiline/normalization-sensitive surfaces keep their existing editor.
func BuildInlineReveal(source string, block Block, inlines []InlineSpan, caret int, collapsed ...bool) *InlineReveal {
	if block.IsCard() || block.Kind != Paragraph && block.Kind != Heading && block.Kind != ListItem && block.Kind != Quote {
		return nil
	}
	if block.Start < 0 || block.Start > block.End || block.End > len(source) {
		return nil
	}
	if block.Kind != Paragraph && block.Kind != Quote && strings.ContainsAny(source[block.Start:block.End], "\r\n") {
		return nil
	}
	start := block.Start
	prefix := false
	if block.Kind == Heading {
		line := FormatLineStart(source, block.Start)
		if line == 0 && block.Start >= 3 && strings.HasPrefix(source, "\ufeff") {
			line = 3
		}
		if strings.HasPrefix(strings.TrimLeft(source[line:block.Start], " "), "#") {
			start, prefix = line, true
		}
	}
	if block.Task && block.List != nil {
		if block.List.Start < 0 || block.List.Start > block.Start {
			return nil
		}
		start, prefix = block.List.Start, true
	}
	var active Span
	for _, in := range inlines {
		if in.Span.Start < start || in.Span.End > block.End {
			continue
		}
		if in.MarkerOpen.End > block.End || in.MarkerClose.End > block.End || in.Kind == "image" {
			return nil
		}
		if caret >= in.Span.Start && caret < in.Span.End && (active.End == 0 || in.Span.End-in.Span.Start < active.End-active.Start) {
			active = in.Span
		}
	}
	if !prefix && active.End == 0 && (len(collapsed) == 0 || !collapsed[0]) {
		return nil
	}
	p := &InlineReveal{Prefix: prefix, Active: active}
	var value strings.Builder
	for at := start; at < block.End; {
		hidden, marker, literal := false, at < block.Start, false
		end := at
		for _, in := range inlines {
			if in.Span.Start < start || in.Span.End > block.End {
				continue
			}
			if in.Kind == "code" || in.Kind == "math" {
				literal = literal || at >= in.Content.Start && at < in.Content.End
			}
			for _, span := range []Span{in.MarkerOpen, in.MarkerClose} {
				if at >= span.Start && at < span.End {
					end = span.End
					if in.Span == active {
						marker = true
					} else {
						hidden = true
					}
				}
			}
		}
		if hidden {
			at = end
			continue
		}
		raw := ""
		if marker && end > at {
			raw = source[at:end]
		} else if n := markdownsyntax.InlineBreakWidth(source[at:block.End]); !literal && n > 0 && !block.HasRawInlineHTML {
			end = at + n
			raw = "\n"
		} else if !literal && (source[at] == '\r' || source[at] == '\n') && (block.Kind == Paragraph || block.Kind == Quote) {
			end = at
			if source[end] == '\r' {
				end++
			}
			if end < block.End && source[end] == '\n' {
				end++
			}
			if block.Kind == Quote {
				for end < block.End && (source[end] == ' ' || source[end] == '\t') {
					end++
				}
				if end < block.End && source[end] == '>' {
					end++
					if end < block.End && (source[end] == ' ' || source[end] == '\t') {
						end++
					}
				}
			}
			raw = "\n"
		} else {
			_, n := utf8.DecodeRuneInString(source[at:block.End])
			end = at + n
			raw = source[at:end]
			if !literal && source[at] == '\\' && end < block.End && strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", rune(source[end])) {
				end++
				raw = source[at+1 : end]
			}
			if !literal && source[at] == '&' {
				if n := strings.IndexByte(source[at:block.End], ';'); n >= 0 && n < 32 {
					entity := source[at : at+n+1]
					if decoded := html.UnescapeString(entity); decoded != entity {
						raw = decoded
						end = at + n + 1
					}
				}
			}
		}
		v := value.Len()
		value.WriteString(raw)
		p.Pieces = append(p.Pieces, RevealPiece{Source: Span{Start: at, End: end}, View: Span{Start: v, End: value.Len()}, Marker: marker})
		at = end
	}
	p.Value = value.String()
	return p
}

func PrefixRevealSafe(source string, b Block) bool {
	if b.Kind != Heading && !(b.Kind == ListItem && b.Task) {
		return false
	}
	if b.Start < 0 || b.End > len(source) || b.Start > b.End || source[b.Start:b.End] != b.Visible || strings.ContainsAny(b.Visible, "\r\n") {
		return false
	}
	if b.Kind == Heading {
		start := FormatLineStart(source, b.Start)
		if start == 0 && b.Start >= 3 && strings.HasPrefix(source, "\ufeff") {
			start = 3
		}
		return strings.HasPrefix(strings.TrimLeft(source[start:b.Start], " "), "#")
	}
	return b.List != nil
}

// Selection maps a directed pair of visible byte offsets back to the original document.
func (p *InlineReveal) Selection(a, b int) editing.Selection {
	x, y := p.SourceAt(min(a, b), false), p.SourceAt(max(a, b), true)
	if a == b {
		y = x
	}
	if a > b {
		x, y = y, x
	}
	return editing.TextSelection(x, y)
}

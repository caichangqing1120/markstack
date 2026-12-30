package markdownview

import (
	"github.com/vivaui/viva/markdown"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownsyntax"
)

// MarkerText maps the visible editor to revealed inline markup. IME
// replacement runs are projected without changing the committed source.
type MarkerText struct {
	Projection *markdownedit.InlineReveal
	Locator    *markdownedit.Locator
	Inlines    []markdownedit.InlineSpan
	Owner      int
	Base       string
	Value      string
	Spans      []markdown.Span
	Extended   []uint8
	Markers    []markdownedit.Span
	// During IME only the replacement's display bytes move. The source
	// projection, active inline and prefix remain frozen.
	inputFrom, inputTo, inputDelta int
	viewFrom, viewTo, viewDelta    int
}

func (v *MarkerText) baseView(at int, upstream bool) int {
	source := v.Locator.VisibleToSource(v.Owner, at)
	if upstream {
		source = v.Locator.VisibleToSourceUpstream(v.Owner, at)
	}
	return v.Projection.ViewAt(source)
}

func (v *MarkerText) ViewAt(at int, upstream bool) int {
	if v.inputDelta != 0 || v.inputFrom != v.inputTo {
		if at > v.inputFrom && at < v.inputTo+v.inputDelta {
			return v.viewFrom + at - v.inputFrom
		}
		if at >= v.inputTo+v.inputDelta {
			return v.baseView(at-v.inputDelta, upstream) + v.viewDelta
		}
	}
	return v.baseView(at, upstream)
}

func (v *MarkerText) InputAt(at int) int {
	if v.inputDelta != 0 || v.inputFrom != v.inputTo {
		if at > v.viewFrom && at < v.viewTo+v.viewDelta {
			return v.inputFrom + at - v.viewFrom
		}
		if at >= v.viewTo+v.viewDelta {
			return v.Locator.SourceToVisible(v.Owner, v.Projection.SourceAt(at-v.viewDelta, false)) + v.inputDelta
		}
	}
	return v.Locator.SourceToVisible(v.Owner, v.Projection.SourceAt(at, false))
}

func (v *MarkerText) Prepare(input string, heading bool) {
	p := v.Projection
	v.Value = p.Value
	v.inputFrom, v.inputTo, v.inputDelta, v.viewFrom, v.viewTo, v.viewDelta = 0, 0, 0, 0, 0, 0
	if input != v.Base {
		if edits := command.Diff([]byte(v.Base), []byte(input)); len(edits) == 1 {
			d := edits[0]
			v.inputFrom, v.inputTo, v.inputDelta = d.Start, d.End, len(d.Text)-(d.End-d.Start)
			v.viewFrom, v.viewTo = v.baseView(d.Start, false), v.baseView(d.End, true)
			if d.Start == d.End {
				v.viewTo = v.viewFrom
			}
			v.viewDelta = len(d.Text) - (v.viewTo - v.viewFrom)
			v.Value = p.Value[:v.viewFrom] + d.Text + p.Value[v.viewTo:]
		}
	}
	v.Spans, v.Markers, v.Extended = v.Spans[:0], v.Markers[:0], v.Extended[:0]
	// Group adjacent pieces before shaping; each content run keeps its style.
	lastMarker := false
	appendSpan := func(value string, style markdown.Style, link string, extended uint8, marker bool) {
		if value == "" {
			return
		}
		if n := len(v.Spans); n > 0 && lastMarker == marker && v.Spans[n-1].Style == style && v.Spans[n-1].Link == link && v.Extended[n-1] == extended {
			v.Spans[n-1].Text += value
			return
		}
		v.Spans = append(v.Spans, markdown.Span{Text: value, Style: style, Link: link})
		v.Extended = append(v.Extended, extended)
		lastMarker = marker
	}
	inserted := false
	for _, piece := range p.Pieces {
		style := markdown.Style(0)
		if heading {
			style |= markdown.Bold
		}
		link := ""
		extended := uint8(0)
		if !piece.Marker {
			for _, in := range v.Inlines {
				if piece.Source.Start < in.Content.Start || piece.Source.End > in.Content.End {
					continue
				}
				switch in.Kind {
				case "strong":
					style |= markdown.Bold
				case "emphasis":
					style |= markdown.Italic
				case "strike":
					style |= markdown.Strike
				case "code":
					style |= markdown.Mono
				case "link":
					link = "marker-view-link" // paint uses the theme's link token; no new hit target
				case "highlight":
					extended |= 1 << markdownsyntax.Highlight
				case "underline":
					extended |= 1 << markdownsyntax.Underline
				case "subscript":
					extended |= 1 << markdownsyntax.Subscript
				case "superscript":
					extended |= 1 << markdownsyntax.Superscript
				case "keyboard":
					extended |= 1 << markdownsyntax.Keyboard
				case "colorspan":
					extended |= 1 << markdownsyntax.ColorSpan
				}
			}
		}
		from, to := piece.View.Start, piece.View.End
		if input != v.Base && !inserted && (from >= v.viewFrom || to > v.viewFrom) {
			insertStyle, insertLink, insertExtended := style, link, extended
			if n := len(v.Spans); piece.Marker && n > 0 && !lastMarker {
				insertStyle, insertLink, insertExtended = v.Spans[n-1].Style, v.Spans[n-1].Link, v.Extended[n-1]
			}
			appendSpan(input[v.inputFrom:v.inputTo+v.inputDelta], insertStyle, insertLink, insertExtended, false)
			inserted = true
		}
		if input != v.Base && to > v.viewFrom && from < v.viewTo {
			continue
		}
		if piece.Marker {
			if input != v.Base && from >= v.viewTo {
				from += v.viewDelta
				to += v.viewDelta
			}
			v.Markers = append(v.Markers, markdownedit.Span{Start: from, End: to})
		}
		appendSpan(p.Value[piece.View.Start:piece.View.End], style, link, extended, piece.Marker)
	}
	if input != v.Base && !inserted {
		appendSpan(input[v.inputFrom:v.inputTo+v.inputDelta], 0, "", 0, false)
	}
}

func (v *MarkerText) IsMarker(at int) bool {
	for _, m := range v.Markers {
		if at >= m.Start && at < m.End {
			return true
		}
	}
	return false
}

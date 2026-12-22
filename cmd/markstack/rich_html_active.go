package main

import (
	"sort"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/richedit"
	htmlcommand "markstack/internal/richedit/command"
)

// htmlStyleRun uses block-visible bytes; markup never enters the input editor.
type htmlStyleRun struct {
	start, end int
	leaf       richedit.Leaf
}

func htmlStyleRuns(block richedit.Block, value string) []htmlStyleRun {
	var original []htmlStyleRun
	at := 0
	for _, leaf := range block.Leaves {
		original = append(original, htmlStyleRun{at, at + len(leaf.Visible), leaf})
		at += len(leaf.Visible)
	}
	diff := htmlcommand.Diff([]byte(block.Visible), []byte(value))
	if len(diff) == 0 {
		return original
	}
	p := diff[0]
	delta := len(p.Text) - (p.End - p.Start)
	owner := -1
	for i, r := range original {
		if r.leaf.ImageSource == "" && r.start <= p.Start && (p.Start < r.end || p.Start == p.End && p.Start == r.end) {
			owner = i
			break
		}
	}
	if owner < 0 && len(original) > 0 {
		owner = len(original) - 1
	}
	var runs []htmlStyleRun
	for i, r := range original {
		if r.start < p.Start {
			end := min(r.end, p.Start)
			if end > r.start {
				runs = append(runs, htmlStyleRun{r.start, end, r.leaf})
			}
		}
		if i == owner && len(p.Text) > 0 {
			runs = append(runs, htmlStyleRun{p.Start, p.Start + len(p.Text), r.leaf})
		}
		if r.end > p.End {
			start := max(r.start, p.End)
			if r.end > start {
				runs = append(runs, htmlStyleRun{start + delta, r.end + delta, r.leaf})
			}
		}
		if r.leaf.ImageSource != "" && r.start == r.end {
			pos := r.start
			if pos > p.End {
				pos += delta
			}
			runs = append(runs, htmlStyleRun{pos, pos, r.leaf})
		}
	}
	if len(runs) == 0 {
		runs = append(runs, htmlStyleRun{0, len(value), richedit.Leaf{}})
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].start < runs[j].start })
	return runs
}
func (state *model) paintHTMLActiveBlock(canvas *gfx.Canvas, palette colors, block *richedit.Block, index int, left, top, width, size, lineHeight float32) float32 {
	v := &state.html
	if state.confirmationCompositionFocus() == htmlInputID {
		canvas.PushFocusScope(confirmScope)
		defer canvas.PopFocusScope()
	}
	value := v.input.String()
	x, y := left, top
	v.wrapCanvas = canvas
	for _, run := range htmlStyleRuns(*block, value) {
		l := run.leaf
		style := gfx.TextStyle{Size: size, Color: palette.ink, Italic: l.Italic, Mono: l.Mono, Face: state.bodyFace(), MonoFace: state.codeFace()}
		if l.Mono && state.preferences.CodeSize != 0 {
			style.Size = state.preferences.CodeFontSize()
		}
		if l.Bold || block.Kind == richedit.Heading {
			style.Weight = gfx.WeightSemibold
		}
		if l.SafeLink {
			style.Color = palette.accent
		}
		if l.ImageSource != "" {
			flat := 0
			for i := 0; i < index; i++ {
				flat += len(v.parsed.Blocks[i].Leaves)
			}
			for i, leaf := range block.Leaves {
				if leaf.Start == l.Start {
					flat += i
					break
				}
			}
			r := ui.Rect{X: x, Y: y, Width: 30, Height: lineHeight}
			if bitmap, ok := state.richHTMLBitmap(l.ImageSource); ok && l.SafeAsset {
				scale := min(float32(1), width/float32(bitmap.Width), 260/float32(bitmap.Height))
				r.Width = float32(bitmap.Width) * scale
				r.Height = float32(bitmap.Height) * scale
				canvas.DrawBitmap(bitmap, r)
			} else {
				canvas.Label("▧", r, style)
			}
			canvas.HitWithOptions(htmlImages.At(flat), r, state.local("选择 HTML 图片", "Select HTML image"), gfx.HitOptions{Role: gfx.RoleButton})
			v.segments = append(v.segments, htmlTextSegment{start: run.start, end: run.end, bounds: r, style: style})
			x, y = left, y+r.Height+8
			continue
		}
		content := value[run.start:run.end]
		if content == "" {
			content = " "
		}
		paintRichHTMLRun(canvas, content, style, left, left+width, &x, &y, lineHeight, l.Underline, l.Strike, func(a, z int, bounds ui.Rect) {
			start, end := min(run.start+a, len(value)), min(run.start+z, len(value))
			bounds.Width = max(1, htmlTextAdvance(canvas, value[start:end], style))
			if start == end {
				bounds.Width = max(18, bounds.Width)
			}
			segment := htmlTextSegment{start: start, end: end, bounds: bounds, style: style}
			v.segments = append(v.segments, segment)
			v.leafTargets = append(v.leafTargets, htmlLeafTarget{blockIndex: index, leafIndex: 0, value: value, segment: segment})
			selection := v.input.Selection()
			from, to := max(start, byteOffsetOfRune(value, selection.Start)), min(end, byteOffsetOfRune(value, selection.End))
			if to > from {
				color := palette.accent
				color.Alpha = .25
				for _, span := range canvas.TextSelectionStyle(nil, value[start:end], style, from-start, to-start) {
					canvas.Fill(ui.Rect{X: bounds.X + span.X, Y: bounds.Y, Width: span.Width, Height: lineHeight}, color)
				}
			}
			highlight := func(from, to int, color ui.Color) {
				from = max(start, from)
				to = min(end, to)
				if to > from {
					for _, span := range canvas.TextSelectionStyle(nil, value[start:end], style, from-start, to-start) {
						canvas.Fill(ui.Rect{X: bounds.X + span.X, Y: bounds.Y, Width: span.Width, Height: lineHeight}, color)
					}
				}
			}
			if cross := v.crossSelection; cross != nil && index >= cross.blockIndex && index <= cross.lastBlock {
				a, z := 0, len(value)
				if index == cross.blockIndex {
					a = cross.start
				}
				if index == cross.lastBlock {
					z = cross.end
				}
				color := palette.accent
				color.Alpha = .25
				highlight(a, z, color)
			}
			if state.find.open && state.find.mode == state.mode {
				for i, m := range state.find.visual {
					if m.block == index {
						color := palette.accent
						color.Alpha = .18
						if i == state.find.index {
							color.Alpha = .36
						}
						highlight(m.start, m.end, color)
					}
				}
			}
			if m := v.workspaceMatch; m != nil && m.block == index {
				color := palette.accent
				color.Alpha = .36
				highlight(m.start, m.end, color)
			}
			if marked, composing := v.input.Composition(); composing {
				a, z := max(start, byteOffsetOfRune(value, marked.Start)), min(end, byteOffsetOfRune(value, marked.End))
				if z > a {
					x0 := htmlTextAdvance(canvas, value[start:a], style)
					w := htmlTextAdvance(canvas, value[a:z], style)
					canvas.Fill(ui.Rect{X: bounds.X + x0, Y: bounds.Y + style.Size*1.4, Width: w, Height: 1}, palette.ink)
				}
			}
			canvas.HitWithOptions(htmlInputID, bounds, state.local("编辑 HTML 文本", "Edit HTML text"), gfx.HitOptions{Role: gfx.RoleTextField, Value: value, TextBounds: ui.Rect{X: left, Y: top, Width: width, Height: lineHeight}, TextSize: size, TextFace: state.bodyFace(), TextColor: ui.Color{}, Multiline: true, HideNativeOverlays: true, NavigationKeys: true, Placement: v})
		})
	}
	if len(v.segments) > 0 {
		v.inputRect = v.segments[0].bounds
	}
	if v.placeCaret {
		if offset, ok := v.OffsetAt(v.clickPoint); ok {
			v.input.MoveTo(utf8.RuneCountInString(value[:offset]), false)
		}
		v.placeCaret = false
	}
	if canvas.Focused() == htmlInputID {
		if caret, ok := v.CaretBounds(); ok {
			canvas.Fill(caret, palette.ink)
		}
	}
	return max(lineHeight, y-top+lineHeight)
}

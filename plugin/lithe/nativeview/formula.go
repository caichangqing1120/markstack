package main

import (
	"strings"
	"unicode/utf8"

	"markstack/internal/editorhost/protocol"
	"markstack/internal/markdownedit"
	"markstack/internal/mathrender"
	"markstack/internal/vectorrender"
)

// Offsets refer to the live UTF-8 input. The scene never becomes a source edit.
type formulaToken struct {
	open, a, z, close int
	scene             vectorrender.Scene
}

func isDisplayMath(b protocol.Block) bool {
	if b.Kind != "fenced-code" {
		return false
	}
	s := strings.TrimSpace(strings.TrimPrefix(b.Preview, "\ufeff"))
	return strings.HasPrefix(s, "$$") || strings.HasPrefix(s, "\\[") || strings.HasPrefix(s, "\\begin{")
}

func formulaTokens(b protocol.Block, text string, size float32, measure vectorrender.Measure) []formulaToken {
	if len(text) > 8192 || !utf8.ValidString(text) {
		return nil
	}
	var out []formulaToken
	add := func(a, z, n int) {
		if a < n || z <= a || z > len(text)-n || !utf8.RuneStart(text[a]) || z < len(text) && !utf8.RuneStart(text[z]) {
			return
		}
		scene, err := mathrender.Layout(text[a:z], float64(size), measure)
		if err != nil || len(scene.Ops) == 0 || len(scene.Ops) > 256 || scene.Width > 4096 || scene.Height > 320 {
			return
		}
		out = append(out, formulaToken{a - n, a, z, z + n, scene})
	}
	if isDisplayMath(b) {
		add(0, len(text), 0)
		return out
	}
	for _, style := range liveFormulaStyles(b, text) {
		a, z := style.Start, style.End
		if style.Kind != "math" || a <= 0 || z <= a || z >= len(text) || len(out) >= 32 {
			continue
		}
		if text[a-1] == '$' && text[z] == '$' {
			add(a, z, 1)
		} else if a >= 2 && z <= len(text)-2 && text[a-2:a] == "\\(" && text[z:z+2] == "\\)" {
			add(a, z, 2)
		}
	}
	return out
}

// Use the prior parser spans only for tokens that still match the live text.
// Verify both offsets and the surrounding Markdown syntax before folding. This
// preserves other formulas while typing, including during provisional IME input.
func liveFormulaStyles(b protocol.Block, text string) []protocol.Style {
	if b.Text == text {
		return b.Styles
	}
	if len(text) > 8192 || len(b.Text) > 8192 {
		return nil
	}
	first := 0
	for first < len(b.Text) && first < len(text) && text[first] == b.Text[first] {
		first++
	}
	last := len(b.Text)
	delta := len(text) - len(b.Text)
	for last > first && last+delta > first && text[last+delta-1] == b.Text[last-1] {
		last--
	}
	var live map[protocol.Style]bool
	var styles []protocol.Style
	for _, s := range b.Styles {
		if s.Kind != "math" || s.Start < 1 || s.End <= s.Start || s.End >= len(b.Text) {
			continue
		}
		if s.Start > last {
			s.Start += delta
			s.End += delta
		} else if s.End >= first {
			continue
		}
		if live == nil {
			live = make(map[protocol.Style]bool)
			for _, span := range markdownedit.ParseInlines([]byte(text)) {
				if span.Kind == "math" {
					live[protocol.Style{Start: span.Content.Start, End: span.Content.End, Kind: "math"}] = true
				}
			}
		}
		if live[s] {
			styles = append(styles, s)
		}
	}
	return styles
}

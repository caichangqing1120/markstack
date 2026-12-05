package aiclient

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// StyledToken is a highlighted text segment with an optional 6-digit hex color.
type StyledToken struct {
	Text string
	Hex  string
}

// WrapStyledLine wraps a single logical line of syntax-highlighted tokens to fit
// within maxWidth, preferring word and code-delimiter boundaries over mid-word breaks.
func WrapStyledLine(tokens []StyledToken, maxWidth float32, measure func(string) float32) [][]StyledToken {
	if len(tokens) == 0 {
		return [][]StyledToken{nil}
	}
	if maxWidth <= 0 || measure == nil {
		return [][]StyledToken{tokens}
	}
	atoms := splitStyledAtoms(tokens)
	var out [][]StyledToken
	var cur []StyledToken
	var curW float32

	appendToken := func(tok StyledToken) {
		if tok.Text == "" {
			return
		}
		if n := len(cur); n > 0 && cur[n-1].Hex == tok.Hex {
			cur[n-1].Text += tok.Text
			return
		}
		cur = append(cur, tok)
	}
	flush := func() {
		out = append(out, cur)
		cur = nil
		curW = 0
	}

	for _, atom := range atoms {
		if atom.Text == "" {
			continue
		}
		w := measure(atom.Text)
		if curW+w <= maxWidth {
			appendToken(atom)
			curW += w
			continue
		}
		// Prefer moving the whole atom to the next line rather than cutting mid-word.
		if curW > 0 {
			flush()
			// Trim inter-token spaces when starting a wrapped continuation line.
			trimmed := strings.TrimLeft(atom.Text, " ")
			if trimmed == "" {
				continue
			}
			atom.Text = trimmed
			w = measure(atom.Text)
			if w <= maxWidth {
				appendToken(atom)
				curW = w
				continue
			}
		}
		// Atom itself exceeds maxWidth on an empty line: split gracefully by rune.
		var chunk strings.Builder
		for _, r := range atom.Text {
			rs := string(r)
			rw := measure(rs)
			if curW+rw > maxWidth && (curW > 0 || chunk.Len() > 0) {
				if chunk.Len() > 0 {
					appendToken(StyledToken{Text: chunk.String(), Hex: atom.Hex})
					chunk.Reset()
				}
				flush()
			}
			chunk.WriteRune(r)
			curW += rw
		}
		if chunk.Len() > 0 {
			appendToken(StyledToken{Text: chunk.String(), Hex: atom.Hex})
		}
	}
	if len(cur) > 0 || len(out) == 0 {
		out = append(out, cur)
	}
	return out
}

func splitStyledAtoms(tokens []StyledToken) []StyledToken {
	atoms := make([]StyledToken, 0, len(tokens)*2)
	for _, tok := range tokens {
		if tok.Text == "" {
			continue
		}
		for _, part := range splitCodeTextAtoms(tok.Text) {
			atoms = append(atoms, StyledToken{Text: part, Hex: tok.Hex})
		}
	}
	return atoms
}

func splitCodeTextAtoms(s string) []string {
	var parts []string
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == ' ' || r == '\t' {
			start := i
			i += size
			for i < len(s) {
				nr, ns := utf8.DecodeRuneInString(s[i:])
				if nr != ' ' && nr != '\t' {
					break
				}
				i += ns
			}
			parts = append(parts, s[start:i])
			continue
		}
		if isCodeWordRune(r) {
			start := i
			i += size
			for i < len(s) {
				nr, ns := utf8.DecodeRuneInString(s[i:])
				if !isCodeWordRune(nr) {
					break
				}
				i += ns
			}
			parts = append(parts, s[start:i])
			continue
		}
		// Single punctuation/delimiter rune forms a natural wrap boundary.
		parts = append(parts, s[i:i+size])
		i += size
	}
	return parts
}

func isCodeWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

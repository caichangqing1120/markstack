// Package cjktype implements Chinese line composition rules following W3C
// Requirements for Chinese Text Layout (CLREQ) and GB/T 15834:
// punctuation classification, half-width edge & adjacent compression, and
// kinsoku (避头尾) line-break prohibition with push-out preferred / push-in fallback.
package cjktype

// PunctClass groups full-width CJK punctuation according to CLREQ adjustment tables.
type PunctClass uint8

const (
	PunctNone        PunctClass = iota
	PunctOpen                   // 开始类：「『（《〈【〔〖“‘
	PunctClose                  // 结束类：」』）》〉】〕〗”’
	PunctFullStop               // 句号类：。．
	PunctComma                  // 逗号/顿号类：，、
	PunctColon                  // 冒号/分号类：：；
	PunctExcl                   // 叹号/问号类：！？
	PunctMiddle                 // 中点类：·・
	PunctInseparable            // 不可分连字符号：—…
)

// Mode controls how aggressively punctuation widths are compressed.
type Mode string

const (
	ModeAll   Mode = "all"   // Compress both line edges and adjacent punctuation pairs (default)
	ModeEdges Mode = "edges" // Compress line-start opening and line-end closing/stop punctuation only
	ModeOff   Mode = "off"   // Disable punctuation compression (kinsoku still available via ForbiddenBreaks)
)

// Options configures punctuation adjustment behavior.
type Options struct {
	Mode Mode
}

// OptionsForMode normalizes a preference string ("", "all", "edges", "off") into Options.
func OptionsForMode(raw string) Options {
	switch raw {
	case "edges":
		return Options{Mode: ModeEdges}
	case "off":
		return Options{Mode: ModeOff}
	default:
		return Options{Mode: ModeAll}
	}
}

// Classify returns the CLREQ punctuation class of r.
func Classify(r rune) PunctClass {
	switch r {
	case '「', '『', '（', '《', '〈', '【', '〔', '〖', '“', '‘':
		return PunctOpen
	case '」', '』', '）', '》', '〉', '】', '〕', '〗', '”', '’':
		return PunctClose
	case '。', '．':
		return PunctFullStop
	case '，', '、':
		return PunctComma
	case '：', '；':
		return PunctColon
	case '！', '？':
		return PunctExcl
	case '·', '・', '‧':
		return PunctMiddle
	case '—', '…':
		return PunctInseparable
	default:
		return PunctNone
	}
}

// IsLineStartForbidden reports whether r MUST NOT appear at the start of a wrapped line (行首禁则).
func IsLineStartForbidden(r rune) bool {
	switch Classify(r) {
	case PunctClose, PunctFullStop, PunctComma, PunctColon, PunctExcl, PunctMiddle:
		return true
	}
	switch r {
	case '％', '‰', '°', '℃', '々', '～', ',', '.', ';', ':', '!', '?', ')', ']', '}':
		return true
	}
	return false
}

// IsLineEndForbidden reports whether r MUST NOT appear at the end of a wrapped line (行尾禁则).
func IsLineEndForbidden(r rune) bool {
	if Classify(r) == PunctOpen {
		return true
	}
	switch r {
	case '￥', '＄', '¥', '£', '€', '(', '[', '{':
		return true
	}
	return false
}

// IsCJKPunct reports whether r is a compressible full-width CJK punctuation mark.
func IsCJKPunct(r rune) bool {
	c := Classify(r)
	return c != PunctNone && c != PunctInseparable
}

// HasCompressiblePunct reports quickly whether text contains any punctuation eligible for compression.
func HasCompressiblePunct(text string) bool {
	for _, r := range text {
		if IsCJKPunct(r) {
			return true
		}
	}
	return false
}

func isStopClass(c PunctClass) bool {
	return c == PunctFullStop || c == PunctComma || c == PunctColon || c == PunctExcl
}

// Adjust returns the per-rune advance delta in em (negative values indicate compression/squeeze)
// for a single laid-out line of runes. The returned slice has length len(line).
func Adjust(line []rune, opts Options) []float32 {
	n := len(line)
	if n == 0 {
		return nil
	}
	deltas := make([]float32, n)
	mode := opts.Mode
	if mode == "" {
		mode = ModeAll
	}
	if mode == ModeOff {
		return deltas
	}

	// 1. Line edge trimming (行首开始类半宽，行尾结束/点号类半宽).
	if Classify(line[0]) == PunctOpen {
		deltas[0] = -0.5
	}
	lastClass := Classify(line[n-1])
	if lastClass == PunctClose || lastClass == PunctFullStop || lastClass == PunctComma || lastClass == PunctColon {
		deltas[n-1] = -0.5
	}
	if mode == ModeEdges {
		return deltas
	}

	// 2. Adjacent punctuation pair compression per CLREQ §3.1.6.
	for i := 0; i+1 < n; i++ {
		c1 := Classify(line[i])
		c2 := Classify(line[i+1])
		if c1 == PunctNone && c2 == PunctNone {
			continue
		}
		switch {
		// Close + Open (e.g. 」「, ）（, 》《, ”“) -> compress first to half-width
		case c1 == PunctClose && c2 == PunctOpen:
			applyMinDelta(deltas, i, -0.5)
		// Close + Close (e.g. ）」, 』”, 》）) -> compress first
		case c1 == PunctClose && c2 == PunctClose:
			applyMinDelta(deltas, i, -0.5)
		// Open + Open (e.g. 「（, （《, “「) -> compress second
		case c1 == PunctOpen && c2 == PunctOpen:
			applyMinDelta(deltas, i+1, -0.5)
		// Stop + Close (e.g. 。」, ，）, ！”) -> compress stop
		case isStopClass(c1) && c2 == PunctClose:
			applyMinDelta(deltas, i, -0.5)
		// Stop + Open (e.g. ，「, 。（, ：“) -> compress stop
		case isStopClass(c1) && c2 == PunctOpen:
			applyMinDelta(deltas, i, -0.5)
		// Close + Stop (e.g. 」，, ）。, 》：) -> compress close
		case c1 == PunctClose && isStopClass(c2):
			applyMinDelta(deltas, i, -0.5)
		// Comma/FullStop + Middle or Close + Middle or Middle + Open
		case (c1 == PunctClose || isStopClass(c1)) && c2 == PunctMiddle:
			applyMinDelta(deltas, i, -0.25)
			applyMinDelta(deltas, i+1, -0.25)
		case c1 == PunctMiddle && c2 == PunctOpen:
			applyMinDelta(deltas, i, -0.25)
			applyMinDelta(deltas, i+1, -0.25)
		// Full-width Excl/Question followed by Excl/Question (e.g. ！？) -> mild trim
		case c1 == PunctExcl && c2 == PunctExcl:
			applyMinDelta(deltas, i, -0.25)
		}
	}
	return deltas
}

func applyMinDelta(deltas []float32, idx int, delta float32) {
	if delta < deltas[idx] {
		deltas[idx] = delta
	}
}

// ForbiddenBreaks returns a boolean slice of length len(runs)+1 where entry i is true
// if a line break immediately before runs[i] violates CLREQ kinsoku rules.
func ForbiddenBreaks(runs []rune) []bool {
	n := len(runs)
	out := make([]bool, n+1)
	if n == 0 {
		return out
	}
	out[0] = true
	out[n] = true
	for i := 1; i < n; i++ {
		prev, cur := runs[i-1], runs[i]
		if IsLineStartForbidden(cur) || IsLineEndForbidden(prev) {
			out[i] = true
			continue
		}
		// Keep consecutive em-dashes (——) and ellipses (……) together.
		if Classify(prev) == PunctInseparable && prev == cur {
			out[i] = true
		}
	}
	return out
}

// ChooseBreak adjusts a desired line split index candidate (0 < candidate < len(runs))
// to satisfy CLREQ kinsoku rules: push-out (pull earlier) is preferred within maxShift
// runes, falling back to push-in (advance later) when no earlier break is legal.
func ChooseBreak(runs []rune, candidate int) int {
	n := len(runs)
	if candidate <= 0 {
		return 0
	}
	if candidate >= n {
		return n
	}
	forbidden := ForbiddenBreaks(runs)
	if !forbidden[candidate] {
		return candidate
	}
	const maxShift = 4
	// 1. Push-out (追出): move split left so forbidden mark stays with preceding character.
	for d := 1; d <= maxShift && candidate-d >= 1; d++ {
		if !forbidden[candidate-d] {
			return candidate - d
		}
	}
	// 2. Push-in (追入) fallback: include trailing forbidden mark on current line.
	for d := 1; d <= maxShift && candidate+d < n; d++ {
		if !forbidden[candidate+d] {
			return candidate + d
		}
	}
	// If even ±4 runes are all forbidden (pathological string of punctuation), keep candidate.
	return candidate
}

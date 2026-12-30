// Package grapheme finds extended grapheme cluster boundaries following UAX #29
// (rules GB1 to GB999, including the Indic conjunct rule GB9c as Unicode 18
// words it), using the same Unicode 18.0.0 properties as the locked Viva text
// stack: combining marks, CRLF, Hangul, emoji modifiers, regional indicator
// pairs and ZWJ sequences. Bytes that are not valid UTF-8 form one-byte
// clusters that behave like Control characters. Every function is allocation
// free; the property table is decoded once at package initialization.
package grapheme

import "unicode/utf8"

type gbClass uint8

const (
	gbOther gbClass = iota
	gbCR
	gbLF
	gbControl
	gbExtend
	gbZWJ
	gbRegionalIndicator
	gbPrepend
	gbSpacingMark
	gbL
	gbV
	gbT
	gbLV
	gbLVT
)

type incbClass uint8

const (
	incbNone incbClass = iota
	incbConsonant
	incbLinker
	incbExtend
)

// prop is the part of a rune's Unicode properties the boundary rules read.
type prop struct {
	gb   gbClass
	incb incbClass
	pict bool
}

// invalid is the stand-in rune for a byte or value that is not a scalar value.
const invalid rune = -1

func propOf(r rune) prop {
	if r < utf8.RuneSelf {
		switch {
		case r < 0:
			return prop{gb: gbControl}
		case r == '\r':
			return prop{gb: gbCR}
		case r == '\n':
			return prop{gb: gbLF}
		case r < 0x20 || r == 0x7F:
			return prop{gb: gbControl}
		}
		return prop{}
	}
	if r > utf8.MaxRune || (r >= 0xD800 && r < 0xE000) {
		return prop{gb: gbControl}
	}
	return lookupProp(r)
}

// Context states of the forward scan.
const (
	pictNone = iota
	pictSeen // ExtPict Extend*
	pictZWJ  // ExtPict Extend* ZWJ
)

const (
	conjNone   = iota
	conjCons   // Consonant [Extend]*
	conjLinked // Linker [Extend Linker]*
)

// scan is the forward state: the previous character and the rule context that
// cannot be read from the pair alone.
type scan struct {
	prev prop
	ri   int
	pict int
	conj int
}

func (s *scan) start(p prop) {
	s.prev = p
	s.ri, s.pict, s.conj = 0, pictNone, conjNone
	s.advance(p)
}

// advance folds p into the context.
func (s *scan) advance(p prop) {
	if p.gb == gbRegionalIndicator {
		s.ri++
	} else {
		s.ri = 0
	}
	switch {
	case p.pict:
		s.pict = pictSeen
	case s.pict == pictSeen && p.gb == gbExtend:
	case s.pict == pictSeen && p.gb == gbZWJ:
		s.pict = pictZWJ
	default:
		s.pict = pictNone
	}
	switch p.incb {
	case incbConsonant:
		s.conj = conjCons
	case incbLinker:
		s.conj = conjLinked
	case incbExtend:
	default:
		s.conj = conjNone
	}
	s.prev = p
}

// joins reports whether there is no boundary between the previous character
// and p (rules GB3 to GB999).
func (s *scan) joins(p prop) bool {
	a := s.prev.gb
	b := p.gb
	switch {
	case a == gbCR && b == gbLF:
		return true
	case a == gbControl || a == gbCR || a == gbLF:
		return false
	case b == gbControl || b == gbCR || b == gbLF:
		return false
	case a == gbL && (b == gbL || b == gbV || b == gbLV || b == gbLVT):
		return true
	case (a == gbLV || a == gbV) && (b == gbV || b == gbT):
		return true
	case (a == gbLVT || a == gbT) && b == gbT:
		return true
	case b == gbExtend || b == gbZWJ || b == gbSpacingMark:
		return true
	case a == gbPrepend:
		return true
	case p.incb == incbConsonant && s.conj == conjLinked:
		return true
	case p.pict && s.pict == pictZWJ:
		return true
	case a == gbRegionalIndicator && b == gbRegionalIndicator:
		return s.ri%2 == 1
	}
	return false
}

func at[T string | []byte](s T, i int) (rune, int) {
	if c := s[i]; c < utf8.RuneSelf {
		return rune(c), 1
	}
	r, n := utf8.DecodeRuneInString(string(s[i:min(len(s), i+utf8.UTFMax)]))
	if r == utf8.RuneError && n <= 1 {
		return invalid, 1
	}
	return r, n
}

func before[T string | []byte](s T, i int) (rune, int) {
	if c := s[i-1]; c < utf8.RuneSelf {
		return rune(c), 1
	}
	r, n := utf8.DecodeLastRuneInString(string(s[max(0, i-utf8.UTFMax):i]))
	if r == utf8.RuneError && n <= 1 {
		return invalid, 1
	}
	return r, n
}

func next(s string, from int) int {
	n := len(s)
	if from >= n {
		return n
	}
	if from < 0 {
		from = 0
	}
	r, w := at(s, from)
	i := from + w
	if i >= n {
		return n
	}
	var st scan
	st.start(propOf(r))
	for i < n {
		r, w = at(s, i)
		p := propOf(r)
		if !st.joins(p) {
			return i
		}
		st.advance(p)
		i += w
	}
	return n
}

// breakBefore reports whether there is a boundary at i, 0 < i < len(s), which
// must be on a character boundary; it reads only what precedes and follows i.
func breakBefore[T string | []byte](s T, i int) bool {
	ar, aw := before(s, i)
	br, _ := at(s, i)
	a, b := propOf(ar), propOf(br)
	var st scan
	// Reconstruct the context the forward scan would hold after a.
	st.prev = a
	switch {
	case a.gb == gbRegionalIndicator && b.gb == gbRegionalIndicator:
		st.ri = 1
		for j := i - aw; j > 0; {
			r, w := before(s, j)
			if propOf(r).gb != gbRegionalIndicator {
				break
			}
			st.ri++
			j -= w
		}
	case a.gb == gbZWJ && b.pict:
		st.pict = pictNone
		for j := i - aw; j > 0; {
			r, w := before(s, j)
			q := propOf(r)
			if q.pict {
				st.pict = pictZWJ
				break
			}
			if q.gb != gbExtend {
				break
			}
			j -= w
		}
	case b.incb == incbConsonant && a.incb != incbNone:
		linked := a.incb == incbLinker
		j := i - aw
		if a.incb != incbConsonant {
			for j > 0 {
				r, w := before(s, j)
				q := propOf(r)
				if q.incb == incbLinker {
					linked = true
				} else if q.incb != incbExtend {
					break
				}
				j -= w
			}
		}
		if linked {
			st.conj = conjLinked
		}
	}
	return !st.joins(b)
}

func boundary(s string, i int) bool {
	n := len(s)
	if i <= 0 || i >= n {
		return i == 0 || i == n
	}
	return breakBefore(s, i)
}

func prev(s string, end int) int {
	n := len(s)
	if end > n {
		end = n
	}
	if end <= 0 {
		return 0
	}
	_, w := before(s, end)
	for i := end - w; i > 0; i -= w {
		if breakBefore(s, i) {
			return i
		}
		_, w = before(s, i)
	}
	return 0
}

// Next returns the byte offset after the extended grapheme cluster starting at
// from, or len(value) when the cluster is the last one. from must be a cluster
// boundary.
func Next(value string, from int) int {
	if from >= 0 && from < len(value) {
		if c := value[from]; c < utf8.RuneSelf && (from+1 == len(value) || value[from+1] < utf8.RuneSelf) {
			if c == '\r' && from+1 < len(value) && value[from+1] == '\n' {
				return from + 2
			}
			return from + 1
		}
	}
	return next(value, from)
}

// Previous returns the byte offset before the extended grapheme cluster ending
// at end, or 0. It agrees with walking Next from the start of value.
func Previous(value string, end int) int {
	if end > 1 && end <= len(value) && value[end-1] < utf8.RuneSelf && value[end-2] < utf8.RuneSelf && !(value[end-1] == '\n' && value[end-2] == '\r') {
		if end == len(value) || value[end] < utf8.RuneSelf {
			return end - 1
		}
	}
	return prev(value, end)
}

// Boundary reports whether i is an extended grapheme cluster boundary of value.
// Zero and len(value) are boundaries; an offset inside a UTF-8 sequence is not.
func Boundary(value string, i int) bool {
	if i > 0 && i < len(value) && !utf8.RuneStart(value[i]) {
		k := i
		for k > 0 && i-k < utf8.UTFMax && !utf8.RuneStart(value[k]) {
			k--
		}
		if _, n := utf8.DecodeRuneInString(value[k:]); utf8.RuneStart(value[k]) && k+n > i {
			return false
		}
	}
	return boundary(value, i)
}

// BoundaryUTF8 checks a byte offset in already validated UTF-8. Read the
// context required by breakBefore, without scanning an unrelated prefix or
// truncating a longer flag, combining sequence, or emoji joiner chain.
func BoundaryUTF8[T string | []byte](s T, i int) bool {
	if i <= 0 || i >= len(s) {
		return i == 0 || i == len(s)
	}
	if s[i-1] < utf8.RuneSelf && s[i] < utf8.RuneSelf {
		return s[i-1] != '\r' || s[i] != '\n'
	}
	return utf8.RuneStart(s[i]) && breakBefore(s, i)
}

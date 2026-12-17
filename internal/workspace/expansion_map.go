package workspace

import "sort"

// ExpansionMap describes ordered replacements in a read-only projection.
// All offsets are UTF-8 bytes. An empty map is the identity.
type ExpansionMap []expansion

type expansion struct {
	from, to   int
	start, end int
}

// SourceOffset returns the reference start for generated content and false
// for exact, so callers can navigate there without offering a source edit.
func (m ExpansionMap) SourceOffset(at int) (offset int, exact bool) {
	i := sort.Search(len(m), func(i int) bool { return m[i].start > at }) - 1
	if i < 0 {
		return at, true
	}
	change := m[i]
	if at < change.end {
		if change.from == change.to {
			return -1, false
		}
		return change.from, false
	}
	return at - change.end + change.to, true
}

func (m ExpansionMap) PreviewOffset(at int) int {
	i := sort.Search(len(m), func(i int) bool { return m[i].from > at }) - 1
	if i < 0 {
		return at
	}
	change := m[i]
	if at < change.to {
		return change.start
	}
	return at - change.to + change.end
}

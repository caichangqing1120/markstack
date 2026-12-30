package markdownmedia

import (
	"sort"

	"github.com/vivaui/viva/markdown"
	"markstack/internal/markdownsyntax"
)

// ProjectedImage retains the source reference used by the inspector, even
// when only a placeholder or an alternative label is currently available.
type ProjectedImage struct {
	Part
	Ref               ImageReference
	Align             string
	WidthPx, WidthPct int
}

// ProjectImages matches Markdown and HTML images against the same parsed
// block boundaries. Decoding and the decision to display a placeholder stay
// with the caller, which may be the editing canvas or a read-only reference.
func ProjectImages(parsed *markdown.Document, source string, refs []ImageReference, standalone func(int, ProjectedImage) bool, mixed func(int, []ProjectedImage)) {
	findBlock := func(start, end int) int {
		i := sort.Search(len(parsed.Blocks), func(i int) bool { return parsed.Blocks[i].Start >= start })
		for ; i < len(parsed.Blocks) && parsed.Blocks[i].Start == start; i++ {
			b := parsed.Blocks[i]
			if b.Kind == markdown.Paragraph && b.End == end {
				return i
			}
		}
		return -1
	}
	firstRef := func(start int) int { return sort.Search(len(refs), func(i int) bool { return refs[i].Start >= start }) }
	seen := make(map[int]bool)
	raw := []byte(source)
	for _, pic := range StandaloneImages(raw) {
		i := findBlock(pic.Start, pic.End)
		if i < 0 {
			continue
		}
		p := ProjectedImage{Part: Part{Alt: pic.Alt, Destination: pic.Destination}}
		if n := firstRef(pic.Start); n < len(refs) && refs[n].Start == pic.Start {
			p.Ref = refs[n]
		}
		seen[i] = standalone(i, p)
	}
	for i, b := range parsed.Blocks {
		if seen[i] || b.Kind != markdown.Paragraph || b.Start < 0 || b.End <= b.Start || b.End > len(source) {
			continue
		}
		src, alt, px, pct, align, ok := markdownsyntax.ParseHTMLImgBlock(source[b.Start:b.End])
		if !ok {
			continue
		}
		p := ProjectedImage{Part: Part{Destination: src, Alt: alt}, WidthPx: px, WidthPct: pct, Align: align}
		for n := firstRef(b.Start); n < len(refs) && refs[n].Start < b.End; n++ {
			if refs[n].End <= b.End && refs[n].Destination == src {
				p.Ref = refs[n]
				break
			}
		}
		standalone(i, p)
	}
	for _, row := range MixedParagraphs(raw) {
		i := findBlock(row.Start, row.End)
		if i < 0 {
			continue
		}
		parts := make([]ProjectedImage, len(row.Parts))
		pos := firstRef(row.Start)
		for j, item := range row.Parts {
			parts[j].Part = item
			if item.Destination != "" && pos < len(refs) && refs[pos].Start < row.End && refs[pos].Destination == item.Destination {
				parts[j].Ref = refs[pos]
				pos++
			}
		}
		mixed(i, parts)
	}
}

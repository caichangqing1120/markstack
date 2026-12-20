package markdownedit

import (
	"bytes"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/yuin/goldmark/ast"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

// Skeleton describes block structure only. Inline reference resolution is not
// part of the structural contract: editing a definition may change distant links.
type Skeleton struct {
	Kind     string
	Level    int
	Span     Span
	Children []Skeleton
}

type Snapshot struct {
	Source          []byte
	Blocks          []Block
	Skeleton        []Skeleton
	Local           bool
	LocalDelta      int
	LocalBlockIndex int
	HasLinkDefs     bool
}

func ParseSnapshot(src []byte) *Snapshot {
	s := &Snapshot{Source: bytes.Clone(src), LocalBlockIndex: -1, HasLinkDefs: bytes.Contains(src, []byte("]:"))}
	s.Blocks = parseBlocks(s.Source, func(root ast.Node) {
		for n := root.FirstChild(); n != nil; n = n.NextSibling() {
			s.Skeleton = append(s.Skeleton, skeletonNode(s.Source, n, 0))
		}
	})
	if metadata, ok := markdownsyntax.Metadata(string(src)); ok {
		s.Skeleton = append([]Skeleton{{Kind: string(FrontMatter), Span: Span{metadata.Start, metadata.End}}}, s.Skeleton...)
	}
	return s
}

func skeletonNode(src []byte, n ast.Node, depth int) Skeleton {
	b := readOnly(src, n, Raw, [32]byte{})
	start := bytes.LastIndexByte(src[:b.Start], '\n') + 1
	end := b.End
	if n.Pos() >= 0 {
		start = min(start, n.Pos())
	}
	switch t := n.(type) {
	case *ast.ThematicBreak:
		start = bytes.LastIndexByte(src[:max(0, n.Pos())], '\n') + 1
		end = nextLine(src, start)
	case *ast.FencedCodeBlock:
		start = bytes.LastIndexByte(src[:max(0, n.Pos())], '\n') + 1
		body := fencedCodeBody(src, t)
		if body.Editable {
			end = nextLine(src, body.End)
		} else {
			end = len(src)
		}
	case *ast.HTMLBlock:
		if t.HasClosure() {
			end = max(end, t.ClosureLine.Stop)
		}
	case *mathrender.Display:
		start, end = t.Start, t.End
	case *markdownsyntax.Callout:
		start, end = t.Start, t.End
	case *markdownsyntax.DialectBlock:
		start, end = t.Start, t.End
	}
	if start == 0 && bytes.HasPrefix(src, []byte("\xef\xbb\xbf")) {
		start = 3
	}
	// Full lines include structural prefixes and trailing newlines.
	if end < len(src) && end > 0 && src[end-1] != '\n' {
		end = nextLine(src, end)
	}
	s := Skeleton{Kind: n.Kind().String(), Level: depth, Span: Span{start, end}}
	if h, ok := n.(*ast.Heading); ok {
		s.Level = h.Level
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if c.Type() == ast.TypeBlock {
			s.Children = append(s.Children, skeletonNode(src, c, depth+1))
		}
	}
	return s
}

// Reparse checks every unaffected top-level block, including nested structure,
// against its translated source range. It returns no candidate on failure.
func (s *Snapshot) Reparse(start, end int, replacement string, ordinary bool) (*Snapshot, error) {
	return s.ReparseAffected(start, end, replacement, ordinary, Span{start, end})
}

func (s *Snapshot) ReparseAffected(start, end int, replacement string, ordinary bool, affected Span) (*Snapshot, error) {
	return s.reparse(start, end, replacement, ordinary, affected, nil)
}

// TypingBuffer belongs to one editor. Only the current and immediately
// preceding projections may be read by the UI. Regular Reparse callers keep
// immutable results, and the snapshot passed on the first edit is never reused.
type TypingBuffer struct {
	current, spare *Snapshot
}

// Reparse applies the ordinary text path with storage from a retired frame.
// A discontinuity in the chain starts a new pair of projections.
func (b *TypingBuffer) Reparse(s *Snapshot, start, end int, replacement string, affected Span) (*Snapshot, error) {
	if b.current != s {
		*b = TypingBuffer{}
	}
	out, err := s.reparse(start, end, replacement, true, affected, b.spare)
	if err != nil || !out.Local {
		*b = TypingBuffer{}
		return out, err
	}
	b.spare, b.current = b.current, out
	return out, nil
}

func (s *Snapshot) reparse(start, end int, replacement string, ordinary bool, affected Span, spare *Snapshot) (*Snapshot, error) {
	if s == nil || start < 0 || end < start || end > len(s.Source) {
		return nil, errors.New("invalid reparse range")
	}
	var next []byte
	if spare != nil {
		next = spare.Source[:0]
	}
	next = slices.Grow(next, len(s.Source)+len(replacement)-(end-start))
	next = append(next, s.Source[:start]...)
	next = append(next, replacement...)
	next = append(next, s.Source[end:]...)
	delta := len(replacement) - (end - start)
	if ordinary {
		if fast, ok := s.tryLocalReparse(next, start, end, replacement, delta, spare); ok {
			return fast, nil
		}
	}
	out := ParseSnapshot(next)
	affectedStart, affectedEnd := affected.Start, affected.End
	for _, top := range s.Skeleton {
		if top.Span.Start <= affected.End && top.Span.End >= affected.Start {
			affectedStart = min(affectedStart, top.Span.Start)
			affectedEnd = max(affectedEnd, top.Span.End)
		}
	}
	beforeOutside := outsideSkeleton(s.Skeleton, affectedStart, affectedEnd, delta, false)
	afterOutside := outsideSkeleton(out.Skeleton, affectedStart, affectedEnd+delta, 0, true)
	if !sameSkeleton(beforeOutside, afterOutside) {
		return nil, errors.New("此操作会破坏后文块结构，已取消")
	}
	return out, nil
}
func outsideSkeleton(all []Skeleton, start, end, delta int, after bool) []Skeleton {
	var out []Skeleton
	for _, s := range all {
		if s.Span.End <= start || s.Span.Start >= end {
			s = cloneSkeleton(s)
			if !after && s.Span.Start >= end {
				shiftSkeleton(&s, delta)
			}
			out = append(out, s)
		}
	}
	return out
}
func sameSkeleton(a, b []Skeleton) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Level != b[i].Level || a[i].Span != b[i].Span || !sameSkeleton(a[i].Children, b[i].Children) {
			return false
		}
	}
	return true
}
func cloneSkeleton(s Skeleton) Skeleton {
	if len(s.Children) == 0 {
		s.Children = nil
		return s
	}
	s.Children = append([]Skeleton(nil), s.Children...)
	for i := range s.Children {
		s.Children[i] = cloneSkeleton(s.Children[i])
	}
	return s
}
func shiftSkeleton(s *Skeleton, d int) {
	s.Span.Start += d
	s.Span.End += d
	for i := range s.Children {
		shiftSkeleton(&s.Children[i], d)
	}
}
func cloneBlock(b Block) Block {
	if p := b.literalInline; p != nil {
		b.literalInline = &cellInlineProjection{units: append([]cellInlineUnit(nil), p.units...)}
	}
	if len(b.parts) > 0 {
		b.parts = append([]inlinePart(nil), b.parts...)
	} else {
		b.parts = nil
	}
	if len(b.Inlines) > 0 {
		b.Inlines = append([]InlineSpan(nil), b.Inlines...)
	} else {
		b.Inlines = nil
	}
	if len(b.Cells) > 0 {
		b.Cells = append([]Cell(nil), b.Cells...)
		for i := range b.Cells {
			if p := b.Cells[i].inline; p != nil {
				q := *p
				if len(p.units) > 0 {
					q.units = append([]cellInlineUnit(nil), p.units...)
				} else {
					q.units = nil
				}
				b.Cells[i].inline = &q
			}
		}
	} else {
		b.Cells = nil
	}
	if b.List != nil {
		m := *b.List
		b.List = &m
	}
	return b
}
func shiftBlock(b *Block, d int) {
	b.Start += d
	b.End += d
	if p := b.literalInline; p != nil {
		for i := range p.units {
			p.units[i].start += d
			p.units[i].end += d
		}
	}
	b.textFrom += d
	b.textTo += d
	if b.Task {
		b.TaskStart += d
	}
	if b.Code.Editable {
		b.Code.Start += d
		b.Code.End += d
	}
	if b.IsCard() {
		b.cardBodyStart += d
		b.cardBodyEnd += d
		b.cardHeaderEnd += d
	}
	if b.List != nil {
		b.List.Line += d
		b.List.Start += d
		b.List.Content += d
		if b.List.Parent >= 0 {
			b.List.Parent += d
		}
		if b.List.Previous >= 0 {
			b.List.Previous += d
		}
	}
	for i := range b.parts {
		p := &b.parts[i]
		p.sourceStart += d
		p.sourceEnd += d
		p.rawStart += d
		p.rawEnd += d
	}
	for i := range b.Cells {
		b.Cells[i].Start += d
		b.Cells[i].End += d
		if p := b.Cells[i].inline; p != nil {
			for j := range p.units {
				p.units[j].start += d
				p.units[j].end += d
			}
		}
	}
	for i := range b.Inlines {
		p := &b.Inlines[i]
		for _, r := range []*Span{&p.Span, &p.MarkerOpen, &p.Content, &p.MarkerClose} {
			r.Start += d
			r.End += d
		}
	}
}

func hasSpecialOrBareCR(data []byte) bool {
	const specialChars = "`~|#>*_-+=![]\\&<$"
	for i := range len(data) {
		c := data[i]
		if c == '\r' {
			if i+1 >= len(data) || data[i+1] != '\n' {
				return true
			}
			continue
		}
		if strings.IndexByte(specialChars, c) >= 0 {
			return true
		}
	}
	return false
}

func bytesEqualStr(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := range len(s) {
		if b[i] != s[i] {
			return false
		}
	}
	return true
}

func (s *Snapshot) tryLocalReparse(next []byte, start, end int, replacement string, delta int, spare *Snapshot) (*Snapshot, bool) {
	const inlineSpecialWithNewline = "\r\n`~|#>*_-+=![]\\&<$"
	if start < 0 || end < start || end > len(s.Source) {
		return nil, false
	}
	i := sort.Search(len(s.Skeleton), func(idx int) bool {
		return s.Skeleton[idx].Span.End >= end
	})
	if i >= len(s.Skeleton) {
		return nil, false
	}
	top := s.Skeleton[i]
	if start < top.Span.Start || end > top.Span.End {
		return nil, false
	}
	fragmentEnd := top.Span.End + delta
	if fragmentEnd < top.Span.Start || fragmentEnd > len(next) {
		return nil, false
	}
	beforeEnd := sort.Search(len(s.Blocks), func(idx int) bool {
		return s.Blocks[idx].Start >= top.Span.Start
	})
	afterStart := beforeEnd
	for afterStart < len(s.Blocks) && s.Blocks[afterStart].Start < top.Span.End {
		afterStart++
	}
	spanBlocks := s.Blocks[beforeEnd:afterStart]
	raw := s.Source[top.Span.Start:top.Span.End]
	// Global link definitions can resolve brackets anywhere in the document.
	// Never reparse a block locally when the edit or its old bytes contain
	// brackets in a document that declares link definitions.
	if s.HasLinkDefs && (bytes.IndexAny(raw, "[]") >= 0 || strings.IndexAny(replacement, "[]") >= 0) {
		return nil, false
	}
	expectedKind := Kind("")
	editedOffset := -1
	oldSpanBlocks := 0
	switch top.Kind {
	case "Paragraph":
		if len(top.Children) != 0 || len(spanBlocks) != 1 {
			return nil, false
		}
		block := spanBlocks[0]
		if start < block.Start || end > block.End || block.literalInline != nil {
			return nil, false
		}
		if block.styled {
			if !styledBlockLocalSafe(s.Source, block, SourcePatch{Start: start, End: end, Text: replacement}, s.HasLinkDefs) {
				return nil, false
			}
		} else if hasSpecialOrBareCR(raw) {
			return nil, false
		}
		expectedKind = Paragraph
	case "Heading":
		if len(top.Children) != 0 || len(spanBlocks) != 1 {
			return nil, false
		}
		block := spanBlocks[0]
		if start < block.Start || end > block.End || block.literalInline != nil {
			return nil, false
		}
		trimmed := bytes.TrimLeft(raw, " ")
		hashes := 0
		for hashes < len(trimmed) && trimmed[hashes] == '#' {
			hashes++
		}
		if hashes == 0 || hashes > 6 || hashes >= len(trimmed) || (trimmed[hashes] != ' ' && trimmed[hashes] != '\t') {
			return nil, false
		}
		prefixLen := len(raw) - len(trimmed) + hashes + 1
		if start < top.Span.Start+prefixLen {
			return nil, false
		}
		if block.styled {
			if !styledBlockLocalSafe(s.Source, block, SourcePatch{Start: start, End: end, Text: replacement}, s.HasLinkDefs) {
				return nil, false
			}
		} else if hasSpecialOrBareCR(trimmed[hashes+1:]) {
			return nil, false
		}
		expectedKind = Heading
	case "Blockquote":
		if len(top.Children) != 1 || top.Children[0].Kind != "Paragraph" || len(top.Children[0].Children) != 0 || len(spanBlocks) != 1 {
			return nil, false
		}
		contentEnd := len(raw)
		if bytes.HasSuffix(raw, []byte("\r\n")) {
			contentEnd -= 2
		} else if bytes.HasSuffix(raw, []byte("\n")) {
			contentEnd--
		}
		if bytes.ContainsAny(raw[:contentEnd], "\r\n") {
			return nil, false
		}
		trimmed := bytes.TrimLeft(raw, " ")
		if len(trimmed) < 2 || trimmed[0] != '>' {
			return nil, false
		}
		prefixLen := len(raw) - len(trimmed) + 1
		if prefixLen < len(raw) && (raw[prefixLen] == ' ' || raw[prefixLen] == '\t') {
			prefixLen++
		}
		if start < top.Span.Start+prefixLen {
			return nil, false
		}
		block := spanBlocks[0]
		if start < block.Start || end > block.End || block.literalInline != nil {
			return nil, false
		}
		if block.styled {
			if !styledBlockLocalSafe(s.Source, block, SourcePatch{Start: start, End: end, Text: replacement}, s.HasLinkDefs) {
				return nil, false
			}
		} else if hasSpecialOrBareCR(raw[prefixLen:]) {
			return nil, false
		}
		expectedKind = Quote
	case "List":
		if top.Span.End-top.Span.Start > 4096 {
			return nil, false
		}
		for _, b := range spanBlocks {
			if start >= b.Start && end <= b.End {
				if b.Kind != ListItem || !b.Editable || b.styled || b.literalInline != nil ||
					!bytesEqualStr(s.Source[b.Start:b.End], b.Visible) ||
					bytes.ContainsAny(s.Source[b.Start:b.End], inlineSpecialWithNewline) {
					return nil, false
				}
				editedOffset = oldSpanBlocks
			}
			oldSpanBlocks++
		}
		if editedOffset < 0 {
			return nil, false
		}
	default:
		return nil, false
	}

	fragment := ParseSnapshot(next[top.Span.Start:fragmentEnd])
	if len(fragment.Skeleton) != 1 || fragment.Skeleton[0].Kind != top.Kind || fragment.Skeleton[0].Level != top.Level {
		return nil, false
	}
	if top.Kind == "List" {
		if len(fragment.Blocks) != oldSpanBlocks || editedOffset >= len(fragment.Blocks) {
			return nil, false
		}
		edited := fragment.Blocks[editedOffset]
		if edited.Kind != ListItem || !edited.Editable || edited.styled || edited.IsCard() {
			return nil, false
		}
	} else {
		if len(fragment.Blocks) != 1 || fragment.Blocks[0].Kind != expectedKind || !fragment.Blocks[0].Editable || fragment.Blocks[0].IsCard() || fragment.Blocks[0].Task {
			return nil, false
		}
		editedOffset = 0
	}

	// Both frames must come from edits of this same single-block root.
	// Their prefixes may be shared, but each owns its deep-copied suffix.
	if spare != nil && (expectedKind == Paragraph || expectedKind == Quote) && afterStart == beforeEnd+1 &&
		s.LocalBlockIndex == beforeEnd && spare.LocalBlockIndex == beforeEnd && len(spare.Blocks) == len(s.Blocks) &&
		spare.Skeleton[i].Kind == top.Kind && spare.Skeleton[i].Span.Start == top.Span.Start {
		spare.replaceLocal(next, i, beforeEnd, fragment, delta)
		return spare, true
	}
	out := &Snapshot{
		Source:          next,
		Local:           true,
		LocalDelta:      delta,
		LocalBlockIndex: -1,
		HasLinkDefs:     nextHasLinkDefs(next),
		Skeleton:        make([]Skeleton, len(s.Skeleton)),
		Blocks:          make([]Block, 0, len(s.Blocks)-afterStart+beforeEnd+len(fragment.Blocks)),
	}
	copy(out.Skeleton[:i], s.Skeleton[:i])
	out.Skeleton[i] = fragment.Skeleton[0]
	shiftSkeleton(&out.Skeleton[i], top.Span.Start)
	var skelChildrenCount int
	for j := i + 1; j < len(s.Skeleton); j++ {
		skelChildrenCount += countSkeletonChildren(s.Skeleton[j])
	}
	var skelArena []Skeleton
	if skelChildrenCount > 0 {
		skelArena = make([]Skeleton, 0, skelChildrenCount)
	}
	for j := i + 1; j < len(s.Skeleton); j++ {
		out.Skeleton[j] = cloneShiftSkeletonArena(s.Skeleton[j], delta, &skelArena)
	}
	fingerprint := sourceFingerprint(next)
	for k := 0; k < beforeEnd; k++ {
		b := s.Blocks[k]
		b.source = fingerprint
		out.Blocks = append(out.Blocks, b)
	}
	out.LocalBlockIndex = beforeEnd + editedOffset
	for _, b := range fragment.Blocks {
		shiftBlock(&b, top.Span.Start)
		b.source = fingerprint
		out.Blocks = append(out.Blocks, b)
	}
	var totalParts, totalInlines, totalCells, totalInlinePtrs, totalUnits, totalLists int
	for k := afterStart; k < len(s.Blocks); k++ {
		b := &s.Blocks[k]
		totalParts += len(b.parts)
		totalInlines += len(b.Inlines)
		totalCells += len(b.Cells)
		if p := b.literalInline; p != nil {
			totalInlinePtrs++
			totalUnits += len(p.units)
		}
		for ci := range b.Cells {
			if p := b.Cells[ci].inline; p != nil {
				totalInlinePtrs++
				totalUnits += len(p.units)
			}
		}
		if b.List != nil {
			totalLists++
		}
	}
	var partsArena []inlinePart
	if totalParts > 0 {
		partsArena = make([]inlinePart, totalParts)
	}
	var inlinesArena []InlineSpan
	if totalInlines > 0 {
		inlinesArena = make([]InlineSpan, totalInlines)
	}
	var cellsArena []Cell
	if totalCells > 0 {
		cellsArena = make([]Cell, totalCells)
	}
	var cellInlineArena []cellInlineProjection
	if totalInlinePtrs > 0 {
		cellInlineArena = make([]cellInlineProjection, totalInlinePtrs)
	}
	var unitsArena []cellInlineUnit
	if totalUnits > 0 {
		unitsArena = make([]cellInlineUnit, totalUnits)
	}
	var listsArena []ListMarker
	if totalLists > 0 {
		listsArena = make([]ListMarker, totalLists)
	}
	var partPos, inlinePos, cellPos, cellInlinePos, unitPos, listPos int
	for k := afterStart; k < len(s.Blocks); k++ {
		b := s.Blocks[k]
		if p := b.literalInline; p != nil {
			slot := &cellInlineArena[cellInlinePos]
			cellInlinePos++
			units := unitsArena[unitPos : unitPos+len(p.units) : unitPos+len(p.units)]
			copy(units, p.units)
			for i := range units {
				units[i].start += delta
				units[i].end += delta
			}
			slot.units = units
			unitPos += len(p.units)
			b.literalInline = slot
		}
		if n := len(b.parts); n > 0 {
			dst := partsArena[partPos : partPos+n : partPos+n]
			copy(dst, b.parts)
			for pi := range dst {
				dst[pi].sourceStart += delta
				dst[pi].sourceEnd += delta
				dst[pi].rawStart += delta
				dst[pi].rawEnd += delta
			}
			b.parts = dst
			partPos += n
		} else {
			b.parts = nil
		}
		if n := len(b.Inlines); n > 0 {
			dst := inlinesArena[inlinePos : inlinePos+n : inlinePos+n]
			copy(dst, b.Inlines)
			for ii := range dst {
				p := &dst[ii]
				p.Span.Start += delta
				p.Span.End += delta
				p.MarkerOpen.Start += delta
				p.MarkerOpen.End += delta
				p.Content.Start += delta
				p.Content.End += delta
				p.MarkerClose.Start += delta
				p.MarkerClose.End += delta
			}
			b.Inlines = dst
			inlinePos += n
		} else {
			b.Inlines = nil
		}
		if n := len(b.Cells); n > 0 {
			dst := cellsArena[cellPos : cellPos+n : cellPos+n]
			copy(dst, b.Cells)
			for ci := range dst {
				dst[ci].Start += delta
				dst[ci].End += delta
				if p := dst[ci].inline; p != nil {
					slot := &cellInlineArena[cellInlinePos]
					cellInlinePos++
					*slot = *p
					if un := len(p.units); un > 0 {
						udst := unitsArena[unitPos : unitPos+un : unitPos+un]
						copy(udst, p.units)
						for ui := range udst {
							udst[ui].start += delta
							udst[ui].end += delta
						}
						slot.units = udst
						unitPos += un
					} else {
						slot.units = nil
					}
					dst[ci].inline = slot
				}
			}
			b.Cells = dst
			cellPos += n
		} else {
			b.Cells = nil
		}
		if b.List != nil {
			slot := &listsArena[listPos]
			listPos++
			*slot = *b.List
			slot.Line += delta
			slot.Start += delta
			slot.Content += delta
			if slot.Parent >= 0 {
				slot.Parent += delta
			}
			if slot.Previous >= 0 {
				slot.Previous += delta
			}
			b.List = slot
		}
		b.Start += delta
		b.End += delta
		b.textFrom += delta
		b.textTo += delta
		if b.Task {
			b.TaskStart += delta
		}
		if b.Code.Editable {
			b.Code.Start += delta
			b.Code.End += delta
		}
		if b.IsCard() {
			b.cardBodyStart += delta
			b.cardBodyEnd += delta
			b.cardHeaderEnd += delta
		}
		b.source = fingerprint
		out.Blocks = append(out.Blocks, b)
	}
	return out, true
}

func (dst *Snapshot) replaceLocal(next []byte, root, index int, fragment *Snapshot, delta int) {
	// The spare is two versions behind. Translate its own independent suffix,
	// but report only the most recent change to the preview and outline.
	shift := len(next) - len(dst.Source)
	offset := dst.Skeleton[root].Span.Start
	dst.Source, dst.LocalDelta, dst.HasLinkDefs = next, delta, nextHasLinkDefs(next)
	dst.Skeleton[root] = fragment.Skeleton[0]
	shiftSkeleton(&dst.Skeleton[root], offset)
	dst.Blocks[index] = fragment.Blocks[0]
	shiftBlock(&dst.Blocks[index], offset)
	if shift != 0 {
		for i := root + 1; i < len(dst.Skeleton); i++ {
			shiftSkeleton(&dst.Skeleton[i], shift)
		}
	}
	fingerprint := sourceFingerprint(next)
	for i := range dst.Blocks {
		if shift != 0 && i > index {
			shiftBlock(&dst.Blocks[i], shift)
		}
		dst.Blocks[i].source = fingerprint
	}
}

func countSkeletonChildren(s Skeleton) int {
	total := len(s.Children)
	for i := range s.Children {
		total += countSkeletonChildren(s.Children[i])
	}
	return total
}

func cloneShiftSkeletonArena(s Skeleton, d int, arena *[]Skeleton) Skeleton {
	s.Span.Start += d
	s.Span.End += d
	if len(s.Children) == 0 {
		s.Children = nil
		return s
	}
	base := len(*arena)
	*arena = append(*arena, s.Children...)
	children := (*arena)[base : base+len(s.Children) : base+len(s.Children)]
	for i := range children {
		children[i] = cloneShiftSkeletonArena(children[i], d, arena)
	}
	s.Children = children
	return s
}

// LocalBlockFastPath reports whether [start, end] lies strictly inside an editable
// literal block whose source bytes equal Block.Visible.
func (s *Snapshot) LocalBlockFastPath(start, end int) bool {
	if s == nil || start < 0 || end < start || end > len(s.Source) {
		return false
	}
	i := sort.Search(len(s.Blocks), func(idx int) bool {
		return s.Blocks[idx].End >= end
	})
	if i >= len(s.Blocks) {
		return false
	}
	b := s.Blocks[i]
	if b.Start > start || !b.Editable || b.styled {
		return false
	}
	if b.Kind != Paragraph && b.Kind != Heading && b.Kind != Quote && b.Kind != ListItem {
		return false
	}
	return bytesEqualStr(s.Source[b.Start:b.End], b.Visible)
}

func nextHasLinkDefs(src []byte) bool { return bytes.Contains(src, []byte("]:")) }

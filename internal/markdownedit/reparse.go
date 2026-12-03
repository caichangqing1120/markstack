package markdownedit

import (
	"bytes"
	"crypto/sha256"
	"errors"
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
	Source   []byte
	Blocks   []Block
	Skeleton []Skeleton
	Local    bool
}

func ParseSnapshot(src []byte) *Snapshot {
	s := &Snapshot{Source: bytes.Clone(src)}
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
	if s == nil || start < 0 || end < start || end > len(s.Source) {
		return nil, errors.New("invalid reparse range")
	}
	next := make([]byte, 0, len(s.Source)+len(replacement)-(end-start))
	next = append(next, s.Source[:start]...)
	next = append(next, replacement...)
	next = append(next, s.Source[end:]...)
	delta := len(replacement) - (end - start)
	if ordinary && !strings.ContainsAny(replacement+string(s.Source[start:end]), "\r\n`~|#>*_-+=![]\\&<$") {
		for i, top := range s.Skeleton {
			if top.Kind != "Paragraph" || start < top.Span.Start || end > top.Span.End || len(top.Children) != 0 {
				continue
			}
			// Restrict the local path to literal paragraphs; reference-dependent and
			// container blocks use the full parser with all document context.
			raw := s.Source[top.Span.Start:top.Span.End]
			if bytes.ContainsAny(raw, "\r`~|#>*_-+=![]\\&<$") {
				continue
			}
			fragment := ParseSnapshot(next[top.Span.Start : top.Span.End+delta])
			if len(fragment.Skeleton) != 1 || fragment.Skeleton[0].Kind != top.Kind || len(fragment.Blocks) != 1 {
				break
			}
			out := &Snapshot{Source: next, Local: true, Skeleton: append([]Skeleton(nil), s.Skeleton...), Blocks: make([]Block, 0, len(s.Blocks))}
			out.Skeleton[i] = fragment.Skeleton[0]
			shiftSkeleton(&out.Skeleton[i], top.Span.Start)
			for j := i + 1; j < len(out.Skeleton); j++ {
				out.Skeleton[j] = cloneSkeleton(out.Skeleton[j])
				shiftSkeleton(&out.Skeleton[j], delta)
			}
			fingerprint := sha256.Sum256(next)
			for _, b := range s.Blocks {
				if b.Start >= top.Span.Start {
					continue
				}
				b = cloneBlock(b)
				if b.Start >= top.Span.End {
					shiftBlock(&b, delta)
				}
				b.source = fingerprint
				if b.Start < top.Span.Start {
					out.Blocks = append(out.Blocks, b)
				}
			}
			for _, b := range fragment.Blocks {
				shiftBlock(&b, top.Span.Start)
				b.source = fingerprint
				out.Blocks = append(out.Blocks, b)
			}
			for _, b := range s.Blocks {
				if b.Start >= top.Span.End {
					b = cloneBlock(b)
					shiftBlock(&b, delta)
					b.source = fingerprint
					out.Blocks = append(out.Blocks, b)
				}
			}
			return out, nil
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
	b.parts = append([]inlinePart(nil), b.parts...)
	b.Inlines = append([]InlineSpan(nil), b.Inlines...)
	b.Cells = append([]Cell(nil), b.Cells...)
	for i := range b.Cells {
		if p := b.Cells[i].inline; p != nil {
			q := *p
			q.units = append([]cellInlineUnit(nil), p.units...)
			b.Cells[i].inline = &q
		}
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

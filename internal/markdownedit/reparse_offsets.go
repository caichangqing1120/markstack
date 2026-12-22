package markdownedit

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
	shiftInlines(b.Inlines, d)
}

func shiftInlines(inlines []InlineSpan, d int) {
	for i := range inlines {
		p := &inlines[i]
		for _, r := range []*Span{&p.Span, &p.MarkerOpen, &p.Content, &p.MarkerClose} {
			r.Start += d
			r.End += d
		}
	}
}

// Empty list markers and open fences may extend beyond the range computed
// from a list's text lines. Slicing there would drop part of the syntax tree.
func (s Skeleton) containsDescendants(bounds Span) bool {
	for _, child := range s.Children {
		if child.Span.Start < bounds.Start || child.Span.End > bounds.End || !child.containsDescendants(bounds) {
			return false
		}
	}
	return true
}

package main

import (
	"strings"
	"unicode/utf8"

	"markstack/internal/editorhost"
	"markstack/internal/editorhost/protocol"
)

// The host's temporary editor sees only visible text. The request carries
// the two paragraph indices and their local offsets, never a raw source span.
type paragraphSelection struct {
	first, last, a, z        int
	original, prefix, suffix string
}

func selectableBlock(b protocol.Block) bool {
	switch b.Kind {
	case "paragraph", "heading", "list-item", "quote":
	default:
		return false
	}
	if !b.Editable || b.Image || len(b.Cells) > 0 {
		return false
	}
	for _, style := range b.Styles {
		if style.Kind == "math" || style.Kind == "image" {
			return false
		}
	}
	return true
}

func (p *panel) beginSelection(i, a, j, z int) bool {
	if p.adding || p.preview || p.blocked || p.doc.ReadOnly || !p.idle() {
		return false
	}
	if i > j {
		i, j, a, z = j, i, z, a
	}
	if i < 0 || j <= i || j >= len(p.doc.Blocks) {
		return false
	}
	left, right := p.doc.Blocks[i].Text, p.doc.Blocks[j].Text
	if a < 0 || z < 0 || a > len(left) || z > len(right) || !utf8.ValidString(left[:a]) || !utf8.ValidString(right[:z]) {
		return false
	}
	var buf strings.Builder
	for n := i; n <= j; n++ {
		b := p.doc.Blocks[n]
		if !selectableBlock(b) {
			return false
		}
		if n > i {
			buf.WriteByte('\n')
			if b.Kind != "list-item" || p.doc.Blocks[n-1].Kind != "list-item" {
				buf.WriteByte('\n')
			}
		}
		if buf.Len()+len(b.Text) > editorhost.MaxInput {
			return false
		}
		buf.WriteString(b.Text)
	}
	p.selectBlock(i)
	s := &paragraphSelection{first: i, last: j, a: a, z: z, original: buf.String(), prefix: left[:a], suffix: right[z:]}
	p.span = s
	p.draft = s.original
	p.start, p.end = a, len(p.draft)-len(s.suffix)
	p.focus, p.selectHit = true, true
	return true
}

func (s *paragraphSelection) change(value string) *protocol.Change {
	if len(value) < len(s.prefix)+len(s.suffix) || !strings.HasPrefix(value, s.prefix) || !strings.HasSuffix(value, s.suffix) {
		return nil
	}
	return &protocol.Change{Index: s.first, Last: s.last, Start: s.a, End: s.z, Action: "selection", Text: value[len(s.prefix) : len(value)-len(s.suffix)]}
}

func (p *panel) acceptSelection(c *protocol.Change, r protocol.Reply) {
	s := p.span
	if s == nil || c.Index != s.first || c.Last != s.last {
		p.code, p.blocked, p.saveNext = "stale", true, false
		return
	}
	submitted := s.prefix + c.Text + s.suffix
	if submitted == "" && p.draft == "" {
		save := p.saveNext && r.Code == ""
		p.load(r)
		p.saveNext = save
	} else if c.Index < len(r.Blocks) && r.Blocks[c.Index].Editable && r.Blocks[c.Index].Text == submitted {
		p.span = nil
		p.doc = r
		p.focus, p.selectHit, p.fieldReady = true, true, false
		p.start, p.end = min(p.start, len(p.draft)), min(p.end, len(p.draft))
	} else {
		p.blocked, p.copyOnly, p.code, p.saveNext = true, true, "recovered", false
		return
	}
	p.code, p.blocked = r.Code, r.Code != ""
	if r.Saved && !p.local() && !p.saveNext && !p.blocked {
		p.code = "saved"
	}
}

type pointerRange struct {
	from, anchor, to, head int
	release                bool
}

// The native selection field contains the entire merged text, while the
// backend receives only the replacement between the two untouched edges.
func (p *panel) matchesDraft(c *protocol.Change) bool {
	if c == nil {
		return !p.local()
	}
	if c.Action != "selection" {
		return c.Text == p.draft
	}
	s := p.span
	return s != nil && s.first == c.Index && s.last == c.Last &&
		len(p.draft) == len(s.prefix)+len(c.Text)+len(s.suffix) &&
		strings.HasPrefix(p.draft, s.prefix) && strings.HasSuffix(p.draft, s.suffix) &&
		p.draft[len(s.prefix):len(p.draft)-len(s.suffix)] == c.Text
}

func (p *panel) showSelectionDraft() bool {
	return p.span != nil && (p.composing || p.local() || p.blocked)
}

func (p *panel) hiddenByDraft(i int) bool {
	return p.span != nil && i > p.span.first && i <= p.span.last && p.showSelectionDraft()
}

func (p *panel) highlight(i int) (int, int, bool) {
	var first, last, a, z int
	if s := p.span; s != nil && !p.showSelectionDraft() {
		first, last, a, z = s.first, s.last, s.a, s.z
	} else if d := p.drag; d != nil {
		first, last, a, z = d.from, d.to, d.anchor, d.head
		if first > last {
			first, last, a, z = last, first, z, a
		}
	} else {
		return 0, 0, false
	}
	if i < first || i > last || i >= len(p.doc.Blocks) {
		return 0, 0, false
	}
	if i != first {
		a = 0
	}
	if i != last {
		z = len(p.doc.Blocks[i].Text)
	}
	return a, z, true
}

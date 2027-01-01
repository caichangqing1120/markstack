package main

import (
	"strings"

	"markstack/internal/editorhost"
	"markstack/internal/editorhost/protocol"
)

func blockText(b protocol.Block, cell int) string {
	if cell >= 0 && cell < len(b.Cells) {
		return b.Cells[cell].Text
	}
	return b.Text
}

func isInsertion(action string) bool {
	switch action {
	case "append", "before", "after", "range":
		return true
	}
	return false
}

func structural(action string) bool {
	switch action {
	case "up", "down", "delete":
		return true
	}
	return false
}

func (p *panel) insertChange() *protocol.Change {
	c := p.insert
	c.Text = p.draft
	return &c
}

func (p *panel) beginInsert(action string, end int) {
	if !p.idle() || p.blocked || p.selected < 0 || p.doc.ReadOnly || p.preview || p.adding {
		return
	}
	i := p.selected
	var initial string
	if action == "range" {
		var ok bool
		initial, ok = (editorhost.Buffer{Source: string(p.doc.Markdown)}).ParagraphRange(i, end)
		if !ok {
			p.code = "unsafe"
			return
		}
	}
	p.beginAppend()
	p.insert = protocol.Change{Action: action, Index: i, End: end}
	p.draft = initial
}

func (p *panel) chooseCell(cell int) {
	if !p.idle() || p.blocked || p.selected < 0 || cell < 0 || cell >= len(p.doc.Blocks[p.selected].Cells) {
		return
	}
	p.cell = cell
	p.start, p.end, p.fieldReady, p.focus = 0, 0, false, true
	p.draft = blockText(p.doc.Blocks[p.selected], cell)
}

// Match in visual document order, including read-only content. Offsets stay
// UTF-8 byte positions until the backend maps the selection to the host.
func (p *panel) find(query string) {
	if query == "" || p.composing || p.blocked {
		return
	}
	if p.adding {
		at := strings.Index(p.draft[min(p.end, len(p.draft)):], query)
		if at >= 0 {
			at += min(p.end, len(p.draft))
		} else {
			at = strings.Index(p.draft, query)
		}
		p.noMatch = at < 0
		if at >= 0 {
			p.start, p.end, p.selectHit = at, at+len(query), true
		}
		return
	}
	if !p.idle() {
		return
	}
	n := len(p.doc.Blocks)
	if n == 0 {
		return
	}
	first := max(0, p.selected, p.match)
	for step := 0; step <= n; step++ {
		i := (first + step) % n
		b := p.doc.Blocks[i]
		for j := 0; j < max(1, len(b.Cells)); j++ {
			text := blockText(b, j)
			if !b.Editable && len(b.Cells) == 0 {
				text = b.Preview
			}
			start := 0
			if step == 0 && (i == p.selected || i == p.match) {
				if j < p.cell {
					continue
				}
				if j == p.cell {
					start = min(p.end, len(text))
				}
			}
			at := strings.Index(text[start:], query)
			if at < 0 {
				continue
			}
			if i != p.selected {
				p.selectBlock(-1)
				if b.Editable {
					p.selectBlock(i)
				}
			}
			if b.Editable && len(b.Cells) > 0 && p.cell != j {
				p.chooseCell(j)
			}
			p.cell = j
			p.start, p.end, p.selectHit = start+at, start+at+len(query), b.Editable
			p.finding, p.noMatch, p.match = true, false, i
			return
		}
	}
	p.noMatch = true
}

func (p *panel) styled(k string) bool {
	if p.selected < 0 || p.start >= p.end {
		return false
	}
	for _, s := range p.doc.Blocks[p.selected].Styles {
		if s.Kind == k && s.Start <= p.start && s.End >= p.end {
			return true
		}
	}
	return false
}

func (p *panel) extendRange() {
	if !p.adding || p.insert.Action != "range" || p.composing || p.blocked || p.pending != nil || p.command != nil {
		return
	}
	b := editorhost.Buffer{Source: string(p.doc.Markdown)}
	old, ok := b.ParagraphRange(p.insert.Index, p.insert.End)
	next, valid := b.ParagraphRange(p.insert.Index, p.insert.End+1)
	if !ok || !valid || !strings.HasPrefix(next, old) {
		p.code = "unsafe"
		return
	}
	if len(p.draft)+len(next)-len(old) > editorhost.MaxInput {
		p.code = "limit"
		return
	}
	p.insert.End++
	p.draft += next[len(old):]
	p.focus, p.fieldReady, p.code = true, false, ""
}

// Viva retains at most 256 Markdown controls. Leave space for the old
// view during a redraw, and keep the active editor outside recycled rows.
func (p *panel) virtual() bool { return len(p.doc.Blocks) > 128 }

func dockField(rows []protocol.Block, i int) bool {
	b := rows[i]
	return len(rows) > 128 || b.Kind == "heading" || len(b.Styles) > 0 || b.Image || len(b.Cells) > 0
}

func (p *panel) isCode() bool {
	return !p.adding && p.selected >= 0 && p.selected < len(p.doc.Blocks) && p.doc.Blocks[p.selected].Kind == "fenced-code"
}

func (p *panel) clearField() {
	if p.selected < 0 || !p.offerClear || p.blocked || p.doc.ReadOnly || p.composing || p.pending != nil || p.command != nil {
		return
	}
	p.input("", false, 0, 0)
	p.focus, p.fieldReady, p.offerClear = true, false, false
}

// The input contains only the editable text. Keep its list marker visible
// beside the field without ever adding the marker to the editable value.
func editingMarker(b protocol.Block) string {
	if b.Kind != "list-item" {
		return ""
	}
	if b.Task {
		if b.Checked {
			return "☑"
		}
		return "☐"
	}
	raw := strings.TrimLeft(strings.TrimPrefix(b.Preview, "\ufeff"), " \t")
	n := 0
	for n < len(raw) && raw[n] >= '0' && raw[n] <= '9' {
		n++
	}
	if n > 0 && n <= 9 && n < len(raw) && (raw[n] == '.' || raw[n] == ')') {
		return raw[:n+1]
	}
	return "•"
}

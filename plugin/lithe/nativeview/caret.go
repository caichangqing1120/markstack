package main

import (
	"markstack/internal/editorhost/protocol"
	"strings"
	"unicode/utf8"
)

// follow translates one confirmed input into the new page and visible
// caret. If the field still matches, leave Viva's native history intact.
func (p *panel) follow(r *protocol.Reply, submitted string) bool {
	f := r.Focus
	i := f.Index - r.Page*protocol.PageSize
	if i < 0 || i >= len(r.Blocks) || f.Trailing < 0 || f.Trailing > 64<<10 {
		return false
	}
	row := &r.Blocks[i]
	if !row.Editable || len(row.Cells) > 0 {
		if p.draft != submitted {
			return false
		}
		p.selected, p.draft, p.focus = -1, "", false
		return true
	}
	row.Text += strings.Repeat("\n", f.Trailing)
	if f.Caret < 0 || f.Caret > len(row.Text) || !utf8.ValidString(row.Text[:f.Caret]) {
		return false
	}
	if p.doc.Page == r.Page && p.selected == i && row.Text == submitted {
		return true
	}
	text, start, end := row.Text, f.Caret, f.Caret
	// A split can finish after the user has continued typing in the middle
	// of the new item. Rebase only the exact suffix confirmed by the host.
	cut := strings.LastIndexByte(submitted, '\n') + 1
	if row.Kind == "list-item" && cut > 0 && text == submitted[cut:] &&
		strings.HasPrefix(p.draft, submitted[:cut]) && p.start >= cut && p.end >= p.start && p.end <= len(p.draft) {
		text, start, end = p.draft[cut:], p.start-cut, p.end-cut
	} else if p.draft != submitted {
		if submitted == "" || !strings.HasPrefix(p.draft, submitted) || f.Caret != len(text) {
			return false
		}
		text += p.draft[len(submitted):]
		start, end = len(text), len(text)
	}
	p.resetScroll = p.doc.Page != r.Page
	p.cell, p.confirmDelete, p.linking, p.more = 0, false, false, false
	p.match, p.finding, p.focusFind = -1, false, false
	p.selected, p.draft, p.start, p.end = i, text, start, end
	p.focus, p.fieldReady, p.selectHit, p.offerClear = true, false, true, false
	return true
}

// An IME can deliver a committed candidate and Return in one frame.
// Only consume a newline at the exact marked range; never commit preedit.
func (p *panel) commitCandidate(value string) string {
	prefix, suffix := p.markedPrefix, p.markedSuffix
	p.markedPrefix, p.markedSuffix = "", ""
	if value == p.draft || !strings.HasPrefix(value, prefix) || !strings.HasSuffix(value, "\n"+suffix) || len(value) <= len(prefix)+len(suffix) {
		return value
	}
	at := len(value) - len(suffix) - 1
	p.focus, p.fieldReady, p.selectHit = true, false, true
	if at == len(prefix) {
		return p.draft
	}
	p.start, p.end = at, at
	return value[:at] + suffix
}

func incompleteMarker(text string) bool {
	// A lone dash after a paragraph can temporarily parse as a Setext underline.
	s := strings.TrimSpace(text[strings.LastIndexByte(text, '\n')+1:])
	if s == "" {
		return false
	}
	if len(s) <= 6 && strings.Trim(s, "#") == "" {
		return true
	}
	if s == "-" || s == "+" || s == "*" || s == ">" {
		return true
	}
	if len(s) > 1 && len(s) <= 10 && strings.ContainsAny(s[len(s)-1:], ".)") && strings.Trim(s[:len(s)-1], "0123456789") == "" {
		return true
	}
	// The first closing * of **bold** temporarily looks like emphasis.
	return strings.HasPrefix(s, "**") && strings.HasSuffix(s, "*") && !strings.HasSuffix(s, "**")
}

// Remember a click made while the previous field still has a write in
// flight. Never move focus to a row that changed identity during a split.
type blockChoice struct {
	index, count int
	preview      string
	cell         *cellChoice
}

func (p *panel) finishSwitch() {
	to := p.switchTo
	if to == nil {
		return
	}
	if p.blocked || to.count != len(p.doc.Blocks) {
		p.switchTo = nil
	} else if to.cell != nil {
		p.finishCellSwitch(to)
	} else if p.doc.Blocks[to.index].Preview != to.preview {
		p.switchTo = nil
	} else if p.idle() {
		p.selectBlock(to.index)
		if row := p.rows[to.index]; row != nil && row.ready {
			p.focus = false
			p.fieldSeed = p.draft
		}
	}
}

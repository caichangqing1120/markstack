package main

import (
	"strings"
	"unicode/utf8"

	"markstack/internal/editorhost/protocol"
)

// The view has one outstanding request. Continued typing replaces the next
// draft, never the immutable change currently awaiting the host's answer.
type panel struct {
	docked                                 bool
	pictureHandles                         []uint64
	retire                                 []uint64
	more                                   bool
	sourceAfterSave                        bool
	finishPending, finishRefused           bool
	markedPrefix, markedSuffix             string
	cell                                   int
	insert                                 protocol.Change
	confirmDelete, linking, focusLink      bool
	match                                  int
	autoOpen                               bool
	fieldReady, offerClear                 bool
	fieldSeed                              string
	finding, focusFind, noMatch, selectHit bool
	adding                                 bool
	resumable, resuming, copyOnly          bool
	title                                  string
	chinese                                bool
	doc                                    protocol.Reply
	selected                               int
	draft                                  string
	start, end                             int
	composing, focus, preview, resetScroll bool
	serial                                 uint64
	pending, command                       *protocol.Request
	received                               *protocol.Reply
	discardDraft                           string
	dropping, rejectedInput                bool
	code                                   string
	blocked, saveNext                      bool
}

func newPanel() *panel { return &panel{selected: -1, match: -1} }

func (p *panel) load(r protocol.Reply) {
	p.finding, p.focusFind, p.noMatch, p.selectHit = false, false, false, false
	p.retire = append(p.retire, p.pictureHandles...)
	p.pictureHandles = make([]uint64, len(r.Pictures))
	p.doc = r
	p.finishPending, p.finishRefused = false, false
	p.insert = protocol.Change{}
	p.confirmDelete, p.linking, p.match, p.cell = false, false, -1, 0
	p.fieldReady, p.offerClear, p.fieldSeed = false, false, ""
	p.adding, p.resumable, p.copyOnly = false, false, false
	p.selected = -1
	p.draft = ""
	p.rejectedInput = false
	p.composing = false
	p.start, p.end = 0, 0
	p.blocked, p.saveNext = false, false
	p.code = ""
}

func (p *panel) local() bool {
	if p.adding {
		return p.draft != ""
	}
	return p.selected >= 0 && p.selected < len(p.doc.Blocks) && p.draft != blockText(p.doc.Blocks[p.selected], p.cell)
}

func (p *panel) idle() bool {
	return !p.composing && p.pending == nil && p.command == nil && !p.saveNext && !p.local()
}

func (p *panel) selectBlock(i int) {
	if i == -1 && !p.idle() && !p.composing {
		p.finishRefused = p.blocked
		p.finishPending = !p.blocked
		return
	}
	if !p.idle() || p.adding || i >= len(p.doc.Blocks) || i < -1 {
		return
	}
	if i >= 0 {
		if !p.doc.Blocks[i].Editable {
			return
		}
		p.cell = 0
		p.more = false
		p.docked = dockField(p.doc.Blocks, i)
		p.draft = blockText(p.doc.Blocks[i], 0)
	} else {
		p.draft = ""
	}
	p.start, p.end = 0, 0
	p.finding, p.focusFind, p.noMatch, p.selectHit = false, false, false, false
	p.fieldReady, p.offerClear = false, false
	p.selected, p.focus = i, i >= 0
	p.finishPending, p.finishRefused = false, false
	p.confirmDelete, p.linking, p.match = false, false, -1
	p.rejectedInput = false
	if !p.blocked {
		p.code = ""
	}
}

func (p *panel) input(text string, composing bool, start, end int) {
	if p.selected < 0 && !p.adding {
		return
	}
	p.composing = composing
	if composing || text != p.draft {
		p.sourceAfterSave = false
		p.finishPending, p.finishRefused = false, false
	}
	// A toolbar click can precede the editor in this same draw. Never
	// format the previous selection after a text event has superseded it.
	if (composing || text != p.draft) && p.command != nil && p.command.Op == "apply" {
		p.command = nil
	}
	if composing {
		return
	}
	p.start, p.end = start, end
	if text != p.draft {
		p.confirmDelete, p.linking = false, false
		p.rejectedInput, p.offerClear = false, false
		p.draft = text
		if !p.copyOnly && (p.code == "unsafe" || p.code == "busy" || p.code == "limit") {
			p.blocked = false
		}
		if !p.blocked {
			p.code = ""
		}
	}
}

// The native field refuses an over-budget snapshot before declaring its
// control. Re-seed the last readable input on the next draw. In particular,
// never save the old value on behalf of a click in this rejected frame.
func (p *panel) rejectInput() {
	p.sourceAfterSave = false
	p.fieldReady, p.offerClear = false, false
	p.rejectedInput, p.focus, p.composing = true, true, false
	p.saveNext, p.command = false, nil
	p.dropping, p.discardDraft = false, ""
}

func (p *panel) navigate(op string, page int) {
	// The host can finish writing the file one frame before we receive
	// the acknowledgement. Keep the click until this exact save succeeds.
	if op == "source" && p.pending != nil && p.pending.Op == "save" && !p.composing && !p.blocked {
		p.sourceAfterSave = true
		return
	}
	// Revealing the original tab does not replace this view's draft.
	reveal := op == "source" && p.blocked && !p.composing && p.pending == nil && p.command == nil
	if !p.idle() && !reveal {
		return
	}
	p.command = &protocol.Request{Op: op, Page: max(0, page)}
}

func (p *panel) beginAppend() {
	if !p.idle() || p.doc.ReadOnly || p.preview || p.blocked {
		return
	}
	p.finding, p.focusFind, p.noMatch, p.selectHit = false, false, false, false
	p.fieldReady, p.offerClear = false, false
	p.insert = protocol.Change{Action: "append"}
	p.selected, p.adding, p.focus, p.draft = -1, true, true, ""
	p.rejectedInput = false
	p.start, p.end = 0, 0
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

func (p *panel) save() {
	if p.composing || p.doc.ReadOnly || p.blocked || p.command != nil || p.preview || p.selected < 0 && p.adding && p.draft == "" {
		return
	}
	if p.pending != nil {
		switch p.pending.Op {
		case "apply":
			// Save after this write even when it is an append.
		case "save":
			// Coalesce duplicate clicks, but honor a new save after typing.
			if p.pending.Change == nil && !p.local() ||
				p.pending.Change != nil && p.pending.Change.Text == p.draft {
				return
			}
		default:
			return
		}
	}
	p.saveNext = true
	p.rejectedInput = false
}

func (p *panel) action(i int, kind string) {
	if !p.idle() || p.adding || p.blocked || i < 0 || i >= len(p.doc.Blocks) || !p.doc.Blocks[i].Editable {
		return
	}
	if (kind == "link" || kind == "**" || kind == "*" || kind == "~~" || kind == "==" || kind == "`") && (i != p.selected || p.start == p.end) {
		p.code = "selection"
		return
	}
	p.command = &protocol.Request{Op: "apply", Page: p.doc.Page, Change: &protocol.Change{
		Index: i, Action: kind, Start: p.start, End: p.end}}
}

// next is called only after the current frame's text input state is known.
func (p *panel) next() (protocol.Request, bool) {
	if p.pending != nil || p.composing {
		return protocol.Request{}, false
	}
	var q protocol.Request
	if p.command != nil {
		q = *p.command
		p.command = nil
	} else if !p.blocked && (p.local() && !p.adding || p.saveNext) {
		if !p.saveNext && !p.finishPending && !p.adding && p.doc.Blocks[p.selected].Kind == "paragraph" && incompleteMarker(p.draft) {
			// A lone marker can temporarily parse as an empty list or
			// read-only heading. Wait for its content or an explicit commit.
			return protocol.Request{}, false
		}
		q.Op, q.Page = "apply", p.doc.Page
		if p.saveNext {
			q.Op = "save"
			p.saveNext = false
		}
		if p.local() {
			if p.adding {
				q.Change = p.insertChange()
			} else {
				q.Change = &protocol.Change{Index: p.selected, Text: p.draft, Start: p.start, End: p.end}
				if f := p.doc.Focus; f != nil && f.Index == q.Change.Index {
					q.Change.Trailing = f.Trailing
				}
				if cells := p.doc.Blocks[p.selected].Cells; len(cells) > p.cell {
					cell := cells[p.cell]
					q.Change.Action = "cell"
					q.Change.Row, q.Change.Column = cell.Row, cell.Column
				}
			}
		}
	} else {
		return protocol.Request{}, false
	}
	q.Title, q.Target, q.Canvas = p.title, p.doc.Target, true
	p.serial++
	p.pending = &q
	return q, true
}

func (p *panel) complete(r protocol.Reply) {
	q := p.pending
	if q == nil {
		return
	}
	p.pending = nil
	defer func() {
		if p.finishPending {
			if p.blocked {
				p.finishPending, p.finishRefused = false, true
			} else if p.idle() {
				p.selectBlock(-1)
			}
		}
	}()
	if q.Op == "save" || q.Op == "apply" {
		r.Pictures = p.doc.Pictures
	}
	if p.sourceAfterSave {
		p.sourceAfterSave = false
		defer func() {
			if r.Saved && r.Code == "" && !p.blocked && p.idle() {
				p.navigate("source", 0)
			}
		}()
	}
	// A transient failure revealing source must not clear a draft conflict.
	if r.Code != "" && p.blocked && q.Op == "source" {
		return
	}
	if q.Op == "link" {
		if r.Code != "" {
			p.code = r.Code
		}
		return
	}
	if r.Code != "" {
		if !r.Applied && q.Change != nil && q.Change.Action != "" && q.Change.Action != "cell" && !p.adding && r.Code == "unsafe" {
			p.code = r.Code
			p.saveNext = false
			return
		}
		p.code, p.blocked, p.saveNext = r.Code, true, false
		p.dropping, p.discardDraft = false, ""
		if r.Code == "unsafe" && q.Change != nil && q.Change.Action == "" && p.draft != q.Change.Text {
			p.blocked, p.code = false, ""
		}
		if !r.Applied {
			return
		}
	}
	switch q.Op {
	case "open":
		p.code, p.blocked = "opened", false
	case "source":
		if !p.blocked {
			p.code = ""
		}
	case "read", "preview":
		// A refresh can overlap user input. Only an explicit discard of
		// this exact draft may replace a changed field with host data.
		changed := p.dropping && p.discardDraft != p.draft
		drop := p.dropping && !changed
		p.dropping, p.discardDraft = false, ""
		if changed || p.composing || (p.local() && !drop) {
			return
		}
		p.preview = q.Op == "preview"
		p.resetScroll = p.doc.Page != r.Page
		first := p.doc.ID == ""
		p.load(r)
		if first || p.resuming {
			p.resuming = false
			drafts.recover(p)
		}
	case "apply", "save":
		if r.ID == "" || r.ID != q.ID || r.Title != q.Title {
			p.code, p.blocked, p.saveNext = "stale", true, false
			return
		}
		if q.Change != nil && p.adding && isInsertion(q.Change.Action) && (r.Applied || r.Code == "") {
			if p.composing || p.draft != q.Change.Text {
				// The appended text is already in the host. Keep the input
				// alive and don't replay the whole paragraph as a new append.
				p.doc = r
				p.copyOnly = true
				p.code, p.blocked, p.saveNext = "stale", true, false
				return
			}
			saveAfterAppend := p.saveNext && r.Code == "" && !r.Saved
			p.load(r)
			p.saveNext = saveAfterAppend
			p.code = r.Code
			p.blocked = r.Code != ""
			if r.Saved && !p.local() && !p.saveNext {
				p.code = "saved"
			}
			return
		}
		if r.Focus != nil && r.Applied && q.Change != nil && q.Change.Action == "" {
			if !p.follow(&r, q.Change.Text) {
				// Keep an ambiguous newer edit available to copy. Never replay
				// the original field against a different paragraph.
				p.copyOnly, p.blocked, p.code, p.saveNext = true, true, "recovered", false
				return
			}
		} else if q.Change == nil && p.doc.Focus != nil && p.doc.Focus.Trailing > 0 && p.doc.Page == r.Page {
			// Saving without editing does not change the projection.
			r.Focus, r.Blocks = p.doc.Focus, p.doc.Blocks
		}
		// Never replace a newer draft with the text from an older response.
		if q.Change != nil && structural(q.Change.Action) {
			if p.composing || p.local() {
				p.copyOnly, p.blocked, p.code, p.saveNext = true, true, "stale", false
				return
			}
			save := p.saveNext && r.Code == ""
			p.load(r)
			p.saveNext = save
			p.code = r.Code
			p.blocked = r.Code != ""
			return
		}
		if r.Focus == nil && p.selected >= 0 && p.selected < len(r.Blocks) && len(p.doc.Blocks[p.selected].Cells) > 0 {
			old, updated := p.doc.Blocks[p.selected].Cells, r.Blocks[p.selected].Cells
			if p.cell >= len(updated) || updated[p.cell].Row != old[p.cell].Row || updated[p.cell].Column != old[p.cell].Column {
				p.blocked, p.code, p.saveNext = true, "stale", false
				return
			}
		}
		if r.Focus == nil && p.selected >= 0 && (p.selected >= len(r.Blocks) || !r.Blocks[p.selected].Editable || r.Page != q.Page ||
			q.Change != nil && (q.Change.Action == "" || q.Change.Action == "cell") && blockText(r.Blocks[p.selected], p.cell) != q.Change.Text) {
			p.blocked, p.code, p.saveNext = true, "stale", false
			return
		}
		p.doc = r
		if p.selected >= 0 && !p.docked && !p.composing && !p.local() && q.Change != nil && q.Change.Action != "" {
			row := r.Blocks[p.selected]
			if row.Kind == "heading" || len(row.Styles) > 0 {
				p.docked, p.focus, p.fieldReady, p.selectHit = true, true, false, true
			}
		}
		if r.Code == "" {
			p.code, p.blocked = "", false
			if r.Saved && !p.local() && !p.saveNext {
				p.code = "saved"
			}
		}
	}
}

func dockField(rows []protocol.Block, i int) bool {
	b := rows[i]
	return len(rows) > 12 || b.Kind == "heading" || len(b.Styles) > 0 || b.Image || len(b.Cells) > 0
}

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
	dock := dockField(r.Blocks, i)
	if p.doc.Page == r.Page && p.selected == i && row.Text == submitted && p.docked == dock {
		return true
	}
	text, at := row.Text, f.Caret
	if p.draft != submitted {
		if submitted == "" || !strings.HasPrefix(p.draft, submitted) || at != len(text) {
			return false
		}
		text += p.draft[len(submitted):]
		at = len(text)
	}
	p.resetScroll = p.doc.Page != r.Page
	p.docked, p.cell, p.confirmDelete, p.linking, p.more = dock, 0, false, false, false
	p.match, p.finding, p.focusFind = -1, false, false
	p.selected, p.draft, p.start, p.end = i, text, at, at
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
	s := strings.TrimSpace(text)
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

func main() {}

package main

import (
	"markstack/internal/editorhost/protocol"
)

// The view has one outstanding request. Continued typing replaces the next
// draft, never the immutable change currently awaiting the host's answer.
type panel struct {
	formatOpen                             bool
	dark                                   bool
	editorSaveRequested                    bool
	trackingMatch, awaitJump               bool
	drag                                   *pointerRange
	frameID                                uint64
	span                                   *paragraphSelection
	reveal                                 bool
	switchTo                               *blockChoice
	custom, refreshing                     bool
	boundID                                string
	notice                                 *protocol.DocumentEvent
	rows                                   map[int]*writingRow
	tableRows                              map[cellKey]*writingRow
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
	p.formatOpen = false
	p.reveal, p.trackingMatch, p.awaitJump = false, false, false
	p.drag = nil
	p.span = nil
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
	if p.span != nil {
		return p.draft != p.span.original
	}
	if p.adding {
		return p.draft != ""
	}
	return p.selected >= 0 && p.selected < len(p.doc.Blocks) && p.draft != blockText(p.doc.Blocks[p.selected], p.cell)
}

func (p *panel) idle() bool {
	return !p.composing && p.pending == nil && p.command == nil && !p.saveNext && !p.local()
}

func (p *panel) selectBlock(i int) {
	p.switchTo = nil
	if i >= 0 && i < len(p.doc.Blocks) && !p.idle() && !p.adding && !p.blocked && !p.composing && p.selected >= 0 && p.doc.Blocks[i].Editable && p.command == nil && (p.pending == nil || p.pending.Op == "apply" || p.pending.Op == "save") {
		p.switchTo = &blockChoice{index: i, count: len(p.doc.Blocks), preview: p.doc.Blocks[i].Preview}
		p.finishPending, p.finishRefused = false, false
		return
	}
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
		p.draft = blockText(p.doc.Blocks[i], 0)
	} else {
		p.draft = ""
	}
	p.span = nil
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
		p.switchTo = nil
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
	p.span = nil
	p.insert = protocol.Change{Action: "append"}
	p.selected, p.adding, p.focus, p.draft = -1, true, true, ""
	p.rejectedInput = false
	p.start, p.end = 0, 0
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
			if p.matchesDraft(p.pending.Change) {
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
	p.syncDocument()
	var q protocol.Request
	if p.command != nil {
		q = *p.command
		p.command = nil
	} else if !p.blocked && (p.local() && !p.adding || p.saveNext) {
		if !p.saveNext && !p.finishPending && p.switchTo == nil && !p.adding && p.doc.Blocks[p.selected].Kind == "paragraph" && incompleteMarker(p.draft) {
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
			if p.span != nil {
				q.Change = p.span.change(p.draft)
				if q.Change == nil {
					p.code, p.blocked, p.saveNext = "unsafe", true, false
					return protocol.Request{}, false
				}
			} else if p.adding {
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
	if p.boundID != "" {
		q.Bound, q.ID = true, p.boundID
	}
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
	refreshing := p.refreshing
	p.refreshing = false
	if q.Bound && (q.Op == "read" || q.Op == "preview") && r.Code == "" && (r.ID != p.boundID || r.Title != p.title) {
		r = protocol.Reply{Code: "closed"}
	}
	defer func() {
		p.finishSwitch()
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
		if !r.Applied && q.Change != nil && q.Change.Action != "" && q.Change.Action != "cell" && q.Change.Action != "selection" && !p.adding && r.Code == "unsafe" {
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
			if refreshing && p.doc.Target != r.Target {
				p.code, p.blocked, p.saveNext = "stale", true, false
			}
			return
		}
		p.preview = q.Op == "preview"
		if p.preview && len(r.Markdown) != 0 {
			r.Source, r.Markdown = string(r.Markdown), nil
		}
		p.resetScroll = p.doc.Page != r.Page
		if refreshing {
			p.refresh(r)
			return
		}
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
		if q.Change != nil && q.Change.Action == "selection" {
			p.acceptSelection(q.Change, r)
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
		if c := q.Change; c != nil && c.Index == p.selected && c.Action != "" && c.Action != "cell" && c.Action != "task" && !p.local() && !p.blocked && p.switchTo == nil && !p.finishPending {
			p.selectHit = true
		}
		if r.Code == "" {
			p.code, p.blocked = "", false
			if r.Saved && !p.local() && !p.saveNext {
				p.code = "saved"
			}
		}
	}
}

func main() {}

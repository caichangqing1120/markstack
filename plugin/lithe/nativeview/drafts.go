package main

import (
	"sync"

	"markstack/internal/editorhost/protocol"
)

// Lithe may close a tab while the backend still has an outstanding edit.
// Keep only committed, unacknowledged text in memory, never IME marked
// text or whole documents. No unsaved text is written to a private file.
var drafts draftCache

type draftCache struct {
	mu    sync.Mutex
	items []pendingDraft
}
type pendingDraft struct {
	scope, token, text string
	page, index, cell  int
	insert             protocol.Change
	adding, copyOnly   bool
}

func (c *draftCache) remember(p *panel) {
	// A local undo can return to the old snapshot while an earlier
	// replacement is still being applied in the host.
	reverting := p.pending != nil && p.pending.Change != nil && (p.pending.Change.Action == "" || p.pending.Change.Action == "cell" || p.pending.Change.Action == "selection") &&
		!p.matchesDraft(p.pending.Change) && p.selected >= 0
	if p.doc.Scope == "" || (!p.local() && !reverting) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d := pendingDraft{scope: p.doc.Scope, token: p.doc.Token, text: p.draft, page: p.doc.Page, index: p.selected, cell: p.cell, insert: p.insert, adding: p.adding, copyOnly: p.copyOnly || p.span != nil}
	for i, item := range c.items {
		if item.scope == d.scope {
			c.items[i] = d
			return
		}
	}
	// Cap at 16 input buffers, at most one MiB of text in the entire process.
	if len(c.items) == 16 {
		copy(c.items, c.items[1:])
		c.items = c.items[:15]
	}
	c.items = append(c.items, d)
}

func (c *draftCache) recover(p *panel) {
	if p.doc.Scope == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, d := range c.items {
		if d.scope != p.doc.Scope {
			continue
		}
		if !d.adding && p.doc.Page != d.page && d.page*protocol.PageSize < p.doc.Total {
			p.resuming = true
			p.navigate("read", d.page)
			return
		}
		c.items[i] = c.items[len(c.items)-1]
		c.items[len(c.items)-1] = pendingDraft{}
		c.items = c.items[:len(c.items)-1]
		same := !d.adding && d.page == p.doc.Page && d.index >= 0 && d.index < len(p.doc.Blocks)
		if same && blockText(p.doc.Blocks[d.index], d.cell) == d.text {
			return
		}
		p.resumable = !d.copyOnly && p.doc.Token == d.token && !p.doc.ReadOnly && (d.adding || same && p.doc.Blocks[d.index].Editable)
		p.copyOnly = !p.resumable
		p.selected = -1
		if same && p.doc.Blocks[d.index].Editable && p.resumable {
			p.selected, p.cell = d.index, d.cell
		} else {
			p.adding = true
		}
		p.insert = d.insert
		p.draft, p.blocked, p.focus = d.text, true, true
		p.code = "recovered"
		return
	}
}

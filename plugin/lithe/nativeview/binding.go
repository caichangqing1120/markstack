package main

import (
	"encoding/json"
	"io/fs"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/editorhost/protocol"
)

// A file editor is bound exactly once by the host, before its first draw.
// Keep the ID separate from doc until a verified first snapshot arrives.
func (p *panel) bindDocument(raw []byte) bool {
	var d struct {
		ID   string `json:"documentID"`
		Path string `json:"path"`
	}
	if p.title != "" || p.boundID != "" || !utf8.Valid(raw) || json.Unmarshal(raw, &d) != nil ||
		d.ID == "" || strings.IndexFunc(d.ID, unicode.IsControl) >= 0 || !fs.ValidPath(d.Path) ||
		strings.ContainsAny(d.Path, "\\:") || strings.IndexFunc(d.Path, unicode.IsControl) >= 0 {
		return false
	}
	switch strings.ToLower(path.Ext(d.Path)) {
	case ".md", ".markdown":
	default:
		return false
	}
	p.boundID, p.title = d.ID, protocol.Caption(d.Path)
	p.navigate("read", 0)
	return true
}

// Native notifications are delivered before the field is sampled. Defer
// their effects until composition and any earlier write have settled.
func (p *panel) changed(e protocol.DocumentEvent) {
	if p.boundID != "" && p.boundID == e.ID && (e.Closed || e.Version >= p.doc.Version) && (p.notice == nil || !p.notice.Closed && (e.Closed || e.Version >= p.notice.Version)) {
		p.notice = &e
	}
}

func (p *panel) syncDocument() {
	e := p.notice
	if e == nil || p.doc.ID == "" || p.blocked {
		return
	}
	p.notice = nil
	if e.Closed {
		p.code, p.blocked, p.saveNext, p.command = "closed", true, false, nil
		return
	}
	if e.Version < p.doc.Version {
		return
	}
	if e.Version == p.doc.Version && e.ReadOnly == p.doc.ReadOnly {
		// An edit echo can arrive after the same revision was saved.
		if p.doc.Saved && e.Dirty {
			return
		}
		if p.doc.Dirty && !e.Dirty && !p.local() && p.code == "" {
			p.code = "saved"
			p.doc.Saved = true
		}
		p.doc.Dirty = e.Dirty
		if e.Dirty && p.code == "saved" {
			p.code = ""
		}
		return
	}
	if p.local() || p.adding {
		p.code, p.blocked, p.saveNext, p.command = "stale", true, false, nil
		return
	}
	op := "read"
	if p.preview {
		op = "preview"
	}
	if p.command != nil && (p.command.Op == "read" || p.command.Op == "preview") {
		return
	}
	p.refreshing = true
	p.command = &protocol.Request{Op: op, Page: p.doc.Page}
}

// Keep the native field and caret when another paragraph changed. For
// undo/redo of the active paragraph, reset only that field's history.
func (p *panel) refresh(r protocol.Reply) {
	i, cell, start, end := p.selected, p.cell, p.start, p.end
	old, docked, seed := p.draft, p.docked, p.fieldSeed
	find, match := p.finding, p.match
	p.load(r)
	p.finding = find
	if i < 0 || i >= len(r.Blocks) || !r.Blocks[i].Editable || cell > 0 && cell >= len(r.Blocks[i].Cells) {
		return
	}
	row := r.Blocks[i]
	p.selected, p.cell, p.docked = i, cell, dockField(r.Blocks, i)
	p.draft = blockText(row, cell)
	if match == i {
		p.match = i
	}
	p.fieldSeed = seed
	if old == p.draft && docked == p.docked {
		p.start, p.end = start, end
		return
	}
	clamp := func(pos int) int {
		pos = max(0, min(pos, len(p.draft)))
		for pos > 0 && pos < len(p.draft) && !utf8.RuneStart(p.draft[pos]) {
			pos--
		}
		return pos
	}
	p.start, p.end = clamp(start), clamp(end)
	p.focus, p.selectHit = true, true
}

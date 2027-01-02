package main

import (
	"bytes"

	"markstack/internal/editorhost"
	"markstack/internal/editorhost/protocol"
)

// Only share a complete projection of identical source, never a transient
// trailing-line projection or the result of a change that follow may mutate.
// All metadata (including version, dirty and saved) belongs to the new reply.
func (p *panel) projectReply(r *protocol.Reply) {
	old := &p.doc
	if old.ID != "" && r.ID == old.ID && r.Scope == old.Scope && r.Path == old.Path &&
		r.Page == old.Page && old.ReadOnly == r.ReadOnly && old.Blocks != nil &&
		!p.preview && r.Focus == nil && (old.Focus == nil || old.Focus.Trailing == 0) &&
		bytes.Equal(old.Markdown, r.Markdown) {
		r.Blocks = old.Blocks
	} else {
		blocks, err := (editorhost.Buffer{Source: string(r.Markdown)}).Canvas(r.ReadOnly)
		if err != nil {
			*r = protocol.Reply{Code: "unsafe"}
			return
		}
		r.Blocks = blocks
	}
	r.Total = len(r.Blocks)
}

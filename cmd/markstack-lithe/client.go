package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"markstack/internal/editorhost"
	"markstack/internal/editorhost/protocol"
)

type client struct {
	ctx  lithe.WorkspaceContext
	host *lithe.Host
}

type snapshot struct {
	focus    *protocol.Focus
	Document summary `json:"document"`
	Text     *string `json:"text"`
}

func (c client) request(method string, params map[string]any, result any) error {
	full := "lithe/host/" + method
	supported, err := c.host.Supports(full)
	if err != nil {
		return err
	}
	if !supported {
		return problem("unsupported")
	}
	if params == nil {
		params = make(map[string]any)
	}
	params["context"] = c.ctx
	raw, err := c.host.Request(full, params)
	if err != nil {
		return err
	}
	if len(raw) == 0 || !utf8.Valid(raw) || json.Unmarshal(raw, result) != nil {
		return problem("failed")
	}
	return nil
}

func (c client) read(id string) (snapshot, error) {
	var s snapshot
	err := c.request("documents/getSnapshot", map[string]any{"documentID": id}, &s)
	if err != nil {
		return s, err
	}
	if s.Text == nil || !validDocument(s.Document) || s.Document.ID != id || strings.ContainsRune(*s.Text, 0) {
		return s, problem("closed")
	}
	if len(*s.Text) > editorhost.MaxSnapshot {
		return s, editorhost.ErrTooLarge
	}
	// Lithe 0.8 counts standalone CR as a column. 0.9 counts it as a
	// line break. Never submit a range that could address different text.
	if strings.Count(*s.Text, "\r") != strings.Count(*s.Text, "\r\n") {
		return s, problem("lineEnding")
	}
	return s, nil
}

func (c client) open() (protocol.Reply, error) {
	var reply protocol.Reply
	var d summary
	if err := c.request("editor/getActive", nil, &d); err != nil {
		return reply, err
	}
	if !validDocument(d) {
		return reply, problem("markdown")
	}
	// Probe snapshot availability before selecting a tab. Oversized files
	// must remain in the original editor, not open a truncated projection.
	s, err := c.read(d.ID)
	if err != nil {
		return reply, err
	}
	if d.Path != s.Document.Path {
		return reply, problem("stale")
	}
	var result struct{ Opened bool }
	reply.Title = caption(d)
	err = c.request("editor/openView", map[string]any{"viewID": protocol.ViewID, "title": reply.Title}, &result)
	if err == nil && !result.Opened {
		err = problem("failed")
	}
	return reply, err
}

// The desktop delivers only a caption to the native tab. Match it to exactly
// one live Markdown document in this invocation's workspace, never to a path
// opened by the plugin. Once bound, only the captured ID may be used.
func (c client) resolve(q protocol.Request) (snapshot, error) {
	id := q.ID
	if id == "" {
		if q.Op != "read" || q.Title == "" {
			return snapshot{}, problem("invalid")
		}
		var list struct{ Documents []summary }
		if err := c.request("documents/list", nil, &list); err != nil {
			return snapshot{}, err
		}
		for _, d := range list.Documents {
			if validDocument(d) && caption(d) == q.Title {
				if id != "" {
					return snapshot{}, problem("closed")
				}
				id = d.ID
			}
		}
		if id == "" {
			return snapshot{}, problem("closed")
		}
	}
	s, err := c.read(id)
	if err == nil && caption(s.Document) != q.Title {
		return snapshot{}, problem("closed")
	}
	return s, err
}

// An undo, a reopened project or reused public ID may bring back the same
// revision number. Bind edits to the exact text and context shown to the user.
func (c client) target(s snapshot) protocol.Target {
	d := s.Document
	sum := sha256.New()
	fmt.Fprintf(sum, "%s\x00%d\x00%s\x00%s\x00%d\x00%s", c.ctx.ID(), c.ctx.Generation(), d.ID, d.Path, d.Version, *s.Text)
	return protocol.Target{ID: d.ID, Version: d.Version, Token: fmt.Sprintf("%x", sum.Sum(nil))}
}

func (c client) handle(q protocol.Request) (protocol.Reply, error) {
	var reply protocol.Reply
	if q.Change != nil && q.Op != "apply" && q.Op != "save" {
		return reply, problem("invalid")
	}
	switch q.Op {
	case "open":
		return c.open()
	case "apply", "save", "source", "read", "preview", "link":
	default:
		return reply, problem("invalid")
	}
	s, err := c.resolve(q)
	if err != nil {
		return reply, err
	}
	if q.Op == "link" {
		u, err := url.Parse(q.URL)
		if q.Target != c.target(s) {
			return reply, problem("stale")
		}
		if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(q.URL, "\\\r\n") {
			return reply, problem("invalid")
		}
		var result struct{ Opened bool }
		if err := c.request("browser/openExternal", map[string]any{"url": q.URL}, &result); err != nil {
			return reply, err
		}
		if !result.Opened {
			return reply, problem("failed")
		}
		return reply, nil
	}
	if q.Op == "source" {
		return reply, c.source(s.Document)
	}
	if q.Op == "read" || q.Op == "preview" {
		return c.page(s, q)
	}
	if s.Document.ReadOnly {
		return reply, problem("readonly")
	}
	if q.Target != c.target(s) {
		return reply, problem("stale")
	}
	if q.Change == nil && q.Op == "apply" {
		return reply, problem("invalid")
	}
	applied := false
	if q.Change != nil {
		s, applied, err = c.apply(s, *q.Change)
		if err != nil {
			return reply, err
		}
	}
	reply, err = c.page(s, q)
	reply.Applied = applied
	if err != nil || q.Op != "save" {
		return reply, err
	}
	var saved struct{ Document summary }
	// Do not repeat an edit when the save fails. Its result is already in
	// Lithe's live undo stack and the response carries that new version.
	err = c.request("documents/save", map[string]any{"documentID": s.Document.ID, "expectedVersion": s.Document.Version}, &saved)
	if err != nil {
		return reply, err
	}
	d := saved.Document
	if d.ID != s.Document.ID || d.Path != s.Document.Path || d.Version != s.Document.Version || d.Dirty {
		return reply, problem("stale")
	}
	reply.Saved, reply.Dirty = true, false
	return reply, nil
}

func (c client) apply(s snapshot, change protocol.Change) (snapshot, bool, error) {
	d := s.Document
	original := editorhost.Buffer{Source: *s.Text, LineEnding: d.LineEnding}
	edit, err := original.Change(change)
	if err != nil {
		if err == editorhost.ErrTooLarge {
			return s, false, err
		}
		return s, false, problem("unsafe")
	}
	if edit.Next == *s.Text {
		return s, false, nil
	}
	if err := checkPatch(original, edit); err != nil {
		return s, false, problem("unsafe")
	}
	var result struct {
		DocumentID string
		Version    int
		Applied    bool
	}
	item := map[string]any{"range": map[string]editorhost.Position{"start": edit.Start, "end": edit.End}, "text": edit.Text}
	err = c.request("editor/applyEdits", map[string]any{"documentID": d.ID, "expectedVersion": d.Version, "edits": []any{item}}, &result)
	if err != nil {
		return s, false, err
	}
	if !result.Applied || result.DocumentID != d.ID || result.Version == d.Version {
		return s, false, problem("stale")
	}
	next, err := c.read(d.ID)
	if err != nil {
		return s, true, err
	}
	if next.Document.Path != d.Path || next.Document.Version != result.Version || *next.Text != edit.Next {
		return s, true, problem("stale")
	}
	next.focus = edit.Focus
	return next, true, nil
}

func (c client) source(d summary) error {
	var roots struct{ Folders []struct{ RootID string } }
	if err := c.request("workspace/getFolders", nil, &roots); err != nil {
		return err
	}
	if len(roots.Folders) != 1 || roots.Folders[0].RootID == "" {
		return problem("workspace")
	}
	var shown summary
	resource := map[string]string{"rootID": roots.Folders[0].RootID, "path": d.Path}
	if err := c.request("editor/reveal", map[string]any{"resource": resource}, &shown); err != nil {
		return err
	}
	if shown.ID != d.ID {
		return problem("closed")
	}
	return nil
}

func (c client) page(s snapshot, q protocol.Request) (protocol.Reply, error) {
	d := s.Document
	r := protocol.Reply{Target: c.target(s), Path: d.Path, Title: caption(d), Dirty: d.Dirty, ReadOnly: d.ReadOnly}
	// A native view can outlive the selected source tab. A draft must
	// never appear in a different project with the same file name.
	r.Scope = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%s/%s", c.ctx.ID(), c.ctx.Generation(), d.ID, d.Path))))
	buffer := editorhost.Buffer{Source: *s.Text, LineEnding: d.LineEnding}
	if q.Canvas && (q.Op == "read" || q.Op == "preview") && c.host != nil {
		r.Pictures = c.pictures(s)
	}
	if q.Op == "preview" {
		r.Source, r.Page = buffer.Reading(), q.Page
		// JSON escaping can expand Markdown beyond the budget available to
		// thumbnails. Keep the complete reading text even in that case.
		if len(r.Pictures) > 0 {
			if encoded, err := json.Marshal(r); err != nil || len(encoded) > 1<<20-4096 {
				r.Pictures = nil
			}
		}
		return r, nil
	}
	// Send a single bounded snapshot to the continuous view. Even a document
	// of thousands of short blocks fits the host's 1 MiB reply budget.
	if q.Canvas {
		r.Focus = s.focus
		r.Markdown = []byte(buffer.Source)
		return r, nil
	}
	blocks := buffer.Blocks()
	r.Total = len(blocks)
	last := max(0, len(blocks)-1) / protocol.PageSize
	r.Page = min(q.Page, last)
	if s.focus != nil {
		r.Focus = s.focus
		r.Page = s.focus.Index / protocol.PageSize
	}
	if q.Change != nil && q.Change.Action == "append" {
		r.Page = last
	}
	start := r.Page * protocol.PageSize
	for _, b := range blocks[start:min(start+protocol.PageSize, len(blocks))] {
		preview, err := buffer.Preview(b)
		if err != nil {
			return protocol.Reply{}, problem("unsafe")
		}
		row := protocol.Block{Kind: string(b.Kind), Preview: preview, Editable: b.Editable && !d.ReadOnly, Task: b.Task, Checked: b.Checked}
		if row.Editable {
			row.Text = b.Text
		}
		r.Blocks = append(r.Blocks, row)
	}
	return r, nil
}

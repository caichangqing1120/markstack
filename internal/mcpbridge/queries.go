package mcpbridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"markstack/internal/editproposal"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownmedia"
	"markstack/internal/mcpserver"
	"markstack/internal/richedit"
	"markstack/internal/workspace"
)

// ActiveDocument is the JSON payload returned by get_active_document.
type ActiveDocument struct {
	Title          string `json:"title"`
	Path           string `json:"path"`
	Text           string `json:"text"`
	BaseHash       string `json:"baseHash"`
	SelectionStart int    `json:"selectionStart"`
	SelectionEnd   int    `json:"selectionEnd"`
	Truncated      bool   `json:"truncated"`
}

func (b *Bridge) readSnapshot(ctx context.Context, name string) (toolSnapshot, *mcpserver.RPCError) {
	if name == "list_workspace_files" {
		tree, err := b.host.Tree(ctx)
		if err != nil {
			return toolSnapshot{}, uiUnavailable()
		}
		return workspaceTree(tree), nil
	}
	doc, err := b.host.ActiveDocument(ctx)
	if err != nil {
		return toolSnapshot{}, uiUnavailable()
	}
	if !doc.Exists {
		return toolSnapshot{failure: "no_active_document"}, nil
	}
	if name == "get_active_document" && doc.Composing {
		return toolSnapshot{failure: "document_composing"}, nil
	}
	body, truncated := TextLimit(doc.Committed, DocumentLimit)
	if name == "get_outline" {
		return toolSnapshot{value: BuildOutline(body, doc.Kind, truncated)}, nil
	}
	selection := doc.Committed
	return toolSnapshot{value: ActiveDocument{
		Title:          doc.Title,
		Path:           doc.Path,
		Text:           body,
		BaseHash:       editproposal.ComputeHash(selection),
		SelectionStart: runeToByteOffset(selection, doc.SelectionStart),
		SelectionEnd:   runeToByteOffset(selection, doc.SelectionEnd),
		Truncated:      truncated,
	}}, nil
}

func runeToByteOffset(value string, index int) int {
	for offset := range value {
		if index == 0 {
			return offset
		}
		index--
	}
	return len(value)
}

type outlineHeading struct {
	Title      string
	Level      int
	ByteOffset int
}

// BuildOutline builds the JSON outline payload for an active document.
func BuildOutline(source string, kind workspace.DocumentKind, truncated bool) Object {
	headings := []Object{}
	add := func(title string, level, offset int) bool {
		if len(headings) >= ListLimit {
			truncated = true
			return false
		}
		title, cut := TextLimit(title, 512)
		truncated = truncated || cut
		headings = append(headings, Object{"title": title, "level": level, "byteOffset": offset})
		return true
	}
	switch kind {
	case workspace.MarkdownKind:
		for _, entry := range markdownOutline(source) {
			if !add(entry.Title, entry.Level, entry.ByteOffset) {
				break
			}
		}
	case workspace.RichHTMLKind:
		for _, block := range richedit.Parse([]byte(source)).Blocks {
			if block.Kind == richedit.Heading && !add(strings.TrimSpace(block.Visible), block.Level, block.Start) {
				break
			}
		}
	}
	return Object{"headings": headings, "truncated": truncated}
}

func markdownOutline(source string) []outlineHeading {
	snapshot := markdownedit.ParseSnapshot([]byte(source))
	var headings []outlineHeading
	for _, block := range snapshot.Blocks {
		title, level, offset := "", 0, 0
		switch block.Kind {
		case markdownedit.Heading:
			lineStart := strings.LastIndexByte(source[:min(block.Start, len(source))], '\n') + 1
			if lineStart == 0 && strings.HasPrefix(source, "\xef\xbb\xbf") {
				lineStart = 3
			}
			level = strings.Count(strings.TrimSpace(source[lineStart:min(block.Start, len(source))]), "#")
			title, offset = strings.TrimSpace(block.Visible), lineStart
		case markdownedit.Paragraph:
			if stTitle, stLevel, ok := setextHeading(source, block); ok {
				title, level, offset = stTitle, stLevel, block.Start
			}
		}
		if level < 1 || level > 6 {
			continue
		}
		headings = append(headings, outlineHeading{Title: title, Level: level, ByteOffset: offset})
	}
	return headings
}

func setextHeading(source string, block markdownedit.Block) (string, int, bool) {
	if block.Start < 0 || block.End <= block.Start || block.End > len(source) {
		return "", 0, false
	}
	raw := source[block.Start:block.End]
	if strings.TrimSpace(raw) == "" || strings.Contains(raw, "\n\n") {
		return "", 0, false
	}
	withoutTail := strings.TrimRight(raw, "\r\n")
	lastNL := strings.LastIndexByte(withoutTail, '\n')
	if lastNL < 0 {
		return "", 0, false
	}
	underline := strings.TrimSpace(withoutTail[lastNL+1:])
	want := ""
	level := 0
	switch {
	case underline != "" && strings.Trim(underline, "=") == "":
		want, level = "=", 1
	case underline != "" && strings.Trim(underline, "-") == "":
		want, level = "-", 2
	default:
		return "", 0, false
	}
	if strings.Trim(underline, want) != "" {
		return "", 0, false
	}
	title := strings.TrimSpace(strings.TrimSpace(withoutTail[:lastNL]))
	if title == "" || strings.HasPrefix(title, "#") {
		return "", 0, false
	}
	if strings.ContainsRune(title, '\n') {
		return "", 0, false
	}
	return title, level, true
}

func workspaceTree(tree TreeSnapshot) toolSnapshot {
	if tree.Root == "" {
		return toolSnapshot{failure: "no_workspace"}
	}
	type treeEntry struct {
		Path      string `json:"path"`
		Name      string `json:"name"`
		Depth     int    `json:"depth"`
		Directory bool   `json:"directory"`
	}
	nodes := tree.Nodes
	entries := make([]treeEntry, 0, min(len(nodes), ListLimit))
	truncated, bytesLeft := len(nodes) > ListLimit, DocumentLimit
	for _, node := range nodes[:min(len(nodes), ListLimit)] {
		relative, err := filepath.Rel(tree.Root, node.Path)
		if err == nil && filepath.IsLocal(relative) {
			bytesLeft -= len(relative) + len(node.Name)
			if bytesLeft < 0 {
				truncated = true
				break
			}
			entries = append(entries, treeEntry{Path: filepath.ToSlash(relative), Name: node.Name, Depth: node.Depth, Directory: node.Dir})
		}
	}
	return toolSnapshot{value: Object{"files": entries, "truncated": truncated}}
}

func (b *Bridge) proposalStatusTool(ctx context.Context, args map[string]json.RawMessage) (toolSnapshot, *mcpserver.RPCError) {
	id, ok := mcpString(args, "proposalId")
	if !ok || id == "" || len(args) != 1 {
		return toolSnapshot{failure: "invalid_arguments"}, nil
	}
	status, found, err := b.host.ProposalStatus(ctx, id)
	if err != nil {
		return toolSnapshot{}, uiUnavailable()
	}
	if !found {
		return toolSnapshot{failure: "not_found"}, nil
	}
	return toolSnapshot{value: Object{"proposalId": id, "status": status}}, nil
}

func (b *Bridge) auditWorkspaceHealth(ctx context.Context, args map[string]json.RawMessage) (toolSnapshot, *mcpserver.RPCError) {
	if len(args) != 0 {
		return toolSnapshot{failure: "invalid_arguments"}, nil
	}
	where, err := b.host.Workspace(ctx)
	if err != nil {
		return toolSnapshot{}, uiUnavailable()
	}
	if where.Root == "" {
		return toolSnapshot{failure: "no_workspace"}, nil
	}
	report, err := workspace.AuditVaultHealth(ctx, where.Root)
	if err != nil {
		return toolSnapshot{failure: "workspace_unavailable"}, nil
	}
	return toolSnapshot{value: report}, nil
}

func (b *Bridge) queryWorkspace(ctx context.Context, name string, args map[string]json.RawMessage) (toolSnapshot, *mcpserver.RPCError) {
	where, err := b.host.Workspace(ctx)
	if err != nil {
		return toolSnapshot{}, uiUnavailable()
	}
	if where.Root == "" {
		return toolSnapshot{failure: "no_workspace"}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch name {
	case "search_workspace":
		query, ok := mcpString(args, "query")
		limit := 100
		if raw, exists := args["maxResults"]; exists {
			value, decodeErr := mcpserver.DecodeInt(raw)
			if decodeErr != nil || value <= 0 {
				return toolSnapshot{failure: "invalid_arguments"}, nil
			}
			limit = min(value, 100)
		}
		if !ok || strings.TrimSpace(query) == "" || len(query) > 4096 || !mcpKeys(args, "query", "maxResults") {
			return toolSnapshot{failure: "invalid_arguments"}, nil
		}
		hits := make([]workspace.SearchHit, 0, limit)
		summary, searchErr := workspace.Search(ctx, where.Root, workspace.SearchOptions{Query: query, Regex: false, MaxResults: limit}, func(hit workspace.SearchHit) bool {
			hits = append(hits, hit)
			return true
		})
		if searchErr != nil {
			return toolSnapshot{failure: "workspace_search_failed"}, nil
		}
		return toolSnapshot{value: Object{"hits": hits, "truncated": summary.Truncated}}, nil
	case "get_backlinks":
		activePath := where.ActivePath
		if len(args) > 0 {
			target, ok := mcpString(args, "target")
			if !ok || len(args) != 1 || !filepath.IsLocal(filepath.FromSlash(target)) {
				return toolSnapshot{failure: "invalid_target"}, nil
			}
			activePath = filepath.Join(where.Root, filepath.FromSlash(target))
		}
		links, incomplete, backlinkErr := workspace.Backlinks(ctx, where.Root, activePath)
		if backlinkErr != nil {
			return toolSnapshot{failure: "backlinks_unavailable"}, nil
		}
		return toolSnapshot{value: Object{"backlinks": links, "truncated": incomplete}}, nil
	default:
		if len(args) != 0 {
			return toolSnapshot{failure: "invalid_arguments"}, nil
		}
		audit, auditErr := markdownmedia.Audit(ctx, where.Root)
		if auditErr != nil {
			return toolSnapshot{failure: "orphan_scan_failed"}, nil
		}
		orphans := []markdownmedia.AuditedImage{}
		truncated := audit.Incomplete
		for _, image := range audit.Orphans {
			if image.Trashable() {
				if len(orphans) >= ListLimit {
					truncated = true
					break
				}
				orphans = append(orphans, image)
			}
		}
		return toolSnapshot{value: Object{"orphans": orphans, "truncated": truncated}}, nil
	}
}

func (b *Bridge) readWorkspaceFileTool(ctx context.Context, args map[string]json.RawMessage) (toolSnapshot, *mcpserver.RPCError) {
	relPath, ok := mcpString(args, "path")
	if !ok || strings.TrimSpace(relPath) == "" || len(args) != 1 {
		return toolSnapshot{failure: "invalid_arguments"}, nil
	}
	clean := filepath.Clean(filepath.FromSlash(relPath))
	if !VisiblePath(clean) {
		return toolSnapshot{failure: "invalid_target"}, nil
	}
	st, err := b.host.FileState(ctx, clean)
	if err != nil {
		return toolSnapshot{}, uiUnavailable()
	}
	if st.Root == "" {
		return toolSnapshot{failure: "no_workspace"}, nil
	}
	rootHandle, _, err := OpenWorkspaceRoot(st.Root)
	if err != nil {
		return toolSnapshot{failure: "workspace_unavailable"}, nil
	}
	defer rootHandle.Close()
	if err := ChangesetSafePath(rootHandle, clean); err != nil {
		return toolSnapshot{failure: "invalid_target"}, nil
	}
	if st.Composing {
		return toolSnapshot{failure: "document_composing"}, nil
	}
	var textBody string
	if st.Open {
		textBody = st.Text
	} else {
		info, statErr := rootHandle.Lstat(clean)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return toolSnapshot{failure: "not_found"}, nil
			}
			return toolSnapshot{failure: "read_failed"}, nil
		}
		if !info.Mode().IsRegular() || info.Size() > workspace.MaxDocumentSize {
			return toolSnapshot{failure: "read_only_document"}, nil
		}
		raw, readErr := ReadWorkspaceFileVersion(rootHandle, clean, info)
		if readErr != nil || !utf8.Valid(raw) {
			return toolSnapshot{failure: "read_failed"}, nil
		}
		if len(raw) >= 3 && raw[0] == 0xef && raw[1] == 0xbb && raw[2] == 0xbf {
			raw = raw[3:]
		}
		textBody = string(raw)
	}
	limited, truncated := TextLimit(textBody, DocumentLimit)
	return toolSnapshot{value: Object{
		"path":      filepath.ToSlash(clean),
		"text":      limited,
		"baseHash":  editproposal.ComputeHash(textBody),
		"truncated": truncated,
	}}, nil
}

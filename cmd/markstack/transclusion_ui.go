package main

import (
	"bytes"
	"path/filepath"
	"strings"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) documentWorkspaceRelSlash(doc *session.Document) string {
	if state.session.Root == "" || doc == nil || doc.Path == "" {
		return ""
	}
	rel, err := filepath.Rel(evalPathClean(state.session.Root), evalPathClean(doc.Path))
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}

func (state *model) expandPathTransclusions(absPath, raw string) string {
	if state.session.Root == "" || !strings.Contains(raw, "![[") {
		return raw
	}
	fromRel := ""
	if absPath != "" {
		if rel, err := filepath.Rel(evalPathClean(state.session.Root), evalPathClean(absPath)); err == nil && filepath.IsLocal(rel) {
			fromRel = filepath.ToSlash(rel)
		}
	}
	return string(workspace.ExpandTransclusions(state.session.Root, fromRel, []byte(raw), 3))
}

func (state *model) expandDocumentTransclusions(doc *session.Document, raw string) string {
	if state.session.Root == "" || doc == nil || doc.Kind != workspace.MarkdownKind || !strings.Contains(raw, "![[") {
		return raw
	}
	return string(workspace.ExpandTransclusions(state.session.Root, state.documentWorkspaceRelSlash(doc), []byte(raw), 3))
}

func (state *model) expandDocumentBytesForExport(doc *session.Document, raw []byte) []byte {
	if state.session.Root == "" || doc == nil || doc.Kind != workspace.MarkdownKind || !bytes.Contains(raw, []byte("![[")) {
		return raw
	}
	return workspace.ExpandTransclusions(state.session.Root, state.documentWorkspaceRelSlash(doc), raw, 3)
}

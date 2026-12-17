package main

import (
	"bytes"
	"strings"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) expandPathTransclusions(absPath, raw string) string {
	if state.session.Root == "" || !strings.Contains(raw, "![[") {
		return raw
	}
	root, fromRel := workspace.DocumentReferenceRoot(state.session.Root, absPath)
	return string(workspace.ExpandTransclusions(root, fromRel, []byte(raw), 3))
}

func (state *model) expandDocumentTransclusions(doc *session.Document, raw string) string {
	if state.session.Root == "" || doc == nil || doc.Kind != workspace.MarkdownKind || !strings.Contains(raw, "![[") {
		return raw
	}
	return state.expandPathTransclusions(doc.Path, raw)
}

func (state *model) expandDocumentBytesForExport(doc *session.Document, raw []byte) []byte {
	if state.session.Root == "" || doc == nil || doc.Kind != workspace.MarkdownKind || !bytes.Contains(raw, []byte("![[")) {
		return raw
	}
	root, rel := workspace.DocumentReferenceRoot(state.session.Root, doc.Path)
	return workspace.ExpandTransclusions(root, rel, raw, 3)
}

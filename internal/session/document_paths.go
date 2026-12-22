package session

import (
	"bytes"
	"path/filepath"
	"strings"

	"markstack/internal/workspace"
)

func (s *Session) ExpandPathTransclusions(absPath, raw string) string {
	if s.Root == "" || !strings.Contains(raw, "![[") {
		return raw
	}
	root, fromRel := workspace.DocumentReferenceRoot(s.Root, absPath)
	return string(workspace.ExpandTransclusions(root, fromRel, []byte(raw), 3))
}

func (s *Session) ExpandDocumentTransclusions(doc *Document, raw string) string {
	if s.Root == "" || doc == nil || doc.Kind != workspace.MarkdownKind || !strings.Contains(raw, "![[") {
		return raw
	}
	return s.ExpandPathTransclusions(doc.Path, raw)
}

func (s *Session) ExpandDocumentBytesForExport(doc *Document, raw []byte) []byte {
	if s.Root == "" || doc == nil || doc.Kind != workspace.MarkdownKind || !bytes.Contains(raw, []byte("![[")) {
		return raw
	}
	root, rel := workspace.DocumentReferenceRoot(s.Root, doc.Path)
	return workspace.ExpandTransclusions(root, rel, raw, 3)
}

func (s *Session) FindOpenTabByPath(fullPath string) (int, *Document) {
	clean := filepath.Clean(fullPath)
	for i, doc := range s.Tabs {
		if doc.Path != "" && filepath.Clean(doc.Path) == clean {
			return i, doc
		}
	}
	return -1, nil
}

func (s *Session) StandaloneDocuments() []*Document {
	var documents []*Document
	for _, document := range s.Tabs {
		if document.Path != "" && s.Root != "" {
			relative, err := filepath.Rel(s.Root, document.Path)
			if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative) {
				continue
			}
		}
		documents = append(documents, document)
	}
	return documents
}

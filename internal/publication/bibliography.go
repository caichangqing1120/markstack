package publication

import (
	"strings"

	"markstack/internal/editorcore"
	"markstack/internal/i18n"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func ExpandBibliography(rootPath string, locale i18n.Locale, doc *session.Document, raw []byte, preset string) []byte {
	if rootPath == "" || doc == nil || doc.Kind != workspace.MarkdownKind || !strings.Contains(string(raw), "[@") {
		return raw
	}
	root, _ := workspace.DocumentReferenceRoot(rootPath, doc.Path)
	if root != rootPath {
		return raw
	}
	entries, err := workspace.LoadWorkspaceBibTeX(root)
	if err != nil || len(entries) == 0 {
		return raw
	}
	style := "default"
	lang := editorcore.DetectDocumentLanguage(string(raw))
	if preset == "academic" {
		if lang == "zh" {
			style = "gbt7714"
		} else {
			style = "apa"
		}
	}
	heading := i18n.Legacy(locale, "参考文献", "References")
	if lang == "en" {
		heading = "References"
	}
	return workspace.ExpandCitationsWithStyle(raw, entries, heading, style)
}

package workspace

import (
	"bytes"
	"strings"

	"markstack/internal/editorcore"
)

func ExpandDocumentBytesSnapshot(workspaceRoot, docPath string, kind DocumentKind, raw []byte) []byte {
	if workspaceRoot == "" || kind != MarkdownKind || !bytes.Contains(raw, []byte("![[")) {
		return raw
	}
	root, rel := DocumentReferenceRoot(workspaceRoot, docPath)
	return ExpandTransclusions(root, rel, raw, 3)
}

func ExpandBibTeXSnapshot(workspaceRoot, docPath string, kind DocumentKind, raw []byte, preset string, local func(string, string) string) []byte {
	if workspaceRoot == "" || kind != MarkdownKind || !strings.Contains(string(raw), "[@") {
		return raw
	}
	root, _ := DocumentReferenceRoot(workspaceRoot, docPath)
	if root != workspaceRoot {
		return raw
	}
	entries, err := LoadWorkspaceBibTeX(root)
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
	heading := local("参考文献", "References")
	if lang == "en" {
		heading = "References"
	}
	return ExpandCitationsWithStyle(raw, entries, heading, style)
}

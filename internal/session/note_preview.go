package session

import (
	"os"
	"path/filepath"
	"strings"

	"markstack/internal/i18n"
	"markstack/internal/markdownsyntax"
	"markstack/internal/workspace"
)

// An empty open note is a valid draft. Do not substitute its previous
// on-disk contents or include uncommitted composition in another view.
func (s *Session) openNoteText(fullPath string) (string, bool) {
	path := workspace.CleanResolvedPath(fullPath)
	for _, tab := range s.Tabs {
		if tab != nil && tab.Path != "" && workspace.CleanResolvedPath(tab.Path) == path {
			return tab.CommittedText(), true
		}
	}
	return "", false
}

func (s *Session) LinkPreview(destination string, locale i18n.Locale) (title, excerpt, absPath string, ok bool) {
	cur := s.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind {
		return "", "", "", false
	}
	parsed, local := workspace.MarkdownLinkURL(destination)
	if !local || parsed == nil {
		return "", "", "", false
	}

	// Same-document footnote or heading fragment
	if parsed.Path == "" && parsed.Fragment != "" {
		src := cur.CommittedText()
		if fnBody, fnTitle, found := extractFootnoteExcerpt(src, parsed.Fragment); found {
			return fnTitle, fnBody, cur.Path, true
		}
		if sec, found := workspace.ExtractMarkdownSection(src, parsed.Fragment); found {
			return "#" + parsed.Fragment, trimPreviewLines(sec, 18), cur.Path, true
		}
		return "", "", "", false
	}

	if s.Root == "" {
		return "", "", "", false
	}
	var relPath string
	if strings.HasPrefix(destination, workspace.WikiLinkSchemePrefix) {
		fromRel := ""
		if cur.Path != "" {
			if r, err := filepath.Rel(workspace.CleanResolvedPath(s.Root), workspace.CleanResolvedPath(cur.Path)); err == nil && filepath.IsLocal(r) {
				fromRel = filepath.ToSlash(r)
			}
		}
		resolved, found := workspace.ResolveWikiLinkTarget(s.Root, fromRel, parsed.Path)
		if !found {
			return "", "", "", false
		}
		relPath = filepath.FromSlash(resolved)
	} else {
		r, err := workspace.RelativeMarkdownPath(s.Root, cur.Path, parsed.Path)
		if err != nil {
			return "", "", "", false
		}
		relPath = r
	}

	fullPath := filepath.Join(s.Root, relPath)
	body, found := s.openNoteText(fullPath)
	if !found {
		root, err := os.OpenRoot(s.Root)
		if err != nil {
			return "", "", "", false
		}
		defer root.Close()
		body, err = workspace.ReadNotePreview(root, relPath)
		if err != nil {
			return "", "", "", false
		}
	}

	clean := strings.TrimSpace(string(markdownsyntax.StripMetadata([]byte(body))))
	noteName := strings.TrimSuffix(filepath.Base(fullPath), filepath.Ext(fullPath))
	if parsed.Fragment != "" {
		if fnBody, fnTitle, found := extractFootnoteExcerpt(clean, parsed.Fragment); found {
			return noteName + " · " + fnTitle, fnBody, fullPath, true
		}
		if sec, found := workspace.ExtractMarkdownSection(clean, parsed.Fragment); found {
			return noteName + " § " + parsed.Fragment, trimPreviewLines(sec, 18), fullPath, true
		}
	}
	if clean == "" {
		clean = i18n.Legacy(locale, "（空白笔记）", "(Empty note)")
	}
	return noteName, trimPreviewLines(clean, 18), fullPath, true
}

func extractFootnoteExcerpt(src, fragment string) (body, title string, ok bool) {
	label := strings.TrimSpace(fragment)
	label = strings.TrimPrefix(label, "fn:")
	label = strings.TrimPrefix(label, "fn-")
	label = strings.TrimPrefix(label, "^")
	if label == "" {
		return "", "", false
	}
	prefix := "[^" + label + "]:"
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if head, tail, ok := strings.Cut(trimmed, "]:"); ok && strings.EqualFold(head+"]:", prefix) {
			var out []string
			first := strings.TrimSpace(tail)
			if first != "" {
				out = append(out, first)
			}
			for j := i + 1; j < len(lines); j++ {
				next := lines[j]
				if strings.HasPrefix(next, "    ") || strings.HasPrefix(next, "\t") {
					out = append(out, strings.TrimSpace(next))
				} else {
					break
				}
			}
			return strings.Join(out, "\n"), "[^" + label + "]", len(out) > 0
		}
	}
	return "", "", false
}

func trimPreviewLines(s string, maxLines int) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(s), "\r\n", "\n"), "\n")
	if len(lines) <= maxLines {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:maxLines], "\n") + "\n\n…"
}

func (s *Session) TransclusionCard(docPath, target, section string) (title, body string, ok bool) {
	if s.Root == "" || strings.TrimSpace(target) == "" {
		return "", "", false
	}
	root, fromRel := workspace.DocumentReferenceRoot(s.Root, docPath)
	resolvedRel, found := workspace.ResolveWikiLinkTarget(root, fromRel, target)
	if !found {
		return "", "", false
	}
	fullPath := filepath.Join(root, filepath.FromSlash(resolvedRel))
	body, open := s.openNoteText(fullPath)
	if !open {
		handle, err := os.OpenRoot(root)
		if err != nil {
			return "", "", false
		}
		defer handle.Close()
		body, err = workspace.ReadEmbeddedNote(handle, resolvedRel)
		if err != nil {
			return "", "", false
		}
	}
	title = strings.TrimSuffix(filepath.Base(resolvedRel), filepath.Ext(resolvedRel))
	if section != "" {
		secBody, found := workspace.ExtractMarkdownSection(body, section)
		if !found {
			return "", "", false
		}
		body = stripLeadingATXHeadingLine(secBody)
		title += " › " + section
	}
	return title, trimPreviewLines(strings.TrimSpace(body), 28), true
}

func stripLeadingATXHeadingLine(sec string) string {
	norm := strings.ReplaceAll(sec, "\r\n", "\n")
	trimmed := strings.TrimLeft(norm, " \t\n")
	if !strings.HasPrefix(trimmed, "#") {
		return sec
	}
	if nl := strings.IndexByte(trimmed, '\n'); nl >= 0 {
		return strings.TrimSpace(trimmed[nl+1:])
	}
	return ""
}

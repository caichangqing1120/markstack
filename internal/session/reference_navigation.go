package session

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

// ReferenceSearchHit verifies both the revision and UTF-8 source byte range
// without selecting a tab or using a stale disk match in a dirty document.
func (s *Session) ReferenceSearchHit(hit workspace.SearchHit) (Reference, int, error) {
	if s.Root == "" || !workspace.IsMarkdown(hit.Path) || hit.Rich {
		return Reference{}, 0, workspace.ErrOutsideWorkspace
	}
	rel, err := filepath.Rel(s.Root, hit.Path)
	if err != nil || !filepath.IsLocal(rel) {
		return Reference{}, 0, workspace.ErrOutsideWorkspace
	}
	var note Reference
	if hit.FromBuffer {
		_, doc := s.FindOpenTabByPath(hit.Path)
		if doc == nil || sha256.Sum256([]byte(doc.CommittedText())) != hit.Fingerprint {
			return Reference{}, 0, workspace.ErrConflict
		}
		note = ReferenceFor(doc)
	} else {
		snap, err := workspace.LoadWorkspaceMarkdown(s.Root, rel)
		if err != nil {
			return Reference{}, 0, err
		}
		if snap.Size() > 8<<20 {
			return Reference{}, 0, workspace.ErrDocumentTooLarge
		}
		if sha256.Sum256(snap.Bytes) != hit.Fingerprint {
			return Reference{}, 0, workspace.ErrConflict
		}
		note = Reference{Path: snap.Path, Saved: snap.Location(), Title: filepath.Base(snap.Path), Source: snap.Text, root: s.Root}
		for _, doc := range s.Tabs {
			if doc.Path == hit.Path || doc.SavedLocation() == snap.Location() {
				if doc.Dirty() || !doc.MatchesSavedRevision(snap) || doc.CommittedText() != snap.Text {
					return Reference{}, 0, workspace.ErrConflict
				}
				note = ReferenceFor(doc)
				break
			}
		}
	}
	if hit.FileName {
		return note, 0, nil
	}
	at, n := hit.ByteOffset, hit.MatchBytes
	if at < 0 || n < 0 || at > len(note.Source) || n > len(note.Source)-at || !utf8.ValidString(note.Source[:at]) || !utf8.ValidString(note.Source[at:at+n]) {
		return Reference{}, 0, workspace.ErrConflict
	}
	return note, at, nil
}

// RelativeLink keeps regular navigation and side navigation on the same
// Markdown/wiki resolution rules. The read itself is rooted separately.
func (s *Session) RelativeLink(path string, wiki bool) (string, string, error) {
	current := s.Current()
	if current == nil {
		return "", "", workspace.ErrOutsideWorkspace
	}
	root, from := workspace.DocumentReferenceRoot(s.Root, current.Path)
	if wiki {
		if target, ok := workspace.ResolveWikiLinkTarget(root, from, path); ok {
			return root, filepath.FromSlash(target), nil
		}
		return root, "", os.ErrNotExist
	}
	relative, err := workspace.RelativeMarkdownPath(root, current.Path, path)
	return root, relative, err
}

func (s *Session) ReferenceLink(destination string) (Reference, int, error) {
	parsed, local := workspace.MarkdownLinkURL(destination)
	cur := s.Current()
	if !local || cur == nil || cur.Kind != workspace.MarkdownKind {
		return Reference{}, 0, workspace.ErrOutsideWorkspace
	}
	note := ReferenceFor(cur)
	if parsed.Path != "" {
		root, relative, err := s.RelativeLink(parsed.Path, strings.HasPrefix(destination, workspace.WikiLinkSchemePrefix))
		if err != nil {
			return Reference{}, 0, err
		}
		if root != s.Root {
			location, err := workspace.CanonicalLocation(cur.Path)
			if err != nil || location != cur.SavedLocation() {
				return Reference{}, 0, workspace.ErrOutsideWorkspace
			}
		}
		if root == "" || !filepath.IsLocal(relative) || !workspace.IsMarkdown(relative) {
			return Reference{}, 0, workspace.ErrOutsideWorkspace
		}
		note, err = s.ReadReference(filepath.Join(root, relative), root)
		if err != nil {
			return Reference{}, 0, err
		}
	}
	if parsed.Fragment == "" {
		return note, 0, nil
	}
	if offset, ok := markdownsyntax.ResolveFootnoteFragmentOffset(note.Source, parsed.Fragment); ok {
		return note, offset, nil
	}
	var outline markdownview.Outline
	outline.Rebuild(note.Source, nil)
	index, ok := outline.Anchors[strings.ToLower(parsed.Fragment)]
	if !ok {
		index, ok = outline.Anchors[markdownsyntax.HeadingSlug(parsed.Fragment)]
	}
	if !ok {
		return Reference{}, 0, os.ErrNotExist
	}
	return note, outline.Entries[index].Start, nil
}

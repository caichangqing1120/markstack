package session

import (
	"path/filepath"
	"slices"

	"markstack/internal/workspace"
)

// Reference is a read projection. A live document is identified by the
// session object, never a title. Passive disk reads don't create a tab.
type Reference struct {
	Document                   *Document
	Path, Title, Source, Saved string
	root                       string
}

func ReferenceFor(doc *Document) Reference {
	return Reference{Document: doc, Path: doc.Path, Saved: doc.SavedLocation(), Title: doc.Title, Source: doc.CommittedText()}
}

// ReadReference honors the initiating workspace/standalone document's root.
// Use the normal text decoder (including BOM and legacy encodings).
func (s *Session) ReadReference(path, root string) (Reference, error) {
	if path == "" || !filepath.IsAbs(path) || workspace.KindOf(path) == workspace.UnsupportedKind {
		return Reference{}, workspace.ErrOutsideWorkspace
	}
	path = filepath.Clean(path)
	var rel string
	if root != "" {
		var err error
		rel, err = filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) {
			return Reference{}, workspace.ErrOutsideWorkspace
		}
	}
	if _, doc := s.FindOpenTabByPath(path); doc != nil {
		return ReferenceFor(doc), nil
	}
	var snap workspace.Snapshot
	var err error
	if root == "" {
		snap, err = workspace.Load(path)
	} else {
		snap, err = workspace.LoadWorkspaceDocument(root, rel)
	}
	if err != nil {
		return Reference{}, err
	}
	if snap.Size() > 8<<20 {
		return Reference{}, workspace.ErrDocumentTooLarge
	}
	for _, doc := range s.Tabs {
		if sameDocumentLocation(doc.SavedLocation(), snap.Location()) {
			return ReferenceFor(doc), nil
		}
	}
	return Reference{Path: snap.Path, Saved: snap.Location(), Title: filepath.Base(snap.Path), Source: snap.Text, root: root}, nil
}

// Detached keeps the original file boundary when single-document mode
// removes a clean tab during an explicit handoff.
func (r Reference) Detached(root string) Reference {
	r.Document = nil
	r.root, _ = workspace.DocumentReferenceRoot(root, r.Path)
	return r
}

// Reopen revalidates passive disk content after a collapsed reference has
// been hidden. For drafts retain the original identity, even after Save As.
func (r Reference) Reopen(s *Session) (Reference, error) {
	if r.Document == nil {
		return s.ReadReference(r.Path, r.root)
	}
	if !r.Refresh(s) {
		return Reference{}, workspace.ErrConflict
	}
	return r, nil
}

// Refresh never reads the filesystem on a paint. A closed or discarded draft
// must not be revived by a later document with the same display name.
func (r *Reference) Refresh(s *Session) bool {
	d := r.Document
	if d != nil {
		if !slices.Contains(s.Tabs, d) {
			return false
		}
	} else {
		if r.Path == "" {
			return false
		}
		_, d = s.FindOpenTabByPath(r.Path)
	}
	if d != nil {
		*r = ReferenceFor(d)
	}
	return true
}

// ActivateReference binds to exactly the draft shown in the reference pane.
// Revalidate passive snapshots through their original root, before changing
// the tab list. The source view and its history are never cloned.
func (s *Session) ActivateReference(r Reference) error {
	if s.pending != nil || !r.Refresh(s) {
		return workspace.ErrConflict
	}
	if d := r.Document; d != nil {
		if d.ReadOnly() || d.Kind != workspace.MarkdownKind {
			return workspace.ErrReadOnlyPreview
		}
		if _, busy := d.Editor.Composition(); busy {
			return ErrCompositionPending
		}
		s.Active = slices.Index(s.Tabs, d)
		return nil
	}
	if !workspace.IsMarkdown(r.Path) {
		return workspace.ErrOutsideWorkspace
	}
	var snap workspace.Snapshot
	var err error
	if r.root != "" {
		rel, e := filepath.Rel(r.root, r.Path)
		if e != nil {
			return workspace.ErrOutsideWorkspace
		}
		snap, err = workspace.LoadWorkspaceMarkdown(r.root, rel)
	} else {
		snap, err = workspace.Load(r.Path)
	}
	if err != nil {
		return err
	}
	if snap.Text != r.Source {
		return workspace.ErrConflict
	}
	for _, d := range s.Tabs {
		if sameDocumentLocation(d.Path, snap.Path) || sameDocumentLocation(d.SavedLocation(), snap.Location()) {
			return s.ActivateReference(ReferenceFor(d))
		}
	}
	d := newDiskDocument(snap, workspace.MarkdownKind)
	s.nextID++
	d.ID = s.nextID
	s.Tabs = append(s.Tabs, d)
	s.Active = len(s.Tabs) - 1
	return nil
}

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

type syncOpenDocument struct {
	state *model
	doc   *session.Document
}

func syncDocumentsAt(state *model, path string) []syncOpenDocument {
	states := []*model{state}
	windowGroupMu.Lock()
	if group := windowGroups[state]; group != nil {
		for other, candidate := range windowGroups {
			if other != state && candidate == group {
				states = append(states, other)
			}
		}
	}
	windowGroupMu.Unlock()
	var found []syncOpenDocument
	for _, owner := range states {
		for _, doc := range owner.session.Tabs {
			if doc.Path != "" && session.SameDocumentLocation(doc.Path, path) {
				found = append(found, syncOpenDocument{owner, doc})
			}
		}
	}
	return found
}

func checkSyncOpenDocuments(state *model, path string) error {
	for _, opened := range syncDocumentsAt(state, path) {
		if opened.state.session.Pending() != nil || opened.doc.Dirty() || opened.doc.ReadOnly() || opened.state.documentComposing(opened.doc) || opened.state.hasCommittedProjectionFor(opened.doc) {
			return fmt.Errorf("%w: open document has unsaved changes or pending composition: %s", workspace.ErrConflict, filepath.Base(path))
		}
		if err := opened.doc.VerifyDisk(); err != nil {
			return err
		}
	}
	return nil
}

// workspaceJournal records each workspace file a restore replaced or
// deleted, with what was there before, so a failed restore can put the files
// and the windows that reloaded them back.
type workspaceJournal struct {
	changes []workspaceChange
}

type workspaceChange struct {
	syncbackup.FileChange
	reloaded []reloadedDocument
}

// reloadedDocument is an open document a restore reloaded, as it was before.
type reloadedDocument struct {
	owner  *model
	doc    *session.Document
	before session.Document
}

// rollback puts the recorded files back in reverse order: replaced files get
// their old bytes and permissions, created files are removed, and the windows
// that reloaded a file load the old bytes again.
func (journal *workspaceJournal) rollback(state *model) error {
	if len(journal.changes) == 0 {
		return nil
	}
	root, err := os.OpenRoot(state.session.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	var failure error
	for i := len(journal.changes) - 1; i >= 0; i-- {
		change := journal.changes[i]
		if err := change.Undo(root); err != nil {
			failure = errors.Join(failure, fmt.Errorf("%s: %w", change.Rel, err))
			continue
		}
		path := filepath.Join(state.session.Root, change.Rel)
		for j := len(change.reloaded) - 1; j >= 0; j-- {
			opened := change.reloaded[j]
			*opened.doc = opened.before
			if err := opened.owner.session.Reload(opened.doc, workspace.ReadDiskRevision(path), false); err != nil {
				failure = errors.Join(failure, fmt.Errorf("%s: %w", change.Rel, err))
			}
			delete(opened.owner.persistence.autoSave.pending, opened.doc.ID)
			if opened.owner.session.Current() == opened.doc {
				opened.owner.resetDocumentView()
			}
			opened.owner.syncDiskWatch()
			opened.owner.invalidator.Invalidate()
		}
	}
	journal.changes = nil
	state.refresh()
	return failure
}

// applyWorkspaceRestore writes the restored workspace files and records each
// replaced file in journal.
func (c syncCoordinator) applyWorkspaceRestore(files map[string][]byte, journal *workspaceJournal) error {
	state := c.state
	paths, err := c.workspaceRestorePaths(files)
	if err != nil || len(paths) == 0 {
		return err
	}
	root, err := os.OpenRoot(state.session.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, rel := range paths {
		name := "workspace/" + filepath.ToSlash(rel)
		path := filepath.Join(state.session.Root, rel)
		if dir := filepath.Dir(rel); dir != "." {
			if err := root.MkdirAll(dir, 0750); err != nil {
				return err
			}
		}
		if err := checkSyncOpenDocuments(state, path); err != nil {
			return err
		}
		data := files[name]
		change := workspaceChange{FileChange: syncbackup.FileChange{Rel: rel}}
		if old, err := root.ReadFile(rel); err == nil {
			if bytes.Equal(old, data) {
				continue
			}
			info, err := root.Lstat(rel)
			if err != nil {
				return err
			}
			change.Existed, change.Old, change.Perm = true, old, info.Mode().Perm()
			if state.persistence.snapshots.Dir != "" && len(old) > 0 && len(old) <= 512<<10 && (workspace.IsMarkdown(rel) || workspace.KindOf(rel) == workspace.RichHTMLKind) {
				if _, err := state.persistence.snapshots.RecordWithReason(path, old, session.SnapshotReasonBeforeRestore); err != nil {
					return err
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := syncbackup.WriteAtomic(root, rel, data); err != nil {
			return err
		}
		journal.changes = append(journal.changes, change)
		recorded := &journal.changes[len(journal.changes)-1]
		revision := workspace.ReadDiskRevision(path)
		for _, opened := range syncDocumentsAt(state, path) {
			recorded.reloaded = append(recorded.reloaded, reloadedDocument{owner: opened.state, doc: opened.doc, before: *opened.doc})
			if err := opened.state.session.ReloadSynced(opened.doc, revision, false); err != nil {
				return err
			}
			delete(opened.state.persistence.autoSave.pending, opened.doc.ID)
			if opened.state.session.Current() == opened.doc {
				opened.state.resetDocumentView()
			}
			opened.state.syncDiskWatch()
			opened.state.invalidator.Invalidate()
		}
	}
	state.refresh()
	return nil
}

// applySyncDeletions deletes the files a remote deleted and records each in
// journal with its bytes and permissions.
func (c syncCoordinator) applySyncDeletions(relPaths []string, journal *workspaceJournal) error {
	if len(relPaths) == 0 {
		return nil
	}
	state := c.state
	root, err := os.OpenRoot(state.session.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, rel := range relPaths {
		clean := filepath.Clean(filepath.FromSlash(rel))
		if !filepath.IsLocal(clean) || clean == "." {
			return workspace.ErrOutsideWorkspace
		}
		path := filepath.Join(state.session.Root, clean)
		if len(syncDocumentsAt(state, path)) > 0 {
			return fmt.Errorf("%w: close the open document before applying a remote deletion: %s", workspace.ErrConflict, rel)
		}
		info, err := root.Lstat(clean)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return workspace.ErrConflict
		}
		previous, err := root.ReadFile(clean)
		if err != nil {
			return err
		}
		if state.persistence.snapshots.Dir != "" && len(previous) > 0 && len(previous) <= 512<<10 && (workspace.IsMarkdown(clean) || workspace.KindOf(clean) == workspace.RichHTMLKind) {
			if _, err := state.persistence.snapshots.RecordWithReason(path, previous, session.SnapshotReasonBeforeRestore); err != nil {
				return err
			}
		}
		if err := root.Remove(clean); err != nil {
			return err
		}
		journal.changes = append(journal.changes, workspaceChange{FileChange: syncbackup.FileChange{Rel: clean, Existed: true, Old: previous, Perm: info.Mode().Perm()}})
	}
	state.refresh()
	return nil
}

func (c syncCoordinator) workspaceRestorePaths(files map[string][]byte) ([]string, error) {
	root := c.state.session.Root
	paths, err := syncbackup.RestorePaths(root, files)
	if err != nil {
		return nil, err
	}
	for _, rel := range paths {
		if err := checkSyncOpenDocuments(c.state, filepath.Join(root, rel)); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

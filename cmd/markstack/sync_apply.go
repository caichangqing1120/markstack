package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

type syncOpenDocument struct {
	state *model
	doc   *session.Document
}

func verifySyncInputs(rootPath string, before map[string][]byte, writes map[string][]byte, deletes []string) error {
	names := make(map[string]bool, len(writes)+len(deletes))
	for name := range writes {
		if strings.HasPrefix(name, "workspace/") {
			names[name] = true
		}
	}
	for _, rel := range deletes {
		names["workspace/"+filepath.ToSlash(rel)] = true
	}
	if len(names) == 0 {
		return nil
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return err
	}
	defer root.Close()
	for name := range names {
		rel := filepath.FromSlash(strings.TrimPrefix(name, "workspace/"))
		if !filepath.IsLocal(rel) {
			return workspace.ErrOutsideWorkspace
		}
		expected, existed := before[name]
		current, err := root.ReadFile(rel)
		if !existed && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !existed || !bytes.Equal(expected, current) {
			return fmt.Errorf("%w during synchronization: %s", workspace.ErrConflict, rel)
		}
	}
	return nil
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
	rel      string
	existed  bool
	old      []byte
	perm     os.FileMode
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
		if err := change.undo(root); err != nil {
			failure = errors.Join(failure, fmt.Errorf("%s: %w", change.rel, err))
			continue
		}
		path := filepath.Join(state.session.Root, change.rel)
		for j := len(change.reloaded) - 1; j >= 0; j-- {
			opened := change.reloaded[j]
			*opened.doc = opened.before
			if err := opened.owner.session.Reload(opened.doc, workspace.ReadDiskRevision(path), false); err != nil {
				failure = errors.Join(failure, fmt.Errorf("%s: %w", change.rel, err))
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

func (change workspaceChange) undo(root *os.Root) error {
	if !change.existed {
		if err := root.Remove(change.rel); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := writeAtomicSyncConflictFile(root, change.rel, change.old); err != nil {
		return err
	}
	return root.Chmod(change.rel, change.perm)
}

// applyWorkspaceRestore writes the restored workspace files and records each
// replaced file in journal.
func (c syncCoordinator) applyWorkspaceRestore(files map[string][]byte, journal *workspaceJournal) error {
	state := c.state
	var names []string
	for name := range files {
		if strings.HasPrefix(name, "workspace/") {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	root, err := os.OpenRoot(state.session.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	sort.Strings(names)
	if err := c.checkWorkspaceRestore(files); err != nil {
		return err
	}
	for _, name := range names {
		rel := filepath.FromSlash(strings.TrimPrefix(name, "workspace/"))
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
		change := workspaceChange{rel: rel}
		if old, err := root.ReadFile(rel); err == nil {
			if bytes.Equal(old, data) {
				continue
			}
			info, err := root.Lstat(rel)
			if err != nil {
				return err
			}
			change.existed, change.old, change.perm = true, old, info.Mode().Perm()
			if state.persistence.snapshots.Dir != "" && len(old) > 0 && len(old) <= 512<<10 && (workspace.IsMarkdown(rel) || workspace.KindOf(rel) == workspace.RichHTMLKind) {
				if _, err := state.persistence.snapshots.RecordWithReason(path, old, session.SnapshotReasonBeforeRestore); err != nil {
					return err
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := writeAtomicSyncConflictFile(root, rel, data); err != nil {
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

func (c syncCoordinator) checkWorkspaceRestore(files map[string][]byte) error {
	state := c.state
	var names []string
	for name := range files {
		if strings.HasPrefix(name, "workspace/") {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	root, err := os.OpenRoot(state.session.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	// Check the complete set before replacing anything, including drafts in other windows.
	for _, name := range names {
		rel := filepath.FromSlash(strings.TrimPrefix(name, "workspace/"))
		if !filepath.IsLocal(rel) || rel == "." {
			return workspace.ErrOutsideWorkspace
		}
		if workspace.IsMarkdown(rel) || workspace.KindOf(rel) == workspace.RichHTMLKind {
			data := files[name]
			if _, err := workspace.DecodeText(data); err != nil {
				return err
			}
		}
		if info, err := root.Lstat(rel); err == nil {
			if !info.Mode().IsRegular() {
				return workspace.ErrConflict
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := checkSyncOpenDocuments(state, filepath.Join(state.session.Root, rel)); err != nil {
			return err
		}
	}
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
		journal.changes = append(journal.changes, workspaceChange{rel: clean, existed: true, old: previous, perm: info.Mode().Perm()})
	}
	state.refresh()
	return nil
}

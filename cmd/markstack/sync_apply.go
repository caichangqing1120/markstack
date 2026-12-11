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

func (c syncCoordinator) applyWorkspaceRestore(files map[string][]byte) error {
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
		if old, err := root.ReadFile(rel); err == nil {
			if bytes.Equal(old, data) {
				continue
			}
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
		revision := workspace.ReadDiskRevision(path)
		for _, opened := range syncDocumentsAt(state, path) {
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

func (c syncCoordinator) applySyncDeletions(relPaths []string) error {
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
		if state.persistence.snapshots.Dir != "" && info.Size() > 0 && info.Size() <= 512<<10 && (workspace.IsMarkdown(clean) || workspace.KindOf(clean) == workspace.RichHTMLKind) {
			previous, err := root.ReadFile(clean)
			if err != nil {
				return err
			}
			if _, err := state.persistence.snapshots.RecordWithReason(path, previous, session.SnapshotReasonBeforeRestore); err != nil {
				return err
			}
		}
		if err := root.Remove(clean); err != nil {
			return err
		}
	}
	state.refresh()
	return nil
}

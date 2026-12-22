package syncbackup

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"markstack/internal/workspace"
)

func VerifyInputs(rootPath string, before map[string][]byte, writes map[string][]byte, deletes []string) error {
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

// RestorePaths validates the complete workspace portion of a backup before
// the desktop checks open drafts. It returns sorted local paths.
func RestorePaths(rootPath string, files map[string][]byte) ([]string, error) {
	var names []string
	for name := range files {
		if strings.HasPrefix(name, "workspace/") {
			raw := strings.TrimPrefix(name, "workspace/")
			rel := filepath.FromSlash(raw)
			if filepath.ToSlash(rel) != raw {
				return nil, workspace.ErrOutsideWorkspace
			}
			names = append(names, rel)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	sort.Strings(names)
	for _, rel := range names {
		if !filepath.IsLocal(rel) || rel == "." || filepath.Clean(rel) != rel {
			return nil, workspace.ErrOutsideWorkspace
		}
		if workspace.IsMarkdown(rel) || workspace.KindOf(rel) == workspace.RichHTMLKind {
			data := files["workspace/"+filepath.ToSlash(rel)]
			if _, err := workspace.DecodeText(data); err != nil {
				return nil, err
			}
		}
		if info, err := root.Lstat(rel); err == nil {
			if !info.Mode().IsRegular() {
				return nil, workspace.ErrConflict
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return names, nil
}

// FileChange contains only the reversible file operation. The UI owns the
// separately captured state of any editors that reloaded the file.
type FileChange struct {
	Rel     string
	Existed bool
	Old     []byte
	Perm    os.FileMode
}

func (change FileChange) Undo(root *os.Root) error {
	if !change.Existed {
		if err := root.Remove(change.Rel); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := WriteAtomic(root, change.Rel, change.Old); err != nil {
		return err
	}
	return root.Chmod(change.Rel, change.Perm)
}

// WriteAtomic replaces only regular workspace files via a synced temporary file.
func WriteAtomic(root *os.Root, relDest string, data []byte) error {
	if !filepath.IsLocal(relDest) || relDest == "." || filepath.Clean(relDest) != relDest {
		return workspace.ErrOutsideWorkspace
	}
	perm := os.FileMode(0o640)
	if info, err := root.Lstat(relDest); err == nil {
		if !info.Mode().IsRegular() {
			return workspace.ErrOutsideWorkspace
		}
		if p := info.Mode().Perm(); p != 0 {
			perm = p
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmpName := ".markstack-sync-" + hex.EncodeToString(rnd[:])
	tmpRel := tmpName
	if dir := filepath.Dir(relDest); dir != "." {
		tmpRel = filepath.Join(dir, tmpName)
	}
	tmp, err := root.OpenFile(tmpRel, os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = root.Remove(tmpRel)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := root.Chmod(tmpRel, perm); err != nil {
		return err
	}
	if err := root.Rename(tmpRel, relDest); err != nil {
		return err
	}
	cleanup = false
	return nil
}

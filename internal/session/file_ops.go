package session

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"markstack/internal/workspace"
)

var ErrDirtyDocument = errors.New("save or discard open changes before moving to Trash")

type renamedTab struct {
	document *Document
	path     string
}

func reconcileRenamedTabs(affected []renamedTab) error {
	var postError error
	for _, tab := range affected {
		original := tab.document.snapshot
		next, err := workspace.LoadView(tab.path)
		if original.EncodingExplicit {
			next, err = workspace.LoadViewAs(tab.path, original.Encoding)
		}
		tab.document.Path, tab.document.Title = tab.path, filepath.Base(tab.path)
		if err != nil || next.Preview != original.Preview || !bytes.Equal(next.Bytes, original.Bytes) || original.Preview && !original.Revision().SameFile(next.Revision()) {
			tab.document.snapshot = workspace.Snapshot{Path: tab.path, BOM: original.BOM, Newline: original.Newline, Mode: original.Mode, Preview: original.Preview, Encoding: original.Encoding, EncodingExplicit: original.EncodingExplicit}
			tab.document.snapshotSHA256Done = false
			tab.document.recoveryConflict = true
			tab.document.recoveryExists = true
			tab.document.recoveryBaseline = sha256.Sum256(original.Bytes)
			tab.document.recoveryLocation = tab.path
			postError = workspace.ErrConflict
			continue
		}
		if !strings.ContainsAny(next.Text, "\r\n") && (original.Newline == "\n" || original.Newline == "\r\n") {
			// Line-free bytes cannot reveal the newline; keep the preference this tab already knew.
			next.Newline = original.Newline
		}
		tab.document.snapshot = next
		tab.document.snapshotSHA256Done = false
		tab.document.recoveryConflict = false
		tab.document.recoveryLocation = ""
	}
	return postError
}

func (session *Session) RenameDocument(tabIndex int, newName string) (oldPath, newPath string, err error) {
	return session.renameDocument(tabIndex, newName, nil)
}

func (session *Session) renameDocument(tabIndex int, newName string, afterRename func(target string)) (oldPath, newPath string, err error) {
	if session.pending != nil {
		return "", "", errors.New("another document transition is pending")
	}
	if tabIndex < 0 || tabIndex >= len(session.Tabs) {
		return "", "", errors.New("document not found")
	}
	doc := session.Tabs[tabIndex]
	newName = strings.TrimSpace(newName)
	if doc.Path == "" {
		if targetKind := workspace.KindOf(newName); targetKind != doc.Kind {
			if targetKind != workspace.UnsupportedKind {
				if err := workspace.ValidateName(newName); err != nil {
					return "", "", err
				}
				return "", "", errors.New("cannot rename a document to a different format")
			}
			ext := untitledExtension(doc)
			if ext == "" {
				return "", "", errors.New("cannot rename a document to a different format")
			}
			newName += ext
		}
		if err := workspace.ValidateName(newName); err != nil {
			return "", "", err
		}
		doc.Title = newName
		return "", "", nil
	}
	if filepath.Ext(newName) == "" {
		if ext := filepath.Ext(doc.Path); ext != "" && (doc.Kind == workspace.MarkdownKind || doc.Kind == workspace.RichHTMLKind) {
			newName += ext
		}
	}
	if err := workspace.ValidateName(newName); err != nil {
		return "", "", err
	}
	oldLocation, err := workspace.CanonicalLocation(doc.Path)
	if err != nil {
		return "", "", err
	}
	if session.Root != "" {
		if root, rootErr := filepath.EvalSymlinks(session.Root); rootErr == nil {
			if rel, within := relativePath(root, oldLocation); within && rel != "." {
				target := filepath.Join(root, filepath.Dir(rel), newName)
				renamed, err := session.renameNode(oldLocation, newName, afterRename)
				if err != nil {
					if renamed {
						return oldLocation, target, err
					}
					return "", "", err
				}
				return oldLocation, target, nil
			}
		}
	}
	if rawInfo, lstatErr := os.Lstat(doc.Path); lstatErr != nil {
		return "", "", lstatErr
	} else if rawInfo.Mode()&os.ModeSymlink != 0 || !rawInfo.Mode().IsRegular() {
		return "", "", workspace.ErrOutsideWorkspace
	}
	info, err := os.Lstat(oldLocation)
	if err != nil {
		return "", "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", "", workspace.ErrOutsideWorkspace
	}
	parent := filepath.Dir(oldLocation)
	oldBase := filepath.Base(oldLocation)
	if oldBase == newName {
		return oldLocation, oldLocation, nil
	}
	target := filepath.Join(parent, newName)
	if workspace.KindOf(oldLocation) != workspace.KindOf(target) {
		return "", "", errors.New("cannot rename a document to a different format")
	}
	var affected []renamedTab
	for _, candidate := range session.Tabs {
		if candidate.Path == "" {
			continue
		}
		loc, locErr := resolveTabLocation(candidate)
		if locErr != nil {
			return "", "", locErr
		}
		if !sameDocumentLocation(loc, oldLocation) {
			continue
		}
		if err := workspace.Verify(candidate.snapshot); err != nil {
			return "", "", err
		}
		affected = append(affected, renamedTab{document: candidate, path: target})
	}
	if err := workspace.Rename(parent, oldBase, newName); err != nil {
		return "", "", err
	}
	if afterRename != nil {
		afterRename(target)
	}
	return oldLocation, target, reconcileRenamedTabs(affected)
}

func (session *Session) RenameNode(oldPath, newName string) error {
	_, err := session.renameNode(oldPath, newName, nil)
	return err
}

func (session *Session) renameNode(oldPath, newName string, afterRename func(target string)) (bool, error) {
	if session.pending != nil {
		return false, errors.New("another document transition is pending")
	}
	if session.Root == "" {
		return false, workspace.ErrOutsideWorkspace
	}
	if err := workspace.ValidateName(newName); err != nil {
		return false, err
	}
	root, err := filepath.EvalSymlinks(session.Root)
	if err != nil {
		return false, err
	}
	if info, err := os.Lstat(session.Root); err != nil || !info.Mode().IsDir() {
		return false, workspace.ErrOutsideWorkspace
	}
	oldLocation, err := workspace.CanonicalLocation(oldPath)
	if err != nil {
		return false, err
	}
	relative, within := relativePath(root, oldLocation)
	if !within || relative == "." {
		return false, workspace.ErrOutsideWorkspace
	}
	info, err := os.Lstat(oldLocation)
	if err != nil {
		return false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() && !info.IsDir() {
		return false, workspace.ErrOutsideWorkspace
	}
	targetRelative := filepath.Join(filepath.Dir(relative), newName)
	if relative == targetRelative {
		return false, nil
	}
	target := filepath.Join(root, targetRelative)
	if !info.IsDir() && workspace.KindOf(oldLocation) != workspace.KindOf(target) {
		return false, errors.New("cannot rename a document to a different format")
	}
	var affected []renamedTab
	for _, document := range session.Tabs {
		if document.Path == "" {
			continue
		}
		location, err := resolveTabLocation(document)
		if err != nil {
			return false, err
		}
		suffix, inside := relativePath(oldLocation, location)
		if !inside || !info.IsDir() && suffix != "." {
			continue
		}
		if err := workspace.Verify(document.snapshot); err != nil {
			return false, err
		}
		newPath := target
		if suffix != "." {
			newPath = filepath.Join(target, suffix)
		}
		affected = append(affected, renamedTab{document: document, path: newPath})
	}
	if err := workspace.Rename(root, relative, targetRelative); err != nil {
		return false, err
	}
	if afterRename != nil {
		afterRename(target)
	}
	postError := reconcileRenamedTabs(affected)
	nodes, err := workspace.Scan(root)
	if err == nil {
		session.Nodes = nodes
	}
	if postError != nil {
		return true, postError
	}
	return true, err
}

func untitledExtension(doc *Document) string {
	if ext := filepath.Ext(doc.Title); ext != "" && workspace.KindOf("doc"+ext) == doc.Kind {
		return ext
	}
	switch doc.Kind {
	case workspace.MarkdownKind:
		return ".md"
	case workspace.RichHTMLKind:
		return ".mh"
	case workspace.PlainKind:
		return ".txt"
	default:
		return ""
	}
}

func resolveTabLocation(document *Document) (string, error) {
	location, err := workspace.CanonicalLocation(document.Path)
	if err == nil {
		return location, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if saved := document.SavedLocation(); saved != "" {
		return saved, nil
	}
	if document.recoveryLocation != "" {
		return document.recoveryLocation, nil
	}
	if abs, absErr := filepath.Abs(document.Path); absErr == nil {
		return filepath.Clean(abs), nil
	}
	return filepath.Clean(document.Path), nil
}

func relativePath(root, path string) (string, bool) {
	if root == "" || path == "" {
		return "", false
	}
	cleanRoot := filepath.Clean(root)
	cleanPath := filepath.Clean(path)
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		relative, err := filepath.Rel(cleanRoot, cleanPath)
		return relative, err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
	}
	rVol, rRooted, rParts := splitCleanedPath(cleanRoot)
	pVol, pRooted, pParts := splitCleanedPath(cleanPath)
	if rRooted != pRooted || !strings.EqualFold(rVol, pVol) {
		return "", false
	}
	if !rRooted && (slices.Contains(rParts, "..") || slices.Contains(pParts, "..")) {
		relative, err := filepath.Rel(cleanRoot, cleanPath)
		return relative, err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
	}
	if len(pParts) < len(rParts) {
		return "", false
	}
	exactMatch := rVol == pVol
	for i := range rParts {
		if !strings.EqualFold(rParts[i], pParts[i]) {
			return "", false
		}
		if rParts[i] != pParts[i] {
			exactMatch = false
		}
	}
	if !exactMatch {
		matchedAnchor := joinSplitPath(pVol, pRooted, pParts[:len(rParts)])
		if !samePathAnchor(cleanRoot, matchedAnchor) {
			return "", false
		}
	}
	if len(pParts) == len(rParts) {
		return ".", true
	}
	return strings.Join(pParts[len(rParts):], string(filepath.Separator)), true
}

func splitCleanedPath(clean string) (vol string, rooted bool, parts []string) {
	vol = filepath.VolumeName(clean)
	rest := clean[len(vol):]
	if len(rest) > 0 && os.IsPathSeparator(rest[0]) {
		rooted = true
		rest = rest[1:]
	}
	if rest == "" || rest == "." {
		return vol, rooted, nil
	}
	return vol, rooted, strings.Split(rest, string(filepath.Separator))
}

func joinSplitPath(vol string, rooted bool, parts []string) string {
	prefix := vol
	if rooted {
		prefix += string(filepath.Separator)
	}
	if len(parts) == 0 {
		if prefix == "" {
			return "."
		}
		return prefix
	}
	return prefix + strings.Join(parts, string(filepath.Separator))
}

func (session *Session) TrashNode(path string) (workspace.TrashResult, error) {
	if session.pending != nil || session.Root == "" {
		return workspace.TrashResult{}, workspace.ErrOutsideWorkspace
	}
	root, err := filepath.EvalSymlinks(session.Root)
	if err != nil {
		return workspace.TrashResult{}, err
	}
	if info, err := os.Lstat(session.Root); err != nil || !info.Mode().IsDir() {
		return workspace.TrashResult{}, workspace.ErrOutsideWorkspace
	}
	location, err := workspace.CanonicalLocation(path)
	if err != nil {
		return workspace.TrashResult{}, err
	}
	relative, inside := relativePath(root, location)
	if !inside || relative == "." {
		return workspace.TrashResult{}, workspace.ErrOutsideWorkspace
	}
	info, err := os.Lstat(location)
	if err != nil {
		return workspace.TrashResult{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() && !info.IsDir() {
		return workspace.TrashResult{}, workspace.ErrOutsideWorkspace
	}
	var affected []int
	for index, document := range session.Tabs {
		if document.Path == "" {
			continue
		}
		documentLocation, err := resolveTabLocation(document)
		if err != nil {
			return workspace.TrashResult{}, err
		}
		suffix, child := relativePath(location, documentLocation)
		if !child || !info.IsDir() && suffix != "." {
			continue
		}
		if document.Dirty() {
			return workspace.TrashResult{}, ErrDirtyDocument
		}
		if err := workspace.Verify(document.snapshot); err != nil {
			return workspace.TrashResult{}, err
		}
		affected = append(affected, index)
	}
	result, err := workspace.Trash(root, relative)
	if err != nil {
		return workspace.TrashResult{}, err
	}
	for index := len(affected) - 1; index >= 0; index-- {
		session.close(affected[index])
	}
	if nodes, err := workspace.Scan(root); err == nil {
		session.Nodes = nodes
	}
	return result, nil
}

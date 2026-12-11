package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

// A backup uses portable workspace copies of externally authorized images.
// Only the archived projection is rewritten; live files and editor text retain
// the user's references. Restoring never needs to grant an absolute root.
func collectAuthorizedImageAssets(state *model, files map[string][]byte) error {
	roots := state.imageHost.cfg.Local.AuthorizedRoots
	if len(roots) == 0 {
		return nil
	}
	var total int64
	for name, data := range files {
		if strings.HasPrefix(name, "workspace/") && !workspace.IsMarkdown(name) {
			total += int64(len(data))
		}
	}
	var documents []string
	for name := range files {
		if strings.HasPrefix(name, "workspace/") && (workspace.IsMarkdown(name) || workspace.KindOf(name) == workspace.RichHTMLKind) {
			documents = append(documents, name)
		}
	}
	sort.Strings(documents)
	for _, name := range documents {
		relative := strings.TrimPrefix(name, "workspace/")
		documentPath := filepath.Join(state.session.Root, filepath.FromSlash(relative))
		location, err := workspace.CanonicalLocation(documentPath)
		if err != nil {
			return err
		}
		decoded, err := workspace.DecodeText(files[name])
		if err != nil {
			return err
		}
		source := []byte(decoded.Text)
		var patches []workspace.TextPatch
		for _, reference := range markdownmedia.ImageReferences(source) {
			if isRemoteImage(reference.Destination) {
				continue
			}
			if _, _, err := readDocumentImageAt(state.session.Root, documentPath, location, reference.Destination, nil); err == nil {
				continue
			}
			data, _, err := readDocumentImageAt(state.session.Root, documentPath, location, reference.Destination, roots)
			if errors.Is(err, workspace.ErrOutsideWorkspace) || errors.Is(err, os.ErrNotExist) || errors.Is(err, workspace.ErrAssetTooLarge) {
				continue
			}
			if err != nil {
				return err
			}
			if int64(len(data)) > syncbackup.MaxSyncAssetFileBytes {
				continue
			}
			_, format, err := imagecodec.Decode(data)
			if err != nil {
				continue
			}
			ext := "." + format
			if format == "jpeg" {
				ext = ".jpg"
			}
			asset := fmt.Sprintf("assets/imported/%x%s", sha256.Sum256(data), ext)
			key := "workspace/" + asset
			if _, exists := files[key]; !exists {
				total += int64(len(data))
				if total > syncbackup.MaxSyncAssetsTotalBytes {
					return errors.New("authorized images exceed the backup media size limit")
				}
				files[key] = data
			}
			link, err := filepath.Rel(filepath.Dir(documentPath), filepath.Join(state.session.Root, filepath.FromSlash(asset)))
			if err != nil {
				return err
			}
			patch := reference.Rename(filepath.ToSlash(link))
			patches = append(patches, workspace.TextPatch{Start: patch.Start, End: patch.End, Text: patch.Text})
		}
		if len(patches) == 0 {
			continue
		}
		sort.Slice(patches, func(i, j int) bool { return patches[i].Start < patches[j].Start })
		snapshot := workspace.Snapshot{Bytes: files[name], Text: decoded.Text, Encoding: decoded.Encoding, BOM: decoded.BOM}
		projection, err := snapshot.EncodePatches(patches)
		if err != nil {
			return err
		}
		if workspace.KindOf(name) == workspace.RichHTMLKind {
			total += int64(len(projection) - len(files[name]))
			if total > syncbackup.MaxSyncAssetsTotalBytes {
				return errors.New("authorized images exceed the backup media size limit")
			}
		}
		files[name] = projection
	}
	return nil
}

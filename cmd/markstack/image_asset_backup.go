package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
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
		if strings.HasPrefix(name, "workspace/") && filepath.Ext(name) != ".md" {
			total += int64(len(data))
		}
	}
	var documents []string
	for name := range files {
		if strings.HasPrefix(name, "workspace/") && (filepath.Ext(name) == ".md" || filepath.Ext(name) == ".mh") {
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
		source := files[name]
		var patches []markdownmedia.Patch
		for _, reference := range markdownmedia.ImageReferences(source) {
			if isRemoteImage(reference.Destination) {
				continue
			}
			if _, err := workspace.ReadAsset(state.session.Root, documentPath, location, reference.Destination); err == nil {
				continue
			}
			data, _, err := workspace.ReadAuthorizedAsset(documentPath, location, reference.Destination, roots)
			if errors.Is(err, workspace.ErrOutsideWorkspace) {
				continue
			}
			if err != nil {
				return err
			}
			if int64(len(data)) > syncbackup.MaxSyncAssetFileBytes {
				return errors.New("an authorized image exceeds the backup image size limit")
			}
			_, format, err := imagecodec.Decode(data)
			if err != nil {
				return err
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
			patches = append(patches, reference.Rename(filepath.ToSlash(link)))
		}
		sort.Slice(patches, func(i, j int) bool { return patches[i].Start > patches[j].Start })
		projection := string(source)
		for _, patch := range patches {
			projection = projection[:patch.Start] + patch.Text + projection[patch.End:]
		}
		files[name] = []byte(projection)
	}
	return nil
}

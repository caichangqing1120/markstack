package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"

	"markstack/internal/markdownmedia"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// prepareExportMedia builds a source projection and an alias loader. Remote
// bytes are read only from the integrity-checked cache after a separate export
// opt-in; no export path is allowed to turn a cache miss into a network fetch.
// The original Document and its edit history are never modified.
func prepareExportMedia(state *model, current *session.Document, source []byte) ([]byte, func(string) ([]byte, error), error) {
	aliases := make(map[string][]byte)
	root, path, location := state.session.Root, "", ""
	if current != nil {
		path, location = current.Path, current.SavedLocation()
	}
	roots := append([]string(nil), state.imageHost.cfg.Local.AuthorizedRoots...)
	load := func(relative string) ([]byte, error) {
		if data, ok := aliases[relative]; ok {
			return data, nil
		}
		data, _, err := readDocumentOrVaultAssetAt(root, path, location, relative)
		if err != nil && len(roots) > 0 {
			data, _, err = workspace.ReadAuthorizedAsset(path, location, relative, roots)
		}
		return data, err
	}
	var patches []markdownmedia.Patch
	for _, reference := range markdownmedia.ImageReferences(source) {
		var data []byte
		if isRemoteImage(reference.Destination) {
			if !state.preferences.ExportCachedRemoteImages {
				continue
			}
			owner := ensureRemoteImages(state)
			if owner.err != nil {
				return nil, nil, owner.err
			}
			var err error
			data, err = owner.cache.ReadCached(reference.Destination)
			if err != nil {
				return nil, nil, errors.New(state.local("远程图片未缓存或缓存已损坏，请先加载图片再导出", "A remote image is not cached or its cache is damaged; load it before exporting"))
			}
		} else {
			if len(state.imageHost.cfg.Local.AuthorizedRoots) == 0 || current == nil || current.Path == "" {
				continue
			}
			if _, _, err := readDocumentOrVaultAssetAt(state.session.Root, current.Path, current.SavedLocation(), reference.Destination); err == nil {
				continue
			}
			var err error
			data, _, err = workspace.ReadAuthorizedAsset(current.Path, current.SavedLocation(), reference.Destination, state.imageHost.cfg.Local.AuthorizedRoots)
			if err != nil {
				continue
			}
		}
		alias := fmt.Sprintf("__markstack_media__/%x.image", sha256.Sum256(data))
		aliases[alias] = data
		patches = append(patches, reference.Rename(alias))
	}
	sort.Slice(patches, func(i, j int) bool { return patches[i].Start > patches[j].Start })
	projection := string(source)
	for _, patch := range patches {
		projection = projection[:patch.Start] + patch.Text + projection[patch.End:]
	}
	return []byte(projection), load, nil
}

package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"markstack/internal/markdownmedia"
	"markstack/internal/session"
)

// prepareExportMedia builds a source projection and an alias loader. Remote
// bytes are read only from the integrity-checked cache after a separate export
// opt-in; no export path is allowed to turn a cache miss into a network fetch.
// The original Document and its edit history are never modified.
func prepareExportMedia(state *model, current *session.Document, source []byte) ([]byte, func(string) ([]byte, error), error) {
	return prepareDocumentMedia(state, current, source, state.preferences.ExportCachedRemoteImages)
}

func prepareDocumentMedia(state *model, current *session.Document, source []byte, cachedRemote bool) ([]byte, func(string) ([]byte, error), error) {
	aliases := make(map[string][]byte)
	root, documentPath, location := state.session.Root, "", ""
	if current != nil {
		documentPath, location = current.Path, current.SavedLocation()
	}
	roots := append([]string(nil), state.imageHost.cfg.Local.AuthorizedRoots...)
	load := func(relative string) ([]byte, error) {
		if data, ok := aliases[relative]; ok {
			return data, nil
		}
		data, _, err := readDocumentImageAt(root, documentPath, location, relative, roots)
		return data, err
	}
	var patches []markdownmedia.Patch
	for _, reference := range markdownmedia.ImageReferences(source) {
		var data []byte
		if isRemoteImage(reference.Destination) {
			if !cachedRemote {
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
			if current == nil || current.Path == "" {
				continue
			}
			destination := reference.Destination
			for strings.HasPrefix(destination, "./") {
				destination = strings.TrimPrefix(destination, "./")
			}
			if len(roots) == 0 && !strings.HasPrefix(destination, "../") {
				continue
			}
			var resolved string
			var err error
			data, resolved, err = readDocumentImageAt(root, documentPath, location, reference.Destination, roots)
			if err != nil {
				continue
			}
			// Generic exporters accept child paths. Alias only images whose
			// verified location lies outside this document's directory.
			relative, err := filepath.Rel(filepath.Dir(location), resolved)
			if err == nil && filepath.IsLocal(relative) {
				continue
			}
		}
		extension := ".image"
		if !isRemoteImage(reference.Destination) {
			switch suffix := strings.ToLower(path.Ext(reference.Destination)); suffix {
			case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
				extension = suffix
			}
		}
		alias := fmt.Sprintf("__markstack_media__/%x%s", sha256.Sum256(data), extension)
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

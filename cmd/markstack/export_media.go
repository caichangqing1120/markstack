package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"markstack/internal/markdownmedia"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// prepareExportMedia builds a source projection and an alias loader. Remote
// bytes are read only from the integrity-checked cache after a separate export
// opt-in; no export path is allowed to turn a cache miss into a network fetch.
// The original Document and its edit history are never modified.
func prepareExportMedia(state *model, current *session.Document, source []byte) ([]byte, func(string) ([]byte, error), error) {
	return prepareDocumentMedia(state, current, source, state.preferences.ExportCachedRemoteImages)
}

func prepareDocumentMedia(state *model, current *session.Document, source []byte, cachedRemote bool) ([]byte, func(string) ([]byte, error), error) {
	access := assetAccess{root: state.session.Root, roots: append([]string(nil), state.imageHost.cfg.Local.AuthorizedRoots...)}
	if current != nil {
		access.path, access.saved = current.Path, current.SavedLocation()
	}
	var cached func(string) ([]byte, error)
	if cachedRemote {
		cached = func(destination string) ([]byte, error) {
			owner := ensureRemoteImages(state)
			if owner.err != nil {
				return nil, owner.err
			}
			data, err := owner.cache.ReadCached(destination)
			if err != nil {
				return nil, errors.New(state.local("远程图片未缓存或缓存已损坏，请先加载图片再导出", "A remote image is not cached or its cache is damaged; load it before exporting"))
			}
			return data, nil
		}
	}
	return access.prepare(source, cached)
}

// prepare runs against an immutable path snapshot, including when the
// publication preview is built outside the event loop.
func (access assetAccess) prepare(source []byte, cached func(string) ([]byte, error)) ([]byte, func(string) ([]byte, error), error) {
	aliases := make(map[string][]byte)
	root, documentPath, location, roots := access.root, access.path, access.saved, access.roots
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
			if cached == nil {
				continue
			}
			var err error
			data, err = cached(reference.Destination)
			if err != nil {
				return nil, nil, err
			}
		} else {
			if documentPath == "" {
				continue
			}
			destination := reference.Destination
			for strings.HasPrefix(destination, "./") {
				destination = strings.TrimPrefix(destination, "./")
			}
			uri := workspace.IsFileURI(reference.Destination)
			if !uri && len(roots) == 0 && !strings.HasPrefix(destination, "../") {
				continue
			}
			var resolved string
			var err error
			data, resolved, err = readDocumentImageAt(root, documentPath, location, reference.Destination, roots)
			if err != nil {
				continue
			}
			// Generic exporters only understand relative child paths.
			relative, err := filepath.Rel(filepath.Dir(location), resolved)
			if !uri && err == nil && filepath.IsLocal(relative) {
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
	if len(patches) == 0 {
		return source, load, nil
	}
	// ImageReferences returns source order. Copy each span only once.
	projection := make([]byte, 0, len(source))
	last := 0
	for _, patch := range patches {
		if patch.Start < last || patch.End < patch.Start || patch.End > len(source) {
			return nil, nil, workspace.ErrSourceProvenance
		}
		projection = append(projection, source[last:patch.Start]...)
		projection = append(projection, patch.Text...)
		last = patch.End
	}
	return append(projection, source[last:]...), load, nil
}

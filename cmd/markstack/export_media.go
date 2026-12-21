package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"markstack/internal/markdownmedia"
	"markstack/internal/remotemedia"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type exportMediaSnapshot struct {
	access         assetAccess
	cachedRemote   bool
	remoteCache    *remotemedia.Cache
	remoteCacheErr error
	missingMsg     string
}

func newExportMediaSnapshot(root, docPath, saved string, roots []string, cachedRemote bool, remote *remoteImageState, missingMsg string) exportMediaSnapshot {
	snap := exportMediaSnapshot{
		access: assetAccess{
			root:  root,
			path:  docPath,
			saved: saved,
			roots: append([]string(nil), roots...),
		},
		cachedRemote: cachedRemote,
		missingMsg:   missingMsg,
	}
	if cachedRemote && remote != nil {
		snap.remoteCache = remote.cache
		snap.remoteCacheErr = remote.err
	}
	return snap
}

// prepareExportMediaSnapshot runs strictly off an immutable media snapshot with
// zero *model/*Document access and zero network requests (reading only
// authorized local files and already-cached remote blobs).
func prepareExportMediaSnapshot(snap exportMediaSnapshot, source []byte) ([]byte, func(string) ([]byte, error), error) {
	var cached func(string) ([]byte, error)
	if snap.cachedRemote {
		cached = func(destination string) ([]byte, error) {
			if snap.remoteCacheErr != nil {
				return nil, snap.remoteCacheErr
			}
			if snap.remoteCache == nil {
				return nil, errors.New(snap.missingMsg)
			}
			data, err := snap.remoteCache.ReadCached(destination)
			if err != nil {
				return nil, errors.New(snap.missingMsg)
			}
			return data, nil
		}
	}
	return snap.access.prepare(source, cached)
}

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

// preparedMarkdownMedia is the projected Markdown source plus its alias loader
// and alias-to-original-destination mapping for one export build.
type preparedMarkdownMedia struct {
	Source      []byte
	Load        func(string) ([]byte, error)
	AliasToDest map[string]string
}

// prepare runs against an immutable path snapshot, including when the
// publication preview is built outside the event loop.
func (access assetAccess) prepare(source []byte, cached func(string) ([]byte, error)) ([]byte, func(string) ([]byte, error), error) {
	prep, err := access.prepareWithLoader(source, func(destination string) ([]byte, string, error) {
		return readDocumentImageAt(access.root, access.path, access.saved, destination, access.roots)
	}, cached, newPublicationImageBudget())
	if err != nil {
		return nil, nil, err
	}
	return prep.Source, prep.Load, nil
}

// prepareWithLoader projects Markdown image references through an injected
// local/remote loader so a single build shares the exact same bytes across
// check, prepare and compile phases. AliasToDest maps synthesized aliases back
// to their original reference destinations.
func (access assetAccess) prepareWithLoader(
	source []byte,
	readLocal func(destination string) (data []byte, resolved string, err error),
	cached func(destination string) ([]byte, error),
	budget *publicationImageBudget,
) (preparedMarkdownMedia, error) {
	aliases := make(map[string][]byte)
	aliasToDest := make(map[string]string)
	documentPath, location, roots := access.path, access.saved, access.roots
	load := func(relative string) ([]byte, error) {
		if data, ok := aliases[relative]; ok {
			return data, nil
		}
		destination, transient := aliasToDest[relative]
		if !transient {
			data, _, err := readLocal(relative)
			return data, err
		}
		// A projected name binds the exact bytes used by the preview. A
		// cache-only re-read must never substitute a newer revision.
		var data []byte
		var err error
		if isRemoteImage(destination) {
			data, err = cached(destination)
		} else {
			data, _, err = readLocal(destination)
		}
		if err != nil {
			return nil, err
		}
		if mediaAlias(data, path.Ext(relative)) != relative {
			return nil, workspace.ErrConflict
		}
		return data, nil
	}
	var patches []workspace.TextPatch
	for _, reference := range markdownmedia.ImageReferences(source) {
		var data []byte
		if isRemoteImage(reference.Destination) {
			if cached == nil {
				continue
			}
			var err error
			data, err = cached(reference.Destination)
			if err != nil {
				return preparedMarkdownMedia{}, err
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
			data, resolved, err = readLocal(reference.Destination)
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
		alias := mediaAlias(data, extension)
		if _, known := aliasToDest[alias]; !known && budget.charge(data) {
			aliases[alias] = data
		}
		aliasToDest[alias] = reference.Destination
		patches = append(patches, workspace.TextPatch(reference.Rename(alias)))
	}
	if len(patches) == 0 {
		return preparedMarkdownMedia{Source: source, Load: load, AliasToDest: aliasToDest}, nil
	}
	if err := markdownmedia.OrderAssetPatches(patches, len(source)); err != nil {
		return preparedMarkdownMedia{}, err
	}
	projection := make([]byte, 0, len(source))
	last := 0
	for _, patch := range patches {
		projection = append(projection, source[last:patch.Start]...)
		projection = append(projection, patch.Text...)
		last = patch.End
	}
	return preparedMarkdownMedia{Source: append(projection, source[last:]...), Load: load, AliasToDest: aliasToDest}, nil
}

func mediaAlias(data []byte, extension string) string {
	return fmt.Sprintf("__markstack_media__/%x%s", sha256.Sum256(data), extension)
}

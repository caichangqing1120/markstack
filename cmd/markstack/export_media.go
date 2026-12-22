package main

import (
	"errors"

	"markstack/internal/markdownmedia"
	"markstack/internal/remotemedia"
	"markstack/internal/session"
)

type exportMediaSnapshot struct {
	access         markdownmedia.Access
	cachedRemote   bool
	remoteCache    *remotemedia.Cache
	remoteCacheErr error
	missingMsg     string
}

func newExportMediaSnapshot(root, docPath, saved string, roots []string, cachedRemote bool, remote *remoteImageState, missingMsg string) exportMediaSnapshot {
	snap := exportMediaSnapshot{
		access: markdownmedia.Access{
			Root:  root,
			Path:  docPath,
			Saved: saved,
			Roots: append([]string(nil), roots...),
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
	return snap.access.Prepare(source, cached, markdownmedia.NewImageBudget(0))
}

// prepareExportMedia builds a source projection and an alias loader. Remote
// bytes are read only from the integrity-checked cache after a separate export
// opt-in; no export path is allowed to turn a cache miss into a network fetch.
// The original Document and its edit history are never modified.
func prepareExportMedia(state *model, current *session.Document, source []byte) ([]byte, func(string) ([]byte, error), error) {
	return prepareDocumentMedia(state, current, source, state.preferences.ExportCachedRemoteImages)
}

func prepareDocumentMedia(state *model, current *session.Document, source []byte, cachedRemote bool) ([]byte, func(string) ([]byte, error), error) {
	access := markdownmedia.Access{Root: state.session.Root, Roots: append([]string(nil), state.imageHost.cfg.Local.AuthorizedRoots...)}
	if current != nil {
		access.Path, access.Saved = current.Path, current.SavedLocation()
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
	return access.Prepare(source, cached, markdownmedia.NewImageBudget(0))
}

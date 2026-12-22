package main

import (
	"errors"

	"markstack/internal/markdownmedia"
	"markstack/internal/publication"
	"markstack/internal/session"
)

func newExportMediaSnapshot(root, docPath, saved string, roots []string, cachedRemote bool, remote *remoteImageState, missingMsg string) publication.ExportMedia {
	snap := publication.ExportMedia{
		Access: markdownmedia.Access{
			Root:  root,
			Path:  docPath,
			Saved: saved,
			Roots: append([]string(nil), roots...),
		},
		CachedRemote: cachedRemote,
		MissingMsg:   missingMsg,
	}
	if cachedRemote && remote != nil {
		snap.RemoteCache = remote.cache
		snap.RemoteCacheErr = remote.err
	}
	return snap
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

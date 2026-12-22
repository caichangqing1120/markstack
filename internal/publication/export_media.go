package publication

import (
	"errors"

	"markstack/internal/markdownmedia"
	"markstack/internal/remotemedia"
)

type ExportMedia struct {
	Access         markdownmedia.Access
	CachedRemote   bool
	RemoteCache    *remotemedia.Cache
	RemoteCacheErr error
	MissingMsg     string
}

// prepareExportMediaSnapshot runs strictly off an immutable media snapshot with
// zero *model/*Document access and zero network requests (reading only
// authorized local files and already-cached remote blobs).
func prepareExportMediaSnapshot(snap ExportMedia, source []byte) ([]byte, func(string) ([]byte, error), error) {
	var cached func(string) ([]byte, error)
	if snap.CachedRemote {
		cached = func(destination string) ([]byte, error) {
			if snap.RemoteCacheErr != nil {
				return nil, snap.RemoteCacheErr
			}
			if snap.RemoteCache == nil {
				return nil, errors.New(snap.MissingMsg)
			}
			data, err := snap.RemoteCache.ReadCached(destination)
			if err != nil {
				return nil, errors.New(snap.MissingMsg)
			}
			return data, nil
		}
	}
	return snap.Access.Prepare(source, cached, markdownmedia.NewImageBudget(0))
}

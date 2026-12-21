package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/docir"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/publication"
)

func newPublicationIRKey(r publicationRequest, expanded []byte) publicationIRKey {
	return publicationIRKey{
		irKind: publication.TargetIRKind(r.options.Target), expandedSHA: sha256.Sum256(expanded),
		sourceSHA: sha256.Sum256([]byte(r.source)), originalSHA: sha256.Sum256([]byte(r.original)), offset: r.offset, rich: r.rich,
		locale: r.locale, preset: r.options.Preset, root: r.access.root, path: r.access.path,
		saved: r.access.saved, hasRemoteCache: r.cached != nil,
	}
}

// collectPublicationImageRefs returns the deduplicated, sorted union of every
// image reference reachable from expanded and observed. It must cover the same
// dependency set for cache verification and export.

func (r publicationRequest) verifyIRCache(cache *publicationIRCache, key publicationIRKey) bool {
	if cache == nil || !cache.cacheable || cache.key != key || !slices.Equal(cache.authorizedRoots, r.access.roots) {
		return false
	}
	for _, dep := range cache.localDeps {
		_, resolved, info, err := r.access.resolveImageWithInfo(dep.dest, true)
		if dep.present {
			if err != nil || resolved == "" || info == nil || filepath.Clean(resolved) != dep.resolvedAbs {
				return false
			}
			if !info.Mode().IsRegular() || info.Size() != dep.size || info.ModTime().UnixNano() != dep.modTimeNano {
				return false
			}
			if !sameFileIdentity(dep.info, info) {
				return false
			}
		} else if err == nil {
			return false
		}
	}
	for _, dep := range cache.remoteDeps {
		if !dep.cachedEnabled {
			continue
		}
		if r.remoteMeta == nil {
			return false
		}
		digest, size, ok := r.remoteMeta(dep.url)
		if ok != dep.ok || size != dep.size || digest != dep.digest {
			return false
		}
	}
	if len(cache.linkDeps) > 0 {
		links := r.newLinkChecker(false)
		matched := links.Matches(cache.linkDeps)
		links.Close()
		if !matched {
			return false
		}
	}
	return true
}

// buildImageLoaders returns shared per-build local/remote readers and the
// frozen memory byte table used by cached reloads.

type publicationBuildLoaders struct {
	local        func(string) loadedBuildImage
	remote       func(string) ([]byte, error)
	check        func(string) error
	observed     *[]string
	actualRemote map[string]struct {
		size   int64
		digest string
	}
	loadedBytes map[string][]byte
}

func (r publicationRequest) newBuildLoaders(budget *publicationImageBudget, images map[string]loadedBuildImage, remote map[string]loadedRemoteImage, actualRemote map[string]struct {
	size   int64
	digest string
}, loadedBytes map[string][]byte, observed *[]string) publicationBuildLoaders {
	readLocalBytes := func(key string) (data []byte, resolved string, info os.FileInfo, readErr, decodeErr error) {
		if hook := testReadLocalImageHook; hook != nil {
			if err := hook(key); err != nil {
				return nil, "", nil, err, nil
			}
		}
		data, resolved, info, readErr = readDocumentImageAtWithInfo(r.access.root, r.access.path, r.access.saved, key, r.access.roots)
		if readErr != nil {
			return nil, "", nil, readErr, nil
		}
		_, _, decodeErr = imagecodec.Decode(data)
		return data, resolved, info, nil, decodeErr
	}
	readLocal := func(dest string) loadedBuildImage {
		key := markdownmedia.LocalImageKey(dest)
		*observed = append(*observed, key)
		if img, ok := images[key]; ok && !img.unretained {
			return img
		}
		data, resolved, info, readErr, decodeErr := readLocalBytes(key)
		img := loadedBuildImage{resolved: resolved, info: info, readErr: readErr, decodeErr: decodeErr}
		if readErr == nil && decodeErr == nil {
			if budget.charge(data) {
				img.data = data
				loadedBytes[key] = data
			} else {
				img.unretained = true
			}
		}
		images[key] = img
		// The retention budget bounds the shared snapshot, never image
		// selection: bytes that do not fit are served to the current caller
		// transiently and re-read on demand instead of degrading the image.
		served := img
		if img.unretained {
			served.data = data
		}
		// A URL-decoded fallback may share bytes with the decoded spelling, but
		// only after confirming both spellings resolve to the same physical file
		// and never by overwriting an entry bound to a different file.
		if readErr == nil && resolved != "" {
			if alias, ok := markdownmedia.LocalImageDecodeAlias(key); ok {
				if existing, bound := images[alias]; bound {
					if existing.readErr == nil && existing.resolved != "" &&
						filepath.Clean(existing.resolved) == filepath.Clean(resolved) &&
						loadedBytes[alias] == nil && !existing.unretained && !img.unretained {
						loadedBytes[alias] = data
					}
				} else if r.aliasResolvesToSameFile(alias, resolved) {
					images[alias] = img
					if !img.unretained {
						loadedBytes[alias] = data
					}
				}
			}
		}
		return served
	}
	readRemote := func(dest string) ([]byte, error) {
		*observed = append(*observed, dest)
		if img, ok := remote[dest]; ok && !img.unretained {
			return img.data, img.err
		}
		if r.cached == nil {
			err := errors.New("remote image cache disabled")
			remote[dest] = loadedRemoteImage{err: err}
			return nil, err
		}
		data, err := r.cached(dest)
		entry := loadedRemoteImage{data: data, err: err}
		if err == nil {
			digest := fmt.Sprintf("%x", sha256.Sum256(data))
			actualRemote[dest] = struct {
				size   int64
				digest string
			}{size: int64(len(data)), digest: digest}
			if budget.charge(data) {
				loadedBytes[dest] = data
			} else {
				entry.data = nil
				entry.unretained = true
			}
		}
		remote[dest] = entry
		if entry.unretained {
			return data, nil
		}
		return entry.data, entry.err
	}
	check := func(dest string) error {
		img := readLocal(dest)
		if img.readErr != nil {
			return img.readErr
		}
		return img.decodeErr
	}
	return publicationBuildLoaders{
		local: readLocal, remote: readRemote, check: check, observed: observed,
		actualRemote: actualRemote, loadedBytes: loadedBytes,
	}
}

// aliasResolvesToSameFile confirms a URL-decoded alias points at the exact
// physical file the literal key read resolved to, using a zero-byte probe.
func (r publicationRequest) aliasResolvesToSameFile(alias, resolved string) bool {
	_, aliasResolved, err := r.access.resolveImage(alias, true)
	return err == nil && aliasResolved != "" && filepath.Clean(aliasResolved) == filepath.Clean(resolved)
}

func localDepEqual(a, b localImageDep) bool {
	if a.dest != b.dest || a.resolvedAbs != b.resolvedAbs || a.present != b.present ||
		a.size != b.size || a.modTimeNano != b.modTimeNano {
		return false
	}
	if !a.present {
		return true
	}
	return sameFileIdentity(a.info, b.info)
}

// localReadMatchesDep confirms the FileInfo captured from the handle that
// supplied the bytes has the sampled size and modification time.
func localReadMatchesDep(info os.FileInfo, dep localImageDep) bool {
	return info != nil && info.Size() == dep.size && info.ModTime().UnixNano() == dep.modTimeNano
}

func remoteDepEqual(a, b remoteImageDep) bool {
	return a.url == b.url && a.cachedEnabled == b.cachedEnabled && a.ok == b.ok &&
		a.size == b.size && a.digest == b.digest
}

func (r publicationRequest) freezeIRCache(key publicationIRKey, expanded []byte, prep preparedMarkdownMedia, master *docir.Document, baseIssues []publication.Issue, previewImages map[string]gfx.Bitmap, preLocal map[string]localImageDep, preRemote map[string]remoteImageDep, observed []string, actualRemote map[string]struct {
	size   int64
	digest string
}, preUncacheable bool, loadedBytes map[string][]byte, images map[string]loadedBuildImage, linkDeps []publication.LocalLinkDep, budget *publicationImageBudget) *publicationIRCache {
	if preUncacheable || master == nil || budget != nil && budget.exceeded {
		return nil
	}
	if testAfterImageLoadHook != nil {
		testAfterImageLoadHook()
	}
	allLocal, allRemote := publication.CollectImageRefs(expanded, r.rich, observed)
	localDeps := make([]localImageDep, 0, len(allLocal))
	seenLocal := make(map[string]bool, len(allLocal))
	for _, dest := range allLocal {
		key := markdownmedia.LocalImageKey(dest)
		if seenLocal[key] {
			continue
		}
		seenLocal[key] = true
		pre, ok := preLocal[key]
		if !ok {
			return nil
		}
		post, ok := r.sampleLocalImage(key)
		if !ok || !localDepEqual(pre, post) {
			return nil
		}
		if img, read := images[key]; read {
			if img.readErr != nil {
				if post.present {
					return nil
				}
			} else if !post.present || img.resolved == "" || img.info == nil || filepath.Clean(img.resolved) != post.resolvedAbs ||
				!sameFileIdentity(img.info, post.info) || !sameFileIdentity(img.info, pre.info) ||
				!localReadMatchesDep(img.info, pre) || !localReadMatchesDep(img.info, post) {
				return nil
			}
		}
		localDeps = append(localDeps, post)
	}
	remoteDeps := make([]remoteImageDep, 0, len(allRemote))
	for _, url := range allRemote {
		pre, ok := preRemote[url]
		if !ok {
			return nil
		}
		post, ok := r.sampleRemoteImage(url)
		if !ok || !remoteDepEqual(pre, post) {
			return nil
		}
		if post.cachedEnabled {
			if r.remoteMeta == nil {
				return nil
			}
			if actual, read := actualRemote[url]; read && (actual.size != post.size || actual.digest != post.digest) {
				return nil
			}
		}
		remoteDeps = append(remoteDeps, post)
	}
	// Only DOCX cache hits reload images from the frozen byte table; PDF cache
	// hits render straight from the shared IR assets, so dropping loadBytes for
	// PDF avoids retaining bytes of images the export quota already rejected.
	var loadCopy map[string][]byte
	if key.irKind == publication.TargetIRKind(publication.DOCX) {
		loadCopy = make(map[string][]byte, len(loadedBytes))
		for name, data := range loadedBytes {
			loadCopy[name] = data
		}
	}
	retained := publicationRetainedBytes(loadCopy, master.Images)
	if budget != nil && retained > budget.limit {
		return nil
	}
	return &publicationIRCache{
		key: key, cacheable: true, authorizedRoots: slices.Clone(r.access.roots),
		localDeps: localDeps, remoteDeps: remoteDeps, linkDeps: slices.Clone(linkDeps),
		baseCheckIssues: slices.Clone(baseIssues),
		preparedSrc:     slices.Clone(prep.Source), loadBytes: loadCopy, retainedBytes: retained,
		masterDoc: master.CloneDOM(), previewImages: previewImages,
	}
}

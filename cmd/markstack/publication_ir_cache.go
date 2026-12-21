package main

import (
	"os"
	"path/filepath"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/docir"
	"markstack/internal/i18n"
	"markstack/internal/publication"
)

// Test hooks let cache tests inject a deterministic barrier between build
// phases. Production builds leave these nil.
var (
	testAfterCheckImageHook func()
	testAfterImageLoadHook  func()
	testReadLocalImageHook  func(dest string) error
)

type publicationIRKey struct {
	irKind         string
	expandedSHA    [32]byte
	sourceSHA      [32]byte
	originalSHA    [32]byte
	offset         int
	rich           bool
	locale         i18n.Locale
	preset         string
	root, path     string
	saved          string
	hasRemoteCache bool
}

type localImageDep struct {
	dest        string
	resolvedAbs string
	present     bool
	size        int64
	modTimeNano int64
	info        os.FileInfo
}

// sameFileIdentity reports whether both values describe the same physical file
// using os.SameFile. Nil identities never match.
func sameFileIdentity(left, right os.FileInfo) bool {
	if left == nil || right == nil {
		return false
	}
	return os.SameFile(left, right)
}

type remoteImageDep struct {
	url           string
	cachedEnabled bool
	ok            bool
	size          int64
	digest        string
}

type publicationIRCache struct {
	key             publicationIRKey
	cacheable       bool
	authorizedRoots []string
	localDeps       []localImageDep
	remoteDeps      []remoteImageDep
	linkDeps        []publication.LocalLinkDep
	baseCheckIssues []publication.Issue
	preparedSrc     []byte
	loadBytes       map[string][]byte
	retainedBytes   int
	masterDoc       *docir.Document
	previewImages   map[string]gfx.Bitmap
}

type loadedBuildImage struct {
	data       []byte
	resolved   string
	info       os.FileInfo
	readErr    error
	decodeErr  error
	unretained bool
}

// contentErr reports whether later build phases may consume the image bytes.
// Images whose bytes were not retained in the shared snapshot are still served
// transiently by the loader, so only read and decode failures block content.
func (img loadedBuildImage) contentErr() error {
	if img.readErr != nil {
		return img.readErr
	}
	return img.decodeErr
}

type loadedRemoteImage struct {
	data       []byte
	err        error
	unretained bool
}

func (r publicationRequest) sampleLocalImage(dest string) (localImageDep, bool) {
	dep := localImageDep{dest: dest}
	_, resolved, info, err := r.access.resolveImageWithInfo(dest, true)
	if err != nil {
		return dep, true
	}
	if resolved == "" || info == nil {
		return dep, false
	}
	dep.resolvedAbs = filepath.Clean(resolved)
	if !info.Mode().IsRegular() {
		return dep, true
	}
	dep.present = true
	dep.size = info.Size()
	dep.modTimeNano = info.ModTime().UnixNano()
	dep.info = info
	return dep, true
}

func (r publicationRequest) sampleRemoteImage(dest string) (remoteImageDep, bool) {
	dep := remoteImageDep{url: dest}
	if r.cached == nil {
		return dep, true
	}
	dep.cachedEnabled = true
	if r.remoteMeta == nil {
		return dep, false
	}
	digest, size, ok := r.remoteMeta(dest)
	dep.ok, dep.size, dep.digest = ok, size, digest
	return dep, true
}

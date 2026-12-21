package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

func boundAssetDocument(documentPath, savedLocation string) error {
	canonical, err := CanonicalLocation(documentPath)
	if err != nil || savedLocation == "" || canonical != savedLocation {
		return ErrOutsideWorkspace
	}
	info, err := os.Lstat(documentPath)
	if err != nil || !info.Mode().IsRegular() {
		return ErrOutsideWorkspace
	}
	return nil
}

// Normalize only Darwin's fixed system aliases. User-controlled path components
// must still pass the same checks when calculating links and opening the root.
func physicalSystemPath(directory string) string {
	if runtime.GOOS == "darwin" {
		for _, alias := range []string{"/var", "/tmp", "/etc"} {
			if directory == alias || strings.HasPrefix(directory, alias+"/") {
				return "/private" + directory
			}
		}
	}
	return directory
}

func openAssetRoot(directory string) (*os.Root, error) {
	if !filepath.IsAbs(directory) {
		return nil, ErrOutsideWorkspace
	}
	directory = physicalSystemPath(directory)
	volumeRoot := filepath.VolumeName(directory) + string(filepath.Separator)
	root, err := os.OpenRoot(volumeRoot)
	if err != nil {
		return nil, err
	}
	suffix := strings.TrimPrefix(directory, volumeRoot)
	if suffix != "" {
		for _, part := range strings.Split(suffix, string(filepath.Separator)) {
			child, err := openImageSubdir(root, part)
			root.Close()
			if err != nil {
				return nil, err
			}
			root = child
		}
	}
	return root, nil
}

// WriteImportedAsset writes only under the document directory or a separately
// selected authorized root. It never overwrites different bytes at a collision.
// The caller validates image bytes with the shared image codec before writing.
func WriteImportedAsset(documentPath, savedLocation, authorizedRoot, directory, name string, data []byte) (string, error) {
	if len(data) > maxAssetBytes {
		return "", ErrAssetTooLarge
	}
	if err := boundAssetDocument(documentPath, savedLocation); err != nil {
		return "", err
	}
	if !filepath.IsLocal(filepath.FromSlash(directory)) || strings.ContainsAny(directory, "\\:") || !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, "\\/<>:\"|?*") || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrOutsideWorkspace
	}
	boundary := filepath.Dir(savedLocation)
	if authorizedRoot != "" {
		if unsafeAssetRoot(authorizedRoot) || !filepath.IsAbs(authorizedRoot) || filepath.Clean(authorizedRoot) != authorizedRoot {
			return "", ErrOutsideWorkspace
		}
		boundary = physicalSystemPath(authorizedRoot)
	}
	root, err := openAssetRoot(boundary)
	if err != nil {
		return "", err
	}
	defer root.Close()
	for _, part := range strings.Split(directory, "/") {
		if part == ".." {
			return "", ErrOutsideWorkspace
		}
	}
	directory = filepath.ToSlash(filepath.Clean(filepath.FromSlash(directory)))
	if _, err := imageComponents(filepath.Join(filepath.FromSlash(directory), name)); err != nil {
		return "", err
	}
	assets := root
	if directory != "." {
		for _, part := range strings.Split(directory, "/") {
			if err := assets.Mkdir(part, 0755); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
			child, err := openImageSubdir(assets, part)
			if err != nil {
				return "", err
			}
			defer child.Close()
			assets = child
		}
	}
	stem, ext := strings.TrimSuffix(name, path.Ext(name)), path.Ext(name)
	for attempt := 1; attempt <= 10000; attempt++ {
		candidate := name
		if attempt > 1 {
			candidate = fmt.Sprintf("%s-%d%s", stem, attempt, ext)
		}
		target := filepath.Join(boundary, filepath.FromSlash(directory), candidate)
		link, err := filepath.Rel(filepath.Dir(savedLocation), target)
		if err != nil {
			return "", errors.New("the image directory must be on the same volume as the document")
		}
		file, err := assets.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if errors.Is(err, os.ErrExist) {
			info, statErr := assets.Lstat(candidate)
			if statErr != nil || !info.Mode().IsRegular() {
				return "", ErrOutsideWorkspace
			}
			if info.Size() != int64(len(data)) {
				continue
			}
			existing, readErr := readRootAsset(assets, candidate, int64(maxAssetBytes))
			if readErr != nil {
				return "", readErr
			}
			if bytes.Equal(existing, data) {
				return filepath.ToSlash(link), nil
			}
			continue
		}
		if err != nil {
			return "", err
		}
		_, writeErr := file.Write(data)
		if writeErr == nil {
			writeErr = file.Sync()
		}
		closeErr := file.Close()
		if writeErr == nil {
			writeErr = closeErr
		}
		if writeErr != nil {
			assets.Remove(candidate)
			return "", writeErr
		}
		if err := boundAssetDocument(documentPath, savedLocation); err != nil {
			return "", err
		}
		return filepath.ToSlash(link), nil
	}
	return "", ErrAssetContentConflict
}

// ReadAuthorizedAsset is a separate capability from ReadAsset. Supplying an
// image reference without a picker-granted root never widens the local reader.
func ReadAuthorizedAsset(documentPath, savedLocation, relative string, authorizedRoots []string) ([]byte, string, error) {
	data, resolved, _, err := ReadAuthorizedAssetWithInfo(documentPath, savedLocation, relative, authorizedRoots)
	return data, resolved, err
}

// ReadAuthorizedAssetWithInfo reads an authorized asset and returns the file
// identity observed from the opened handle that supplied the bytes.
func ReadAuthorizedAssetWithInfo(documentPath, savedLocation, relative string, authorizedRoots []string) ([]byte, string, os.FileInfo, error) {
	return authorizedAssetWithInfo(documentPath, savedLocation, relative, authorizedRoots, maxAssetBytes)
}

func ProbeAuthorizedAsset(documentPath, savedLocation, relative string, authorizedRoots []string) error {
	_, _, err := authorizedAsset(documentPath, savedLocation, relative, authorizedRoots, 0)
	return err
}

// ProbeAuthorizedAssetWithPath applies the same checks as ProbeAuthorizedAsset
// and returns the verified absolute path without reading image contents.
func ProbeAuthorizedAssetWithPath(documentPath, savedLocation, relative string, authorizedRoots []string) (string, error) {
	_, resolved, err := authorizedAsset(documentPath, savedLocation, relative, authorizedRoots, 0)
	return resolved, err
}

// ProbeAuthorizedAssetWithPathInfo applies the same checks as
// ProbeAuthorizedAssetWithPath and also returns the verified handle identity.
func ProbeAuthorizedAssetWithPathInfo(documentPath, savedLocation, relative string, authorizedRoots []string) (string, os.FileInfo, error) {
	_, resolved, info, err := authorizedAssetWithInfo(documentPath, savedLocation, relative, authorizedRoots, 0)
	return resolved, info, err
}

func authorizedAsset(documentPath, savedLocation, relative string, authorizedRoots []string, limit int64) ([]byte, string, error) {
	data, resolved, _, err := authorizedAssetWithInfo(documentPath, savedLocation, relative, authorizedRoots, limit)
	return data, resolved, err
}

func authorizedAssetWithInfo(documentPath, savedLocation, relative string, authorizedRoots []string, limit int64) ([]byte, string, os.FileInfo, error) {
	if err := boundAssetDocument(documentPath, savedLocation); err != nil {
		return nil, "", nil, err
	}
	if relative == "" || path.IsAbs(relative) || path.Clean(relative) != relative || strings.ContainsAny(relative, "\\:") || strings.ContainsFunc(relative, unicode.IsControl) {
		return nil, "", nil, ErrOutsideWorkspace
	}
	// Earlier imports could spell the same location through /var or /tmp.
	target := physicalSystemPath(filepath.Join(filepath.Dir(savedLocation), filepath.FromSlash(relative)))
	return readAuthorizedTargetWithInfo(target, authorizedRoots, limit)
}

func readAuthorizedTarget(target string, authorizedRoots []string, limit int64) ([]byte, string, error) {
	data, resolved, _, err := readAuthorizedTargetWithInfo(target, authorizedRoots, limit)
	return data, resolved, err
}

func readAuthorizedTargetWithInfo(target string, authorizedRoots []string, limit int64) ([]byte, string, os.FileInfo, error) {
	for _, boundary := range authorizedRoots {
		if unsafeAssetRoot(boundary) || !filepath.IsAbs(boundary) || filepath.Clean(boundary) != boundary {
			continue
		}
		boundary = physicalSystemPath(boundary)
		confined := imageRootRelative(boundary, target)
		if confined == "" {
			continue
		}
		root, err := openAssetRoot(boundary)
		if err != nil {
			return nil, "", nil, err
		}
		data, info, err := walkRootAsset(root, confined, limit)
		root.Close()
		if err != nil {
			return nil, "", nil, err
		}
		return data, filepath.Join(boundary, confined), info, nil
	}
	return nil, "", nil, ErrOutsideWorkspace
}

// AssetIOHook, when non-nil, observes image asset file I/O at the actual
// workspace boundary. probeOpen reports a zero-byte identity probe open
// (limit == 0); contentRead reports a content read with bytesRead set to the
// number of bytes returned before any error.
var AssetIOHook func(probeOpen, contentRead bool, bytesRead int)

// testAssetReadWrapper lets workspace tests inject a partial read error.
var testAssetReadWrapper func(io.Reader) io.Reader

func readRootAsset(root *os.Root, relative string, limit int64) ([]byte, error) {
	data, _, err := walkRootAsset(root, relative, limit)
	return data, err
}

// probeRootAsset runs the same symlink walk and open/SameFile identity checks
// as readRootAsset without reading file contents, and reports the opened
// handle's verified identity.
func probeRootAsset(root *os.Root, relative string) (os.FileInfo, error) {
	_, info, err := walkRootAsset(root, relative, 0)
	return info, err
}

// walkRootAsset returns the handle's FileInfo from after the content read (or
// the open probe when limit == 0) so callers can compare it with os.SameFile
// without re-statting by path. The post-read stat must match the pre-read stat
// and the bytes actually read; an in-place rewrite during the read fails closed.
func walkRootAsset(root *os.Root, relative string, limit int64) ([]byte, os.FileInfo, error) {
	parts, err := imageComponents(relative)
	if err != nil {
		return nil, nil, ErrOutsideWorkspace
	}
	var final os.FileInfo
	for depth := 1; depth <= len(parts); depth++ {
		part := parts[depth-1]
		info, err := root.Lstat(part)
		if err != nil {
			return nil, nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || depth < len(parts) && !info.IsDir() || depth == len(parts) && !info.Mode().IsRegular() {
			return nil, nil, ErrOutsideWorkspace
		}
		if depth < len(parts) {
			child, err := openImageSubdir(root, part)
			if err != nil {
				return nil, nil, err
			}
			defer child.Close()
			root = child
		}
		final = info
	}
	if final.Size() > maxAssetBytes || limit > 0 && final.Size() > limit {
		return nil, nil, ErrAssetTooLarge
	}
	file, err := root.Open(parts[len(parts)-1])
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	if limit == 0 && AssetIOHook != nil {
		AssetIOHook(true, false, 0)
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(final, opened) {
		return nil, nil, ErrOutsideWorkspace
	}
	if limit == 0 {
		return nil, opened, nil
	}
	var reader io.Reader = io.LimitReader(file, limit+1)
	if testAssetReadWrapper != nil {
		reader = testAssetReadWrapper(reader)
	}
	data, err := io.ReadAll(reader)
	if AssetIOHook != nil {
		AssetIOHook(false, true, len(data))
	}
	if err != nil {
		return nil, nil, err
	}
	if int64(len(data)) > limit {
		return nil, nil, ErrAssetTooLarge
	}
	after, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !os.SameFile(opened, after) || after.Size() != opened.Size() ||
		!after.ModTime().Equal(opened.ModTime()) || int64(len(data)) != after.Size() {
		return nil, nil, ErrAssetChanged
	}
	return data, after, nil
}

// WriteNewAssetBundle atomically publishes a fresh portable article archive.
func WriteNewAssetBundle(target string, data []byte) error {
	if !strings.EqualFold(filepath.Ext(target), ".zip") {
		return ErrOutsideWorkspace
	}
	if !RenameAvailable() {
		return writeAtomicNew(target, data, 0644)
	}
	// A portable drive may not support hard links. Publish the complete
	// archive using the platform's atomic no-replace rename in this folder.
	temp, err := stageAtomic(target, data, 0644)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	dir, err := os.Open(filepath.Dir(target))
	if err != nil {
		return err
	}
	defer dir.Close()
	err = renameNoReplace(dir, filepath.Base(temp), dir, filepath.Base(target))
	if errors.Is(err, os.ErrExist) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	return syncParentDirectory(target)
}

func unsafeAssetRoot(directory string) bool {
	portable := strings.ReplaceAll(directory, `\`, "/")
	if strings.HasPrefix(portable, "//") {
		return true
	}
	for _, part := range strings.Split(portable, "/") {
		if sensitiveAssetComponent(part) {
			return true
		}
	}
	return false
}

func openImageSubdir(parent *os.Root, part string) (*os.Root, error) {
	info, err := parent.Lstat(part)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return nil, ErrOutsideWorkspace
	}
	child, err := parent.OpenRoot(part)
	if err != nil {
		return nil, err
	}
	opened, err := child.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		child.Close()
		return nil, ErrOutsideWorkspace
	}
	return child, nil
}

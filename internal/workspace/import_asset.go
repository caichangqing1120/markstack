package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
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

func openAssetRoot(directory string) (*os.Root, error) {
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrOutsideWorkspace
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, ErrOutsideWorkspace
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
		if !filepath.IsAbs(authorizedRoot) || filepath.Clean(authorizedRoot) != authorizedRoot {
			return "", ErrOutsideWorkspace
		}
		boundary = authorizedRoot
	}
	root, err := openAssetRoot(boundary)
	if err != nil {
		return "", err
	}
	defer root.Close()
	directory = filepath.ToSlash(filepath.Clean(filepath.FromSlash(directory)))
	if directory != "." {
		var components []string
		for _, part := range strings.Split(directory, "/") {
			components = append(components, part)
			relative := filepath.Join(components...)
			if err := root.Mkdir(relative, 0755); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
			info, err := root.Lstat(relative)
			if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return "", ErrOutsideWorkspace
			}
		}
	}
	assets, err := root.OpenRoot(filepath.FromSlash(directory))
	if err != nil {
		return "", ErrOutsideWorkspace
	}
	defer assets.Close()
	assetInfo, err := root.Stat(filepath.FromSlash(directory))
	opened, openedErr := assets.Stat(".")
	if err != nil || openedErr != nil || !os.SameFile(assetInfo, opened) {
		return "", ErrOutsideWorkspace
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
	if err := boundAssetDocument(documentPath, savedLocation); err != nil {
		return nil, "", err
	}
	if relative == "" || path.IsAbs(relative) || path.Clean(relative) != relative || strings.ContainsAny(relative, "\\:") || strings.ContainsFunc(relative, unicode.IsControl) {
		return nil, "", ErrOutsideWorkspace
	}
	target := filepath.Join(filepath.Dir(savedLocation), filepath.FromSlash(relative))
	for _, boundary := range authorizedRoots {
		if !filepath.IsAbs(boundary) || filepath.Clean(boundary) != boundary {
			continue
		}
		confined, err := filepath.Rel(boundary, target)
		if err != nil || !filepath.IsLocal(confined) {
			continue
		}
		root, err := openAssetRoot(boundary)
		if err != nil {
			return nil, "", err
		}
		data, err := readRootAsset(root, confined, maxAssetBytes)
		root.Close()
		if err != nil {
			return nil, "", err
		}
		return data, target, nil
	}
	return nil, "", ErrOutsideWorkspace
}

func readRootAsset(root *os.Root, relative string, limit int64) ([]byte, error) {
	parts, err := workspaceComponents(relative)
	if err != nil {
		return nil, ErrOutsideWorkspace
	}
	var final os.FileInfo
	for depth := 1; depth <= len(parts); depth++ {
		info, err := root.Lstat(filepath.Join(parts[:depth]...))
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || depth < len(parts) && !info.IsDir() || depth == len(parts) && !info.Mode().IsRegular() {
			return nil, ErrOutsideWorkspace
		}
		final = info
	}
	if final.Size() > limit {
		return nil, ErrAssetTooLarge
	}
	file, err := root.Open(relative)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(final, opened) {
		return nil, ErrOutsideWorkspace
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrAssetTooLarge
	}
	return data, nil
}

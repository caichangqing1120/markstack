package markdownmedia

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"markstack/internal/imagecodec"
	"markstack/internal/workspace"
)

const (
	MaxDropImageBytes  = imagecodec.MaxBytes
	MaxDropImageDim    = 8192
	MaxDropImagePixels = 24 << 20
)

func IsSupportedDropImage(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func ImageAlt(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	clean := strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', '[', ']', '(', ')', 0:
			return -1
		default:
			return r
		}
	}, base)
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return "图片"
	}
	return clean
}

func ReadImageFile(path string) ([]byte, string, error) {
	data, alt, _, err := ReadImageAsset(path)
	return data, alt, err
}

func ReadImageAsset(path string) ([]byte, string, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, "", "", workspace.ErrOutsideWorkspace
	}
	if !info.Mode().IsRegular() || info.Size() > MaxDropImageBytes {
		return nil, "", "", workspace.ErrAssetTooLarge
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, "", "", err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, "", "", workspace.ErrOutsideWorkspace
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxDropImageBytes+1))
	if err != nil {
		return nil, "", "", err
	}
	if len(data) > MaxDropImageBytes {
		return nil, "", "", workspace.ErrAssetTooLarge
	}
	alt := ImageAlt(path)
	_, format, err := imagecodec.Decode(data)
	if err != nil {
		return nil, "", "", err
	}
	switch format {
	case "tiff":
		portable, portableFormat, err := imagecodec.ForExport(data)
		if err != nil || portableFormat != "png" {
			if err == nil {
				err = errors.New("unsupported TIFF export format")
			}
			return nil, "", "", err
		}
		return portable, alt, ".png", nil
	case "png":
		return data, alt, ".png", nil
	case "jpeg":
		return data, alt, ".jpg", nil
	case "gif":
		return data, alt, ".gif", nil
	case "webp", "svg":
		return data, alt, "." + format, nil
	}
	return nil, "", "", errors.New("unsupported image format")
}

func ValidImageDimensions(w, h int) bool {
	return w > 0 && h > 0 && w <= MaxDropImageDim && h <= MaxDropImageDim && w <= MaxDropImagePixels/h
}

func ImageMimeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".tif", ".tiff":
		return "image/tiff"
	default:
		return "image/png"
	}
}

func LocalImageAssetPath(data []byte, ext string) string {
	ext = strings.ToLower(ext)
	if ext == "" || ext == ".png" {
		return workspace.PNGAssetPath(data)
	}
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	digest := sha256.Sum256(data)
	return "assets/" + hex.EncodeToString(digest[:]) + ext
}

func WriteLocalImageAsset(documentPath, savedLocation string, data []byte, ext string) (string, error) {
	if len(data) > MaxDropImageBytes {
		return "", workspace.ErrAssetTooLarge
	}
	ext = strings.ToLower(ext)
	if ext == "" || ext == ".png" {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return "", err
		}
		if !ValidImageDimensions(cfg.Width, cfg.Height) {
			return "", workspace.ErrAssetTooLarge
		}
		if cfg.Width <= 4096 && cfg.Height <= 4096 && cfg.Width <= (8<<20)/cfg.Height {
			return workspace.WritePNGAsset(documentPath, savedLocation, data)
		}
		if _, err := png.Decode(bytes.NewReader(data)); err != nil {
			return "", err
		}
		ext = ".png"
	}
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	location, err := workspace.CanonicalLocation(documentPath)
	if err != nil || savedLocation == "" || location != savedLocation {
		return "", workspace.ErrOutsideWorkspace
	}
	docInfo, err := os.Lstat(documentPath)
	if err != nil || !docInfo.Mode().IsRegular() {
		return "", workspace.ErrOutsideWorkspace
	}
	dir := filepath.Dir(savedLocation)
	dirInfo, err := os.Lstat(dir)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return "", workspace.ErrOutsideWorkspace
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", workspace.ErrOutsideWorkspace
	}
	defer root.Close()
	opened, err := root.Open(".")
	if err != nil {
		return "", workspace.ErrOutsideWorkspace
	}
	openedInfo, err := opened.Stat()
	opened.Close()
	if err != nil || !os.SameFile(dirInfo, openedInfo) {
		return "", workspace.ErrOutsideWorkspace
	}
	curInfo, err := root.Lstat(filepath.Base(documentPath))
	if err != nil || !os.SameFile(docInfo, curInfo) {
		return "", workspace.ErrOutsideWorkspace
	}
	if err := root.Mkdir("assets", 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	assetsInfo, err := root.Lstat("assets")
	if err != nil || !assetsInfo.IsDir() || assetsInfo.Mode()&os.ModeSymlink != 0 {
		return "", workspace.ErrOutsideWorkspace
	}
	assets, err := root.OpenRoot("assets")
	if err != nil {
		return "", workspace.ErrOutsideWorkspace
	}
	defer assets.Close()
	opened, err = assets.Open(".")
	if err != nil {
		return "", workspace.ErrOutsideWorkspace
	}
	openedInfo, err = opened.Stat()
	opened.Close()
	if err != nil || !os.SameFile(assetsInfo, openedInfo) {
		return "", workspace.ErrOutsideWorkspace
	}
	relative := LocalImageAssetPath(data, ext)
	name := strings.TrimPrefix(relative, "assets/")
	file, err := assets.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		if existingInfo, statErr := assets.Lstat(name); errors.Is(err, os.ErrExist) || statErr == nil {
			if statErr != nil || !existingInfo.Mode().IsRegular() {
				return "", workspace.ErrOutsideWorkspace
			}
			if existingInfo.Size() != int64(len(data)) {
				return "", workspace.ErrAssetContentConflict
			}
			existing, readErr := assets.ReadFile(name)
			if readErr != nil {
				return "", workspace.ErrOutsideWorkspace
			}
			if !bytes.Equal(existing, data) {
				return "", workspace.ErrAssetContentConflict
			}
			return relative, nil
		}
		return "", err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		_ = assets.Remove(name)
		return "", err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		_ = assets.Remove(name)
		return "", err
	}
	if err := file.Close(); err != nil {
		_ = assets.Remove(name)
		return "", err
	}
	return relative, nil
}

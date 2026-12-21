package assetledger

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

// MissingImageName returns a valid image basename for a missing destination.
func MissingImageName(dest string) string {
	if workspace.IsFileURI(dest) {
		if p, err := workspace.FileImagePath(dest); err == nil {
			return filepath.Base(p)
		}
		return ""
	}
	name := path.Base(markdownmedia.NormalizeImageSeparators(dest))
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	if workspace.ValidateName(name) != nil || !workspace.IsImageExtension(name) {
		return ""
	}
	return name
}

// LocalAssetPath returns the deterministic workspace asset path for data/ext.
func LocalAssetPath(data []byte, ext string) string {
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

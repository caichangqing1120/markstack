package assetledger

import (
	"net/url"
	"path"
	"path/filepath"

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

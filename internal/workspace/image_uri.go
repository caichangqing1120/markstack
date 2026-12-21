package workspace

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

func IsFileURI(value string) bool {
	return len(value) >= 5 && strings.EqualFold(value[:5], "file:")
}

// FileImagePath parses an absolute local file URI once. It grants no access.
func FileImagePath(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "file" || u.Opaque != "" || u.User != nil || u.Host != "" && !strings.EqualFold(u.Host, "localhost") || strings.ContainsAny(value, "?#") {
		return "", ErrOutsideWorkspace
	}
	p := u.Path
	// EscapedPath can re-encode a raw Unicode path and lose the distinction
	// between a literal separator and a percent-encoded separator.
	if !utf8.ValidString(p) || !path.IsAbs(p) || path.Clean(p) != p || strings.Contains(p, "\\") || strings.ContainsFunc(p, unicode.IsControl) || strings.Contains(strings.ToLower(value), "%2f") {
		return "", ErrOutsideWorkspace
	}
	if runtime.GOOS == "windows" {
		if len(p) < 4 || p[2:4] != ":/" || !((p[1] >= 'A' && p[1] <= 'Z') || (p[1] >= 'a' && p[1] <= 'z')) {
			return "", ErrOutsideWorkspace
		}
		p = p[1:]
	}
	target := filepath.FromSlash(p)
	if !filepath.IsAbs(target) || strings.Contains(strings.TrimPrefix(target, filepath.VolumeName(target)), ":") {
		return "", ErrOutsideWorkspace
	}
	return physicalSystemPath(target), nil
}

func ReadFileImage(documentPath, savedLocation, uri string, roots []string) ([]byte, string, error) {
	data, resolved, _, err := ReadFileImageWithInfo(documentPath, savedLocation, uri, roots)
	return data, resolved, err
}

// ReadFileImageWithInfo reads a file URI image and returns the opened handle's
// file identity together with the bytes it supplied.
func ReadFileImageWithInfo(documentPath, savedLocation, uri string, roots []string) ([]byte, string, os.FileInfo, error) {
	return fileImageWithInfo(documentPath, savedLocation, uri, roots, maxAssetBytes)
}

func ProbeFileImage(documentPath, savedLocation, uri string, roots []string) error {
	_, _, err := fileImage(documentPath, savedLocation, uri, roots, 0)
	return err
}

// ProbeFileImageWithPath applies the same checks as ProbeFileImage and returns
// the verified absolute path without reading image contents.
func ProbeFileImageWithPath(documentPath, savedLocation, uri string, roots []string) (string, error) {
	_, resolved, err := fileImage(documentPath, savedLocation, uri, roots, 0)
	return resolved, err
}

// ProbeFileImageWithPathInfo applies the same checks as ProbeFileImageWithPath
// and also returns the verified handle identity.
func ProbeFileImageWithPathInfo(documentPath, savedLocation, uri string, roots []string) (string, os.FileInfo, error) {
	_, resolved, info, err := fileImageWithInfo(documentPath, savedLocation, uri, roots, 0)
	return resolved, info, err
}

func fileImage(documentPath, savedLocation, uri string, roots []string, limit int64) ([]byte, string, error) {
	data, resolved, _, err := fileImageWithInfo(documentPath, savedLocation, uri, roots, limit)
	return data, resolved, err
}

func fileImageWithInfo(documentPath, savedLocation, uri string, roots []string, limit int64) ([]byte, string, os.FileInfo, error) {
	target, err := FileImagePath(uri)
	if err != nil {
		return nil, "", nil, err
	}
	if err := boundAssetDocument(documentPath, savedLocation); err != nil {
		return nil, "", nil, err
	}
	return readAuthorizedTargetWithInfo(target, append([]string{filepath.Dir(savedLocation)}, roots...), limit)
}

// FileImageReference identifies references for the workspace media audit, even
// when the referring document has not been granted access to render the file.
func FileImageReference(root, uri string) string {
	target, err := FileImagePath(uri)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(imageRootRelative(physicalSystemPath(root), target))
}

func imageRootRelative(root, target string) string {
	if rel, err := filepath.Rel(root, target); err == nil && filepath.IsLocal(rel) {
		return rel
	}
	return imageShortRootRelative(root, target)
}

// Windows permits long and 8.3 names to be mixed within the same path.
// Only substitute components of the trusted root. Descendants are passed
// untouched to the ordinary symlink and file checks inside that root.
func imageAliasRelative(longName, shortName, target string) string {
	long := strings.Split(filepath.ToSlash(longName), "/")
	short := strings.Split(filepath.ToSlash(shortName), "/")
	parts := strings.Split(filepath.ToSlash(target), "/")
	if len(long) != len(short) || len(parts) <= len(long) {
		return ""
	}
	for i, name := range long {
		if !strings.EqualFold(name, parts[i]) && !strings.EqualFold(short[i], parts[i]) {
			return ""
		}
	}
	rel := filepath.FromSlash(strings.Join(parts[len(long):], "/"))
	if filepath.Clean(rel) != rel || !filepath.IsLocal(rel) {
		return ""
	}
	return rel
}

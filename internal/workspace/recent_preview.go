package workspace

import (
	"io"
	"path/filepath"
	"strings"
	"time"
)

// RecentPreview reads at most the first 8 KiB of a previously opened local
// document. The path and opened descriptor must still name the same regular file.
func RecentPreview(path string) (string, time.Time, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || KindOf(path) == UnsupportedKind || strings.HasPrefix(filepath.VolumeName(path), "\\\\") {
		return "", time.Time{}, ErrOutsideWorkspace
	}
	parent, err := openAssetRoot(filepath.Dir(path))
	if err != nil {
		return "", time.Time{}, err
	}
	defer parent.Close()
	name := filepath.Base(path)
	expected, err := parent.Lstat(name)
	if err != nil {
		return "", time.Time{}, err
	}
	if !expected.Mode().IsRegular() {
		return "", time.Time{}, ErrOutsideWorkspace
	}
	file, err := parent.Open(name)
	if err != nil {
		return "", time.Time{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !SameFileRevision(expected, opened) {
		return "", time.Time{}, ErrConflict
	}
	const limit = 8 << 10
	data, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return "", time.Time{}, err
	}
	current, err := parent.Lstat(name)
	if err != nil || !SameFileRevision(expected, current) || int64(len(data)) != min(expected.Size(), limit) {
		return "", time.Time{}, ErrConflict
	}
	if expected.Size() > limit {
		data, err = previewEncodedPrefix(data, nil)
		if err != nil {
			return "", time.Time{}, err
		}
	}
	decoded, err := DecodeText(data)
	return decoded.Text, expected.ModTime(), err
}

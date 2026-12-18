package workspace

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Derive both spellings from the trusted directory only. Never ask Windows
// to expand, resolve links in, or open an untrusted absolute image path.
func imageShortRootRelative(root, target string) string {
	if len(filepath.VolumeName(root)) != 2 || !filepath.IsAbs(root) || !strings.Contains(root, "~") && !strings.Contains(target, "~") {
		return ""
	}
	longName := root
	if strings.Contains(root, "~") {
		canonical, err := filepath.EvalSymlinks(root)
		if err != nil || unsafeAssetRoot(canonical) {
			return ""
		}
		longName = canonical
	}
	const prefix = "\\\\?\\"
	path, err := windows.UTF16PtrFromString(prefix + longName)
	if err != nil {
		return ""
	}
	size, err := windows.GetShortPathName(path, nil, 0)
	if err != nil || size == 0 || size > 32768 {
		return ""
	}
	buf := make([]uint16, size)
	n, err := windows.GetShortPathName(path, &buf[0], size)
	if err != nil || n == 0 || n >= size {
		return ""
	}
	shortName := strings.TrimPrefix(windows.UTF16ToString(buf[:n]), prefix)
	return imageAliasRelative(longName, shortName, target)
}

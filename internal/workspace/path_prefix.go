package workspace

import (
	"path/filepath"
	"strings"
)

func HasPathPrefix(path, prefix string) bool {
	if prefix == "" {
		return false
	}
	if path == prefix {
		return true
	}
	sep := string(filepath.Separator)
	if strings.HasSuffix(prefix, sep) {
		return strings.HasPrefix(path, prefix)
	}
	return strings.HasPrefix(path, prefix+sep)
}

func RebasePath(path, oldPrefix, newPrefix string) string {
	if path == oldPrefix {
		return newPrefix
	}
	sep := string(filepath.Separator)
	rest := strings.TrimPrefix(path, oldPrefix)
	if strings.HasSuffix(oldPrefix, sep) {
		if strings.HasSuffix(newPrefix, sep) {
			return newPrefix + rest
		}
		return newPrefix + sep + rest
	}
	if strings.HasSuffix(newPrefix, sep) {
		return newPrefix + strings.TrimPrefix(rest, sep)
	}
	return newPrefix + rest
}

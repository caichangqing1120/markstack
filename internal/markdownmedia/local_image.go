package markdownmedia

import (
	"errors"
	"net/url"
	"path"
	"strings"
	"unicode"
)

// ReadLocalImage preserves literal percent filenames, then accepts a URL-escaped
// path. Each candidate must stay relative before reaching the asset reader.
func ReadLocalImage(destination string, load func(string) ([]byte, error)) ([]byte, string, error) {
	original := trimImageDotPrefix(NormalizeImageSeparators(destination))
	if load == nil || !safeLocalImagePath(original) {
		return nil, original, errors.New("invalid local image path")
	}
	data, err := load(original)
	if err == nil && len(data) > 0 {
		return data, original, nil
	}
	decoded, decodeErr := url.PathUnescape(original)
	decoded = trimImageDotPrefix(decoded)
	if decodeErr == nil && decoded != original {
		if !safeLocalImagePath(decoded) {
			return nil, original, errors.New("invalid local image path")
		}
		data, err = load(decoded)
		return data, decoded, err
	}
	return data, original, err
}

func trimImageDotPrefix(value string) string {
	for strings.HasPrefix(value, "./") {
		value = strings.TrimPrefix(value, "./")
	}
	return value
}

func safeLocalImagePath(value string) bool {
	return value != "" && value != "." && value != ".." && !strings.HasPrefix(value, "../") && !path.IsAbs(value) &&
		path.Clean(value) == value && !strings.ContainsAny(value, `\:`) && strings.IndexFunc(value, unicode.IsControl) < 0
}

// NormalizeImageSeparators accepts the explicit Windows current-directory form
// without admitting UNC, drive-qualified, or arbitrary backslash paths.
func NormalizeImageSeparators(value string) string {
	if strings.HasPrefix(value, `.\`) {
		return strings.ReplaceAll(value, `\`, "/")
	}
	return value
}

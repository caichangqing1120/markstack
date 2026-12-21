package markdownmedia

import (
	"errors"
	"net/url"
	"path"
	"strings"
	"unicode"
)

// LocalImageKey folds the equivalent spellings of one local image destination
// into the key ReadLocalImage reads: Windows current-directory separators are
// normalized and leading "./" segments are dropped. Remote URLs and file URIs
// are left untouched so callers can use it for every destination.
func LocalImageKey(destination string) string {
	return trimImageDotPrefix(NormalizeImageSeparators(destination))
}

// LocalImageDecodeAlias returns the URL-decoded spelling of a local image key
// when it differs and stays a clean relative path. It mirrors the fallback
// candidate ReadLocalImage tries after the literal destination fails, so a
// build that reads either spelling shares the same in-memory bytes.
func LocalImageDecodeAlias(key string) (string, bool) {
	if strings.Contains(key, "://") {
		return "", false
	}
	decoded, err := url.PathUnescape(key)
	if err != nil {
		return "", false
	}
	decoded = LocalImageKey(decoded)
	if decoded == key || path.Clean(decoded) != decoded {
		return "", false
	}
	rawParents, decodedParents := key, decoded
	for strings.HasPrefix(rawParents, "../") && strings.HasPrefix(decodedParents, "../") {
		rawParents = strings.TrimPrefix(rawParents, "../")
		decodedParents = strings.TrimPrefix(decodedParents, "../")
	}
	if strings.HasPrefix(decodedParents, "../") {
		return "", false
	}
	return decoded, true
}

// ReadLocalImage preserves literal percent filenames, then accepts a URL-escaped
// path. Each candidate must stay relative before reaching the asset reader.
func ReadLocalImage(destination string, load func(string) ([]byte, error)) ([]byte, string, error) {
	original := LocalImageKey(destination)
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

// ContainsImageSyntax reports whether source carries Markdown image syntax or
// an HTML <img> tag in any ASCII casing. It is the cheap gate callers use
// before running the full reference scan.
func ContainsImageSyntax(source string) bool {
	return strings.Contains(source, "![") || ContainsFoldASCII(source, "<img")
}

// ContainsFoldASCII reports whether s contains lowerNeedle, ignoring ASCII
// case. lowerNeedle must already be lower case; the scan allocates nothing.
func ContainsFoldASCII(s, lowerNeedle string) bool {
	n := len(lowerNeedle)
	if n == 0 {
		return true
	}
	if len(s) < n {
		return false
	}
	first := lowerNeedle[0]
	firstUpper := first
	if first >= 'a' && first <= 'z' {
		firstUpper = first - ('a' - 'A')
	}
	limit := len(s) - n
	for i := 0; i <= limit; i++ {
		b := s[i]
		if b != first && b != firstUpper {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
			c := s[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != lowerNeedle[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

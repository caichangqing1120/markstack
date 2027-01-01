package protocol

import (
	"crypto/sha256"
	"fmt"
	"path"
	"unicode/utf8"
)

// Lithe reuses tabs by their display title. Preserve the path when possible,
// and disambiguate long paths without splitting multibyte text.
func Caption(filename string) string {
	const prefix = "MarkStack · "
	if len(prefix)+len(filename) <= 256 {
		return prefix + filename
	}
	digest := sha256.Sum256([]byte(filename))
	tail := path.Base(filename)
	if len(tail) > 190 {
		tail = tail[len(tail)-190:]
		for len(tail) > 0 && !utf8.RuneStart(tail[0]) {
			tail = tail[1:]
		}
	}
	return fmt.Sprintf("%s%x…/%s", prefix, digest[:8], tail)
}

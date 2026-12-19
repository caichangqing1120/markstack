package markdownsyntax

import (
	"strconv"
	"strings"
	"unicode"
)

// HeadingSlug normalizes a heading title into a URL-friendly anchor fragment
// shared by the editor outline and PDF/HTML internal anchor resolvers.
func HeadingSlug(title string) string {
	var slug strings.Builder
	for _, character := range strings.TrimSpace(title) {
		switch {
		case unicode.IsSpace(character):
			slug.WriteByte('-')
		case character == '-' || character == '_' || unicode.IsLetter(character) || unicode.IsNumber(character) || unicode.IsMark(character):
			slug.WriteRune(unicode.ToLower(character))
		}
	}
	return slug.String()
}

// HeadingAnchor generates a unique heading anchor using HeadingSlug and
// deduplicates repeated headings with -1, -2, ... suffixes, updating used.
func HeadingAnchor(title string, used map[string]int) string {
	base := HeadingSlug(title)
	if used == nil {
		return base
	}
	anchor := base
	if suffix, exists := used[base]; exists {
		for {
			suffix++
			anchor = base + "-" + strconv.Itoa(suffix)
			if _, taken := used[anchor]; !taken {
				break
			}
		}
		used[base] = suffix
	}
	used[anchor] = 0
	return anchor
}

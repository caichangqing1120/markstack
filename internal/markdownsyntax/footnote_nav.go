package markdownsyntax

import (
	"strings"
	"unicode/utf8"
)

func FootnoteDestinationAt(source string, offset int) string {
	refs, defs := ParseFootnotes(source)
	for _, ref := range refs {
		if offset >= ref.Start && offset <= ref.End {
			return "#fn:" + ref.ID
		}
	}
	for _, def := range defs {
		idEnd := min(def.End, def.Start+len("[^")+len(def.ID)+len("]:"))
		if offset >= def.Start && offset <= idEnd {
			return "#fnref:" + def.ID
		}
	}
	return ""
}

func ResolveFootnoteFragmentOffset(source, fragment string) (int, bool) {
	refs, defs := ParseFootnotes(source)
	switch {
	case strings.HasPrefix(fragment, "fn:"):
		id := strings.TrimPrefix(fragment, "fn:")
		for _, def := range defs {
			if def.ID == id {
				return def.Start, true
			}
		}
	case strings.HasPrefix(fragment, "fnref:"):
		id := strings.TrimPrefix(fragment, "fnref:")
		for _, ref := range refs {
			if ref.ID == id {
				return ref.Start, true
			}
		}
	}
	return 0, false
}

func ByteOffsetToRune(source string, byteOffset int) int {
	byteOffset = max(0, min(byteOffset, len(source)))
	return utf8.RuneCountInString(source[:byteOffset])
}

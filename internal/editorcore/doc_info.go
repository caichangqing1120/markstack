package editorcore

import (
	"unicode"
	"unicode/utf8"
)

func ComputeDocInfo(source string) (nonSpace, paragraphs int) {
	blockHasNonSpace := false
	prevWasLF := false
	for i := 0; i < len(source); {
		b := source[i]
		if b == '\r' && i+1 < len(source) && source[i+1] == '\n' {
			i += 2
			if prevWasLF {
				if blockHasNonSpace {
					paragraphs++
				}
				blockHasNonSpace = false
				prevWasLF = false
			} else {
				prevWasLF = true
			}
			continue
		}
		if b == '\n' {
			i++
			if prevWasLF {
				if blockHasNonSpace {
					paragraphs++
				}
				blockHasNonSpace = false
				prevWasLF = false
			} else {
				prevWasLF = true
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(source[i:])
		i += size
		prevWasLF = false
		if !unicode.IsSpace(r) {
			nonSpace++
			blockHasNonSpace = true
		}
	}
	if blockHasNonSpace {
		paragraphs++
	}
	return nonSpace, paragraphs
}

func WordLetter(character rune) bool {
	if character < utf8.RuneSelf {
		return character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9'
	}
	return unicode.IsLetter(character) || unicode.IsNumber(character)
}

func CJKLetter(character rune) bool {
	return character >= 0x2e80 && unicode.IsLetter(character) && unicode.In(character, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Bopomofo)
}

package chromestate

import "unicode"

func PaletteScore(query []rune, value string) int {
	if len(query) == 0 {
		return 0
	}
	matched, score, previous, index := 0, 0, -2, 0
	boundary := true
	for _, char := range value {
		if unicode.ToLower(char) == query[matched] {
			score += 10
			if boundary {
				score += 8
			}
			if index == previous+1 {
				score += 6
			}
			previous = index
			matched++
			if matched == len(query) {
				return max(1, score-min(index, 24))
			}
		}
		boundary = !unicode.IsLetter(char) && !unicode.IsDigit(char)
		index++
	}
	return 0
}

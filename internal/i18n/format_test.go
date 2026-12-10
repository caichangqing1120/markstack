package i18n

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// A signature identifies the argument slot and verb, including integer width
// and precision arguments. Sorting permits grammatically necessary reordering.
// This belongs to the translation gate, not the runtime lookup path.
func formatSignature(value string) ([]string, error) {
	var signature []string
	next := 1
	for pos := 0; pos < len(value); {
		if value[pos] != '%' {
			pos++
			continue
		}
		pos++
		if pos < len(value) && value[pos] == '%' {
			pos++
			continue
		}
		index := func() error {
			if pos >= len(value) || value[pos] != '[' {
				return nil
			}
			end := strings.IndexByte(value[pos:], ']')
			if end < 0 {
				return fmt.Errorf("unterminated argument index in %q", value)
			}
			number, err := strconv.Atoi(value[pos+1 : pos+end])
			if err != nil || number <= 0 {
				return fmt.Errorf("invalid argument index in %q", value)
			}
			next, pos = number, pos+end+1
			return nil
		}
		if err := index(); err != nil {
			return nil, err
		}
		for pos < len(value) && strings.ContainsRune("#+- 0", rune(value[pos])) {
			pos++
		}
		width := func() {
			if pos < len(value) && value[pos] == '*' {
				signature = append(signature, fmt.Sprintf("%d:*", next))
				next++
				pos++
			} else {
				for pos < len(value) && value[pos] >= '0' && value[pos] <= '9' {
					pos++
				}
			}
		}
		width()
		if pos < len(value) && value[pos] == '.' {
			pos++
			if err := index(); err != nil {
				return nil, err
			}
			width()
		}
		if err := index(); err != nil {
			return nil, err
		}
		if pos >= len(value) || !strings.ContainsRune("vTtbcdoOxXUeEfFgGspqwx", rune(value[pos])) {
			return nil, fmt.Errorf("invalid formatting verb in %q", value)
		}
		signature = append(signature, fmt.Sprintf("%d:%c", next, value[pos]))
		next++
		pos++
	}
	slices.Sort(signature)
	return signature, nil
}

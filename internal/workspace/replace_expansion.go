package workspace

import (
	"context"
	"regexp"
	"strings"
)

// expandReplaceTemplate gives regexp the same capture syntax as ExpandString
// while bounding the temporary result when a large group is referenced many
// times. Never split a $$ escape or a name between two expansion calls.
func expandReplaceTemplate(ctx context.Context, re *regexp.Regexp, template, source string, loc []int, newline string) (string, error) {
	const maxRaw = 2 * MaxDocumentSize // CRLF -> LF can halve the byte count.
	var out []byte
	for len(template) > 0 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		start := 0
		if strings.HasPrefix(template, "$$") {
			start = 2
		} else if template[0] == '$' {
			start = 1
		}
		end := len(template)
		if pos := strings.IndexByte(template[start:], '$'); pos >= 0 {
			end = start + pos
		}
		out = re.ExpandString(out, template[:end], source, loc)
		if len(out) > maxRaw {
			return "", ErrDocumentTooLarge
		}
		template = template[end:]
	}
	return normalizeReplaceNewlines(string(out), newline), nil
}

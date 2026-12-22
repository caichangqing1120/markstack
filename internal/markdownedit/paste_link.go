package markdownedit

import (
	"strings"
	"unicode"

	"markstack/internal/editing"
)

func PastedWebAddress(value string) string {
	scheme, rest, found := strings.Cut(value, "://")
	if !found || !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https") {
		return ""
	}
	// A sentence pasted from a Chinese document often has no space between
	// the URL and punctuation. Let the regular Markdown parser split it.
	if strings.ContainsAny(value, "，。；！？、：」』》”）】") || strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return ""
	}
	// Preserve the authority verbatim, including brackets around IPv6.
	address := value
	if at := strings.IndexAny(rest, "/?#"); at >= 0 {
		address = scheme + "://" + rest[:at] + escapeLinkTarget.Replace(rest[at:])
	}
	if !SafeLinkURL(address) {
		return ""
	}
	return address
}

var escapeLinkTarget = strings.NewReplacer("(", "%28", ")", "%29", "[", "%5B", "]", "%5D", " ", "%20")

// Bound the destination explicitly so adjacent letters typed afterwards
// cannot silently change it. Selection pastes are handled by smart wrap.
func PastedWebLink(source string, checkInlines bool, sel editing.Selection, value string) (editing.Selection, string) {
	if sel.Anchor != sel.Head || sel.Head < 0 || sel.Head > len(source) {
		return sel, value
	}
	destination := PastedWebAddress(value)
	if destination == "" {
		return sel, value
	}
	if checkInlines {
		for _, in := range ParseInlines([]byte(source)) {
			if in.Kind == "link" && sel.Head == in.Content.End && in.MarkerClose.End > in.Content.End {
				sel = editing.TextSelection(in.Span.End, in.Span.End)
				break
			}
			if (in.Kind == "link" || in.Kind == "code" || in.Kind == "math" || in.Kind == "image") && sel.Head >= in.Content.Start && sel.Head <= in.Content.End {
				return sel, value
			}
		}
	}
	// A generated '[' after an unescaped '!' starts an image. After an
	// odd backslash it is literal. Preserve the clipboard text in both cases.
	prefix := source[:sel.Head]
	withoutBang, bang := strings.CutSuffix(prefix, "!")
	escaped := (len(withoutBang)-len(strings.TrimRight(withoutBang, "\\")))%2 == 1
	if bang != escaped {
		return sel, value
	}
	label := strings.NewReplacer("[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "~", "\\~", "`", "\\`", "$", "\\$", "&", "\\&").Replace(value)
	return sel, "[" + label + "](" + destination + ")"
}

// EscapeLinkTarget quotes delimiters in a pasted Markdown target.
func EscapeLinkTarget(value string) string { return escapeLinkTarget.Replace(value) }

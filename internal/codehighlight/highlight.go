package codehighlight

import (
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"markstack/internal/workspace"
)

const maxHighlightBytes = 1 << 20

// Span represents a contiguous piece of source code and an optional 6-digit
// uppercase hex RGB color (without leading '#'). Empty Hex renders default ink.
type Span struct {
	Text string
	Hex  string
}

var regexLexer = chroma.MustNewLexer(&chroma.Config{Name: "Regular expression"}, func() chroma.Rules {
	return chroma.Rules{"root": {
		{Pattern: `\\.`, Type: chroma.LiteralStringEscape},
		{Pattern: `\[(?:\\.|[^\]\\])*\]`, Type: chroma.LiteralStringRegex},
		{Pattern: `\{\d+(?:,\d*)?\}`, Type: chroma.LiteralNumber},
		{Pattern: `[-^$.*+?()|]`, Type: chroma.Keyword},
		{Pattern: `.`, Type: chroma.Text},
	}}
})

// LexerFor resolves a raw or canonical language tag (or fence info string) to
// its canonical chroma lexer, ensuring editor and export highlighting agree.
func LexerFor(language string) chroma.Lexer {
	fields := strings.Fields(language)
	if len(fields) == 0 {
		return nil
	}
	canonical := workspace.NormalizeCodeLanguage(fields[0])
	if canonical == "" {
		return nil
	}
	switch canonical {
	case "sqlite", "plsql":
		return lexers.Get("sql")
	case "less":
		return lexers.Get("scss")
	case "regex":
		return regexLexer
	}
	return lexers.Get(canonical)
}

// Highlight tokenizes source code with chroma into merged colored spans using a
// high-contrast light theme suitable for Rich HTML clipboard and DOCX exports.
func Highlight(source, language string) (spans []Span) {
	if source == "" {
		return nil
	}
	fallback := []Span{{Text: source}}
	if len(source) > maxHighlightBytes || !utf8.ValidString(source) {
		return fallback
	}
	lexer := LexerFor(language)
	if lexer == nil {
		return fallback
	}
	defer func() {
		if recover() != nil {
			spans = fallback
		}
	}()
	iterator, err := lexer.Tokenise(&chroma.TokeniseOptions{State: "root", EnsureLF: false}, source)
	if err != nil {
		return fallback
	}
	out := make([]Span, 0, 32)
	offset := 0
	for token := iterator(); token != chroma.EOF; token = iterator() {
		if token.Value == "" {
			continue
		}
		if !strings.HasPrefix(source[offset:], token.Value) {
			return fallback
		}
		hex := tokenHex(token.Type)
		if len(out) > 0 && out[len(out)-1].Hex == hex {
			out[len(out)-1].Text += token.Value
		} else {
			out = append(out, Span{Text: token.Value, Hex: hex})
		}
		offset += len(token.Value)
	}
	if offset != len(source) {
		return fallback
	}
	return out
}

func tokenHex(kind chroma.TokenType) string {
	switch {
	case kind.InCategory(chroma.Comment), kind == chroma.GenericDeleted:
		return "6E7781"
	case kind.InSubCategory(chroma.LiteralString), kind == chroma.GenericInserted:
		return "0A3069"
	case kind.InSubCategory(chroma.LiteralNumber):
		return "0550AE"
	case kind == chroma.KeywordType:
		return "953800"
	case kind.InCategory(chroma.Keyword), kind == chroma.NameTag, kind == chroma.GenericHeading, kind == chroma.GenericSubheading:
		return "CF222E"
	case kind.InSubCategory(chroma.NameFunction), kind == chroma.NameAttribute, kind == chroma.NameDecorator:
		return "8250DF"
	case kind.InSubCategory(chroma.NameBuiltin), kind == chroma.NameClass:
		return "953800"
	case kind.InCategory(chroma.Operator):
		return "0550AE"
	default:
		return ""
	}
}

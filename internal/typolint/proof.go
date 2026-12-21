package typolint

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/markdownsyntax"
)

const MaxWritingDictionaryBytes = 64 << 10
const WritingDictionaryName = "writing-terms.md"

type Term struct{ Original, Replacement string }

type Finding struct {
	Start, End  int
	Replacement string
}

func ParseTerms(data []byte, invalidLineFormat string) ([]Term, error) {
	var result []Term
	seen := make(map[string]bool)
	for i, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		a, b, ok := strings.Cut(line, "=>")
		a, b = strings.TrimSpace(a), strings.TrimSpace(b)
		if !ok || a == "" || b == "" || strings.ContainsAny(b, "\r\n") || seen[a] {
			return nil, fmt.Errorf(invalidLineFormat, i+1)
		}
		seen[a] = true
		result = append(result, Term{a, b})
	}
	return result, nil
}

func ReadWorkspaceDictionary(rootPath string) ([]byte, bool, error) {
	if strings.TrimSpace(rootPath) == "" {
		return nil, false, nil
	}
	wsRoot, err := os.OpenRoot(rootPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	defer wsRoot.Close()
	dirInfo, err := wsRoot.Lstat(".markstack")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return nil, false, errors.New("workspace .markstack directory is unsafe")
	}
	msRoot, err := wsRoot.OpenRoot(".markstack")
	if err != nil {
		return nil, false, err
	}
	defer msRoot.Close()
	info, err := msRoot.Lstat(WritingDictionaryName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxWritingDictionaryBytes {
		return nil, false, errors.New("workspace writing-terms.md is unsafe or exceeds 64 KiB")
	}
	file, err := msRoot.Open(WritingDictionaryName)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || !os.SameFile(info, st) {
		return nil, false, errors.New("workspace writing-terms.md changed during read")
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxWritingDictionaryBytes+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > MaxWritingDictionaryBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, false, errors.New("workspace writing-terms.md must be valid UTF-8 <= 64 KiB")
	}
	return bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), true, nil
}

func MergeTerms(globalTerms, workspaceTerms []Term) []Term {
	order := make([]string, 0, len(globalTerms)+len(workspaceTerms))
	values := make(map[string]string, len(globalTerms)+len(workspaceTerms))
	add := func(term Term) {
		if _, exists := values[term.Original]; !exists {
			order = append(order, term.Original)
		}
		values[term.Original] = term.Replacement
	}
	for _, term := range globalTerms {
		add(term)
	}
	for _, term := range workspaceTerms {
		add(term)
	}
	merged := make([]Term, 0, len(order))
	for _, orig := range order {
		rep := values[orig]
		if orig != "" && rep != "" && orig != rep {
			merged = append(merged, Term{Original: orig, Replacement: rep})
		}
	}
	return merged
}

func TermsToTypography(terms []Term) []markdownsyntax.TypographyTerm {
	if len(terms) == 0 {
		return nil
	}
	out := make([]markdownsyntax.TypographyTerm, 0, len(terms))
	for _, term := range terms {
		if term.Original != "" && term.Replacement != "" && term.Original != term.Replacement {
			out = append(out, markdownsyntax.TypographyTerm{Original: term.Original, Replacement: term.Replacement})
		}
	}
	return out
}

func Findings(source string, terms []Term) []Finding {
	return FindingsWithOptions(source, markdownsyntax.TypographyLintOptions{
		Terms: TermsToTypography(terms),
	})
}

func FindingsWithOptions(source string, opts markdownsyntax.TypographyLintOptions) []Finding {
	var findings []Finding
	byInitial := make(map[byte][]markdownsyntax.TypographyTerm)
	for _, term := range opts.Terms {
		if term.Original != "" && term.Replacement != "" && term.Original != term.Replacement {
			byInitial[term.Original[0]] = append(byInitial[term.Original[0]], term)
		}
	}
	var allRuns []WritingRun
	ForEachWritingRun(source, func(run WritingRun) {
		allRuns = append(allRuns, run)
		start, limit := run.Start, run.End
		for i := start; i < limit; {
			var best markdownsyntax.TypographyTerm
			for _, term := range byInitial[source[i]] {
				if len(term.Original) > len(best.Original) && strings.HasPrefix(source[i:limit], term.Original) && termBoundary(source, i, i+len(term.Original)) {
					best = term
				}
			}
			if best.Original != "" {
				end := i + len(best.Original)
				findings = append(findings, Finding{i, end, best.Replacement})
				i = end
				continue
			}
			r, n := utf8.DecodeRuneInString(source[i:limit])
			prev, _ := utf8.DecodeLastRuneInString(source[start:i])
			next, _ := utf8.DecodeRuneInString(source[i+n : limit])
			if unicode.Is(unicode.Han, prev) && (unicode.Is(unicode.Han, next) || r == '!' || r == '?') {
				if idx := strings.IndexRune(",;:!?", r); idx >= 0 {
					findings = append(findings, Finding{i, i + n, string([]rune("，；：！？")[idx])})
				}
			}
			i += n
		}
	})
	if opts.QuoteStyle == "corner" || opts.QuoteStyle == "curly" {
		findings = append(findings, collectQuoteFindings(source, allRuns, opts.QuoteStyle)...)
		sort.Slice(findings, func(i, j int) bool {
			if findings[i].Start == findings[j].Start {
				return findings[i].End < findings[j].End
			}
			return findings[i].Start < findings[j].Start
		})
	}
	return findings
}

func collectQuoteFindings(source string, runs []WritingRun, style string) []Finding {
	var findings []Finding
	for _, group := range GroupRunsByParagraph(source, runs) {
		texts := make([]string, len(group))
		for i, run := range group {
			texts[i] = source[run.Start:run.End]
		}
		updated, changed := markdownsyntax.NormalizePairedQuotesAcrossRuns(texts, style)
		if !changed {
			continue
		}
		for i, run := range group {
			orig := texts[i]
			next := updated[i]
			if orig == next {
				continue
			}
			oPos, nPos := 0, 0
			for oPos < len(orig) && nPos < len(next) {
				or, osz := utf8.DecodeRuneInString(orig[oPos:])
				nr, nsz := utf8.DecodeRuneInString(next[nPos:])
				if or != nr {
					findings = append(findings, Finding{
						Start:       run.Start + oPos,
						End:         run.Start + oPos + osz,
						Replacement: string(nr),
					})
				}
				oPos += osz
				nPos += nsz
			}
		}
	}
	return findings
}

func termBoundary(source string, start, end int) bool {
	word := func(r rune) bool { return r == '_' || unicode.Is(unicode.Latin, r) || unicode.IsDigit(r) }
	first, _ := utf8.DecodeRuneInString(source[start:end])
	last, _ := utf8.DecodeLastRuneInString(source[start:end])
	prev, _ := utf8.DecodeLastRuneInString(source[:start])
	next, _ := utf8.DecodeRuneInString(source[end:])
	return !(word(first) && word(prev) || word(last) && word(next))
}

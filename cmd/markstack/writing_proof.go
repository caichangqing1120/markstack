package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"markstack/internal/markdownsyntax"
	"markstack/internal/privatefile"
	"markstack/internal/workspace"
)

type writingTerm struct{ original, replacement string }
type writingFinding struct {
	start, end  int
	replacement string
}
type writingProof struct {
	id         int
	generation uint64
	source     string
	finding    writingFinding
}

const (
	writingDictionaryName     = "writing-terms.md"
	maxWritingDictionaryBytes = 64 << 10
)

func parseWritingTerms(data []byte, invalidLineFormat string) ([]writingTerm, error) {
	var result []writingTerm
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
		result = append(result, writingTerm{a, b})
	}
	return result, nil
}

func readWorkspaceWritingDictionary(rootPath string) ([]byte, bool, error) {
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
	info, err := msRoot.Lstat(writingDictionaryName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxWritingDictionaryBytes {
		return nil, false, errors.New("workspace writing-terms.md is unsafe or exceeds 64 KiB")
	}
	file, err := msRoot.Open(writingDictionaryName)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || !os.SameFile(info, st) {
		return nil, false, errors.New("workspace writing-terms.md changed during read")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxWritingDictionaryBytes+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > maxWritingDictionaryBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, false, errors.New("workspace writing-terms.md must be valid UTF-8 <= 64 KiB")
	}
	return bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), true, nil
}

func mergeWritingTerms(globalTerms, workspaceTerms []writingTerm) []writingTerm {
	order := make([]string, 0, len(globalTerms)+len(workspaceTerms))
	values := make(map[string]string, len(globalTerms)+len(workspaceTerms))
	add := func(term writingTerm) {
		if _, exists := values[term.original]; !exists {
			order = append(order, term.original)
		}
		values[term.original] = term.replacement
	}
	for _, term := range globalTerms {
		add(term)
	}
	for _, term := range workspaceTerms {
		add(term)
	}
	merged := make([]writingTerm, 0, len(order))
	for _, orig := range order {
		rep := values[orig]
		if orig != "" && rep != "" && orig != rep {
			merged = append(merged, writingTerm{original: orig, replacement: rep})
		}
	}
	return merged
}

func writingTermsToTypography(terms []writingTerm) []markdownsyntax.TypographyTerm {
	if len(terms) == 0 {
		return nil
	}
	out := make([]markdownsyntax.TypographyTerm, 0, len(terms))
	for _, term := range terms {
		if term.original != "" && term.replacement != "" && term.original != term.replacement {
			out = append(out, markdownsyntax.TypographyTerm{Original: term.original, Replacement: term.replacement})
		}
	}
	return out
}

func writingDictionary(state *model, edit bool) ([]writingTerm, error) {
	store, err := defaultPreferencesStore()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(store.Path), "writing")
	var globalTerms []writingTerm
	root, err := privatefile.OpenRoot(dir, edit)
	if err != nil && (!errors.Is(err, os.ErrNotExist) || edit) {
		return nil, err
	}
	if root != nil {
		defer root.Close()
		data, readErr := privatefile.Read(root, writingDictionaryName, maxWritingDictionaryBytes)
		if errors.Is(readErr, os.ErrNotExist) {
			if edit {
				data = []byte(state.local("# 术语词典\n\n# 每行填写：原词 => 推荐词\n# 示例：Github => GitHub\n", "# Terminology dictionary\n\n# Enter one rule per line: original => preferred\n# Example: Github => GitHub\n"))
				readErr = privatefile.WriteNew(root, writingDictionaryName, data)
			} else {
				data, readErr = nil, nil
			}
		}
		if readErr != nil {
			return nil, readErr
		}
		if edit {
			if !state.openFile(filepath.Join(dir, writingDictionaryName)) {
				return nil, fmt.Errorf("%s", state.message)
			}
			return nil, nil
		}
		if len(data) > 0 {
			globalTerms, err = parseWritingTerms(data, state.local("术语词典第 %d 行无效", "Invalid dictionary rule on line %d"))
			if err != nil {
				return nil, err
			}
		}
	} else if edit {
		return nil, err
	}

	var workspaceTerms []writingTerm
	if wsData, found, wsErr := readWorkspaceWritingDictionary(state.session.Root); wsErr != nil {
		return nil, wsErr
	} else if found && len(wsData) > 0 {
		workspaceTerms, err = parseWritingTerms(wsData, state.local("术语词典第 %d 行无效", "Invalid dictionary rule on line %d"))
		if err != nil {
			return nil, err
		}
	}
	return mergeWritingTerms(globalTerms, workspaceTerms), nil
}

func writingFindings(source string, terms []writingTerm) []writingFinding {
	return writingFindingsWithOptions(source, markdownsyntax.TypographyLintOptions{
		Terms: writingTermsToTypography(terms),
	})
}

func writingFindingsWithOptions(source string, opts markdownsyntax.TypographyLintOptions) []writingFinding {
	var findings []writingFinding
	byInitial := make(map[byte][]markdownsyntax.TypographyTerm)
	for _, term := range opts.Terms {
		if term.Original != "" && term.Replacement != "" && term.Original != term.Replacement {
			byInitial[term.Original[0]] = append(byInitial[term.Original[0]], term)
		}
	}
	var allRuns []writingRun
	forEachWritingRun(source, func(run writingRun) {
		allRuns = append(allRuns, run)
		start, limit := run.Start, run.End
		for i := start; i < limit; {
			var best markdownsyntax.TypographyTerm
			for _, term := range byInitial[source[i]] {
				if len(term.Original) > len(best.Original) && strings.HasPrefix(source[i:limit], term.Original) && writingTermBoundary(source, i, i+len(term.Original)) {
					best = term
				}
			}
			if best.Original != "" {
				end := i + len(best.Original)
				findings = append(findings, writingFinding{i, end, best.Replacement})
				i = end
				continue
			}
			r, n := utf8.DecodeRuneInString(source[i:limit])
			prev, _ := utf8.DecodeLastRuneInString(source[start:i])
			next, _ := utf8.DecodeRuneInString(source[i+n : limit])
			if unicode.Is(unicode.Han, prev) && (unicode.Is(unicode.Han, next) || r == '!' || r == '?') {
				if idx := strings.IndexRune(",;:!?", r); idx >= 0 {
					findings = append(findings, writingFinding{i, i + n, string([]rune("，；：！？")[idx])})
				}
			}
			i += n
		}
	})
	if opts.QuoteStyle == "corner" || opts.QuoteStyle == "curly" {
		findings = append(findings, collectWritingQuoteFindings(source, allRuns, opts.QuoteStyle)...)
		sort.Slice(findings, func(i, j int) bool {
			if findings[i].start == findings[j].start {
				return findings[i].end < findings[j].end
			}
			return findings[i].start < findings[j].start
		})
	}
	return findings
}

func groupWritingRunsByParagraph(source string, runs []writingRun) [][]writingRun {
	if len(runs) == 0 {
		return nil
	}
	var groups [][]writingRun
	cur := []writingRun{runs[0]}
	for i := 1; i < len(runs); i++ {
		gap := source[runs[i-1].End:runs[i].Start]
		if strings.Contains(gap, "\n\n") || strings.Contains(gap, "\r\n\r\n") {
			groups = append(groups, cur)
			cur = []writingRun{runs[i]}
			continue
		}
		cur = append(cur, runs[i])
	}
	groups = append(groups, cur)
	return groups
}

func collectWritingQuoteFindings(source string, runs []writingRun, style string) []writingFinding {
	var findings []writingFinding
	for _, group := range groupWritingRunsByParagraph(source, runs) {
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
					findings = append(findings, writingFinding{
						start:       run.Start + oPos,
						end:         run.Start + oPos + osz,
						replacement: string(nr),
					})
				}
				oPos += osz
				nPos += nsz
			}
		}
	}
	return findings
}

func writingTermBoundary(source string, start, end int) bool {
	word := func(r rune) bool { return r == '_' || unicode.Is(unicode.Latin, r) || unicode.IsDigit(r) }
	first, _ := utf8.DecodeRuneInString(source[start:end])
	last, _ := utf8.DecodeLastRuneInString(source[start:end])
	prev, _ := utf8.DecodeLastRuneInString(source[:start])
	next, _ := utf8.DecodeRuneInString(source[end:])
	return !(word(first) && word(prev) || word(last) && word(next))
}

func runWritingProof(state *model, replace bool) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	cur := state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind || state.documentComposing(cur) || !state.pendingCompositionFocus().IsZero() || !state.flushCardDraft() {
		return result
	}
	state.syncDocumentGenerations()
	generation := state.documentGeneration(cur)
	proof := &state.writing.proof
	source := cur.Text()
	valid := proof.id == cur.ID && proof.source == source && proof.generation == generation
	if replace && (proof.id == 0 || cur.ReadOnly() || state.mode == readMode) {
		return result
	}
	if replace && !valid {
		clearStaleWritingProof(state)
		return result
	}
	terms, err := writingDictionary(state, false)
	if err != nil {
		state.message = err.Error()
		return result
	}
	findings := writingFindingsWithOptions(source, markdownsyntax.TypographyLintOptions{
		PanguSpacing: state.preferences.TypographyPanguSpace,
		QuoteStyle:   state.preferences.TypographyQuoteStyle,
		Terms:        writingTermsToTypography(terms),
	})
	if replace {
		for _, f := range findings {
			if f == proof.finding {
				if err := cur.EditRange(f.start, f.end, f.replacement); err != nil {
					state.message = err.Error()
					return result
				}
				state.resetDocumentView()
				*proof = writingProof{}
				return result
			}
		}
		clearStaleWritingProof(state)
		return result
	}
	if len(findings) == 0 {
		*proof = writingProof{}
		state.message = state.local("未发现术语或标点问题", "No terminology or punctuation issues found")
		return result
	}
	f := findings[0]
	if valid {
		for _, next := range findings {
			if next.start > proof.finding.start {
				f = next
				break
			}
		}
	}
	if state.mode == editMode || state.mode == splitMode {
		cur.Editor.SetSelection(text.Range{Start: cur.Editor.RuneIndex(f.start), End: cur.Editor.RuneIndex(f.end)})
		state.focusRequest = sourceID
	} else if !state.focusMarkdownSource(f.start, f.end, state.mode != readMode) {
		return result
	}
	*proof = writingProof{cur.ID, generation, source, f}
	state.message = fmt.Sprintf(state.local("校对建议：%s → %s", "Proofreading suggestion: %s → %s"), source[f.start:f.end], f.replacement)
	return result
}

func clearStaleWritingProof(state *model) {
	state.writing.proof = writingProof{}
	state.message = state.local("校对建议已失效，请重新定位", "This suggestion is out of date. Run proofreading again.")
}

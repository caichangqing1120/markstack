package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"markstack/internal/markdownedit"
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

const writingDictionaryName = "writing-terms.md"

func writingDictionary(state *model, edit bool) ([]writingTerm, error) {
	store, err := defaultPreferencesStore()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(store.Path), "writing")
	root, err := privatefile.OpenRoot(dir, edit)
	if !edit && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := privatefile.Read(root, writingDictionaryName, 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		if !edit {
			return nil, nil
		}
		data = []byte(state.local("# 术语词典\n\n# 每行填写：原词 => 推荐词\n# 示例：Github => GitHub\n", "# Terminology dictionary\n\n# Enter one rule per line: original => preferred\n# Example: Github => GitHub\n"))
		err = privatefile.WriteNew(root, writingDictionaryName, data)
	}
	if err != nil {
		return nil, err
	}
	if edit {
		if !state.openFile(filepath.Join(dir, writingDictionaryName)) {
			return nil, fmt.Errorf("%s", state.message)
		}
		return nil, nil
	}
	var result []writingTerm
	seen := make(map[string]bool)
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		a, b, ok := strings.Cut(line, "=>")
		a, b = strings.TrimSpace(a), strings.TrimSpace(b)
		if !ok || a == "" || b == "" || strings.ContainsAny(b, "\r\n") || seen[a] {
			return nil, fmt.Errorf(state.local("术语词典第 %d 行无效", "Invalid dictionary rule on line %d"), i+1)
		}
		seen[a] = true
		if a != b {
			result = append(result, writingTerm{a, b})
		}
	}
	return result, nil
}

func writingFindings(source string, terms []writingTerm) []writingFinding {
	var findings []writingFinding
	byInitial := make(map[byte][]writingTerm)
	for _, term := range terms {
		if term.original != "" {
			byInitial[term.original[0]] = append(byInitial[term.original[0]], term)
		}
	}
	forEachWritingRun(source, func(start, limit int) {
		for i := start; i < limit; {
			var best writingTerm
			for _, term := range byInitial[source[i]] {
				if len(term.original) > len(best.original) && strings.HasPrefix(source[i:limit], term.original) && writingTermBoundary(source, i, i+len(term.original)) {
					best = term
				}
			}
			if best.original != "" {
				end := i + len(best.original)
				findings = append(findings, writingFinding{i, end, best.replacement})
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
	return findings
}

// Only contiguous prose can be edited. Ranges always refer to the original
// UTF-8 bytes, even when inline markup is nested.
func forEachWritingRun(source string, visit func(start, end int)) {
	for _, block := range markdownedit.NewLocator([]byte(source)).Blocks {
		switch block.Kind {
		case markdownedit.Paragraph, markdownedit.Heading, markdownedit.Quote, markdownedit.ListItem:
		default:
			continue
		}
		if block.HasRawInlineHTML || block.Comment {
			continue
		}
		// Walk protected intervals once. Markup delimiters never become dictionary words.
		var skip []markdownedit.Span
		for _, in := range block.Inlines {
			switch in.Kind {
			case "code", "link", "image", "math", "autolink", "keyboard", "underline", "colorspan", "superscript", "subscript":
				skip = append(skip, in.Span)
			default:
				skip = append(skip, in.MarkerOpen, in.MarkerClose)
			}
		}
		sort.Slice(skip, func(i, j int) bool { return skip[i].Start < skip[j].Start })
		position := 0
		for i := block.Start; i < block.End; {
			for position < len(skip) && skip[position].End <= i {
				position++
			}
			limit := block.End
			if position < len(skip) {
				if skip[position].Start <= i {
					i = skip[position].End
					continue
				}
				limit = min(limit, skip[position].Start)
			}
			if limit > i {
				visit(i, limit)
			}
			i = limit
		}
	}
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
	if replace && (!valid || cur.ReadOnly() || state.mode == readMode) {
		return result
	}
	terms, err := writingDictionary(state, false)
	if err != nil {
		state.message = err.Error()
		return result
	}
	findings := writingFindings(source, terms)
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
		return result
	}
	if len(findings) == 0 {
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

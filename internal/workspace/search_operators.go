package workspace

import (
	"bytes"
	"context"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

type StructuredQuery struct {
	Tags     []string
	Paths    []string
	Titles   []string
	FreeText string
}

func (q StructuredQuery) HasFilters() bool {
	return len(q.Tags) > 0 || len(q.Paths) > 0 || len(q.Titles) > 0
}

// ParseStructuredQuery extracts tag:, path:, and title: operators from a non-regex query.
func ParseStructuredQuery(raw string) StructuredQuery {
	var q StructuredQuery
	var free []string
	for token := range strings.FieldsSeq(raw) {
		lower := strings.ToLower(token)
		switch {
		case strings.HasPrefix(lower, "tag:") && len(token) > 4:
			tag := strings.TrimPrefix(strings.Trim(token[4:], `"'`), "#")
			if tag != "" {
				q.Tags = append(q.Tags, strings.ToLower(tag))
			}
		case strings.HasPrefix(lower, "path:") && len(token) > 5:
			p := strings.Trim(filepath.ToSlash(token[5:]), `"'`)
			if p != "" {
				q.Paths = append(q.Paths, strings.ToLower(p))
			}
		case strings.HasPrefix(lower, "title:") && len(token) > 6:
			t := strings.Trim(token[6:], `"'`)
			if t != "" {
				q.Titles = append(q.Titles, strings.ToLower(t))
			}
		default:
			free = append(free, token)
		}
	}
	q.FreeText = strings.Join(free, " ")
	return q
}

func extractNoteMetadata(name string, content []byte) (docTitle string, allTags map[string]bool) {
	allTags = make(map[string]bool)
	docTitle = strings.TrimSuffix(name, filepath.Ext(name))
	text := string(content)

	// Parse YAML frontmatter title & tags if present.
	if strings.HasPrefix(text, "---\n") || strings.HasPrefix(text, "---\r\n") {
		rest := text[4:]
		if strings.HasPrefix(text, "---\r\n") {
			rest = text[5:]
		}
		if end := strings.Index(rest, "\n---"); end >= 0 {
			fm := rest[:end]
			for line := range strings.SplitSeq(fm, "\n") {
				trimmed := strings.TrimSpace(line)
				colon := strings.IndexByte(trimmed, ':')
				if colon <= 0 {
					continue
				}
				k := strings.ToLower(strings.TrimSpace(trimmed[:colon]))
				v := strings.TrimSpace(trimmed[colon+1:])
				if k == "title" {
					if clean := strings.Trim(v, `"'`); clean != "" {
						docTitle = clean
					}
				} else if k == "tags" || k == "tag" {
					v = strings.Trim(v, "[]")
					for part := range strings.FieldsFuncSeq(v, func(r rune) bool { return r == ',' || r == ' ' }) {
						t := strings.ToLower(strings.TrimPrefix(strings.Trim(part, `"'`), "#"))
						if t != "" {
							allTags[t] = true
						}
					}
				}
			}
		}
	}

	// Scan inline #tags and first ATX H1 heading.
	foundH1 := false
	inFence := false
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if !foundH1 && strings.HasPrefix(trimmed, "# ") {
			h1 := strings.TrimSpace(trimmed[2:])
			if h1 != "" {
				docTitle = h1
				foundH1 = true
			}
		}
		for i := 0; i < len(trimmed); i++ {
			if trimmed[i] != '#' {
				continue
			}
			if i > 0 && trimmed[i-1] != ' ' && trimmed[i-1] != '\t' && trimmed[i-1] != '(' && trimmed[i-1] != '[' {
				continue
			}
			j := i + 1
			for j < len(trimmed) {
				c := trimmed[j]
				if c == ' ' || c == '\t' || c == ',' || c == '.' || c == ')' || c == ']' || c == '#' || c == '\r' {
					break
				}
				j++
			}
			if j > i+1 {
				tag := strings.ToLower(trimmed[i+1 : j])
				allTags[tag] = true
				i = j - 1
			}
		}
	}
	return docTitle, allTags
}

func MatchesMetadataFilters(relative, name string, content []byte, q StructuredQuery) bool {
	if !q.HasFilters() {
		return true
	}
	slashRel := strings.ToLower(filepath.ToSlash(relative))
	for _, wantPath := range q.Paths {
		if !strings.Contains(slashRel, wantPath) {
			return false
		}
	}
	if len(q.Titles) == 0 && len(q.Tags) == 0 {
		return true
	}
	docTitle, tags := extractNoteMetadata(name, content)
	lowerName := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	lowerTitle := strings.ToLower(docTitle)
	for _, wantTitle := range q.Titles {
		if !strings.Contains(lowerTitle, wantTitle) && !strings.Contains(lowerName, wantTitle) {
			return false
		}
	}
	for _, wantTag := range q.Tags {
		matched := tags[wantTag]
		if !matched {
			for have := range tags {
				if strings.HasPrefix(have, wantTag+"/") {
					matched = true
					break
				}
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func firstNonEmptyPreview(content []byte) string {
	text := string(content)
	if strings.HasPrefix(text, "---\n") || strings.HasPrefix(text, "---\r\n") {
		if idx := strings.Index(text[4:], "\n---"); idx >= 0 {
			rest := text[4+idx+4:]
			if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
				text = rest[nl+1:]
			}
		}
	}
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			if len(trimmed) > 120 {
				return trimmed[:120]
			}
			return trimmed
		}
	}
	return ""
}

// NoteSnippet represents a BM25-ranked workspace note excerpt for AI retrieval and citations.
type NoteSnippet struct {
	Path     string
	Relative string
	Title    string
	Heading  string
	Snippet  string
	Score    float64
}

func tokenizeBM25(text string) []string {
	var tokens []string
	var word strings.Builder
	var prevCJK rune
	flushWord := func() {
		if word.Len() >= 2 {
			w := word.String()
			if !bm25StopWord(w) {
				tokens = append(tokens, w)
			}
		}
		word.Reset()
	}
	for _, r := range strings.ToLower(text) {
		switch {
		case r >= 0x4e00 && r <= 0x9fff:
			flushWord()
			tokens = append(tokens, string(r))
			if prevCJK != 0 {
				tokens = append(tokens, string([]rune{prevCJK, r}))
			}
			prevCJK = r
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			prevCJK = 0
			word.WriteRune(r)
		default:
			prevCJK = 0
			flushWord()
		}
	}
	flushWord()
	return tokens
}

func bm25StopWord(w string) bool {
	switch w {
	case "the", "and", "for", "with", "that", "this", "from", "are", "was", "what", "how", "why", "can", "you":
		return true
	}
	return false
}

// RetrieveRelevantNotes ranks Markdown notes in root against query using BM25 with title/tag boosting.
func RetrieveRelevantNotes(ctx context.Context, root, query, excludeAbsPath string, topK int) ([]NoteSnippet, error) {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(query) == "" || topK <= 0 {
		return nil, nil
	}
	qTokens := tokenizeBM25(query)
	if len(qTokens) == 0 {
		return nil, nil
	}
	uniqueQ := make([]string, 0, len(qTokens))
	seenQ := make(map[string]bool, len(qTokens))
	for _, tok := range qTokens {
		if !seenQ[tok] {
			seenQ[tok] = true
			uniqueQ = append(uniqueQ, tok)
		}
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	absRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, err
	}
	rootHandle, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, err
	}
	defer rootHandle.Close()

	type indexedDoc struct {
		absPath  string
		relSlash string
		title    string
		raw      string
		tf       map[string]float64
		docLen   float64
	}
	var docs []indexedDoc
	df := make(map[string]int, len(uniqueQ))
	var totalLen float64

	_ = fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil || len(docs) >= 1000 {
			return fs.SkipAll
		}
		if walkErr != nil || rel == "." {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(name, ".") || excludedSearchDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() || !IsMarkdown(name) {
			return nil
		}
		fullPath := filepath.Join(absRoot, filepath.FromSlash(rel))
		if excludeAbsPath != "" && fullPath == excludeAbsPath {
			return nil
		}
		info, statErr := rootHandle.Lstat(rel)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 512<<10 {
			return nil
		}
		rawBytes, readErr := rootHandle.ReadFile(rel)
		if readErr != nil || bytes.IndexByte(rawBytes, 0) >= 0 {
			return nil
		}
		cleanBytes := bytes.TrimPrefix(rawBytes, utf8BOM)
		title, tags := extractNoteMetadata(name, cleanBytes)
		bodyToks := tokenizeBM25(string(cleanBytes))
		titleToks := tokenizeBM25(title + " " + strings.TrimSuffix(name, filepath.Ext(name)))
		tf := make(map[string]float64, 64)
		for _, t := range bodyToks {
			if seenQ[t] {
				tf[t] += 1.0
			}
		}
		for _, t := range titleToks {
			if seenQ[t] {
				tf[t] += 3.0
			}
		}
		for tag := range tags {
			for _, t := range tokenizeBM25(tag) {
				if seenQ[t] {
					tf[t] += 2.5
				}
			}
		}
		if len(tf) == 0 {
			return nil
		}
		for term := range tf {
			df[term]++
		}
		dLen := float64(max(1, len(bodyToks)))
		totalLen += dLen
		docs = append(docs, indexedDoc{
			absPath:  fullPath,
			relSlash: filepath.ToSlash(rel),
			title:    title,
			raw:      string(cleanBytes),
			tf:       tf,
			docLen:   dLen,
		})
		return nil
	})

	if len(docs) == 0 {
		return nil, nil
	}
	avgLen := max(1.0, totalLen/float64(len(docs)))
	const k1, b = 1.5, 0.75
	N := float64(len(docs) + 1)

	var ranked []NoteSnippet
	for _, d := range docs {
		var score float64
		matchedDistinct := 0
		for _, term := range uniqueQ {
			freq := d.tf[term]
			if freq <= 0 {
				continue
			}
			matchedDistinct++
			n := float64(df[term])
			idf := math.Log(1.0 + (N-n+0.5)/(n+0.5))
			norm := freq * (k1 + 1.0) / (freq + k1*(1.0-b+b*(d.docLen/avgLen)))
			score += idf * norm
		}
		if score <= 0 || (len(uniqueQ) >= 3 && matchedDistinct < 2 && score < 1.2) {
			continue
		}
		heading, snippet := bestSectionExcerpt(d.raw, seenQ, 900)
		ranked = append(ranked, NoteSnippet{
			Path:     d.absPath,
			Relative: d.relSlash,
			Title:    d.title,
			Heading:  heading,
			Snippet:  snippet,
			Score:    score,
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Score != ranked[j].Score {
			return ranked[i].Score > ranked[j].Score
		}
		return ranked[i].Relative < ranked[j].Relative
	})
	if len(ranked) > topK {
		ranked = ranked[:topK]
	}
	return ranked, nil
}

func bestSectionExcerpt(raw string, querySet map[string]bool, maxBytes int) (string, string) {
	type sec struct {
		heading string
		body    string
		hits    int
	}
	var sections []sec
	curHeading := ""
	var curBuf strings.Builder
	flush := func() {
		body := strings.TrimSpace(curBuf.String())
		if body != "" {
			hits := 0
			for _, tok := range tokenizeBM25(curHeading + " " + body) {
				if querySet[tok] {
					hits++
				}
			}
			sections = append(sections, sec{heading: curHeading, body: body, hits: hits})
		}
		curBuf.Reset()
	}
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			hashes := 0
			for hashes < len(trimmed) && trimmed[hashes] == '#' {
				hashes++
			}
			if hashes <= 6 && hashes < len(trimmed) && trimmed[hashes] == ' ' {
				flush()
				curHeading = strings.TrimSpace(trimmed[hashes+1:])
				curBuf.WriteString(line)
				curBuf.WriteByte('\n')
				continue
			}
		}
		curBuf.WriteString(line)
		curBuf.WriteByte('\n')
	}
	flush()
	if len(sections) == 0 {
		return "", boundedSnippetUTF8(strings.TrimSpace(raw), maxBytes)
	}
	best := sections[0]
	for _, s := range sections[1:] {
		if s.hits > best.hits {
			best = s
		}
	}
	return best.heading, boundedSnippetUTF8(best.body, maxBytes)
}

func boundedSnippetUTF8(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && (s[limit]&0xc0) == 0x80 {
		limit--
	}
	return s[:limit] + "…"
}

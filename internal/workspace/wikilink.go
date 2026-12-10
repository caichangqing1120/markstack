package workspace

import (
	"path/filepath"
	"sort"
	"strings"
)

// WikilinkCandidate represents one item in the `[[` link autocomplete menu.
type WikilinkCandidate struct {
	RelPath   string
	Heading   string
	Display   string
	CreateNew bool
}

// ByteOffsetOfRune converts a zero-based rune index into a valid UTF-8 byte offset within value.
func ByteOffsetOfRune(value string, runeIndex int) int {
	if runeIndex <= 0 {
		return 0
	}
	for offset := range value {
		if runeIndex == 0 {
			return offset
		}
		runeIndex--
	}
	return len(value)
}

// ParseWikilinkTrigger checks whether an unclosed `[[query` sits directly before runeCaret.
func ParseWikilinkTrigger(line string, runeCaret int) (query string, startByte, caretByte int, ok bool) {
	caretByte = ByteOffsetOfRune(line, runeCaret)
	before := line[:caretByte]
	idx := strings.LastIndex(before, "[[")
	if idx < 0 || strings.ContainsAny(before[idx+2:], "]\n\r") {
		return "", 0, caretByte, false
	}
	return before[idx+2:], idx, caretByte, true
}

// ExtractHeadings parses ATX Markdown headings while ignoring frontmatter and fenced code blocks.
func ExtractHeadings(markdown string) []string {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	var headings []string
	var fence byte
	fenceLen := 0
	startIdx := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			t := strings.TrimSpace(lines[i])
			if t == "---" || t == "..." {
				startIdx = i + 1
				break
			}
		}
	}
	for i := startIdx; i < len(lines); i++ {
		trimmed := strings.TrimLeft(lines[i], " \t")
		if len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			ch := trimmed[0]
			run := 0
			for run < len(trimmed) && trimmed[run] == ch {
				run++
			}
			if fence == 0 && run >= 3 {
				fence, fenceLen = ch, run
				continue
			}
			if fence == ch && run >= fenceLen && strings.TrimSpace(trimmed[run:]) == "" {
				fence, fenceLen = 0, 0
				continue
			}
		}
		if fence != 0 || !strings.HasPrefix(trimmed, "#") {
			continue
		}
		hashes := 0
		for hashes < len(trimmed) && trimmed[hashes] == '#' {
			hashes++
		}
		if hashes < 1 || hashes > 6 || hashes >= len(trimmed) || (trimmed[hashes] != ' ' && trimmed[hashes] != '\t') {
			continue
		}
		text := strings.TrimSpace(trimmed[hashes+1:])
		text = strings.TrimSpace(strings.TrimRight(text, "#"))
		if text != "" {
			headings = append(headings, text)
		}
	}
	return headings
}

// MatchWikilinkCandidates filters relative Markdown paths with fuzzy scoring, optional
// `note#heading` anchor completion, and a create-note fallback when query yields zero files.
func MatchWikilinkCandidates(relPaths []string, query string, readFile func(relPath string) ([]byte, error), limit int) []WikilinkCandidate {
	if limit <= 0 {
		limit = 12
	}
	trimmed := strings.TrimSpace(query)
	if noteQuery, headingQuery, hasHash := strings.Cut(trimmed, "#"); hasHash {
		noteQuery = strings.TrimSpace(noteQuery)
		headQ := strings.ToLower(strings.TrimSpace(headingQuery))
		var noteMatches []scoredPath
		for _, rel := range relPaths {
			score := wikiScore(noteQuery, rel)
			if noteQuery == "" || score >= 0 {
				noteMatches = append(noteMatches, scoredPath{rel: rel, score: score})
			}
		}
		sort.SliceStable(noteMatches, func(i, j int) bool {
			if noteMatches[i].score != noteMatches[j].score {
				return noteMatches[i].score > noteMatches[j].score
			}
			return noteMatches[i].rel < noteMatches[j].rel
		})
		if len(noteMatches) > 4 {
			noteMatches = noteMatches[:4]
		}
		var out []WikilinkCandidate
		for _, nm := range noteMatches {
			if readFile == nil {
				continue
			}
			raw, err := readFile(nm.rel)
			if err != nil {
				continue
			}
			decoded, err := DecodeText(raw)
			if err != nil {
				continue
			}
			for _, heading := range ExtractHeadings(decoded.Text) {
				if headQ != "" && wikiScore(headQ, heading) < 0 {
					continue
				}
				out = append(out, WikilinkCandidate{
					RelPath: nm.rel,
					Heading: heading,
					Display: nm.rel + "#" + heading,
				})
				if len(out) >= limit {
					return out
				}
			}
		}
		return out
	}

	var scored []scoredPath
	for _, rel := range relPaths {
		score := wikiScore(trimmed, rel)
		if trimmed == "" || score >= 0 {
			scored = append(scored, scoredPath{rel: rel, score: score})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].rel < scored[j].rel
	})
	if len(scored) > limit {
		scored = scored[:limit]
	}
	out := make([]WikilinkCandidate, 0, len(scored))
	for _, s := range scored {
		out = append(out, WikilinkCandidate{
			RelPath: s.rel,
			Display: s.rel,
		})
	}
	if len(out) == 0 && trimmed != "" {
		slug := trimmed
		if filepath.Ext(slug) == "" {
			slug += ".md"
		}
		out = append(out, WikilinkCandidate{
			RelPath:   filepath.ToSlash(slug),
			Display:   filepath.ToSlash(slug),
			CreateNew: true,
		})
	}
	return out
}

// HeadingAnchor converts a heading string into a GitHub/Markdown compatible anchor fragment.
func HeadingAnchor(heading string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(heading)) {
		switch {
		case r == ' ' || r == '\t' || r == '-':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r > 127:
			b.WriteRune(r)
			prevDash = false
		}
	}
	return strings.TrimRight(b.String(), "-")
}

type scoredPath struct {
	rel   string
	score int
}

func wikiScore(query, candidate string) int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 0
	}
	c := strings.ToLower(candidate)
	if c == q {
		return 1000
	}
	if strings.HasPrefix(filepath.Base(c), q) {
		return 500
	}
	if idx := strings.Index(c, q); idx >= 0 {
		return 300 - idx
	}
	// Subsequence match
	qi, run := 0, 0
	qr := []rune(q)
	for _, cr := range c {
		if qi < len(qr) && cr == qr[qi] {
			qi++
			run++
		}
	}
	if qi == len(qr) {
		return 100 + run*2 - len([]rune(c))
	}
	return -1
}

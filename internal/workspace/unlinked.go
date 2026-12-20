package workspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/markdownsyntax"
)

// UnlinkedMention locates one plain-text occurrence of a target note's title or filename stem
// in another Markdown file outside links, wikilinks, code, and frontmatter.
type UnlinkedMention struct {
	Relative    string
	Line        int
	Start       int
	End         int
	Context     string
	Matched     string
	Fingerprint [sha256.Size]byte
}

// UnlinkedMentions scans workspace Markdown files for plain-text mentions of target
// that are not yet linked to target.
func UnlinkedMentions(ctx context.Context, root, target string) ([]UnlinkedMention, bool, error) {
	if daemon := PeekVaultDaemon(root); daemon != nil {
		if snap := daemon.Snapshot(); snap != nil && snap.Ready && !snap.ScanIncomplete {
			return snap.UnlinkedMentions(ctx, root, target, "", "")
		}
	}
	return unlinkedMentionsCold(ctx, root, target)
}

func unlinkedMentionsCold(ctx context.Context, root, target string) ([]UnlinkedMention, bool, error) {
	relative, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(relative) || !IsMarkdown(relative) {
		return nil, false, ErrOutsideWorkspace
	}
	relative = filepath.ToSlash(relative)
	snapshot, err := LoadWorkspaceMarkdown(root, filepath.FromSlash(relative))
	if err != nil {
		return nil, false, err
	}
	terms := mentionCandidateTerms(relative, snapshot.Text)
	if len(terms) == 0 {
		return nil, false, nil
	}

	var mentions []UnlinkedMention
	incomplete, err := ScanReferenceFiles(ctx, root, false, func(file ReferenceFile) error {
		if !IsMarkdown(file.Relative) || sameReferencePath(root, relative, file.Relative) {
			return nil
		}
		src := string(file.Text)
		fp := sha256.Sum256(file.Source)
		for _, match := range findProseMentions(src, terms) {
			if len(mentions) >= referenceResultLimit {
				return errReferenceLimit
			}
			match.Relative = file.Relative
			match.Fingerprint = fp
			mentions = append(mentions, match)
		}
		return nil
	})
	return mentions, incomplete, err
}

// ConvertMentionToLink atomically replaces an unlinked plain-text mention with a relative Markdown link,
// verifying the file's SHA-256 fingerprint and matched slice before writing.
func ConvertMentionToLink(root, targetPath string, mention UnlinkedMention) (Snapshot, error) {
	targetRel, err := filepath.Rel(root, targetPath)
	if err != nil || !filepath.IsLocal(targetRel) || !IsMarkdown(targetRel) {
		return Snapshot{}, ErrOutsideWorkspace
	}
	snapshot, err := LoadWorkspaceMarkdown(root, filepath.FromSlash(mention.Relative))
	if err != nil {
		return Snapshot{}, err
	}
	if sha256.Sum256(snapshot.Bytes) != mention.Fingerprint {
		return Snapshot{}, errors.New("mention target changed externally")
	}
	if mention.Start < 0 || mention.End > len(snapshot.Text) || mention.Start >= mention.End || snapshot.Text[mention.Start:mention.End] != mention.Matched {
		return Snapshot{}, errors.New("mention offset changed")
	}
	relLink, err := filepath.Rel(filepath.Dir(filepath.FromSlash(mention.Relative)), targetRel)
	if err != nil {
		return Snapshot{}, err
	}
	linkTarget := filepath.ToSlash(relLink)
	replacement := "[" + mention.Matched + "](" + linkTarget + ")"
	updated, err := snapshot.EncodePatches([]TextPatch{{mention.Start, mention.End, replacement}})
	if err != nil {
		return Snapshot{}, err
	}
	return Write(snapshot, updated)
}

func mentionCandidateTerms(relative, targetText string) []string {
	stem := strings.TrimSuffix(filepath.Base(relative), filepath.Ext(relative))
	candidates := make([]string, 0, 2)
	seen := make(map[string]struct{})
	add := func(s string) {
		s = strings.TrimSpace(s)
		if utf8.RuneCountInString(s) < 2 {
			return
		}
		key := strings.ToLower(s)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		candidates = append(candidates, s)
	}
	add(stem)
	// Also extract first H1 heading if distinct.
	inFM := false
	lineIdx := 0
	for raw := range strings.SplitSeq(strings.TrimPrefix(targetText, "\ufeff"), "\n") {
		idx := lineIdx
		lineIdx++
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if idx == 0 && line == "---" {
			inFM = true
			continue
		}
		if inFM {
			if line == "---" {
				inFM = false
			}
			continue
		}
		if strings.HasPrefix(line, "# ") {
			add(strings.TrimSpace(strings.TrimPrefix(line, "# ")))
			break
		}
		if line != "" {
			break
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return len(candidates[i]) > len(candidates[j])
	})
	return candidates
}

func findProseMentions(source string, terms []string) []UnlinkedMention {
	if len(terms) == 0 || source == "" {
		return nil
	}
	lowerTerms := make([]string, len(terms))
	any := false
	for i, term := range terms {
		lowerTerms[i] = strings.ToLower(term)
		if !any && foldContains(source, lowerTerms[i]) {
			any = true
		}
	}
	if !any {
		return nil
	}
	bodyStart := 0
	lineNum := 1
	if fm, ok := markdownsyntax.Metadata(source); ok {
		lineNum += strings.Count(source[:fm.End], "\n")
		bodyStart = fm.End
	}
	var out []UnlinkedMention
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	offset := bodyStart
	for offset <= len(source) {
		nl := strings.IndexByte(source[offset:], '\n')
		var rawLine string
		nextOffset := len(source) + 1
		if nl >= 0 {
			rawLine = source[offset : offset+nl]
			nextOffset = offset + nl + 1
		} else {
			rawLine = source[offset:]
		}
		line := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimLeft(line, " \t")

		if !inFence {
			if ch, n, ok := tagFenceOpen(trimmed); ok {
				inFence, fenceChar, fenceLen = true, ch, n
				offset = nextOffset
				lineNum++
				continue
			}
		} else {
			if tagFenceClose(trimmed, fenceChar, fenceLen) {
				inFence = false
			}
			offset = nextOffset
			lineNum++
			continue
		}

		// Skip markdown headings & footnote definitions to keep prose conversion high-signal.
		if !strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "[^") {
			hasTerm := false
			for _, lowerTerm := range lowerTerms {
				if foldContains(line, lowerTerm) {
					hasTerm = true
					break
				}
			}
			if hasTerm {
				lowerLine := strings.ToLower(line)
				var excluded [][2]int
				excludedInit := false
				for _, lowerTerm := range lowerTerms {
					if lowerTerm == "" {
						continue
					}
					if !excludedInit {
						if !strings.Contains(lowerLine, lowerTerm) {
							continue
						}
						excluded = lineExcludedSpans(line)
						excludedInit = true
					}
					pos := 0
					for pos < len(lowerLine) {
						idx := strings.Index(lowerLine[pos:], lowerTerm)
						if idx < 0 {
							break
						}
						start := pos + idx
						end := start + len(lowerTerm)
						pos = end
						if end > len(line) || spanOverlaps(start, end, excluded) {
							continue
						}
						if !mentionBoundaryOK(line, start, end) {
							continue
						}
						out = append(out, UnlinkedMention{
							Line:    lineNum,
							Start:   offset + start,
							End:     offset + end,
							Context: trimmed,
							Matched: line[start:end],
						})
						excluded = append(excluded, [2]int{start, end})
					}
				}
			}
		}
		offset = nextOffset
		lineNum++
	}
	return out
}

func foldContains(source, lowerTerm string) bool {
	if lowerTerm == "" || len(lowerTerm) > len(source) {
		return false
	}
	if isASCIIString(lowerTerm) {
		first := lowerTerm[0]
		limit := len(source) - len(lowerTerm)
		for i := 0; i <= limit; i++ {
			if c := source[i]; c != first && asciiLowerByte(c) != first {
				continue
			}
			j := 1
			for ; j < len(lowerTerm); j++ {
				if asciiLowerByte(source[i+j]) != lowerTerm[j] {
					break
				}
			}
			if j == len(lowerTerm) {
				return true
			}
		}
		return false
	}
	if strings.Contains(source, lowerTerm) {
		return true
	}
	if !termHasCaseFold(lowerTerm) {
		return false
	}
	return strings.Contains(strings.ToLower(source), lowerTerm)
}

func asciiLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func termHasCaseFold(lowerTerm string) bool {
	for _, r := range lowerTerm {
		if unicode.SimpleFold(r) != r {
			return true
		}
	}
	return false
}

func lineExcludedSpans(line string) [][2]int {
	var spans [][2]int
	// Inline code backticks
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		ticks := 0
		for i+ticks < len(line) && line[i+ticks] == '`' {
			ticks++
		}
		closeIdx := strings.Index(line[i+ticks:], strings.Repeat("`", ticks))
		if closeIdx >= 0 {
			end := i + ticks + closeIdx + ticks
			spans = append(spans, [2]int{i, end})
			i = end
		} else {
			i += ticks
		}
	}
	// Markdown links [...] (...) and wikilinks [[...]]
	for i := 0; i < len(line); i++ {
		if line[i] == '[' && i+1 < len(line) && line[i+1] == '[' {
			if closeIdx := strings.Index(line[i+2:], "]]"); closeIdx >= 0 {
				spans = append(spans, [2]int{i, i + 2 + closeIdx + 2})
			}
			continue
		}
		if line[i] == '[' {
			if closeBracket := strings.IndexByte(line[i+1:], ']'); closeBracket >= 0 {
				afterBracket := i + 1 + closeBracket + 1
				if afterBracket < len(line) && line[afterBracket] == '(' {
					if closeParen := strings.IndexByte(line[afterBracket+1:], ')'); closeParen >= 0 {
						spans = append(spans, [2]int{i, afterBracket + 1 + closeParen + 1})
					}
				}
			}
		}
	}
	return spans
}

func spanOverlaps(start, end int, spans [][2]int) bool {
	for _, s := range spans {
		if start < s[1] && s[0] < end {
			return true
		}
	}
	return false
}

func mentionBoundaryOK(line string, start, end int) bool {
	first, _ := utf8.DecodeRuneInString(line[start:end])
	last, _ := utf8.DecodeLastRuneInString(line[start:end])
	if isASCIIWordRune(first) && start > 0 {
		prev, _ := utf8.DecodeLastRuneInString(line[:start])
		if isASCIIWordRune(prev) {
			return false
		}
	}
	if isASCIIWordRune(last) && end < len(line) {
		next, _ := utf8.DecodeRuneInString(line[end:])
		if isASCIIWordRune(next) {
			return false
		}
	}
	return true
}

func isASCIIWordRune(r rune) bool {
	return r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
}

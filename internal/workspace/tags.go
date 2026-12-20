package workspace

import (
	"context"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/markdownsyntax"
)

// TagSummary aggregates a single workspace tag and the relative paths of notes carrying it.
type TagSummary struct {
	Name  string
	Files []string
}

// ScanTags collects YAML frontmatter tags and inline #tag tokens across workspace Markdown files,
// skipping fenced code blocks, inline code, URLs, and hexadecimal color literals.
func ScanTags(ctx context.Context, root string) ([]TagSummary, bool, error) {
	if daemon := PeekVaultDaemon(root); daemon != nil {
		if snap := daemon.Snapshot(); snap != nil && snap.Ready && !snap.ScanIncomplete {
			return snap.ScanTags(ctx)
		}
	}
	return scanTagsCold(ctx, root)
}

func scanTagsCold(ctx context.Context, root string) ([]TagSummary, bool, error) {
	byLower := make(map[string]*TagSummary)
	incomplete, err := ScanReferenceFiles(ctx, root, false, func(file ReferenceFile) error {
		if !IsMarkdown(file.Relative) {
			return nil
		}
		raw := file.Text
		tags := extractMarkdownTags(string(raw))
		for _, tag := range tags {
			key := strings.ToLower(tag)
			entry, exists := byLower[key]
			if !exists {
				entry = &TagSummary{Name: tag}
				byLower[key] = entry
			}
			entry.Files = append(entry.Files, file.Relative)
		}
		return nil
	})
	if err != nil {
		return nil, incomplete, err
	}
	summaries := make([]TagSummary, 0, len(byLower))
	for _, entry := range byLower {
		sort.Strings(entry.Files)
		summaries = append(summaries, *entry)
	}
	sort.Slice(summaries, func(i, j int) bool {
		if len(summaries[i].Files) != len(summaries[j].Files) {
			return len(summaries[i].Files) > len(summaries[j].Files)
		}
		return strings.ToLower(summaries[i].Name) < strings.ToLower(summaries[j].Name)
	})
	return summaries, incomplete, nil
}

func extractMarkdownTags(source string) []string {
	seen := make(map[string]struct{})
	var result []string
	addTag := func(raw string) {
		tag := strings.TrimSpace(raw)
		tag = strings.Trim(tag, `"'`)
		tag = strings.TrimPrefix(tag, "#")
		if !validTagName(tag) {
			return
		}
		key := strings.ToLower(tag)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		result = append(result, tag)
	}

	bodyStart := 0
	if fm, ok := markdownsyntax.Metadata(source); ok {
		bodyStart = fm.End
		extractFrontmatterTags(source[fm.BodyStart:fm.BodyEnd], addTag)
	}

	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	for rawLine := range strings.SplitSeq(source[bodyStart:], "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimLeft(line, " \t")
		if !inFence {
			if ch, n, ok := tagFenceOpen(trimmed); ok {
				inFence, fenceChar, fenceLen = true, ch, n
				continue
			}
		} else {
			if tagFenceClose(trimmed, fenceChar, fenceLen) {
				inFence = false
			}
			continue
		}
		extractInlineLineTags(line, addTag)
	}
	return result
}

func extractFrontmatterTags(body string, add func(string)) {
	inTagsList := false
	for rawLine := range strings.SplitSeq(body, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == 0 {
			inTagsList = false
			key, val, ok := strings.Cut(trimmed, ":")
			if !ok {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(key))
			if k != "tags" && k != "tag" {
				continue
			}
			val = strings.TrimSpace(val)
			if val == "" {
				inTagsList = true
				continue
			}
			if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
				val = val[1 : len(val)-1]
			}
			for item := range strings.SplitSeq(val, ",") {
				add(item)
			}
			continue
		}
		if inTagsList && strings.HasPrefix(trimmed, "- ") {
			add(strings.TrimPrefix(trimmed, "- "))
		}
	}
}

func extractInlineLineTags(line string, add func(string)) {
	inCode := false
	codeTicks := 0
	for i := 0; i < len(line); {
		if line[i] == '`' {
			ticks := 0
			for i+ticks < len(line) && line[i+ticks] == '`' {
				ticks++
			}
			if !inCode {
				inCode, codeTicks = true, ticks
			} else if ticks == codeTicks {
				inCode, codeTicks = false, 0
			}
			i += ticks
			continue
		}
		if inCode {
			i++
			continue
		}
		if line[i] != '#' {
			i++
			continue
		}
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(line[:i])
			if isTagChar(prev) || prev == '&' || prev == '/' || prev == '\\' {
				i++
				continue
			}
		}
		end := i + 1
		for end < len(line) {
			r, size := utf8.DecodeRuneInString(line[end:])
			if !isTagChar(r) {
				break
			}
			end += size
		}
		if end > i+1 {
			candidate := line[i+1 : end]
			add(candidate)
		}
		i = end
	}
}

func validTagName(tag string) bool {
	if len(tag) == 0 || len(tag) > 64 {
		return false
	}
	if isHexColorLiteral(tag) {
		return false
	}
	hasAlpha := false
	for _, r := range tag {
		if !isTagChar(r) {
			return false
		}
		if unicode.IsLetter(r) {
			hasAlpha = true
		}
	}
	return hasAlpha
}

func isTagChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '/'
}

func isHexColorLiteral(s string) bool {
	switch len(s) {
	case 3, 4, 6, 8:
	default:
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func tagFenceOpen(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, false
	}
	ch := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 || (ch == '`' && strings.ContainsRune(trimmed[n:], '`')) {
		return 0, 0, false
	}
	return ch, n, true
}

func tagFenceClose(trimmed string, ch byte, minLen int) bool {
	if len(trimmed) < minLen || trimmed[0] != ch {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	return n >= minLen && strings.TrimSpace(trimmed[n:]) == ""
}

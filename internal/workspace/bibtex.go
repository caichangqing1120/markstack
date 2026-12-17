package workspace

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// BibEntry represents a parsed BibTeX reference entry from a workspace .bib file.
type BibEntry struct {
	Key     string `json:"key"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Author  string `json:"author"`
	Year    string `json:"year"`
	Venue   string `json:"venue,omitempty"`
	URL     string `json:"url,omitempty"`
	FileRel string `json:"fileRel,omitempty"`
}

// LoadWorkspaceBibTeX scans root for *.bib files and returns sorted BibEntry items.
func LoadWorkspaceBibTeX(root string) ([]BibEntry, error) {
	if strings.TrimSpace(root) == "" {
		return nil, os.ErrNotExist
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	rootHandle, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, err
	}
	defer rootHandle.Close()

	const (
		maxBibTeXWalkEntries = 50_000
		maxBibTeXFiles       = 256
		maxBibTeXEntries     = 20_000
	)
	var all []BibEntry
	seen := make(map[string]bool)
	walked := 0
	filesRead := 0

	_ = fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || rel == "." {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(name, ".") || ShouldSkipDir(name) {
				return filepath.SkipDir
			}
			walked++
			if walked > maxBibTeXWalkEntries {
				return fs.SkipAll
			}
			return nil
		}
		walked++
		if walked > maxBibTeXWalkEntries || filesRead >= maxBibTeXFiles || len(all) >= maxBibTeXEntries {
			return fs.SkipAll
		}
		if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() || strings.ToLower(filepath.Ext(name)) != ".bib" {
			return nil
		}
		info, statErr := rootHandle.Lstat(rel)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
			return nil
		}
		raw, readErr := rootHandle.ReadFile(rel)
		if readErr != nil {
			return nil
		}
		filesRead++
		relSlash := filepath.ToSlash(rel)
		for _, item := range ParseBibTeX(raw) {
			if len(all) >= maxBibTeXEntries {
				return fs.SkipAll
			}
			if !seen[item.Key] {
				seen[item.Key] = true
				item.FileRel = relSlash
				all = append(all, item)
			}
		}
		return nil
	})

	slices.SortFunc(all, func(a, b BibEntry) int {
		return strings.Compare(strings.ToLower(a.Key), strings.ToLower(b.Key))
	})
	return all, nil
}

// ParseBibTeX parses standard @article{key, field={value}, ...} entries.
func ParseBibTeX(raw []byte) []BibEntry {
	decoded, err := DecodeText(raw)
	if err != nil {
		return nil
	}
	src := decoded.Text
	var out []BibEntry
	i := 0
	for i < len(src) {
		at := strings.IndexByte(src[i:], '@')
		if at < 0 {
			break
		}
		i += at + 1
		brace := strings.IndexByte(src[i:], '{')
		if brace < 0 {
			break
		}
		entryType := strings.ToLower(strings.TrimSpace(src[i : i+brace]))
		i += brace + 1
		if entryType == "comment" || entryType == "preamble" || entryType == "string" {
			depth := 1
			for i < len(src) && depth > 0 {
				switch src[i] {
				case '{':
					depth++
				case '}':
					depth--
				}
				i++
			}
			continue
		}
		// Extract citation key up to ','
		comma := strings.IndexByte(src[i:], ',')
		if comma < 0 {
			break
		}
		citeKey := strings.TrimSpace(src[i : i+comma])
		bodyStart := i + comma + 1
		depth := 1
		j := bodyStart
		for j < len(src) && depth > 0 {
			switch src[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
			j++
		}
		if depth != 0 || citeKey == "" {
			break
		}
		body := src[bodyStart : j-1]
		i = j

		fields := parseBibFields(body)
		venue := fields["journal"]
		if venue == "" {
			venue = fields["booktitle"]
		}
		if venue == "" {
			venue = fields["publisher"]
		}
		link := fields["url"]
		if link == "" && fields["doi"] != "" {
			link = "https://doi.org/" + strings.TrimPrefix(fields["doi"], "https://doi.org/")
		}
		out = append(out, BibEntry{
			Key:    citeKey,
			Type:   entryType,
			Title:  cleanBibText(fields["title"]),
			Author: cleanBibAuthor(fields["author"]),
			Year:   cleanBibText(fields["year"]),
			Venue:  cleanBibText(venue),
			URL:    strings.TrimSpace(link),
		})
	}
	return out
}

func parseBibFields(body string) map[string]string {
	fields := make(map[string]string)
	p := 0
	for p < len(body) {
		for p < len(body) && (body[p] == ' ' || body[p] == '\t' || body[p] == '\r' || body[p] == '\n' || body[p] == ',') {
			p++
		}
		if p >= len(body) {
			break
		}
		eq := strings.IndexByte(body[p:], '=')
		if eq <= 0 {
			break
		}
		name := strings.ToLower(strings.TrimSpace(body[p : p+eq]))
		p += eq + 1
		for p < len(body) && (body[p] == ' ' || body[p] == '\t' || body[p] == '\r' || body[p] == '\n') {
			p++
		}
		if p >= len(body) {
			break
		}
		var val string
		switch body[p] {
		case '{':
			depth := 1
			start := p + 1
			p++
			for p < len(body) && depth > 0 {
				if body[p] == '{' {
					depth++
				} else if body[p] == '}' {
					depth--
				}
				p++
			}
			if p-1 >= start {
				val = body[start : p-1]
			}
		case '"':
			start := p + 1
			p++
			for p < len(body) {
				if body[p] == '"' && body[p-1] != '\\' {
					break
				}
				p++
			}
			if p >= start && p <= len(body) {
				val = body[start:p]
			}
			if p < len(body) {
				p++
			}
		default:
			start := p
			for p < len(body) && body[p] != ',' && body[p] != '\r' && body[p] != '\n' {
				p++
			}
			val = strings.TrimSpace(body[start:p])
		}
		if name != "" {
			fields[name] = val
		}
	}
	return fields
}

func cleanBibText(s string) string {
	s = strings.ReplaceAll(s, "{", "")
	s = strings.ReplaceAll(s, "}", "")
	return strings.Join(strings.Fields(s), " ")
}

func cleanBibAuthor(s string) string {
	s = cleanBibText(s)
	parts := strings.Split(s, " and ")
	for i, part := range parts {
		parts[i] = strings.TrimSpace(part)
	}
	if len(parts) > 3 {
		return parts[0] + " et al."
	}
	return strings.Join(parts, ", ")
}

// FormatBibCitation renders a human-readable bibliography line for an entry (default style).
func FormatBibCitation(e BibEntry) string {
	return FormatBibCitationWithStyle(e, "default")
}

// FormatBibCitationWithStyle formats a BibEntry in "gbt7714" (GB/T 7714-2015),
// "apa" (APA 7th), or "default" style.
func FormatBibCitationWithStyle(e BibEntry, style string) string {
	author := strings.TrimRight(strings.TrimSpace(e.Author), ".")
	title := strings.TrimRight(strings.TrimSpace(e.Title), ".")
	if title == "" {
		title = e.Key
	}
	venue := strings.TrimRight(strings.TrimSpace(e.Venue), ".")
	year := strings.TrimSpace(e.Year)

	switch strings.ToLower(strings.TrimSpace(style)) {
	case "gbt7714":
		docCode := "M"
		if e.Type == "article" {
			docCode = "J"
		} else if e.Type == "inproceedings" || e.Type == "conference" {
			docCode = "C"
		} else if e.Type == "phdthesis" || e.Type == "mastersthesis" {
			docCode = "D"
		}
		var b strings.Builder
		if author != "" {
			b.WriteString(author)
			b.WriteString(". ")
		}
		fmt.Fprintf(&b, "%s[%s].", title, docCode)
		if venue != "" && year != "" {
			fmt.Fprintf(&b, " %s, %s.", venue, year)
		} else if venue != "" {
			fmt.Fprintf(&b, " %s.", venue)
		} else if year != "" {
			fmt.Fprintf(&b, " %s.", year)
		}
		if e.URL != "" {
			b.WriteString(" ")
			b.WriteString(e.URL)
		}
		return b.String()
	case "apa":
		var b strings.Builder
		if author != "" {
			b.WriteString(author)
			b.WriteString(". ")
		}
		if year != "" {
			fmt.Fprintf(&b, "(%s). ", year)
		}
		fmt.Fprintf(&b, "*%s*.", title)
		if venue != "" {
			fmt.Fprintf(&b, " %s.", venue)
		}
		if e.URL != "" {
			b.WriteString(" ")
			b.WriteString(e.URL)
		}
		return b.String()
	}

	var parts []string
	addPart := func(v string) {
		v = strings.TrimRight(strings.TrimSpace(v), ".")
		if v != "" {
			parts = append(parts, v)
		}
	}
	addPart(author)
	if e.Title != "" {
		addPart(fmt.Sprintf("*%s*", title))
	} else {
		addPart(e.Key)
	}
	addPart(venue)
	addPart(year)
	line := strings.Join(parts, ". ")
	if !strings.HasSuffix(line, ".") {
		line += "."
	}
	if e.URL != "" {
		line += " " + e.URL
	}
	return line
}

// ExpandCitations replaces Pandoc-style [@key] citations using the default format.
func ExpandCitations(raw []byte, entries []BibEntry, headingTitle string) []byte {
	return ExpandCitationsWithStyle(raw, entries, headingTitle, "default")
}

// ExpandCitationsWithStyle replaces Pandoc-style [@key] or [@k1; @k2] citations outside code blocks/spans
// with numbered [1], [2] markers and appends a formatted bibliography using style ("gbt7714", "apa", "default").
func ExpandCitationsWithStyle(raw []byte, entries []BibEntry, headingTitle, style string) []byte {
	expanded, _ := ExpandCitationsMapped(raw, entries, headingTitle, style)
	return expanded
}

// ExpandCitationsMapped tracks the numbered references and the generated
// bibliography so the preflight pane can distinguish them from author text.
func ExpandCitationsMapped(raw []byte, entries []BibEntry, headingTitle, style string) ([]byte, ExpansionMap) {
	if len(entries) == 0 || !bytes.Contains(raw, []byte("[@")) {
		return raw, nil
	}
	byKey := make(map[string]BibEntry, len(entries))
	for _, e := range entries {
		byKey[e.Key] = e
	}

	lines := strings.Split(string(raw), "\n")
	inFence := false
	order := make([]string, 0, 8)
	numByKey := make(map[string]int)
	var out strings.Builder
	out.Grow(len(raw) + 256)
	var positions ExpansionMap
	start := 0

	for idx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		if !inFence && strings.Contains(line, "[@") {
			line = replaceCitationsInLine(line, byKey, numByKey, &order, start, out.Len(), &positions)
		}
		start += len(lines[idx]) + 1
		out.WriteString(line)
		if idx+1 < len(lines) {
			out.WriteByte('\n')
		}
	}

	if len(order) == 0 {
		return raw, nil
	}
	bibliography := out.Len()
	if strings.TrimSpace(headingTitle) == "" {
		headingTitle = "参考文献"
	}
	if !strings.HasSuffix(out.String(), "\n") {
		out.WriteByte('\n')
	}
	out.WriteString("\n## ")
	out.WriteString(headingTitle)
	out.WriteString("\n\n")
	for i, key := range order {
		entry := byKey[key]
		fmt.Fprintf(&out, "%d. %s\n", i+1, FormatBibCitationWithStyle(entry, style))
	}
	positions = append(positions, expansion{len(raw), len(raw), bibliography, out.Len()})
	return []byte(out.String()), positions
}

func replaceCitationsInLine(line string, byKey map[string]BibEntry, numByKey map[string]int, order *[]string, rawStart, outputStart int, positions *ExpansionMap) string {
	var b strings.Builder
	inCode := false
	for i := 0; i < len(line); {
		if line[i] == '`' {
			inCode = !inCode
			b.WriteByte(line[i])
			i++
			continue
		}
		if !inCode && strings.HasPrefix(line[i:], "[@") {
			closeIdx := strings.IndexByte(line[i+2:], ']')
			if closeIdx > 0 {
				inner := line[i+1 : i+2+closeIdx]
				nums, ok := resolveCitationCluster(inner, byKey, numByKey, order)
				if ok {
					from, before := rawStart+i, outputStart+b.Len()
					b.WriteByte('[')
					for k, n := range nums {
						if k > 0 {
							b.WriteString(", ")
						}
						b.WriteString(fmt.Sprintf("%d", n))
					}
					b.WriteByte(']')
					i += 2 + closeIdx + 1
					*positions = append(*positions, expansion{from, rawStart + i, before, outputStart + b.Len()})
					continue
				}
			}
		}
		b.WriteByte(line[i])
		i++
	}
	return b.String()
}

func resolveCitationCluster(inner string, byKey map[string]BibEntry, numByKey map[string]int, order *[]string) ([]int, bool) {
	parts := strings.Split(inner, ";")
	var nums []int
	for _, part := range parts {
		tok := strings.TrimSpace(part)
		if !strings.HasPrefix(tok, "@") {
			return nil, false
		}
		tok = strings.TrimPrefix(tok, "@")
		// Allow optional locator suffix like "@knuth1984, p. 42"
		if comma := strings.IndexAny(tok, ", "); comma > 0 {
			tok = tok[:comma]
		}
		if _, exists := byKey[tok]; !exists {
			return nil, false
		}
		num, assigned := numByKey[tok]
		if !assigned {
			*order = append(*order, tok)
			num = len(*order)
			numByKey[tok] = num
		}
		nums = append(nums, num)
	}
	return nums, len(nums) > 0
}

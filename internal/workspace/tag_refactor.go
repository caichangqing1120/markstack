package workspace

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TagRefactorFile describes a lossless file rewrite proposed for renaming or merging a #tag.
type TagRefactorFile struct {
	RelSlash string `json:"relSlash"`
	AbsPath  string `json:"absPath"`
	Original string `json:"original"`
	Proposed string `json:"proposed"`
}

// PlanTagRename scans all workspace Markdown notes and produces lossless diffs renaming
// oldTag -> newTag across both YAML Frontmatter tags and inline #tag occurrences,
// preserving UTF-8 BOM and CRLF/LF line endings. Empty newTag removes the tag.
func PlanTagRename(root, oldTag, newTag string) ([]TagRefactorFile, error) {
	oldClean := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(oldTag), "#"))
	newClean := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(newTag), "#"))
	if oldClean == "" || strings.ContainsAny(oldClean, " \t\r\n,[]#") {
		return nil, errors.New("invalid source tag")
	}
	if newClean != "" && strings.ContainsAny(newClean, " \t\r\n,[]#") {
		return nil, errors.New("invalid target tag")
	}
	if strings.EqualFold(oldClean, newClean) && oldClean == newClean {
		return nil, nil
	}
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
		maxTagRefactorWalkEntries  = 50_000
		maxTagRefactorFiles        = MaxScanNodes
		maxTagRefactorChangedFiles = 4_000
	)
	var changes []TagRefactorFile
	walked := 0
	scannedFiles := 0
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
			if walked > maxTagRefactorWalkEntries {
				return fs.SkipAll
			}
			return nil
		}
		walked++
		if walked > maxTagRefactorWalkEntries || scannedFiles >= maxTagRefactorFiles || len(changes) >= maxTagRefactorChangedFiles {
			return fs.SkipAll
		}
		if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() || !IsMarkdown(name) {
			return nil
		}
		scannedFiles++
		info, statErr := rootHandle.Lstat(rel)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
			return nil
		}
		rawBytes, readErr := rootHandle.ReadFile(rel)
		if readErr != nil || bytes.IndexByte(rawBytes, 0) >= 0 || !utf8.Valid(rawBytes) {
			return nil
		}
		rewritten, changed := rewriteDocumentTag(string(rawBytes), oldClean, newClean)
		if changed && rewritten != string(rawBytes) {
			changes = append(changes, TagRefactorFile{
				RelSlash: filepath.ToSlash(rel),
				AbsPath:  filepath.Join(absRoot, rel),
				Original: string(rawBytes),
				Proposed: rewritten,
			})
		}
		return nil
	})

	slices.SortFunc(changes, func(a, b TagRefactorFile) int {
		return strings.Compare(a.RelSlash, b.RelSlash)
	})
	return changes, nil
}

func rewriteDocumentTag(raw, oldTag, newTag string) (string, bool) {
	hasBOM := strings.HasPrefix(raw, "\xef\xbb\xbf")
	body := strings.TrimPrefix(raw, "\xef\xbb\xbf")
	crlf := strings.Contains(body, "\r\n")
	norm := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	changed := false
	inFrontmatter := false
	frontmatterDone := false
	inTagsList := false
	inFence := false

	outLines := make([]string, 0, len(lines))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if i == 0 && trimmed == "---" {
			inFrontmatter = true
			outLines = append(outLines, line)
			continue
		}
		if inFrontmatter && !frontmatterDone {
			if trimmed == "---" || trimmed == "..." {
				inFrontmatter = false
				frontmatterDone = true
				inTagsList = false
				outLines = append(outLines, line)
				continue
			}
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "tags:") {
				rest := strings.TrimSpace(trimmed[len("tags:"):])
				if rest == "" {
					inTagsList = true
					outLines = append(outLines, line)
					continue
				}
				inTagsList = false
				if nextLine, ok := rewriteInlineFrontmatterTags(line, oldTag, newTag); ok {
					changed = true
					outLines = append(outLines, nextLine)
					continue
				}
				outLines = append(outLines, line)
				continue
			}
			if inTagsList {
				if strings.HasPrefix(trimmed, "- ") {
					val := strings.Trim(strings.TrimSpace(trimmed[2:]), `"'#`)
					if strings.EqualFold(val, oldTag) {
						changed = true
						if newTag == "" {
							continue // drop removed tag item
						}
						indent := line[:strings.IndexByte(line, '-')]
						outLines = append(outLines, indent+"- "+newTag)
						continue
					}
					outLines = append(outLines, line)
					continue
				}
				if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
					inTagsList = false
				}
			}
			outLines = append(outLines, line)
			continue
		}

		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			outLines = append(outLines, line)
			continue
		}
		if !inFence && strings.ContainsRune(line, '#') {
			if nextLine, ok := rewriteInlineHashtags(line, oldTag, newTag); ok {
				changed = true
				outLines = append(outLines, nextLine)
				continue
			}
		}
		outLines = append(outLines, line)
	}

	if !changed {
		return raw, false
	}
	sep := "\n"
	if crlf {
		sep = "\r\n"
	}
	res := strings.Join(outLines, sep)
	if hasBOM {
		res = "\xef\xbb\xbf" + res
	}
	return res, true
}

func rewriteInlineFrontmatterTags(line, oldTag, newTag string) (string, bool) {
	colon := strings.IndexByte(line, ':')
	if colon < 0 {
		return line, false
	}
	prefix := line[:colon+1]
	rest := strings.TrimSpace(line[colon+1:])
	bracketed := strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]")
	inner := rest
	if bracketed {
		inner = rest[1 : len(rest)-1]
	}
	parts := strings.Split(inner, ",")
	var nextParts []string
	seen := make(map[string]bool)
	changed := false
	for _, p := range parts {
		tok := strings.Trim(strings.TrimSpace(p), `"'#`)
		if tok == "" {
			continue
		}
		if strings.EqualFold(tok, oldTag) {
			changed = true
			if newTag == "" {
				continue
			}
			tok = newTag
		}
		key := strings.ToLower(tok)
		if !seen[key] {
			seen[key] = true
			nextParts = append(nextParts, tok)
		}
	}
	if !changed {
		return line, false
	}
	if bracketed {
		return prefix + " [" + strings.Join(nextParts, ", ") + "]", true
	}
	return prefix + " " + strings.Join(nextParts, ", "), true
}

func rewriteInlineHashtags(line, oldTag, newTag string) (string, bool) {
	// Skip ATX heading prefix
	trimmedLeft := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(trimmedLeft, "# ") || strings.HasPrefix(trimmedLeft, "## ") || strings.HasPrefix(trimmedLeft, "### ") ||
		strings.HasPrefix(trimmedLeft, "#### ") || strings.HasPrefix(trimmedLeft, "##### ") || strings.HasPrefix(trimmedLeft, "###### ") {
		// Allow hashtags later in the heading text after the ATX marker
	}
	var b strings.Builder
	inCode := false
	changed := false
	for i := 0; i < len(line); {
		if line[i] == '`' {
			inCode = !inCode
			b.WriteByte(line[i])
			i++
			continue
		}
		if !inCode && line[i] == '#' {
			prevOK := i == 0
			if !prevOK {
				prevRune, _ := utf8.DecodeLastRuneInString(line[:i])
				prevOK = unicode.IsSpace(prevRune) || strings.ContainsRune("([,;:，；：（【", prevRune)
			}
			if prevOK {
				j := i + 1
				for j < len(line) {
					r, w := utf8.DecodeRuneInString(line[j:])
					if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '/' {
						j += w
					} else {
						break
					}
				}
				tagTok := line[i+1 : j]
				if tagTok != "" && strings.EqualFold(tagTok, oldTag) {
					changed = true
					if newTag != "" {
						b.WriteByte('#')
						b.WriteString(newTag)
					}
					i = j
					continue
				}
			}
		}
		b.WriteByte(line[i])
		i++
	}
	return b.String(), changed
}

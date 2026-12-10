package workspace

import (
	"crypto/sha256"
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
	RelSlash    string            `json:"relSlash"`
	AbsPath     string            `json:"absPath"`
	Original    string            `json:"original"`
	Proposed    string            `json:"proposed"`
	Patches     []TextPatch       `json:"patches,omitempty"`
	Fingerprint [sha256.Size]byte `json:"fingerprint"`
}

// PlanTagRename scans all workspace Markdown notes and produces lossless diffs renaming
// oldTag -> newTag across both YAML Frontmatter tags and inline #tag occurrences,
// preserving source encoding, BOM and CRLF/LF line endings. Empty newTag removes the tag.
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
		if readErr != nil {
			return nil
		}
		decoded, decodeErr := DecodeText(rawBytes)
		if decodeErr != nil {
			return nil
		}
		patches := documentTagPatches(decoded.Text, oldClean, newClean)
		rewritten := materializeTagPatches(decoded.Text, patches)
		if len(patches) > 0 && rewritten != decoded.Text {
			changes = append(changes, TagRefactorFile{
				RelSlash: filepath.ToSlash(rel),
				AbsPath:  filepath.Join(absRoot, rel),
				Original: decoded.Text,
				Proposed: rewritten,
				Patches:  patches, Fingerprint: sha256.Sum256(rawBytes),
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
	patches := documentTagPatches(raw, oldTag, newTag)
	return materializeTagPatches(raw, patches), len(patches) > 0
}

func materializeTagPatches(source string, patches []TextPatch) string {
	if len(patches) == 0 {
		return source
	}
	var out strings.Builder
	position := 0
	for _, patch := range patches {
		out.WriteString(source[position:patch.Start])
		out.WriteString(patch.Text)
		position = patch.End
	}
	out.WriteString(source[position:])
	return out.String()
}

func documentTagPatches(source, oldTag, newTag string) []TextPatch {
	at := 0
	if strings.HasPrefix(source, "\ufeff") {
		at = len("\ufeff")
	}
	first := true
	inFrontmatter, frontmatterDone, inTagsList, inFence := false, false, false, false
	var patches []TextPatch
	for at < len(source) {
		end := len(source)
		if relative := strings.IndexByte(source[at:], '\n'); relative >= 0 {
			end = at + relative + 1
		}
		bodyEnd := end
		if bodyEnd > at && source[bodyEnd-1] == '\n' {
			bodyEnd--
			if bodyEnd > at && source[bodyEnd-1] == '\r' {
				bodyEnd--
			}
		}
		line := source[at:bodyEnd]
		trimmed := strings.TrimSpace(line)
		if first && trimmed == "---" {
			inFrontmatter = true
			first = false
			at = end
			continue
		}
		first = false
		if inFrontmatter && !frontmatterDone {
			if trimmed == "---" || trimmed == "..." {
				inFrontmatter = false
				frontmatterDone = true
				inTagsList = false
				at = end
				continue
			}
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "tags:") {
				if strings.TrimSpace(trimmed[len("tags:"):]) == "" {
					inTagsList = true
					at = end
					continue
				}
				inTagsList = false
				if next, changed := rewriteInlineFrontmatterTags(line, oldTag, newTag); changed {
					patches = append(patches, TextPatch{at, bodyEnd, next})
				}
				at = end
				continue
			}
			if inTagsList {
				if strings.HasPrefix(trimmed, "- ") {
					value := strings.Trim(strings.TrimSpace(trimmed[2:]), `"'#`)
					if strings.EqualFold(value, oldTag) {
						if newTag == "" {
							patches = append(patches, TextPatch{at, end, ""})
						} else {
							indent := line[:strings.IndexByte(line, '-')]
							patches = append(patches, TextPatch{at, bodyEnd, indent + "- " + newTag})
						}
					}
					at = end
					continue
				}
				if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
					inTagsList = false
				}
			}
			at = end
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			at = end
			continue
		}
		if !inFence {
			for _, patch := range inlineTagPatches(line, oldTag, newTag) {
				patch.Start += at
				patch.End += at
				patches = append(patches, patch)
			}
		}
		at = end
	}
	return patches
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
	patches := inlineTagPatches(line, oldTag, newTag)
	return materializeTagPatches(line, patches), len(patches) > 0
}
func inlineTagPatches(line, oldTag, newTag string) []TextPatch {
	inCode := false
	var patches []TextPatch
	for i := 0; i < len(line); {
		if line[i] == '`' {
			inCode = !inCode
			i++
			continue
		}
		if !inCode && line[i] == '#' {
			previousOK := i == 0
			if !previousOK {
				previous, _ := utf8.DecodeLastRuneInString(line[:i])
				previousOK = unicode.IsSpace(previous) || strings.ContainsRune("([,;:，；：（【", previous)
			}
			if previousOK {
				end := i + 1
				for end < len(line) {
					r, width := utf8.DecodeRuneInString(line[end:])
					if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '/' {
						end += width
					} else {
						break
					}
				}
				if token := line[i+1 : end]; token != "" && strings.EqualFold(token, oldTag) {
					replacement := ""
					if newTag != "" {
						replacement = "#" + newTag
					}
					patches = append(patches, TextPatch{i, end, replacement})
					i = end
					continue
				}
			}
		}
		i++
	}
	return patches
}

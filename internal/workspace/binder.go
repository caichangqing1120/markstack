package workspace

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"markstack/internal/markdownsyntax"
)

// BinderChapter represents an ordered Markdown chapter in a multi-chapter manuscript.
type BinderChapter struct {
	RelSlash string `json:"relSlash"`
	Title    string `json:"title"`
	Included bool   `json:"included"`
}

// DiscoverBinderChapters discovers ordered chapters from SUMMARY.md / _binder.md if present,
// appending any remaining workspace Markdown files in natural path order.
func DiscoverBinderChapters(root string) ([]BinderChapter, error) {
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
		maxBinderWalkEntries = 50_000
		maxBinderChapters    = 4_000
	)
	titleByRel := make(map[string]string)
	var allRels []string
	walked := 0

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
			if walked > maxBinderWalkEntries {
				return fs.SkipAll
			}
			return nil
		}
		walked++
		if walked > maxBinderWalkEntries || len(allRels) >= maxBinderChapters {
			return fs.SkipAll
		}
		if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() || !IsMarkdown(name) {
			return nil
		}
		info, statErr := rootHandle.Lstat(rel)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
			return nil
		}
		raw, readErr := rootHandle.ReadFile(rel)
		if readErr != nil {
			return nil
		}
		decoded, decodeErr := DecodeText(raw)
		if decodeErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		title, _ := extractNoteMetadata(name, []byte(decoded.Text))
		if strings.TrimSpace(title) == "" {
			title = strings.TrimSuffix(name, filepath.Ext(name))
		}
		titleByRel[relSlash] = title
		allRels = append(allRels, relSlash)
		return nil
	})
	slices.Sort(allRels)
	wikiIdx := NewWikiLinkIndex(allRels)

	var ordered []BinderChapter
	seen := make(map[string]bool)

	// Check SUMMARY.md or _binder.md first
	hasExplicitManifest := false
	for _, manifest := range []string{"_binder.md", "SUMMARY.md"} {
		raw, readErr := rootHandle.ReadFile(manifest)
		if readErr != nil {
			continue
		}
		decoded, decodeErr := DecodeText(raw)
		if decodeErr != nil {
			continue
		}
		seen[manifest] = true
		for _, linkTarget := range extractManifestLinks(decoded.Text) {
			resolved, ok := wikiIdx.Resolve("", linkTarget)
			if !ok {
				cleanRel := path.Clean(strings.TrimPrefix(linkTarget, "./"))
				if _, exists := titleByRel[cleanRel]; exists {
					resolved = cleanRel
					ok = true
				}
			}
			if ok && !seen[resolved] {
				if title, exists := titleByRel[resolved]; exists {
					seen[resolved] = true
					hasExplicitManifest = true
					ordered = append(ordered, BinderChapter{
						RelSlash: resolved,
						Title:    title,
						Included: true,
					})
				}
			}
		}
		if hasExplicitManifest {
			break
		}
	}

	for _, rel := range allRels {
		if seen[rel] || rel == "SUMMARY.md" || rel == "_binder.md" {
			continue
		}
		seen[rel] = true
		ordered = append(ordered, BinderChapter{
			RelSlash: rel,
			Title:    titleByRel[rel],
			Included: !hasExplicitManifest,
		})
	}
	return ordered, nil
}

func extractManifestLinks(src string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		// Support [[WikiLink]] in manifest
		for _, wl := range ParseWikiLinks([]byte(trimmed)) {
			if !wl.Embed && wl.Target != "" {
				out = append(out, wl.Target)
			}
		}
		// Support standard Markdown [Title](path.md)
		pos := 0
		for {
			idx := strings.Index(trimmed[pos:], "](")
			if idx < 0 {
				break
			}
			start := pos + idx + 2
			end := strings.IndexByte(trimmed[start:], ')')
			if end < 0 {
				break
			}
			dest := strings.TrimSpace(trimmed[start : start+end])
			if hash := strings.IndexByte(dest, '#'); hash >= 0 {
				dest = dest[:hash]
			}
			if dest != "" && !strings.Contains(dest, "://") {
				out = append(out, dest)
			}
			pos = start + end + 1
		}
	}
	return out
}

// CompileManuscript merges included BinderChapters into a unified Markdown manuscript,
// expanding transclusions, rebasing relative image paths to root-relative paths, and
// expanding workspace BibTeX citations into a single bibliography at the end.
func CompileManuscript(root string, chapters []BinderChapter, bookTitle, refHeading string) ([]byte, error) {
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

	var buf strings.Builder
	if strings.TrimSpace(bookTitle) != "" {
		buf.WriteString("# ")
		buf.WriteString(strings.TrimSpace(bookTitle))
		buf.WriteString("\n\n")
	}

	written := 0
	for _, ch := range chapters {
		if !ch.Included || strings.TrimSpace(ch.RelSlash) == "" {
			continue
		}
		raw, readErr := rootHandle.ReadFile(filepath.FromSlash(ch.RelSlash))
		if readErr != nil {
			continue
		}
		decoded, decodeErr := DecodeText(raw)
		if decodeErr != nil {
			continue
		}
		clean := markdownsyntax.StripMetadata([]byte(decoded.Text))
		expanded := ExpandTransclusions(absRoot, ch.RelSlash, clean, 3)
		rebased := rebaseChapterImages(string(expanded), path.Dir(ch.RelSlash))
		body := strings.TrimSpace(rebased)
		if body == "" {
			continue
		}
		if written > 0 {
			buf.WriteString("\n\n---\n\n")
		}
		if !strings.HasPrefix(body, "# ") && !strings.HasPrefix(body, "## ") && ch.Title != "" {
			buf.WriteString("# ")
			buf.WriteString(ch.Title)
			buf.WriteString("\n\n")
		}
		buf.WriteString(body)
		buf.WriteByte('\n')
		written++
	}

	compiled := []byte(buf.String())
	if bibEntries, bibErr := LoadWorkspaceBibTeX(absRoot); bibErr == nil && len(bibEntries) > 0 {
		compiled = ExpandCitations(compiled, bibEntries, refHeading)
	}
	return compiled, nil
}

func rebaseChapterImages(src, chapterDir string) string {
	if chapterDir == "" || chapterDir == "." || !strings.Contains(src, "![") {
		return src
	}
	var out strings.Builder
	pos := 0
	for pos < len(src) {
		idx := strings.Index(src[pos:], "![")
		if idx < 0 {
			out.WriteString(src[pos:])
			break
		}
		imgStart := pos + idx
		if strings.HasPrefix(src[imgStart:], "![[") {
			out.WriteString(src[pos : imgStart+3])
			pos = imgStart + 3
			continue
		}
		closeBracket := strings.Index(src[imgStart+2:], "](")
		if closeBracket < 0 {
			out.WriteString(src[pos : imgStart+2])
			pos = imgStart + 2
			continue
		}
		destStart := imgStart + 2 + closeBracket + 2
		closeParen := strings.IndexByte(src[destStart:], ')')
		if closeParen < 0 {
			out.WriteString(src[pos:])
			break
		}
		destRaw := strings.TrimSpace(src[destStart : destStart+closeParen])
		out.WriteString(src[pos:destStart])
		if destRaw != "" && !strings.Contains(destRaw, "://") && !strings.HasPrefix(destRaw, "data:") && !strings.HasPrefix(destRaw, "/") {
			joined := path.Clean(path.Join(chapterDir, destRaw))
			if !strings.HasPrefix(joined, "..") {
				destRaw = joined
			}
		}
		out.WriteString(destRaw)
		out.WriteByte(')')
		pos = destStart + closeParen + 1
	}
	return out.String()
}

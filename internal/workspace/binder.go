package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"markstack/internal/editorcore"
	"markstack/internal/markdownsyntax"
)

// BinderChapter represents an ordered Markdown chapter in a multi-chapter manuscript.
type BinderChapter struct {
	RelSlash  string `json:"relSlash"`
	Title     string `json:"title"`
	Included  bool   `json:"included"`
	WordCount int    `json:"wordCount,omitempty"`
	CJKCount  int    `json:"cjkCount,omitempty"`
}

// BinderInfo captures discovered manuscript chapters along with manifest metadata
// and aggregated included word statistics (excluding front matter).
type BinderInfo struct {
	ManifestFile string          `json:"manifestFile"`
	HasManifest  bool            `json:"hasManifest"`
	Chapters     []BinderChapter `json:"chapters"`
	TotalWords   int             `json:"totalWords"`
	TotalCJK     int             `json:"totalCJK"`
}

// CompileManuscriptOptions configures multi-chapter manuscript compilation.
type CompileManuscriptOptions struct {
	BookTitle   string
	RefHeading  string
	Preset      string
	OpenBuffers map[string]string
}

// DiscoverBinderChapters discovers ordered chapters from SUMMARY.md / _binder.md if present,
// appending any remaining workspace Markdown files in natural path order.
func DiscoverBinderChapters(root string) ([]BinderChapter, error) {
	info, err := DiscoverBinderChaptersWithInfo(root)
	if err != nil {
		return nil, err
	}
	return info.Chapters, nil
}

// DiscoverBinderChaptersWithInfo discovers ordered chapters, reads front-matter-stripped
// word counts per chapter, and returns manifest metadata plus included totals.
func DiscoverBinderChaptersWithInfo(root string) (BinderInfo, error) {
	if strings.TrimSpace(root) == "" {
		return BinderInfo{}, os.ErrNotExist
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return BinderInfo{}, err
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	rootHandle, err := os.OpenRoot(absRoot)
	if err != nil {
		return BinderInfo{}, err
	}
	defer rootHandle.Close()

	const (
		maxBinderWalkEntries = 50_000
		maxBinderChapters    = 4_000
	)
	type chapterMeta struct {
		title     string
		wordCount int
		cjkCount  int
	}
	metaByRel := make(map[string]chapterMeta)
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
		words, cjk := countBinderWords(decoded.Text)
		metaByRel[relSlash] = chapterMeta{
			title:     title,
			wordCount: words,
			cjkCount:  cjk,
		}
		allRels = append(allRels, relSlash)
		return nil
	})
	slices.Sort(allRels)
	wikiIdx := NewWikiLinkIndex(allRels)

	var ordered []BinderChapter
	seen := make(map[string]bool)

	// Check _binder.md or SUMMARY.md first
	hasExplicitManifest := false
	manifestFile := ""
	for _, manifest := range []string{"_binder.md", "SUMMARY.md"} {
		info, statErr := rootHandle.Lstat(manifest)
		if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			continue
		}
		raw, readErr := rootHandle.ReadFile(manifest)
		if readErr != nil {
			continue
		}
		decoded, decodeErr := DecodeText(raw)
		if decodeErr != nil {
			continue
		}
		seen[manifest] = true
		if manifestFile == "" {
			manifestFile = manifest
		}
		for _, linkTarget := range extractManifestLinks(decoded.Text) {
			resolved, ok := wikiIdx.Resolve("", linkTarget)
			if !ok {
				cleanRel := path.Clean(strings.TrimPrefix(linkTarget, "./"))
				if _, exists := metaByRel[cleanRel]; exists {
					resolved = cleanRel
					ok = true
				}
			}
			if ok && !seen[resolved] {
				if meta, exists := metaByRel[resolved]; exists {
					seen[resolved] = true
					hasExplicitManifest = true
					manifestFile = manifest
					ordered = append(ordered, BinderChapter{
						RelSlash:  resolved,
						Title:     meta.title,
						Included:  true,
						WordCount: meta.wordCount,
						CJKCount:  meta.cjkCount,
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
		meta := metaByRel[rel]
		ordered = append(ordered, BinderChapter{
			RelSlash:  rel,
			Title:     meta.title,
			Included:  !hasExplicitManifest,
			WordCount: meta.wordCount,
			CJKCount:  meta.cjkCount,
		})
	}

	totalWords, totalCJK := 0, 0
	for _, ch := range ordered {
		if ch.Included {
			totalWords += ch.WordCount
			totalCJK += ch.CJKCount
		}
	}
	return BinderInfo{
		ManifestFile: manifestFile,
		HasManifest:  hasExplicitManifest,
		Chapters:     ordered,
		TotalWords:   totalWords,
		TotalCJK:     totalCJK,
	}, nil
}

func countBinderWords(source string) (words, cjk int) {
	body := markdownsyntax.StripMetadata([]byte(strings.TrimPrefix(source, "\ufeff")))
	stats := editorcore.CountStats(string(body))
	return stats.TotalWords, stats.CJKChars
}

// SaveBinderManifest atomically persists the chapter order into SUMMARY.md or _binder.md
// within root, strictly rejecting non-whitelisted paths and symlinks.
func SaveBinderManifest(root, manifestFile, bookTitle string, chapters []BinderChapter) error {
	if strings.TrimSpace(root) == "" {
		return os.ErrNotExist
	}
	if strings.TrimSpace(manifestFile) == "" {
		manifestFile = "SUMMARY.md"
	}
	if manifestFile != "SUMMARY.md" && manifestFile != "_binder.md" {
		return fmt.Errorf("%w: manifest must be SUMMARY.md or _binder.md", ErrOutsideWorkspace)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	canonicalRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return err
	}
	rootHandle, err := os.OpenRoot(canonicalRoot)
	if err != nil {
		return err
	}
	defer rootHandle.Close()

	mode := os.FileMode(0o644)
	if info, statErr := rootHandle.Lstat(manifestFile); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return ErrConflict
		}
		if perm := info.Mode().Perm(); perm != 0 {
			mode = perm
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}

	var buf strings.Builder
	title := strings.TrimSpace(bookTitle)
	if title == "" {
		title = "Summary"
	}
	title = strings.NewReplacer("\r", " ", "\n", " ").Replace(title)
	buf.WriteString("# ")
	buf.WriteString(title)
	buf.WriteString("\n")

	written := 0
	seen := make(map[string]bool)
	for _, ch := range chapters {
		if !ch.Included {
			continue
		}
		cleanRel := path.Clean(strings.TrimPrefix(strings.TrimSpace(ch.RelSlash), "./"))
		if cleanRel == "" || cleanRel == "." || strings.HasPrefix(cleanRel, "..") || strings.HasPrefix(cleanRel, "/") ||
			cleanRel == "SUMMARY.md" || cleanRel == "_binder.md" || seen[cleanRel] ||
			!filepath.IsLocal(filepath.FromSlash(cleanRel)) {
			continue
		}
		seen[cleanRel] = true
		label := strings.TrimSpace(ch.Title)
		if label == "" {
			base := path.Base(cleanRel)
			label = strings.TrimSuffix(base, path.Ext(base))
		}
		label = strings.NewReplacer("\r", " ", "\n", " ", "[", "(", "]", ")").Replace(label)
		dest := cleanRel
		if strings.ContainsAny(dest, " \t()") {
			dest = "<" + dest + ">"
		}
		if written == 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString("- [")
		buf.WriteString(label)
		buf.WriteString("](")
		buf.WriteString(dest)
		buf.WriteString(")\n")
		written++
	}

	data := []byte(buf.String())
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	tempName := ".markstack-binder-" + hex.EncodeToString(nonce[:])
	tmpFile, err := rootHandle.OpenFile(tempName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	cleanupTemp := true
	defer func() {
		if cleanupTemp {
			_ = rootHandle.Remove(tempName)
		}
	}()
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	// Re-verify target before atomic rename to guard against concurrent symlink swap.
	if info, statErr := rootHandle.Lstat(manifestFile); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return ErrConflict
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	if err := rootHandle.Rename(tempName, manifestFile); err != nil {
		return err
	}
	cleanupTemp = false
	_ = syncParentDirectory(filepath.Join(canonicalRoot, manifestFile))
	return nil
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
		// Support standard Markdown [Title](path.md) or [Title](<path with spaces.md>)
		pos := 0
		for {
			idx := strings.Index(trimmed[pos:], "](")
			if idx < 0 {
				break
			}
			start := pos + idx + 2
			var dest string
			var nextPos int
			if start < len(trimmed) && trimmed[start] == '<' {
				closeAngle := strings.Index(trimmed[start+1:], ">)")
				if closeAngle < 0 {
					break
				}
				dest = strings.TrimSpace(trimmed[start+1 : start+1+closeAngle])
				nextPos = start + 1 + closeAngle + 2
			} else {
				end := strings.IndexByte(trimmed[start:], ')')
				if end < 0 {
					break
				}
				dest = strings.TrimSpace(trimmed[start : start+end])
				nextPos = start + end + 1
			}
			if hash := strings.IndexByte(dest, '#'); hash >= 0 {
				dest = dest[:hash]
			}
			if dest != "" && !strings.Contains(dest, "://") {
				out = append(out, dest)
			}
			pos = nextPos
		}
	}
	return out
}

// CompileManuscript merges included BinderChapters into a unified Markdown manuscript,
// expanding transclusions, rebasing relative image paths to root-relative paths, and
// expanding workspace BibTeX citations into a single bibliography at the end.
func CompileManuscript(root string, chapters []BinderChapter, bookTitle, refHeading string) ([]byte, error) {
	return CompileManuscriptWithOptions(root, chapters, CompileManuscriptOptions{
		BookTitle:  bookTitle,
		RefHeading: refHeading,
	})
}

// CompileManuscriptWithOptions merges included BinderChapters with optional in-memory
// OpenBuffers overrides and preset-aware bibliography formatting ("academic" selects
// gbt7714 for Chinese documents and apa for English documents).
func CompileManuscriptWithOptions(root string, chapters []BinderChapter, opts CompileManuscriptOptions) ([]byte, error) {
	if strings.TrimSpace(root) == "" {
		return nil, os.ErrNotExist
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	canonicalRoot := absRoot
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		canonicalRoot = eval
	}
	rootHandle, err := os.OpenRoot(canonicalRoot)
	if err != nil {
		return nil, err
	}
	defer rootHandle.Close()

	var buf strings.Builder
	if strings.TrimSpace(opts.BookTitle) != "" {
		buf.WriteString("# ")
		buf.WriteString(strings.TrimSpace(opts.BookTitle))
		buf.WriteString("\n\n")
	}

	written := 0
	for _, ch := range chapters {
		if !ch.Included || strings.TrimSpace(ch.RelSlash) == "" {
			continue
		}
		text, ok := lookupBinderOpenBuffer(opts.OpenBuffers, absRoot, canonicalRoot, ch.RelSlash)
		if !ok {
			raw, readErr := rootHandle.ReadFile(filepath.FromSlash(ch.RelSlash))
			if readErr != nil {
				continue
			}
			decoded, decodeErr := DecodeText(raw)
			if decodeErr != nil {
				continue
			}
			text = decoded.Text
		}
		clean := markdownsyntax.StripMetadata([]byte(strings.TrimPrefix(text, "\ufeff")))
		expanded := ExpandTransclusions(canonicalRoot, ch.RelSlash, clean, 3)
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
	if bibEntries, bibErr := LoadWorkspaceBibTeX(canonicalRoot); bibErr == nil && len(bibEntries) > 0 {
		lang := editorcore.DetectDocumentLanguage(string(compiled))
		style := "default"
		if strings.EqualFold(strings.TrimSpace(opts.Preset), "academic") {
			if lang == "zh" {
				style = "gbt7714"
			} else {
				style = "apa"
			}
		}
		heading := strings.TrimSpace(opts.RefHeading)
		if heading == "" {
			if lang == "en" {
				heading = "References"
			} else {
				heading = "参考文献"
			}
		}
		compiled = ExpandCitationsWithStyle(compiled, bibEntries, heading, style)
	}
	return compiled, nil
}

func lookupBinderOpenBuffer(buffers map[string]string, absRoot, canonicalRoot, relSlash string) (string, bool) {
	if len(buffers) == 0 {
		return "", false
	}
	if text, ok := buffers[relSlash]; ok {
		return text, true
	}
	relNative := filepath.FromSlash(relSlash)
	if text, ok := buffers[filepath.Clean(filepath.Join(canonicalRoot, relNative))]; ok {
		return text, true
	}
	if absRoot != canonicalRoot {
		if text, ok := buffers[filepath.Clean(filepath.Join(absRoot, relNative))]; ok {
			return text, true
		}
	}
	return "", false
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

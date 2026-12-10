package workspace

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"markstack/internal/htmltomd"
)

const (
	maxHealthWalkEntries   = 50_000
	maxHealthMarkdownFiles = MaxScanNodes
	maxHealthRichHTMLFiles = 4_000
	maxHealthImageFiles    = 25_000
)

// VaultHealthIssue describes one broken link, orphan asset, or metadata anomaly.
type VaultHealthIssue struct {
	Kind   string `json:"kind"` // "broken_link", "broken_wikilink", "orphan_image", "frontmatter"
	File   string `json:"file"`
	Line   int    `json:"line,omitempty"`
	Target string `json:"target,omitempty"`
	Detail string `json:"detail"`
}

// VaultHealthReport summarizes workspace integrity and open-format portability metrics.
type VaultHealthReport struct {
	MarkdownFiles     int                `json:"markdownFiles"`
	RichHTMLFiles     int                `json:"richHtmlFiles"`
	ImageFiles        int                `json:"imageFiles"`
	CachedNotes       int                `json:"cachedNotes"`
	BrokenLinks       int                `json:"brokenLinks"`
	OrphanImages      int                `json:"orphanImages"`
	FrontmatterIssues int                `json:"frontmatterIssues"`
	Issues            []VaultHealthIssue `json:"issues"`
}

// AuditVaultHealth scans root for broken standard/wiki links, orphan media assets,
// unclosed YAML frontmatter, and rich-HTML (.mh) portability candidates.
func AuditVaultHealth(ctx context.Context, root string) (VaultHealthReport, error) {
	var report VaultHealthReport
	if strings.TrimSpace(root) == "" {
		return report, errors.New("workspace root required")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return report, err
	}
	absRoot, err = filepath.EvalSymlinks(absRoot)
	if err != nil {
		return report, err
	}
	rootHandle, err := os.OpenRoot(absRoot)
	if err != nil {
		return report, err
	}
	defer rootHandle.Close()

	var mdRels []string
	var mhRels []string
	var imgRels []string
	fileSet := make(map[string]bool)
	wikiIdx := NewWikiLinkIndex(nil)
	walked := 0

	_ = fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if walkErr != nil || rel == "." {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(name, ".") || ShouldSkipDir(name) {
				return filepath.SkipDir
			}
			walked++
			if walked > maxHealthWalkEntries {
				return fs.SkipAll
			}
			return nil
		}
		walked++
		if walked > maxHealthWalkEntries {
			return fs.SkipAll
		}
		if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		fileSet[relSlash] = true
		fileSet[strings.ToLower(relSlash)] = true
		wikiIdx.Add(relSlash)

		switch KindOf(name) {
		case MarkdownKind:
			if len(mdRels) < maxHealthMarkdownFiles {
				report.MarkdownFiles++
				mdRels = append(mdRels, rel)
			}
		case RichHTMLKind:
			if len(mhRels) < maxHealthRichHTMLFiles {
				report.RichHTMLFiles++
				mhRels = append(mhRels, rel)
			}
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".gif" || ext == ".webp" || ext == ".svg" {
			if len(imgRels) < maxHealthImageFiles {
				report.ImageFiles++
				imgRels = append(imgRels, relSlash)
			}
		}
		return nil
	})
	if ctx.Err() != nil {
		return report, ctx.Err()
	}

	referencedImages := make(map[string]bool)

	for _, rel := range mdRels {
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		info, statErr := rootHandle.Lstat(rel)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
			continue
		}
		rawBytes, readErr := rootHandle.ReadFile(rel)
		if readErr != nil {
			continue
		}
		decoded, decodeErr := DecodeText(rawBytes)
		if decodeErr != nil {
			continue
		}
		src := decoded.Text
		relSlash := filepath.ToSlash(rel)

		if fmLine, fmMsg, bad := checkFrontmatterAnomaly(src); bad {
			report.FrontmatterIssues++
			report.Issues = append(report.Issues, VaultHealthIssue{
				Kind:   "frontmatter",
				File:   relSlash,
				Line:   fmLine,
				Detail: fmMsg,
			})
		}

		// 1. Check [[WikiLink]] and ![[Embed]] targets
		for _, wl := range ParseWikiLinks([]byte(src)) {
			if strings.TrimSpace(wl.Target) == "" {
				continue
			}
			resolved, found := wikiIdx.Resolve(relSlash, wl.Target)
			if !found || resolved == "" {
				report.BrokenLinks++
				report.Issues = append(report.Issues, VaultHealthIssue{
					Kind:   "broken_wikilink",
					File:   relSlash,
					Line:   lineNumberAtByte(src, wl.Start),
					Target: wl.Target,
					Detail: "未找到双链目标 [[" + wl.Target + "]]",
				})
			} else {
				referencedImages[strings.ToLower(filepath.ToSlash(resolved))] = true
			}
		}

		// 2. Check standard Markdown relative links [label](target) & ![alt](target)
		for _, link := range scanRelativeMarkdownLinks(src) {
			if resolvedRel, ok := resolveRelativeTarget(relSlash, link.target, fileSet); ok {
				referencedImages[strings.ToLower(resolvedRel)] = true
			} else {
				report.BrokenLinks++
				report.Issues = append(report.Issues, VaultHealthIssue{
					Kind:   "broken_link",
					File:   relSlash,
					Line:   link.line,
					Target: link.target,
					Detail: "失效相对链接 (" + link.target + ")",
				})
			}
		}
	}

	// Mark images referenced from .mh rich HTML files using O(1) basename index lookups
	// instead of an O(M * I) cross-product scan.
	if len(mhRels) > 0 && len(imgRels) > 0 {
		imgByBase := make(map[string][]string, len(imgRels))
		extSet := make(map[string]struct{}, 6)
		maxBaseLen := 0
		for _, imgRel := range imgRels {
			lowRel := strings.ToLower(imgRel)
			lowBase := path.Base(lowRel)
			imgByBase[lowBase] = append(imgByBase[lowBase], lowRel)
			maxBaseLen = max(maxBaseLen, len(lowBase))
			if ext := path.Ext(lowBase); ext != "" {
				extSet[ext] = struct{}{}
			}
		}
		presentExts := make([]string, 0, len(extSet))
		for ext := range extSet {
			presentExts = append(presentExts, ext)
		}
		slices.Sort(presentExts)

		for _, mhRel := range mhRels {
			if ctx.Err() != nil {
				return report, ctx.Err()
			}
			info, statErr := rootHandle.Lstat(mhRel)
			if statErr != nil || !info.Mode().IsRegular() || info.Size() > MaxDocumentSize {
				continue
			}
			if raw, err := rootHandle.ReadFile(mhRel); err == nil {
				if decoded, decodeErr := DecodeText(raw); decodeErr == nil {
					markRichHTMLImageRefs(strings.ToLower(decoded.Text), imgByBase, presentExts, maxBaseLen, referencedImages)
				}
			}
		}
	}

	// 3. Orphan media audit
	slices.Sort(imgRels)
	for _, imgRel := range imgRels {
		if !referencedImages[strings.ToLower(imgRel)] {
			report.OrphanImages++
			report.Issues = append(report.Issues, VaultHealthIssue{
				Kind:   "orphan_image",
				File:   imgRel,
				Target: imgRel,
				Detail: "未被任何文档引用的孤立图片资源",
			})
		}
	}

	idxStats := InspectVaultIndex(absRoot)
	report.CachedNotes = idxStats.CachedNotes
	if report.Issues == nil {
		report.Issues = []VaultHealthIssue{}
	}
	return report, nil
}

// ConvertWorkspaceRichHTMLToMarkdown converts every .mh file in root into a sibling
// standard .md file (using lossless GFM conversion) without deleting the original .mh.
// If a sibling .md already exists, "<stem>.exported.md" is written so nothing is overwritten.
func ConvertWorkspaceRichHTMLToMarkdown(root string) ([]string, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("workspace root required")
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

	var mhFiles []string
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
			if walked > maxHealthWalkEntries {
				return fs.SkipAll
			}
			return nil
		}
		walked++
		if walked > maxHealthWalkEntries || len(mhFiles) >= maxHealthRichHTMLFiles {
			return fs.SkipAll
		}
		if !strings.HasPrefix(name, ".") && entry.Type().IsRegular() && KindOf(name) == RichHTMLKind {
			mhFiles = append(mhFiles, rel)
		}
		return nil
	})
	slices.Sort(mhFiles)

	var created []string
	for _, rel := range mhFiles {
		raw, readErr := rootHandle.ReadFile(rel)
		if readErr != nil {
			continue
		}
		decoded, decodeErr := DecodeText(raw)
		if decodeErr != nil {
			continue
		}
		htmlStr := decoded.Text
		mdText, ok := htmltomd.Convert(htmlStr)
		if !ok {
			mdText = strings.TrimSpace(stripTagsFallback(htmlStr))
		}
		if !strings.HasSuffix(mdText, "\n") {
			mdText += "\n"
		}
		ext := filepath.Ext(rel)
		baseRel := strings.TrimSuffix(rel, ext)
		destRel := baseRel + ".md"
		if _, statErr := rootHandle.Lstat(destRel); statErr == nil {
			destRel = baseRel + ".exported.md"
		}
		f, openErr := rootHandle.OpenFile(destRel, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if openErr != nil {
			continue
		}
		_, wErr := f.Write([]byte(mdText))
		cErr := f.Close()
		if wErr == nil && cErr == nil {
			created = append(created, filepath.ToSlash(destRel))
		}
	}
	return created, nil
}

func stripTagsFallback(s string) string {
	var out strings.Builder
	inTag := false
	for _, ch := range s {
		switch ch {
		case '<':
			inTag = true
		case '>':
			inTag = false
			out.WriteByte(' ')
		default:
			if !inTag {
				out.WriteRune(ch)
			}
		}
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

func checkFrontmatterAnomaly(src string) (int, string, bool) {
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	if !strings.HasPrefix(norm, "---\n") {
		return 0, "", false
	}
	lines := strings.Split(norm, "\n")
	limit := min(len(lines), 80)
	for i := 1; i < limit; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "---" || trimmed == "..." {
			return 0, "", false
		}
	}
	return 1, "YAML Frontmatter 缺少闭合分隔线 (---)", true
}

type scannedRelLink struct {
	target string
	line   int
}

func scanRelativeMarkdownLinks(src string) []scannedRelLink {
	var out []scannedRelLink
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	inFence := false
	for lineIdx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for i := 0; i < len(line); i++ {
			if line[i] == '`' {
				endTick := strings.IndexByte(line[i+1:], '`')
				if endTick >= 0 {
					i += endTick + 1
					continue
				}
			}
			if line[i] == '[' && (i == 0 || line[i-1] != '[') {
				closeBracket := strings.IndexByte(line[i+1:], ']')
				if closeBracket < 0 {
					continue
				}
				parenPos := i + 1 + closeBracket + 1
				if parenPos >= len(line) || line[parenPos] != '(' {
					continue
				}
				closeParen := strings.IndexByte(line[parenPos+1:], ')')
				if closeParen < 0 {
					continue
				}
				rawTarget := strings.TrimSpace(line[parenPos+1 : parenPos+1+closeParen])
				i = parenPos + 1 + closeParen
				if sp := strings.IndexAny(rawTarget, " \t\"'"); sp > 0 {
					rawTarget = rawTarget[:sp]
				}
				rawTarget = strings.Trim(rawTarget, "<>")
				if hash := strings.IndexByte(rawTarget, '#'); hash >= 0 {
					rawTarget = rawTarget[:hash]
				}
				if q := strings.IndexByte(rawTarget, '?'); q >= 0 {
					rawTarget = rawTarget[:q]
				}
				if rawTarget == "" || isExternalOrSchemeTarget(rawTarget) {
					continue
				}
				if decoded, err := url.PathUnescape(rawTarget); err == nil {
					rawTarget = decoded
				}
				out = append(out, scannedRelLink{target: rawTarget, line: lineIdx + 1})
			}
		}
	}
	return out
}

func isExternalOrSchemeTarget(target string) bool {
	lower := strings.ToLower(target)
	for _, prefix := range []string{"http://", "https://", "mailto:", "data:", "tel:", "javascript:", "/"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return strings.Contains(lower, "://")
}

func resolveRelativeTarget(sourceRelSlash, target string, fileSet map[string]bool) (string, bool) {
	baseDir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(sourceRelSlash)))
	joined := filepath.ToSlash(filepath.Clean(filepath.FromSlash(baseDir + "/" + target)))
	if baseDir == "." {
		joined = filepath.ToSlash(filepath.Clean(filepath.FromSlash(target)))
	}
	if fileSet[joined] || fileSet[strings.ToLower(joined)] {
		return joined, true
	}
	if filepath.Ext(joined) == "" {
		for _, ext := range []string{".md", ".markdown", ".mdown"} {
			cand := joined + ext
			if fileSet[cand] || fileSet[strings.ToLower(cand)] {
				return cand, true
			}
		}
	}
	return "", false
}

func lineNumberAtByte(src string, offset int) int {
	offset = max(0, min(len(src), offset))
	return strings.Count(src[:offset], "\n") + 1
}

func markRichHTMLImageRefs(lowerBody string, imgByBase map[string][]string, presentExts []string, maxBaseLen int, referenced map[string]bool) {
	markToken := func(tok string) {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			return
		}
		if rels, ok := imgByBase[tok]; ok {
			for _, rel := range rels {
				referenced[rel] = true
			}
		}
		if strings.ContainsRune(tok, '%') {
			if decoded, err := url.PathUnescape(tok); err == nil && decoded != tok {
				if rels, ok := imgByBase[strings.ToLower(decoded)]; ok {
					for _, rel := range rels {
						referenced[rel] = true
					}
				}
			}
		}
	}
	for _, ext := range presentExts {
		searchFrom := 0
		for searchFrom < len(lowerBody) {
			relIdx := strings.Index(lowerBody[searchFrom:], ext)
			if relIdx < 0 {
				break
			}
			extIdx := searchFrom + relIdx
			end := extIdx + len(ext)
			searchFrom = end
			// Walk back to the nearest structural/path delimiter (bounded by 3x maxBaseLen
			// to handle percent-encoding while preventing O(bodyLen^2) on delimiter-free blobs).
			minStart := 0
			if maxBaseLen > 0 {
				minStart = max(0, end-max(64, maxBaseLen*3))
			}
			hardStart := extIdx
			for hardStart > minStart {
				ch := lowerBody[hardStart-1]
				if ch == '/' || ch == '\\' || ch == '"' || ch == '\'' || ch == '<' || ch == '>' || ch == '\r' || ch == '\n' {
					break
				}
				hardStart--
			}
			fullTok := lowerBody[hardStart:end]
			markToken(fullTok)
			// Check every suffix after softer delimiters (e.g. url(my banner.webp), unquoted text, attr=pic.png).
			for i := 0; i < len(fullTok)-1; i++ {
				switch fullTok[i] {
				case ' ', '\t', '(', '=', '?', '#', ',', ';', ':', '`':
					markToken(fullTok[i+1:])
				}
			}
		}
	}
}

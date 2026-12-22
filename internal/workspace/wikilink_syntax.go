package workspace

import (
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// WikiLinkIndex provides O(1) in-memory Obsidian-style WikiLink resolution without
// issuing per-link filesystem walks. Build one once per scan pass.
type WikiLinkIndex struct {
	exact      map[string]struct{}
	lower      map[string]string
	byBase     map[string][]string
	byBaseBest map[string]string
}

// NewWikiLinkIndex constructs a WikiLinkIndex populated with slash-separated workspace relative paths.
func NewWikiLinkIndex(relSlashes []string) *WikiLinkIndex {
	capHint := max(16, len(relSlashes))
	idx := &WikiLinkIndex{
		exact:      make(map[string]struct{}, capHint),
		lower:      make(map[string]string, capHint),
		byBase:     make(map[string][]string, capHint),
		byBaseBest: make(map[string]string, capHint),
	}
	for _, rel := range relSlashes {
		idx.Add(rel)
	}
	return idx
}

func shorterWikiPath(a, b string) bool {
	return len(a) < len(b) || (len(a) == len(b) && a < b)
}

// Add registers a workspace relative file path in the index.
func (idx *WikiLinkIndex) Add(relSlash string) {
	if idx == nil {
		return
	}
	cleaned := path.Clean(filepath.ToSlash(strings.TrimSpace(relSlash)))
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return
	}
	if _, dup := idx.exact[cleaned]; dup {
		return
	}
	idx.exact[cleaned] = struct{}{}
	lowRel := strings.ToLower(cleaned)
	if prev, ok := idx.lower[lowRel]; !ok || shorterWikiPath(cleaned, prev) {
		idx.lower[lowRel] = cleaned
	}
	lowBase := strings.ToLower(path.Base(cleaned))
	idx.byBase[lowBase] = append(idx.byBase[lowBase], cleaned)
	if prev, ok := idx.byBaseBest[lowBase]; !ok || shorterWikiPath(cleaned, prev) {
		idx.byBaseBest[lowBase] = cleaned
	}
}

// ByBasename returns all indexed slash-separated relative paths matching base (case-insensitive).
func (idx *WikiLinkIndex) ByBasename(base string) []string {
	if idx == nil || base == "" {
		return nil
	}
	return slices.Clone(idx.byBase[strings.ToLower(base)])
}

// wikiCandidates keeps the open, indexing and rename paths in the same order.
// A dot in a basename can be an explicit extension, so only extend bare names.
func wikiCandidates(target string) []string {
	if path.Ext(target) != "" {
		return []string{target}
	}
	return []string{target, target + ".md", target + ".markdown", target + ".mdown"}
}

// Resolve resolves target relative to fromRel using the same precedence as ResolveWikiLinkTarget
// (1: current document dir, 2: workspace root, 3: shortest basename match when target has no '/')
// in O(1) memory lookups with zero filesystem I/O.
func (idx *WikiLinkIndex) Resolve(fromRel, target string) (string, bool) {
	return idx.resolve(fromRel, target, false)
}

// Only automatic edits require an unambiguous basename fallback. A user can
// still navigate to the shortest matching name when several candidates exist.
func (idx *WikiLinkIndex) resolve(fromRel, target string, requireUnique bool) (string, bool) {
	target = strings.TrimSpace(filepath.ToSlash(target))
	if target == "" {
		if fromRel != "" && IsMarkdown(fromRel) {
			return filepath.ToSlash(fromRel), true
		}
		return "", false
	}
	if idx == nil || strings.Contains(target, "://") || strings.HasPrefix(target, "/") || strings.ContainsRune(target, '\x00') {
		return "", false
	}

	candidates := wikiCandidates(target)
	fromDir := "."
	if fromRel != "" {
		fromDir = path.Dir(filepath.ToSlash(fromRel))
	}
	checkRel := func(relSlash string) (string, bool) {
		cleaned := path.Clean(relSlash)
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			return "", false
		}
		if !filepath.IsLocal(filepath.FromSlash(cleaned)) {
			return "", false
		}
		if _, ok := idx.exact[cleaned]; ok {
			return cleaned, true
		}
		if runtime.GOOS != "linux" {
			if actual, ok := idx.lower[strings.ToLower(cleaned)]; ok {
				return actual, true
			}
		}
		return "", false
	}

	// 1. Relative to current document directory.
	for i := range candidates {
		if got, ok := checkRel(path.Join(fromDir, candidates[i])); ok {
			return got, true
		}
	}
	// 2. Relative to workspace root.
	for i := range candidates {
		if got, ok := checkRel(candidates[i]); ok {
			return got, true
		}
	}
	// 3. Obsidian-style shortest-path basename match when target has no '/'.
	if strings.ContainsRune(target, '/') {
		return "", false
	}
	bestMatch := ""
	for i := range candidates {
		base := strings.ToLower(candidates[i])
		if match, ok := idx.byBaseBest[base]; ok {
			if requireUnique && (bestMatch != "" || len(idx.byBase[base]) != 1) {
				return "", false
			}
			if bestMatch == "" || shorterWikiPath(match, bestMatch) {
				bestMatch = match
			}
		}
	}
	if bestMatch != "" {
		return bestMatch, true
	}
	return "", false
}

// WikiLinkSpan describes a parsed [[target#fragment|alias]] or ![[embed|alt]] token in Markdown source.
type WikiLinkSpan struct {
	Start       int
	End         int
	InnerStart  int
	InnerEnd    int
	TargetStart int
	TargetEnd   int
	Line        int
	LineStart   int
	Embed       bool
	Target      string
	Fragment    string
	Alias       string
}

// ParseWikiLinks scans source for Obsidian/WikiLink tokens ([[...]] and ![[...]])
// outside fenced code blocks and inline backtick code spans without mutating source.
func ParseWikiLinks(source []byte) []WikiLinkSpan {
	if len(source) < 4 || !bytes.Contains(source, []byte("[[")) {
		return nil
	}
	var out []WikiLinkSpan
	inFence := false
	var fenceChar byte
	fenceLen := 0
	lineNum := 1
	lineStart := 0

	i := 0
	for i < len(source) {
		// Detect start-of-line fenced code blocks.
		if i == lineStart {
			trimmed := i
			spaces := 0
			for trimmed < len(source) && source[trimmed] == ' ' && spaces < 3 {
				trimmed++
				spaces++
			}
			if trimmed+3 <= len(source) && (source[trimmed] == '`' || source[trimmed] == '~') {
				ch := source[trimmed]
				run := 0
				for trimmed+run < len(source) && source[trimmed+run] == ch {
					run++
				}
				if run >= 3 {
					if !inFence {
						inFence, fenceChar, fenceLen = true, ch, run
					} else if ch == fenceChar && run >= fenceLen {
						rest := trimmed + run
						for rest < len(source) && (source[rest] == ' ' || source[rest] == '\t' || source[rest] == '\r') {
							rest++
						}
						if rest >= len(source) || source[rest] == '\n' {
							inFence = false
						}
					}
					nl := bytes.IndexByte(source[i:], '\n')
					if nl < 0 {
						break
					}
					i += nl + 1
					lineStart = i
					lineNum++
					continue
				}
			}
		}
		if inFence {
			nl := bytes.IndexByte(source[i:], '\n')
			if nl < 0 {
				break
			}
			i += nl + 1
			lineStart = i
			lineNum++
			continue
		}

		c := source[i]
		if c == '\n' {
			i++
			lineStart = i
			lineNum++
			continue
		}
		if c == '\\' && i+1 < len(source) {
			i += 2
			continue
		}
		// Skip inline backtick code spans (`...` or ``...``).
		if c == '`' {
			ticks := 0
			for i+ticks < len(source) && source[i+ticks] == '`' {
				ticks++
			}
			j := i + ticks
			foundClose := false
			for j < len(source) {
				if source[j] == '\n' {
					// Inline code spans should not jump across paragraph blank lines.
					if j+1 < len(source) && (source[j+1] == '\n' || (source[j+1] == '\r' && j+2 < len(source) && source[j+2] == '\n')) {
						break
					}
				}
				if source[j] == '`' {
					closeRun := 0
					for j+closeRun < len(source) && source[j+closeRun] == '`' {
						closeRun++
					}
					if closeRun == ticks {
						// Count newlines crossed inside inline code.
						for k := i; k < j+closeRun; k++ {
							if source[k] == '\n' {
								lineNum++
								lineStart = k + 1
							}
						}
						i = j + closeRun
						foundClose = true
						break
					}
					j += closeRun
					continue
				}
				j++
			}
			if foundClose {
				continue
			}
			i += ticks
			continue
		}

		embed := false
		openPos := i
		if c == '!' && i+2 < len(source) && source[i+1] == '[' && source[i+2] == '[' {
			embed = true
			i += 3
		} else if c == '[' && i+1 < len(source) && source[i+1] == '[' {
			// Avoid matching [[[ triple brackets at outer bracket.
			if i+2 < len(source) && source[i+2] == '[' {
				i++
				continue
			}
			i += 2
		} else {
			i++
			continue
		}

		innerStart := i
		closeRel := -1
		valid := true
		for j := innerStart; j+1 < len(source); j++ {
			if source[j] == '\n' || source[j] == '\r' || (source[j] == '[' && source[j+1] == '[') {
				valid = false
				break
			}
			if source[j] == ']' && source[j+1] == ']' {
				closeRel = j - innerStart
				break
			}
		}
		if !valid || closeRel <= 0 {
			continue
		}
		innerEnd := innerStart + closeRel
		rawInner := string(source[innerStart:innerEnd])

		// Split rawInner into left (target#fragment) and optional |alias.
		leftPart := rawInner
		alias := ""
		leftEndOffset := innerEnd
		if pipeIdx := strings.IndexByte(rawInner, '|'); pipeIdx >= 0 {
			leftPart = rawInner[:pipeIdx]
			alias = strings.TrimSpace(rawInner[pipeIdx+1:])
			leftEndOffset = innerStart + pipeIdx
		}
		targetPart := leftPart
		fragment := ""
		targetEndOffset := leftEndOffset
		if hashIdx := strings.IndexByte(leftPart, '#'); hashIdx >= 0 {
			targetPart = leftPart[:hashIdx]
			fragment = strings.TrimSpace(leftPart[hashIdx+1:])
			targetEndOffset = innerStart + hashIdx
		}

		leadTrim := len(targetPart) - len(strings.TrimLeft(targetPart, " \t"))
		trailTrim := len(strings.TrimLeft(targetPart, " \t")) - len(strings.TrimSpace(targetPart))
		targetClean := strings.TrimSpace(targetPart)
		if targetClean == "" && fragment == "" {
			i = innerEnd + 2
			continue
		}
		out = append(out, WikiLinkSpan{
			Start:       openPos,
			End:         innerEnd + 2,
			InnerStart:  innerStart,
			InnerEnd:    innerEnd,
			TargetStart: innerStart + leadTrim,
			TargetEnd:   max(innerStart+leadTrim, targetEndOffset-trailTrim),
			Line:        lineNum,
			LineStart:   lineStart,
			Embed:       embed,
			Target:      filepath.ToSlash(targetClean),
			Fragment:    fragment,
			Alias:       alias,
		})
		i = innerEnd + 2
	}
	return out
}

// ResolveWikiLinkTarget resolves a WikiLink target (e.g. "architecture", "notes/architecture",
// "../spec.md") relative to root and optional fromRel into a clean slash-separated workspace path.
func ResolveWikiLinkTarget(root, fromRel, target string) (string, bool) {
	target = strings.TrimSpace(filepath.ToSlash(target))
	if target == "" {
		if fromRel != "" && IsMarkdown(fromRel) {
			return filepath.ToSlash(fromRel), true
		}
		return "", false
	}
	if strings.Contains(target, "://") || strings.HasPrefix(target, "/") || strings.ContainsRune(target, '\x00') {
		return "", false
	}
	if root == "" {
		return "", false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	rootHandle, err := os.OpenRoot(absRoot)
	if err != nil {
		return "", false
	}
	defer rootHandle.Close()

	candidates := wikiCandidates(target)
	fromDir := "."
	if fromRel != "" {
		fromDir = path.Dir(filepath.ToSlash(fromRel))
	}

	checkRel := func(relSlash string) (string, bool) {
		cleaned := path.Clean(relSlash)
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			return "", false
		}
		osRel := filepath.FromSlash(cleaned)
		if !filepath.IsLocal(osRel) {
			return "", false
		}
		if info, statErr := rootHandle.Stat(osRel); statErr == nil && info.Mode().IsRegular() {
			return cleaned, true
		}
		return "", false
	}

	// 1. Relative to current document directory first (handles ./, ../, sibling notes, assets/...).
	for _, cand := range candidates {
		if got, ok := checkRel(path.Join(fromDir, cand)); ok {
			return got, true
		}
	}
	// 2. Relative to workspace root (handles "notes/architecture" from anywhere in vault).
	for _, cand := range candidates {
		if got, ok := checkRel(cand); ok {
			return got, true
		}
	}
	// 3. Obsidian-style shortest-path basename match across workspace when target has no '/'.
	if strings.ContainsRune(target, '/') {
		return "", false
	}
	wantLower := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		wantLower[strings.ToLower(c)] = true
	}
	bestMatch := ""
	count := 0
	_ = fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || rel == "." {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(name, ".") || ShouldSkipDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		count++
		if count > 8192 {
			return fs.SkipAll
		}
		if wantLower[strings.ToLower(name)] {
			slash := filepath.ToSlash(rel)
			if bestMatch == "" || len(slash) < len(bestMatch) || (len(slash) == len(bestMatch) && slash < bestMatch) {
				bestMatch = slash
			}
		}
		return nil
	})
	if bestMatch != "" {
		return bestMatch, true
	}
	return "", false
}

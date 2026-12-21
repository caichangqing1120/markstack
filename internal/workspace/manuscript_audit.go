package workspace

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"markstack/internal/markdownsyntax"
)

// ManuscriptAuditKind classifies a cross-chapter consistency finding.
type ManuscriptAuditKind string

const (
	AuditBrokenLink      ManuscriptAuditKind = "broken_link"
	AuditDuplicateAnchor ManuscriptAuditKind = "duplicate_anchor"
	AuditTerminology     ManuscriptAuditKind = "terminology"
	AuditCasingDrift     ManuscriptAuditKind = "casing_drift"
)

// ManuscriptAuditFinding describes a single issue found across compiled manuscript chapters.
type ManuscriptAuditFinding struct {
	Kind        ManuscriptAuditKind `json:"kind"`
	Chapter     string              `json:"chapter"`
	Line        int                 `json:"line"`
	Target      string              `json:"target,omitempty"`
	Suggestion  string              `json:"suggestion,omitempty"`
	Detail      string              `json:"detail"`
	PeerChapter string              `json:"peerChapter,omitempty"`
	PeerLine    int                 `json:"peerLine,omitempty"`
}

// ManuscriptAuditReport summarizes cross-chapter consistency checks.
type ManuscriptAuditReport struct {
	ChaptersScanned   int                      `json:"chaptersScanned"`
	Findings          []ManuscriptAuditFinding `json:"findings"`
	BrokenLinks       int                      `json:"brokenLinks"`
	DuplicateAnchors  int                      `json:"duplicateAnchors"`
	TerminologyIssues int                      `json:"terminologyIssues"`
	CasingDrifts      int                      `json:"casingDrifts"`
}

// ManuscriptAuditOptions provides optional in-memory chapter overrides.
type ManuscriptAuditOptions struct {
	OpenBuffers map[string]string
}

type auditChapterData struct {
	relSlash string
	title    string
	body     string
	anchors  map[string]int // slug -> first 1-based line
	headings []auditHeading
}

type auditHeading struct {
	slug  string
	title string
	line  int
}

type auditLinkRef struct {
	rawDest  string
	filePart string
	fragment string
	line     int
	isWiki   bool
}

type auditTokenOcc struct {
	chapter string
	line    int
	form    string
}

// AuditManuscriptConsistency runs offline cross-chapter consistency checks across
// included chapters under root: broken Markdown/wikilinks, duplicate/conflicting
// heading anchors across chapters, terminology violations, and mixed-case token drift.
func AuditManuscriptConsistency(
	ctx context.Context,
	root string,
	chapters []BinderChapter,
	terms []markdownsyntax.TypographyTerm,
) (ManuscriptAuditReport, error) {
	return AuditManuscriptConsistencyWithOptions(ctx, root, chapters, terms, ManuscriptAuditOptions{})
}

// AuditManuscriptConsistencyWithOptions is like AuditManuscriptConsistency with optional open-buffer overrides.
func AuditManuscriptConsistencyWithOptions(
	ctx context.Context,
	root string,
	chapters []BinderChapter,
	terms []markdownsyntax.TypographyTerm,
	opts ManuscriptAuditOptions,
) (ManuscriptAuditReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ManuscriptAuditReport{}, err
	}
	if strings.TrimSpace(root) == "" {
		return ManuscriptAuditReport{}, os.ErrNotExist
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return ManuscriptAuditReport{}, err
	}
	canonicalRoot := absRoot
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		canonicalRoot = eval
	}
	rootHandle, err := os.OpenRoot(canonicalRoot)
	if err != nil {
		return ManuscriptAuditReport{}, err
	}
	defer rootHandle.Close()

	// Collect workspace files (non-hidden, non-skipped) for target existence & wikilink index.
	fileSet := make(map[string]bool)
	var mdFiles []string
	const maxAuditWalkEntries = 50_000
	walked := 0
	walkErr := fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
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
			if walked > maxAuditWalkEntries {
				return fs.SkipAll
			}
			return nil
		}
		walked++
		if walked > maxAuditWalkEntries {
			return fs.SkipAll
		}
		if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		fileSet[relSlash] = true
		fileSet[strings.ToLower(relSlash)] = true
		if IsMarkdown(name) {
			mdFiles = append(mdFiles, relSlash)
		}
		return nil
	})
	if walkErr != nil && walkErr != fs.SkipAll {
		return ManuscriptAuditReport{}, walkErr
	}
	if err := ctx.Err(); err != nil {
		return ManuscriptAuditReport{}, err
	}

	// Load included chapters (honoring openBuffers when supplied).
	var loaded []auditChapterData
	chapterByRel := make(map[string]*auditChapterData, len(chapters))
	seenChap := make(map[string]bool, len(chapters))
	for _, ch := range chapters {
		if err := ctx.Err(); err != nil {
			return ManuscriptAuditReport{}, err
		}
		if !ch.Included {
			continue
		}
		cleanRel := path.Clean(strings.TrimPrefix(strings.TrimSpace(filepath.ToSlash(ch.RelSlash)), "./"))
		if cleanRel == "" || cleanRel == "." || strings.HasPrefix(cleanRel, "..") || strings.HasPrefix(cleanRel, "/") ||
			!filepath.IsLocal(filepath.FromSlash(cleanRel)) || seenChap[cleanRel] {
			continue
		}
		seenChap[cleanRel] = true
		body, ok := loadAuditChapterBody(rootHandle, canonicalRoot, cleanRel, opts.OpenBuffers)
		if !ok {
			continue
		}
		if !fileSet[cleanRel] {
			fileSet[cleanRel] = true
			fileSet[strings.ToLower(cleanRel)] = true
			mdFiles = append(mdFiles, cleanRel)
		}
		headings := extractAuditHeadings(body)
		anchors := make(map[string]int, len(headings))
		for _, h := range headings {
			if h.slug != "" {
				if _, exists := anchors[h.slug]; !exists {
					anchors[h.slug] = h.line
				}
			}
		}
		loaded = append(loaded, auditChapterData{
			relSlash: cleanRel,
			title:    ch.Title,
			body:     body,
			anchors:  anchors,
			headings: headings,
		})
	}
	for i := range loaded {
		chapterByRel[loaded[i].relSlash] = &loaded[i]
		chapterByRel[strings.ToLower(loaded[i].relSlash)] = &loaded[i]
	}

	slices.Sort(mdFiles)
	mdFiles = slices.Compact(mdFiles)
	wikiIdx := NewWikiLinkIndex(mdFiles)

	report := ManuscriptAuditReport{
		ChaptersScanned: len(loaded),
	}
	addFinding := func(f ManuscriptAuditFinding) {
		report.Findings = append(report.Findings, f)
		switch f.Kind {
		case AuditBrokenLink:
			report.BrokenLinks++
		case AuditDuplicateAnchor:
			report.DuplicateAnchors++
		case AuditTerminology:
			report.TerminologyIssues++
		case AuditCasingDrift:
			report.CasingDrifts++
		}
	}

	// Build global anchor set across all included chapters for intra-manuscript #fragment validation,
	// and detect cross-chapter duplicate / conflicting heading anchors.
	type anchorSite struct {
		chapter string
		line    int
		title   string
	}
	firstAnchor := make(map[string]anchorSite)
	for i := range loaded {
		if err := ctx.Err(); err != nil {
			return ManuscriptAuditReport{}, err
		}
		ch := &loaded[i]
		reportedInChapter := make(map[string]bool)
		for _, h := range ch.headings {
			if h.slug == "" {
				continue
			}
			first, exists := firstAnchor[h.slug]
			if !exists {
				firstAnchor[h.slug] = anchorSite{chapter: ch.relSlash, line: h.line, title: h.title}
				continue
			}
			if first.chapter != ch.relSlash && !reportedInChapter[h.slug] {
				reportedInChapter[h.slug] = true
				addFinding(ManuscriptAuditFinding{
					Kind:        AuditDuplicateAnchor,
					Chapter:     ch.relSlash,
					Line:        h.line,
					Target:      "#" + h.slug,
					PeerChapter: first.chapter,
					PeerLine:    first.line,
					Detail:      fmt.Sprintf("heading anchor #%s conflicts with %s:%d", h.slug, first.chapter, first.line),
				})
			}
		}
	}

	// Check broken links (standard Markdown links + [[wikilinks]]), terminology, and collect casing tokens.
	casingGroups := make(map[string][]auditTokenOcc)
	termOpts := markdownsyntax.TypographyLintOptions{
		PanguSpacing: false,
		QuoteStyle:   "",
		Terms:        terms,
	}

	for i := range loaded {
		if err := ctx.Err(); err != nil {
			return ManuscriptAuditReport{}, err
		}
		ch := &loaded[i]

		// 1. Standard Markdown links
		for _, ref := range scanAuditMarkdownLinks(ch.body) {
			if ref.filePart == "" {
				if ref.fragment != "" {
					fragSlug := markdownsyntax.HeadingSlug(ref.fragment)
					if fragSlug != "" {
						_, inSelf := ch.anchors[fragSlug]
						_, inGlobal := firstAnchor[fragSlug]
						if !inSelf && !inGlobal {
							addFinding(ManuscriptAuditFinding{
								Kind:    AuditBrokenLink,
								Chapter: ch.relSlash,
								Line:    ref.line,
								Target:  "#" + ref.fragment,
								Detail:  fmt.Sprintf("broken anchor link #%s", ref.fragment),
							})
						}
					}
				}
				continue
			}
			resolved, ok := resolveAuditRelativeTarget(rootHandle, ch.relSlash, ref.filePart, fileSet)
			if !ok {
				addFinding(ManuscriptAuditFinding{
					Kind:    AuditBrokenLink,
					Chapter: ch.relSlash,
					Line:    ref.line,
					Target:  ref.rawDest,
					Detail:  fmt.Sprintf("broken link target %q", ref.rawDest),
				})
				continue
			}
			if ref.fragment != "" {
				targetCh := chapterByRel[resolved]
				if targetCh == nil {
					targetCh = chapterByRel[strings.ToLower(resolved)]
				}
				if targetCh != nil {
					fragSlug := markdownsyntax.HeadingSlug(ref.fragment)
					if fragSlug != "" {
						if _, exists := targetCh.anchors[fragSlug]; !exists {
							addFinding(ManuscriptAuditFinding{
								Kind:        AuditBrokenLink,
								Chapter:     ch.relSlash,
								Line:        ref.line,
								Target:      ref.rawDest,
								PeerChapter: targetCh.relSlash,
								Detail:      fmt.Sprintf("broken heading anchor #%s in %s", ref.fragment, targetCh.relSlash),
							})
						}
					}
				}
			}
		}

		// 2. [[wikilinks]] and ![[embeds]]
		for _, wl := range ParseWikiLinks([]byte(ch.body)) {
			target := strings.TrimSpace(wl.Target)
			frag := strings.TrimSpace(wl.Fragment)
			if target == "" {
				if frag != "" {
					fragSlug := markdownsyntax.HeadingSlug(frag)
					if fragSlug != "" {
						if _, ok := ch.anchors[fragSlug]; !ok {
							addFinding(ManuscriptAuditFinding{
								Kind:    AuditBrokenLink,
								Chapter: ch.relSlash,
								Line:    wl.Line,
								Target:  "[[#" + frag + "]]",
								Detail:  fmt.Sprintf("broken wikilink anchor [[#%s]]", frag),
							})
						}
					}
				}
				continue
			}
			resolved, ok := wikiIdx.Resolve(ch.relSlash, target)
			if !ok {
				// Also allow resolving workspace asset/non-md targets relative to chapter or root.
				resolved, ok = resolveAuditRelativeTarget(rootHandle, ch.relSlash, target, fileSet)
			}
			if !ok {
				rawWiki := "[[" + target
				if frag != "" {
					rawWiki += "#" + frag
				}
				rawWiki += "]]"
				addFinding(ManuscriptAuditFinding{
					Kind:    AuditBrokenLink,
					Chapter: ch.relSlash,
					Line:    wl.Line,
					Target:  rawWiki,
					Detail:  fmt.Sprintf("broken wikilink %s", rawWiki),
				})
				continue
			}
			if frag != "" {
				targetCh := chapterByRel[resolved]
				if targetCh == nil {
					targetCh = chapterByRel[strings.ToLower(resolved)]
				}
				if targetCh != nil {
					fragSlug := markdownsyntax.HeadingSlug(frag)
					if fragSlug != "" {
						if _, exists := targetCh.anchors[fragSlug]; !exists {
							rawWiki := "[[" + target + "#" + frag + "]]"
							addFinding(ManuscriptAuditFinding{
								Kind:        AuditBrokenLink,
								Chapter:     ch.relSlash,
								Line:        wl.Line,
								Target:      rawWiki,
								PeerChapter: targetCh.relSlash,
								Detail:      fmt.Sprintf("broken wikilink anchor #%s in %s", frag, targetCh.relSlash),
							})
						}
					}
				}
			}
		}

		// 3. Terminology violations (only when terms are supplied)
		if len(terms) > 0 {
			lint := markdownsyntax.LintTypographyWithOptions(ch.body, termOpts)
			for _, issue := range lint.Issues {
				if issue.Kind != "terminology" {
					continue
				}
				orig, rep := extractAuditTermPair(issue.Summary)
				addFinding(ManuscriptAuditFinding{
					Kind:       AuditTerminology,
					Chapter:    ch.relSlash,
					Line:       issue.Line,
					Target:     orig,
					Suggestion: rep,
					Detail:     issue.Summary,
				})
			}
		}

		// 4. Collect Latin technical/brand tokens for casing-drift detection.
		collectAuditCasingTokens(ch.relSlash, ch.body, casingGroups)
	}

	if err := ctx.Err(); err != nil {
		return ManuscriptAuditReport{}, err
	}

	// Evaluate casing drift across all scanned chapters.
	var driftKeys []string
	for lower := range casingGroups {
		driftKeys = append(driftKeys, lower)
	}
	slices.Sort(driftKeys)
	for _, lower := range driftKeys {
		occs := casingGroups[lower]
		if len(occs) < 2 {
			continue
		}
		counts := make(map[string]int)
		firstPos := make(map[string]auditTokenOcc)
		var forms []string
		for _, occ := range occs {
			if counts[occ.form] == 0 {
				forms = append(forms, occ.form)
				firstPos[occ.form] = occ
			}
			counts[occ.form]++
		}
		if len(forms) < 2 || !hasMeaningfulCasingDrift(forms) {
			continue
		}
		canonical := pickCanonicalCasingForm(forms, counts)
		canonFirst := firstPos[canonical]
		for _, form := range forms {
			if form == canonical {
				continue
			}
			for _, occ := range occs {
				if occ.form != form {
					continue
				}
				addFinding(ManuscriptAuditFinding{
					Kind:        AuditCasingDrift,
					Chapter:     occ.chapter,
					Line:        occ.line,
					Target:      occ.form,
					Suggestion:  canonical,
					PeerChapter: canonFirst.chapter,
					PeerLine:    canonFirst.line,
					Detail:      fmt.Sprintf("casing drift %q vs %q", occ.form, canonical),
				})
			}
		}
	}

	return report, nil
}

func loadAuditChapterBody(rootHandle *os.Root, canonicalRoot, relSlash string, openBuffers map[string]string) (string, bool) {
	if len(openBuffers) > 0 {
		if text, ok := openBuffers[relSlash]; ok {
			return strings.TrimPrefix(text, "\ufeff"), true
		}
		absPath := filepath.Clean(filepath.Join(canonicalRoot, filepath.FromSlash(relSlash)))
		if text, ok := openBuffers[absPath]; ok {
			return strings.TrimPrefix(text, "\ufeff"), true
		}
	}
	relOS := filepath.FromSlash(relSlash)
	info, err := rootHandle.Lstat(relOS)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return "", false
	}
	raw, err := rootHandle.ReadFile(relOS)
	if err != nil {
		return "", false
	}
	decoded, err := DecodeText(raw)
	if err != nil {
		return "", false
	}
	return strings.TrimPrefix(decoded.Text, "\ufeff"), true
}

func resolveAuditRelativeTarget(rootHandle *os.Root, sourceRelSlash, target string, fileSet map[string]bool) (string, bool) {
	if resolved, ok := resolveRelativeTarget(sourceRelSlash, target, fileSet); ok {
		return resolved, true
	}
	// Fallback: check relative to rootHandle (covers files with dot/hidden prefixes or assets).
	baseDir := path.Dir(sourceRelSlash)
	joined := path.Clean(target)
	if baseDir != "." {
		joined = path.Clean(baseDir + "/" + target)
	}
	if strings.HasPrefix(joined, "..") || strings.HasPrefix(joined, "/") || !filepath.IsLocal(filepath.FromSlash(joined)) {
		return "", false
	}
	if info, err := rootHandle.Lstat(filepath.FromSlash(joined)); err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
		return joined, true
	}
	if path.Ext(joined) == "" {
		for _, ext := range []string{".md", ".markdown", ".mdown"} {
			cand := joined + ext
			if info, err := rootHandle.Lstat(filepath.FromSlash(cand)); err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
				return cand, true
			}
		}
	}
	return "", false
}

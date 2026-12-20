package workspace

import (
	"context"
	"crypto/sha256"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
)

func vaultTargetRel(root, target string) (string, error) {
	rel, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(rel) || !IsMarkdown(rel) {
		return "", ErrOutsideWorkspace
	}
	return filepath.ToSlash(rel), nil
}

func normalizeVaultActiveRel(root, activePath string) string {
	if strings.TrimSpace(activePath) == "" {
		return ""
	}
	rel := activePath
	if filepath.IsAbs(rel) {
		r, err := filepath.Rel(root, rel)
		if err != nil {
			return ""
		}
		rel = r
	}
	rel = filepath.ToSlash(filepath.Clean(rel))
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") ||
		!filepath.IsLocal(filepath.FromSlash(rel)) || !IsMarkdown(rel) {
		return ""
	}
	return rel
}

func (base *vaultSnapshotSidebarData) actualRel(rel string) (string, bool) {
	if base == nil {
		return rel, false
	}
	if base.wiki != nil {
		if _, ok := base.wiki.exact[rel]; ok {
			return rel, true
		}
	}
	if runtime.GOOS != "linux" {
		if actual, ok := base.relLower[strings.ToLower(rel)]; ok {
			return actual, true
		}
	}
	return rel, false
}

func (s *VaultSnapshot) sidebarEntryFor(base *vaultSnapshotSidebarData, rel string) *VaultNoteEntry {
	if e := s.Notes[rel]; e != nil {
		return e
	}
	if e := base.oversize[rel]; e != nil {
		return e
	}
	if runtime.GOOS != "linux" {
		if actual, ok := base.relLower[strings.ToLower(rel)]; ok && actual != rel {
			if e := s.Notes[actual]; e != nil {
				return e
			}
			return base.oversize[actual]
		}
	}
	return nil
}

func buildActiveSidebarEntry(rel, content string) *VaultNoteEntry {
	raw := []byte(content)
	text := content
	if decoded, err := DecodeText(raw); err == nil {
		text = decoded.Text
	}
	fp := sha256.Sum256(raw)
	source := []byte(text)
	entry := &VaultNoteEntry{
		RelSlash:    rel,
		RawSHA256:   fp,
		Size:        int64(len(raw)),
		OrderedTags: extractMarkdownTags(text),
		CleanText:   text,
	}
	entry.MarkdownLinks = extractVaultMarkdownLinks(rel, fp, source)
	entry.WikiLinkDetails, entry.WikiTargets = extractVaultWikiDetails(rel, fp, source)
	return entry
}

func gatherVaultBacklinks(root, rel string, index map[string][]Backlink, lower map[string][]string) []Backlink {
	rows := cloneBacklinks(index[rel])
	extra := false
	if runtime.GOOS != "linux" {
		for _, key := range lower[strings.ToLower(rel)] {
			if key == rel {
				continue
			}
			if sameReferencePath(root, rel, key) {
				rows = append(rows, index[key]...)
				extra = true
			}
		}
	}
	if extra {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Relative < rows[j].Relative })
	}
	return rows
}

func filterOutRelative(rows []Backlink, rel string) []Backlink {
	if rel == "" || len(rows) == 0 {
		return rows
	}
	out := rows[:0]
	for _, hit := range rows {
		if hit.Relative != rel {
			out = append(out, hit)
		}
	}
	return out
}

func cloneWikiLinkIndex(idx *WikiLinkIndex) *WikiLinkIndex {
	out := &WikiLinkIndex{
		exact:      map[string]struct{}{},
		lower:      map[string]string{},
		byBase:     map[string][]string{},
		byBaseBest: map[string]string{},
	}
	if idx == nil {
		return out
	}
	if idx.exact != nil {
		out.exact = maps.Clone(idx.exact)
	}
	if idx.lower != nil {
		out.lower = maps.Clone(idx.lower)
	}
	if idx.byBaseBest != nil {
		out.byBaseBest = maps.Clone(idx.byBaseBest)
	}
	for k, v := range idx.byBase {
		out.byBase[k] = slices.Clone(v)
	}
	return out
}

func insertSortedRel(rels []string, rel string) []string {
	out := make([]string, 0, len(rels)+1)
	inserted := false
	for _, r := range rels {
		if !inserted && rel < r {
			out = append(out, rel)
			inserted = true
		}
		out = append(out, r)
	}
	if !inserted {
		out = append(out, rel)
	}
	return out
}

// Backlinks returns reverse links for target using the immutable snapshot indexes.
func (s *VaultSnapshot) Backlinks(ctx context.Context, root, target string) ([]Backlink, bool, error) {
	return s.BacklinksWithActive(ctx, root, target, "", "")
}

// BacklinksWithActive returns reverse links for target with an optional unsaved document override.
func (s *VaultSnapshot) BacklinksWithActive(ctx context.Context, root, target, activePath, activeContent string) ([]Backlink, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	rel, err := vaultTargetRel(root, target)
	if err != nil {
		return nil, false, err
	}
	base := s.sidebarIndexes(root)
	activeRel := normalizeVaultActiveRel(root, activePath)
	var rows []Backlink
	if activeRel == "" {
		rows = gatherVaultBacklinks(root, rel, base.backlinks, base.backlinksLower)
	} else {
		rows = s.backlinksWithActive(root, rel, activeRel, activeContent, base)
	}
	incomplete := s.ScanIncomplete || base.incomplete
	if len(rows) > referenceResultLimit {
		rows = rows[:referenceResultLimit]
		incomplete = true
	}
	return rows, incomplete, nil
}

func (s *VaultSnapshot) backlinksWithActive(root, rel, activeRel, activeContent string, base *vaultSnapshotSidebarData) []Backlink {
	if actual, ok := base.actualRel(activeRel); ok {
		activeRel = actual
	}
	markdownRows := filterOutRelative(gatherVaultBacklinks(root, rel, base.markdownBacklinks, base.markdownLower), activeRel)
	wikiRows := filterOutRelative(gatherVaultBacklinks(root, rel, base.wikiBacklinks, base.wikiLower), activeRel)
	entry := buildActiveSidebarEntry(activeRel, activeContent)
	wiki := base.wiki
	if _, ok := base.wiki.exact[activeRel]; !ok {
		wiki = cloneWikiLinkIndex(base.wiki)
		wiki.Add(activeRel)
		wikiRows = nil
		for _, srcRel := range base.wikiRels {
			e := s.sidebarEntryFor(base, srcRel)
			if e == nil {
				continue
			}
			for i, wl := range e.WikiLinkDetails {
				if i >= len(e.WikiTargets) {
					continue
				}
				if resolved, ok := wiki.Resolve(srcRel, e.WikiTargets[i]); ok && sameReferencePath(root, rel, resolved) {
					wikiRows = append(wikiRows, wl)
				}
			}
		}
	}
	for _, l := range entry.MarkdownLinks {
		if sameReferencePath(root, rel, l.Target) {
			markdownRows = append(markdownRows, l.Backlink)
		}
	}
	for i, wl := range entry.WikiLinkDetails {
		if i >= len(entry.WikiTargets) {
			continue
		}
		if resolved, ok := wiki.Resolve(activeRel, entry.WikiTargets[i]); ok && sameReferencePath(root, rel, resolved) {
			wikiRows = append(wikiRows, wl)
		}
	}
	sort.SliceStable(markdownRows, func(i, j int) bool { return markdownRows[i].Relative < markdownRows[j].Relative })
	sort.SliceStable(wikiRows, func(i, j int) bool { return wikiRows[i].Relative < wikiRows[j].Relative })
	return mergeBacklinks(markdownRows, wikiRows)
}

// UnlinkedMentions finds plain-text mentions of target across snapshot notes.
func (s *VaultSnapshot) UnlinkedMentions(ctx context.Context, root, target, activePath, activeContent string) ([]UnlinkedMention, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	rel, err := vaultTargetRel(root, target)
	if err != nil {
		return nil, false, err
	}
	base := s.sidebarIndexes(root)
	activeRel := normalizeVaultActiveRel(root, activePath)
	if activeRel != "" {
		if actual, ok := base.actualRel(activeRel); ok {
			activeRel = actual
		}
	}
	var activeEntry *VaultNoteEntry
	if activeRel != "" {
		activeEntry = buildActiveSidebarEntry(activeRel, activeContent)
	}
	incomplete := s.ScanIncomplete || base.incomplete
	targetText := ""
	if activeRel != "" && (activeRel == rel || sameReferencePath(root, rel, activeRel)) {
		targetText = activeEntry.CleanText
	} else if entry := s.sidebarEntryFor(base, rel); entry != nil {
		targetText = entry.CleanText
		if targetText == "" && entry.Size > 0 {
			text, _, err := readVaultSidebarText(root, entry.RelSlash, vaultFileVersion{Size: entry.Size, ModTimeNano: entry.ModTimeNano})
			if err != nil {
				return nil, true, nil
			}
			targetText = text
		}
	}
	terms := mentionCandidateTerms(rel, targetText)
	if len(terms) == 0 {
		return nil, incomplete, nil
	}
	rels := base.wikiRels
	if activeRel != "" {
		if _, ok := base.actualRel(activeRel); !ok {
			rels = insertSortedRel(rels, activeRel)
		}
	}
	var out []UnlinkedMention
	for _, srcRel := range rels {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if sameReferencePath(root, rel, srcRel) {
			continue
		}
		var text string
		var fp [sha256.Size]byte
		if activeRel != "" && srcRel == activeRel {
			text = activeEntry.CleanText
			fp = activeEntry.RawSHA256
		} else {
			e := s.sidebarEntryFor(base, srcRel)
			if e == nil {
				continue
			}
			text = e.CleanText
			fp = e.RawSHA256
			if text == "" && e.Size > 0 {
				readText, readFP, err := readVaultSidebarText(root, srcRel, vaultFileVersion{Size: e.Size, ModTimeNano: e.ModTimeNano})
				if err != nil {
					incomplete = true
					continue
				}
				text, fp = readText, readFP
			}
		}
		if text == "" {
			continue
		}
		for _, m := range findProseMentions(text, terms) {
			if len(out) >= referenceResultLimit {
				return out, true, nil
			}
			m.Relative = srcRel
			m.Fingerprint = fp
			out = append(out, m)
		}
	}
	return out, incomplete, nil
}

// ScanTags returns aggregated workspace tags from the immutable snapshot indexes.
func (s *VaultSnapshot) ScanTags(ctx context.Context) ([]TagSummary, bool, error) {
	return s.ScanTagsWithActive(ctx, "", "", "")
}

// ScanTagsWithActive returns aggregated tags with an optional unsaved document override.
func (s *VaultSnapshot) ScanTagsWithActive(ctx context.Context, root, activePath, activeContent string) ([]TagSummary, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	base := s.sidebarIndexes(root)
	activeRel := normalizeVaultActiveRel(root, activePath)
	incomplete := s.ScanIncomplete || base.incomplete
	if activeRel == "" {
		return cloneTags(base.tags), incomplete, nil
	}
	if actual, ok := base.actualRel(activeRel); ok {
		activeRel = actual
	}
	activeEntry := buildActiveSidebarEntry(activeRel, activeContent)
	var oldTags []string
	if oldEntry := s.sidebarEntryFor(base, activeRel); oldEntry != nil {
		oldTags = oldEntry.OrderedTags
	}
	if slices.Equal(oldTags, activeEntry.OrderedTags) {
		return cloneTags(base.tags), incomplete, nil
	}
	rels := base.wikiRels
	if _, ok := base.actualRel(activeRel); !ok {
		rels = insertSortedRel(rels, activeRel)
	}
	summaries := buildTagSummaries(rels, func(rel string) []string {
		if rel == activeRel {
			return activeEntry.OrderedTags
		}
		if e := s.sidebarEntryFor(base, rel); e != nil {
			return e.OrderedTags
		}
		return nil
	})
	return summaries, incomplete, nil
}

// SnapshotSeq changes only when a new immutable vault snapshot is published.
func (d *VaultDaemon) SnapshotSeq() uint64 {
	if d == nil {
		return 0
	}
	return d.snapshotSeq.Load()
}

func (d *VaultDaemon) SidebarBacklinks(ctx context.Context, target, activePath, activeContent string) ([]Backlink, bool, error) {
	s := d.Snapshot()
	if s == nil || !s.Ready || s.ScanIncomplete {
		return nil, false, ErrOutsideWorkspace
	}
	return s.BacklinksWithActive(ctx, d.root, target, activePath, activeContent)
}

func (d *VaultDaemon) SidebarUnlinked(ctx context.Context, target, activePath, activeContent string) ([]UnlinkedMention, bool, error) {
	s := d.Snapshot()
	if s == nil || !s.Ready || s.ScanIncomplete {
		return nil, false, ErrOutsideWorkspace
	}
	return s.UnlinkedMentions(ctx, d.root, target, activePath, activeContent)
}

func (d *VaultDaemon) SidebarTags(ctx context.Context, activePath, activeContent string) ([]TagSummary, bool, error) {
	s := d.Snapshot()
	if s == nil || !s.Ready || s.ScanIncomplete {
		return nil, false, ErrOutsideWorkspace
	}
	return s.ScanTagsWithActive(ctx, d.root, activePath, activeContent)
}

// maxVaultSidebarBytes bounds on-demand sidebar reads for oversize or uncached notes.
const maxVaultSidebarBytes = 16 << 20

// vaultSidebarBeforeReadHook lets tests simulate a concurrent rewrite between
// the version check and the bounded read.
var vaultSidebarBeforeReadHook func()

func loadSidebarEntry(root, rel string, expected vaultFileVersion) (*VaultNoteEntry, error) {
	raw, fp, info, err := readVaultSidebarFile(root, rel, expected)
	if err != nil {
		return nil, err
	}
	decoded, err := DecodeText(raw)
	if err != nil {
		return nil, err
	}
	text := decoded.Text
	source := []byte(text)
	entry := &VaultNoteEntry{
		RelSlash:    rel,
		AbsPath:     filepath.Join(root, filepath.FromSlash(rel)),
		Size:        int64(len(raw)),
		ModTimeNano: info.ModTime().UnixNano(),
		RawSHA256:   fp,
		OrderedTags: extractMarkdownTags(text),
		CleanText:   text,
	}
	entry.MarkdownLinks = extractVaultMarkdownLinks(rel, fp, source)
	entry.WikiLinkDetails, entry.WikiTargets = extractVaultWikiDetails(rel, fp, source)
	return entry, nil
}

// readVaultSidebarFile reads a note through a workspace root handle with the
// same identity and revision checks as the cold reference scanner. The body and
// fingerprint always come from the same verified read.
func readVaultSidebarFile(root, rel string, expected vaultFileVersion) ([]byte, [sha256.Size]byte, os.FileInfo, error) {
	relOS := filepath.FromSlash(rel)
	if !filepath.IsLocal(relOS) {
		return nil, [sha256.Size]byte{}, nil, ErrOutsideWorkspace
	}
	vaultSidebarReadCount.Add(1)
	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		return nil, [sha256.Size]byte{}, nil, err
	}
	defer rootHandle.Close()
	info, err := rootHandle.Lstat(relOS)
	if err != nil {
		return nil, [sha256.Size]byte{}, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, [sha256.Size]byte{}, nil, ErrOutsideWorkspace
	}
	if info.Size() > maxVaultSidebarBytes {
		return nil, [sha256.Size]byte{}, nil, ErrDocumentTooLarge
	}
	if expected.Size > 0 || expected.ModTimeNano != 0 {
		if info.Size() != expected.Size || info.ModTime().UnixNano() != expected.ModTimeNano {
			return nil, [sha256.Size]byte{}, nil, ErrConflict
		}
	}
	if hook := vaultSidebarBeforeReadHook; hook != nil {
		hook()
	}
	raw, err := readReferenceSource(rootHandle, relOS, info)
	if err != nil {
		return nil, [sha256.Size]byte{}, nil, err
	}
	return raw, sha256.Sum256(raw), info, nil
}

func readVaultSidebarText(root, rel string, expected vaultFileVersion) (string, [sha256.Size]byte, error) {
	raw, fp, _, err := readVaultSidebarFile(root, rel, expected)
	if err != nil {
		return "", [sha256.Size]byte{}, err
	}
	decoded, err := DecodeText(raw)
	if err != nil {
		return "", [sha256.Size]byte{}, err
	}
	return decoded.Text, fp, nil
}

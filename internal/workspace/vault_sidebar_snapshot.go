package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yuin/goldmark/ast"
)

// vaultFileVersion identifies the file revision an oversize sidebar entry was built from.
type vaultFileVersion struct {
	Size        int64
	ModTimeNano int64
}

// VaultSnapshot is an immutable point-in-time index snapshot safe for lock-free UI reads.
type VaultSnapshot struct {
	Notes            map[string]*VaultNoteEntry
	SortedRels       []string
	DocFreq          map[string]int
	TotalChunks      int
	AvgChunkLen      float64
	Ready            bool
	FullTextComplete bool
	OversizeRels     []string
	ScanIncomplete   bool
	oversizeMeta     map[string]vaultFileVersion
	sidebar          *vaultSnapshotSidebarData
	sidebarOnce      sync.Once
	root             string
	Seq              uint64
}

// VaultMarkdownLink is the immutable, fully located form of one Markdown link.
type VaultMarkdownLink struct {
	Target   string
	Backlink Backlink
}

// vaultSnapshotSidebarData contains precomputed reverse and tag indexes.
type vaultSnapshotSidebarData struct {
	backlinks         map[string][]Backlink
	backlinksLower    map[string][]string
	markdownBacklinks map[string][]Backlink
	markdownLower     map[string][]string
	wikiBacklinks     map[string][]Backlink
	wikiLower         map[string][]string
	tags              []TagSummary
	wiki              *WikiLinkIndex
	wikiRels          []string
	relLower          map[string]string
	oversize          map[string]*VaultNoteEntry
	incomplete        bool
}

func buildVaultNoteEntryWithRaw(absRoot, relSlash, fileName string, size, mtime int64, raw, clean []byte, includeSectionTokens bool, keepClean bool) *VaultNoteEntry {
	entry := buildVaultNoteEntryWithOptions(absRoot, relSlash, fileName, size, mtime, clean, includeSectionTokens)
	fp := sha256.Sum256(raw)
	entry.RawSHA256 = fp
	entry.OrderedTags = extractMarkdownTags(entry.CleanText)
	entry.MarkdownLinks = extractVaultMarkdownLinks(relSlash, fp, clean)
	entry.WikiLinkDetails, entry.WikiTargets = extractVaultWikiDetails(relSlash, fp, clean)
	if !keepClean {
		entry.CleanText = ""
	}
	return entry
}

func extractVaultMarkdownLinks(rel string, fp [sha256.Size]byte, source []byte) []VaultMarkdownLink {
	var out []VaultMarkdownLink
	if !bytes.Contains(source, []byte("](")) && !bytes.Contains(source, []byte("]:")) {
		return out
	}
	lineStart, lineNo := 0, 1
	_ = WalkMarkdownReferences(context.Background(), source, func(node ast.Node) error {
		link, ok := node.(*ast.Link)
		if !ok {
			return nil
		}
		offset := link.Pos()
		if offset < lineStart || offset >= len(source) {
			return nil
		}
		for {
			n := bytes.IndexByte(source[lineStart:offset], '\n')
			if n < 0 {
				break
			}
			lineStart += n + 1
			lineNo++
		}
		end := bytes.IndexByte(source[offset:], '\n')
		if end < 0 {
			end = len(source) - offset
		}
		line := bytes.TrimSuffix(source[lineStart:offset+end], []byte{'\r'})
		target := MarkdownReferencePath(rel, link.Destination)
		if target == "" {
			return nil
		}
		out = append(out, VaultMarkdownLink{Target: target, Backlink: Backlink{
			Relative: rel, Line: lineNo, ByteOffset: offset,
			Context: searchPreview(line, offset-lineStart), Fingerprint: fp,
		}})
		return nil
	})
	return out
}

func extractVaultWikiDetails(rel string, fp [sha256.Size]byte, source []byte) ([]Backlink, []string) {
	var out []Backlink
	var targets []string
	for _, wl := range ParseWikiLinks(source) {
		if wl.Embed || wl.Target == "" {
			continue
		}
		end := bytes.IndexByte(source[wl.Start:], '\n')
		if end < 0 {
			end = len(source) - wl.Start
		}
		line := bytes.TrimSuffix(source[wl.LineStart:wl.Start+end], []byte{'\r'})
		targets = append(targets, wl.Target)
		out = append(out, Backlink{
			Relative: rel, Line: wl.Line, ByteOffset: wl.Start,
			Context: searchPreview(line, wl.Start-wl.LineStart), Fingerprint: fp,
		})
	}
	return out, targets
}

func (s *VaultSnapshot) sidebarIndexes(root string) *vaultSnapshotSidebarData {
	if s == nil {
		return &vaultSnapshotSidebarData{
			backlinks:         map[string][]Backlink{},
			markdownBacklinks: map[string][]Backlink{},
			wikiBacklinks:     map[string][]Backlink{},
			tags:              []TagSummary{},
		}
	}
	if root == "" {
		root = s.root
	}
	s.sidebarOnce.Do(func() {
		idx := &vaultSnapshotSidebarData{
			backlinks:         make(map[string][]Backlink),
			markdownBacklinks: make(map[string][]Backlink),
			wikiBacklinks:     make(map[string][]Backlink),
			relLower:          make(map[string]string),
			oversize:          make(map[string]*VaultNoteEntry),
		}
		rels := make([]string, 0, len(s.SortedRels)+len(s.OversizeRels))
		rels = append(rels, s.SortedRels...)
		rels = append(rels, s.OversizeRels...)
		slices.Sort(rels)
		rels = slices.Compact(rels)
		idx.wikiRels = rels
		for _, rel := range s.OversizeRels {
			e, err := loadSidebarEntry(root, rel, s.oversizeMeta[rel])
			if err != nil {
				idx.incomplete = true
				continue
			}
			idx.oversize[rel] = e
		}
		idx.wiki = NewWikiLinkIndex(rels)
		for _, rel := range rels {
			idx.relLower[strings.ToLower(rel)] = rel
			e := s.Notes[rel]
			if e == nil {
				e = idx.oversize[rel]
			}
			if e == nil {
				continue
			}
			for _, l := range e.MarkdownLinks {
				idx.markdownBacklinks[l.Target] = append(idx.markdownBacklinks[l.Target], l.Backlink)
			}
			for i, wl := range e.WikiLinkDetails {
				if i >= len(e.WikiTargets) {
					continue
				}
				if target, ok := idx.wiki.Resolve(rel, e.WikiTargets[i]); ok {
					idx.wikiBacklinks[target] = append(idx.wikiBacklinks[target], wl)
				}
			}
		}
		sortBacklinkMap(idx.markdownBacklinks)
		sortBacklinkMap(idx.wikiBacklinks)
		targets := make(map[string]struct{}, len(idx.markdownBacklinks)+len(idx.wikiBacklinks))
		for k := range idx.markdownBacklinks {
			targets[k] = struct{}{}
		}
		for k := range idx.wikiBacklinks {
			targets[k] = struct{}{}
		}
		for k := range targets {
			idx.backlinks[k] = mergeBacklinks(idx.markdownBacklinks[k], idx.wikiBacklinks[k])
		}
		idx.markdownLower = lowerKeyIndex(idx.markdownBacklinks)
		idx.wikiLower = lowerKeyIndex(idx.wikiBacklinks)
		idx.backlinksLower = lowerKeyIndex(idx.backlinks)
		idx.tags = buildTagSummaries(rels, func(rel string) []string {
			if e := s.Notes[rel]; e != nil {
				return e.OrderedTags
			}
			if e := idx.oversize[rel]; e != nil {
				return e.OrderedTags
			}
			return nil
		})
		s.sidebar = idx
	})
	return s.sidebar
}

func sortBacklinkMap(m map[string][]Backlink) {
	for k := range m {
		rows := m[k]
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Relative < rows[j].Relative })
	}
}

func mergeBacklinks(markdownRows, wikiRows []Backlink) []Backlink {
	if len(markdownRows) == 0 && len(wikiRows) == 0 {
		return nil
	}
	out := make([]Backlink, 0, len(markdownRows)+len(wikiRows))
	out = append(out, markdownRows...)
	out = append(out, wikiRows...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Relative < out[j].Relative })
	return out
}

func lowerKeyIndex(m map[string][]Backlink) map[string][]string {
	out := make(map[string][]string, len(m))
	for k := range m {
		lower := strings.ToLower(k)
		out[lower] = append(out[lower], k)
	}
	return out
}

func buildTagSummaries(rels []string, tagsFor func(string) []string) []TagSummary {
	byLower := make(map[string]*TagSummary)
	for _, rel := range rels {
		for _, tag := range tagsFor(rel) {
			key := strings.ToLower(tag)
			entry := byLower[key]
			if entry == nil {
				entry = &TagSummary{Name: tag}
				byLower[key] = entry
			}
			entry.Files = append(entry.Files, rel)
		}
	}
	out := make([]TagSummary, 0, len(byLower))
	for _, entry := range byLower {
		out = append(out, *entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Files) != len(out[j].Files) {
			return len(out[i].Files) > len(out[j].Files)
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func cloneBacklinks(in []Backlink) []Backlink { return append([]Backlink(nil), in...) }

func cloneTags(in []TagSummary) []TagSummary {
	out := make([]TagSummary, len(in))
	for i := range in {
		out[i] = TagSummary{Name: in[i].Name, Files: append([]string(nil), in[i].Files...)}
	}
	return out
}

func vaultSnapshotFullTextComplete(notes map[string]*VaultNoteEntry) bool {
	for _, e := range notes {
		if e != nil && e.CleanText == "" && e.Size > 0 {
			return false
		}
	}
	return true
}

func (d *VaultDaemon) snapshotOversizeRelsLocked() []string {
	out := make([]string, 0, len(d.oversizeRels))
	for rel := range d.oversizeRels {
		out = append(out, rel)
	}
	for rel, e := range d.notes {
		if e != nil && e.Size > 2<<20 && e.Size <= 16<<20 {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (d *VaultDaemon) snapshotOversizeMetaLocked() map[string]vaultFileVersion {
	meta := make(map[string]vaultFileVersion, len(d.oversizeRels))
	for rel, version := range d.oversizeRels {
		meta[rel] = version
	}
	for rel, e := range d.notes {
		if e != nil && e.Size > 2<<20 && e.Size <= 16<<20 {
			if _, ok := meta[rel]; !ok {
				meta[rel] = vaultFileVersion{Size: e.Size, ModTimeNano: e.ModTimeNano}
			}
		}
	}
	return meta
}

// VaultSidebarReadCount exposes the snapshot query read counter for tests and benchmarks.
// Ready snapshot queries never increment it unless reading oversize or uncached notes.
var vaultSidebarReadCount atomic.Int64

func ResetVaultSidebarReadCount()  { vaultSidebarReadCount.Store(0) }
func VaultSidebarReadCount() int64 { return vaultSidebarReadCount.Load() }

func isIndexedSection(sec VaultSectionChunk) bool {
	return len(sec.Tokens) > 0 || sec.Length > 0
}

func entryTokenCount(entry *VaultNoteEntry) int64 {
	if entry == nil {
		return 0
	}
	var total int64
	for _, sec := range entry.Sections {
		total += int64(len(sec.Tokens))
	}
	return total
}

func noteHasDocFreqTokens(entry *VaultNoteEntry) bool {
	if entry == nil {
		return false
	}
	for _, sec := range entry.Sections {
		if isIndexedSection(sec) && len(sec.Tokens) > 0 {
			return true
		}
	}
	return false
}

func sameSectionTokenKeys(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for tok := range a {
		if _, ok := b[tok]; !ok {
			return false
		}
	}
	return true
}

func computeDocFreqDelta(old, next *VaultNoteEntry) map[string]int {
	if old == nil && next == nil {
		return nil
	}
	if old != nil && next != nil && len(old.Sections) == len(next.Sections) {
		allSame := true
		for i := range old.Sections {
			aIdx := isIndexedSection(old.Sections[i])
			bIdx := isIndexedSection(next.Sections[i])
			if aIdx != bIdx {
				allSame = false
				break
			}
			if aIdx && !sameSectionTokenKeys(old.Sections[i].Tokens, next.Sections[i].Tokens) {
				allSame = false
				break
			}
		}
		if allSame {
			return nil
		}
	}
	var delta map[string]int
	if next != nil {
		for _, sec := range next.Sections {
			if !isIndexedSection(sec) || len(sec.Tokens) == 0 {
				continue
			}
			if delta == nil {
				delta = make(map[string]int, len(sec.Tokens))
			}
			for tok := range sec.Tokens {
				delta[tok]++
			}
		}
	}
	if old != nil {
		for _, sec := range old.Sections {
			if !isIndexedSection(sec) || len(sec.Tokens) == 0 {
				continue
			}
			if delta == nil {
				delta = make(map[string]int, len(sec.Tokens))
			}
			for tok := range sec.Tokens {
				if v := delta[tok] - 1; v == 0 {
					delete(delta, tok)
				} else {
					delta[tok] = v
				}
			}
		}
	}
	if len(delta) == 0 {
		return nil
	}
	return delta
}

func (d *VaultDaemon) rebuildCorpusStatsLocked() {
	rels := make([]string, 0, len(d.notes))
	dfCap := max(64, min(len(d.notes)*4, 65536))
	df := make(map[string]int, dfCap)
	totalChunks := 0
	totalLen := 0
	var totalBytes int64
	var totalClean int64
	var totalTokens int64
	for rel, entry := range d.notes {
		rels = append(rels, rel)
		if entry == nil {
			continue
		}
		totalBytes += entry.Size
		totalClean += int64(len(entry.CleanText))
		for _, sec := range entry.Sections {
			if !isIndexedSection(sec) {
				continue
			}
			totalChunks++
			totalLen += sec.Length
			totalTokens += int64(len(sec.Tokens))
			for tok := range sec.Tokens {
				df[tok]++
			}
		}
	}
	slices.Sort(rels)
	d.sortedRels = rels
	d.relsDirty = false
	d.docFreq = df
	d.totalChunks = totalChunks
	d.totalChunkLen = totalLen
	d.totalTextBytes = totalBytes
	d.totalCleanText = totalClean
	d.totalSectionTokens = totalTokens
	if totalChunks > 0 {
		d.avgChunkLen = float64(totalLen) / float64(totalChunks)
	} else {
		d.avgChunkLen = 1
	}
	// Hand ownership of freshly built rels and df straight to the snapshot (no redundant clones);
	// any future in-place mutation clones once via ensureMutableLocked.
	d.notesShared = true
	d.docFreqShared = true
	d.scanReady = true
	seq := d.snapshotSeq.Add(1)
	d.snap.Store(&VaultSnapshot{
		Notes:            d.notes,
		SortedRels:       rels,
		DocFreq:          df,
		TotalChunks:      totalChunks,
		AvgChunkLen:      d.avgChunkLen,
		Ready:            true,
		Seq:              seq,
		FullTextComplete: vaultSnapshotFullTextComplete(d.notes),
		OversizeRels:     d.snapshotOversizeRelsLocked(),
		ScanIncomplete:   d.scanIncomplete,
		oversizeMeta:     d.snapshotOversizeMetaLocked(),
		root:             d.root,
	})
	d.snapshotPublishes.Add(1)
}

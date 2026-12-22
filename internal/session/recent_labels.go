package session

import (
	"path/filepath"
	"strings"
)

// DisplayDocumentTitle strips trailing .md or .markdown extensions case-insensitively
// when !showExt and the remaining base filename is non-empty.
func DisplayDocumentTitle(title string, showExt bool) string {
	if showExt || title == "" {
		return title
	}
	for _, ext := range []string{".markdown", ".md"} {
		if len(title) > len(ext) && strings.EqualFold(title[len(title)-len(ext):], ext) {
			trimmed := title[:len(title)-len(ext)]
			base := trimmed
			if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
				base = base[idx+1:]
			}
			if strings.TrimSpace(base) != "" {
				return trimmed
			}
		}
	}
	return title
}

func (p *Preferences) NavigationDocumentTitle(title string) string {
	return DisplayDocumentTitle(title, !p.HideNavigationExtensions)
}

func RecentPathBase(path string) string {
	cleaned := filepath.Clean(path)
	base := filepath.Base(cleaned)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return cleaned
	}
	return base
}

func RecentLabels(paths []string) []string {
	labels := make([]string, len(paths))
	if len(paths) == 0 {
		return labels
	}
	cleaned := make([]string, len(paths))
	depths := make([]int, len(paths))
	for i, path := range paths {
		cleaned[i] = filepath.Clean(path)
		depths[i] = 1
		labels[i] = recentPathSuffix(cleaned[i], 1)
	}
	for {
		counts := make(map[string]int, len(paths))
		for _, label := range labels {
			counts[label]++
		}
		expanded := false
		for i, label := range labels {
			if counts[label] <= 1 {
				continue
			}
			next := recentPathSuffix(cleaned[i], depths[i]+1)
			if next != label {
				depths[i]++
				labels[i] = next
				expanded = true
			}
		}
		if !expanded {
			break
		}
	}
	return labels
}

func recentPathSuffix(cleaned string, depth int) string {
	if depth <= 1 {
		return RecentPathBase(cleaned)
	}
	parts := make([]string, 0, depth)
	cur := cleaned
	for len(parts) < depth {
		base := filepath.Base(cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			if len(parts) == 0 {
				return cur
			}
			if vol := filepath.VolumeName(cur); vol != "" {
				parts = append(parts, vol)
			}
			break
		}
		if base != "" && base != "." && base != string(filepath.Separator) {
			parts = append(parts, base)
		}
		cur = parent
	}
	if len(parts) == 0 {
		return cleaned
	}
	for left, right := 0, len(parts)-1; left < right; left, right = left+1, right-1 {
		parts[left], parts[right] = parts[right], parts[left]
	}
	return strings.Join(parts, "/")
}

func TabDisplayLabels(tabs []*Document, local func(string, string) string) []string {
	labels := make([]string, len(tabs))
	if len(tabs) == 0 {
		return labels
	}
	diskGroups := make(map[string][]int)
	diskBases := make(map[string]bool)
	for i, doc := range tabs {
		if doc == nil {
			continue
		}
		labels[i] = doc.Title
		if doc.Path != "" {
			base := strings.ToLower(RecentPathBase(filepath.Clean(doc.Path)))
			diskGroups[base] = append(diskGroups[base], i)
			diskBases[base] = true
			if doc.Title != "" {
				diskBases[strings.ToLower(doc.Title)] = true
			}
		}
	}
	for _, indices := range diskGroups {
		if len(indices) <= 1 {
			continue
		}
		paths := make([]string, len(indices))
		for k, idx := range indices {
			paths[k] = tabs[idx].Path
		}
		disambiguated := RecentLabels(paths)
		for k, idx := range indices {
			if disambiguated[k] != "" {
				labels[idx] = disambiguated[k]
			}
		}
	}
	unsavedSuffix := local(" (未保存)", " (unsaved)")
	for i, doc := range tabs {
		if doc != nil && doc.Path == "" && diskBases[strings.ToLower(doc.Title)] {
			labels[i] = doc.Title + unsavedSuffix
		}
	}
	return labels
}

func TabTooltipHint(doc *Document, local func(string, string) string) string {
	if doc == nil {
		return ""
	}
	if doc.Path != "" {
		return doc.Path
	}
	return doc.Title + local("（未保存）", " (unsaved)")
}

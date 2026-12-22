package session

import (
	"cmp"
	"slices"
	"strings"
)

const (
	BundledCodeFamily = "JetBrains Mono"
	OpenSansFamily    = "Open Sans"
)

var editorialSerifFamilies = []string{
	"Songti SC",
	"STSong",
	"Source Han Serif SC",
	"Source Han Serif CN",
	"Noto Serif CJK SC",
	"Noto Serif SC",
	"SimSun",
	"NSimSun",
	"Charter",
	"Georgia",
	"Iowan Old Style",
	"Times New Roman",
	"Liberation Serif",
	"DejaVu Serif",
}

var editorialMonoFamilies = []string{
	BundledCodeFamily,
	"SF Mono",
	"Menlo",
	"Cascadia Mono",
	"Consolas",
	"Monaco",
	"Liberation Mono",
	"DejaVu Sans Mono",
	"Courier New",
}

func NormalizeBodyFont(value string) string {
	switch value {
	case "serif", "mono":
		return value
	default:
		return ""
	}
}

func ResolveBodyFontFamily(bodyFont string, installed []string) string {
	norm := NormalizeBodyFont(bodyFont)
	if norm == "" {
		return ""
	}
	byLower := make(map[string]string, len(installed))
	for _, fam := range installed {
		trimmed := strings.TrimSpace(fam)
		if trimmed != "" {
			key := strings.ToLower(trimmed)
			if _, exists := byLower[key]; !exists {
				byLower[key] = trimmed
			}
		}
	}
	var candidates []string
	var fallback string
	if norm == "serif" {
		candidates = editorialSerifFamilies
		fallback = "Georgia"
	} else {
		candidates = editorialMonoFamilies
		fallback = "Courier New"
	}
	for _, want := range candidates {
		if match, ok := byLower[strings.ToLower(want)]; ok {
			return match
		}
	}
	return fallback
}

type FontSlot uint8

const (
	FontUI FontSlot = iota
	FontBody
	FontCode
)

type FontChoice struct {
	Family    string
	Available bool
}

func InstalledFontChoices(installed []string, query string) []FontChoice {
	query = strings.ToLower(strings.TrimSpace(query))
	seen := make(map[string]bool, len(installed))
	var choices []FontChoice
	for _, name := range installed {
		family := strings.TrimSpace(name)
		key := strings.ToLower(family)
		if key == "" || seen[key] || !strings.Contains(key, query) {
			continue
		}
		seen[key] = true
		choices = append(choices, FontChoice{Family: family, Available: true})
	}
	slices.SortFunc(choices, func(first, second FontChoice) int {
		return strings.Compare(strings.ToLower(first.Family), strings.ToLower(second.Family))
	})
	return choices
}

// Show the bundled family first, then other recommended installed fonts.
func fontChoiceRank(slot FontSlot, family string) int {
	primary := OpenSansFamily
	if slot == FontCode {
		primary = BundledCodeFamily
	}
	if strings.EqualFold(family, primary) {
		return 0
	}
	candidates := editorialSerifFamilies
	if slot == FontCode {
		if strings.EqualFold(family, "Sarasa Mono SC") || strings.EqualFold(family, "等距更纱黑体 SC") {
			return 1
		}
		candidates = editorialMonoFamilies
	} else if slot == FontUI {
		candidates = []string{"Inter", "SF Pro Text", "Segoe UI", "PingFang SC", "Noto Sans CJK SC", "Noto Sans"}
	}
	if slices.ContainsFunc(candidates, func(candidate string) bool { return strings.EqualFold(candidate, family) }) {
		return 1
	}
	return 2
}

func RecommendedFont(slot FontSlot, family string) bool {
	return fontChoiceRank(slot, family) < 2
}

func FontAvailable(installed []string, family string) bool {
	if installed == nil {
		return true // Font enumeration has not completed yet.
	}
	for _, name := range installed {
		if strings.EqualFold(family, name) {
			return true
		}
	}
	return false
}

func (next *Preferences) SetFontFamily(slot FontSlot, family string) bool {
	family = strings.TrimSpace(family)
	if strings.EqualFold(next.FontFamily(slot), family) {
		return false
	}
	switch slot {
	case FontBody:

		next.BodyFontFamily = family
	case FontCode:

		next.CodeFontFamily = family
	default:
		next.UIFontFamily = family
	}
	return true
}

func (p *Preferences) FontFamily(slot FontSlot) string {
	switch slot {
	case FontBody:
		return p.BodyFontFamily
	case FontCode:
		return p.CodeFontFamily
	default:
		return p.UIFontFamily
	}
}

func (p *Preferences) FontChoices(slot FontSlot, installed []string, query string) []FontChoice {
	choices := InstalledFontChoices(installed, query)
	if query == "" {
		slices.SortStableFunc(choices, func(first, second FontChoice) int {
			return cmp.Compare(fontChoiceRank(slot, first.Family), fontChoiceRank(slot, second.Family))
		})
		choices = append([]FontChoice{{Available: true}}, choices...)
	}
	stored := p.FontFamily(slot)
	if stored != "" && strings.Contains(strings.ToLower(stored), strings.ToLower(query)) &&
		!slices.ContainsFunc(choices, func(choice FontChoice) bool { return strings.EqualFold(choice.Family, stored) }) {
		choices = append([]FontChoice{{Family: stored}}, choices...)
	}
	return choices
}

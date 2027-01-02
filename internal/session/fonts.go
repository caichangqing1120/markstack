package session

import (
	"cmp"
	"slices"
	"strings"

	"markstack/internal/i18n"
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

type FontInfo struct {
	IsMonospace, IsSymbol, SupportsCJK bool
}

type FontTraits map[string]FontInfo

type FontChoice struct {
	FontInfo
	Family    string
	Available bool
}

func (c FontChoice) rank(slot FontSlot) int {
	if c.IsSymbol {
		return 4
	}
	if rank := fontChoiceRank(slot, c.Family); rank < 2 {
		return rank
	}
	if slot == FontCode && c.IsMonospace || slot != FontCode && c.SupportsCJK {
		return 2
	}
	return 3
}

func (c FontChoice) Description(slot FontSlot, locale i18n.Locale) string {
	if !c.Available {
		return i18n.Text(locale, "ui.not.installed.system.fallback")
	}
	if c.IsSymbol {
		return i18n.Text(locale, "font.symbols")
	}
	var labels []string
	if RecommendedFont(slot, c.Family) {
		labels = append(labels, i18n.Text(locale, "ui.recommended"))
	}
	if c.SupportsCJK {
		labels = append(labels, i18n.Text(locale, "font.cjk"))
	}
	if c.IsMonospace {
		labels = append(labels, i18n.Text(locale, "publication.mono"))
	}
	return strings.Join(labels, " · ")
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
	return p.FontChoicesWithTraits(slot, installed, query, nil)
}

func (p *Preferences) FontChoicesWithTraits(slot FontSlot, installed []string, query string, traits FontTraits) []FontChoice {
	choices := InstalledFontChoices(installed, query)
	for i := range choices {
		choices[i].FontInfo = traits[choices[i].Family]
	}
	if query == "" {
		slices.SortStableFunc(choices, func(first, second FontChoice) int {
			return cmp.Compare(first.rank(slot), second.rank(slot))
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

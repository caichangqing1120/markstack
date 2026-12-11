package main

import (
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/i18n"
)

var (
	languageTraditionalID = controlTree.ID(page, "language-traditional")
	languageJapaneseID    = controlTree.ID(page, "language-japanese")
	languageKoreanID      = controlTree.ID(page, "language-korean")
	// This is the platform persistence boundary. Preview never calls it.
	syncNativeLocale = setNativeLocale
)

type languagePreview struct {
	value            string
	hovered, blocked gfx.ID
	hoverDue         time.Duration
}

func (state *model) effectiveLocale() i18n.Locale {
	preference := state.preferences.Language
	if state.settingsOpen && state.settings.section == settingsGeneral && state.settings.localePreview.value != "" {
		preference = state.settings.localePreview.value
	}
	locale, err := i18n.ParseLocale(preference)
	if err != nil {
		locale = i18n.System // A model without loaded preferences keeps the default.
	}
	system := state.systemLocale
	if system == "" && state.systemEnglish {
		system = i18n.English // Existing injected/test models may only supply this flag.
	}
	var preferred []string
	if system != "" {
		preferred = []string{string(system)}
	}
	return i18n.Resolve(locale, preferred)
}

func (state *model) chineseUI() bool {
	locale := state.effectiveLocale()
	return locale == i18n.ZhCN || locale == i18n.ZhTW
}

func (state *model) languageChoices() []settingOption {
	hint := state.local("悬停或方向键预览，Enter 确认，Esc 撤销", "Hover or use arrow keys to preview; Enter applies, Esc reverts")
	return []settingOption{
		{languageSystemID, "system", state.local("跟随系统", "System"), hint},
		{languageChineseID, "zh-CN", "简体中文", "简体中文 · " + hint},
		{languageTraditionalID, "zh-TW", "繁體中文", "繁體中文 · " + hint},
		{languageEnglishID, "en", "English", "English · " + hint},
		{languageJapaneseID, "ja", "日本語", "日本語 · " + hint},
		{languageKoreanID, "ko", "한국어", "한국어 · " + hint},
	}
}

func (state *model) cancelLanguagePreview() {
	preview := &state.settings.localePreview
	if preview.value != "" {
		preview.value = ""
		preview.blocked = preview.hovered
		state.invalidator.Invalidate()
	}
}

func (state *model) previewLanguage(value string) {
	if value == state.preferences.Language {
		state.cancelLanguagePreview()
		return
	}
	if state.settings.localePreview.value != value {
		state.settings.localePreview.value = value
		state.invalidator.Invalidate()
	}
}

func (state *model) commitLanguage(value string) {
	if value != state.preferences.Language {
		next := state.preferences
		next.Language = value
		state.changeSettings(next)
	}
	if state.preferences.Language == value {
		state.cancelLanguagePreview()
	}
}

// Two rows keep all six choices reachable at the existing minimum width and
// preserve the existing language control IDs. Neither hovering nor focus writes
// preferences; clicking or Enter commits the chosen value.
func (view settingsView) languageOptions(bounds ui.Rect) {
	state := view.state
	choices := state.languageChoices()
	preview := &state.settings.localePreview
	hovered := view.canvas.Hovered()
	if preview.hovered != hovered {
		preview.hovered, preview.blocked = hovered, gfx.ID{}
		preview.hoverDue = view.canvas.Now() + time.Second
	}
	if hovered != preview.blocked {
		for _, choice := range choices {
			if choice.id == hovered {
				if remaining := preview.hoverDue - view.canvas.Now(); remaining > 0 {
					view.canvas.RequestFrameIn(remaining)
				} else {
					state.previewLanguage(choice.value)
				}
				break
			}
		}
	}
	current := state.preferences.Language
	if preview.value != "" {
		current = preview.value
	}
	view.segments(bounds, current, choices[:3], true, state.commitLanguage)
	bounds.Y += view.rowH()
	view.segments(bounds, current, choices[3:], true, state.commitLanguage)
}

func (state *model) onLanguagePreviewKey(event gfx.KeyEvent) gfx.EventResult {
	if !state.settingsOpen || state.settings.section != settingsGeneral {
		return gfx.EventResult{}
	}
	preview := &state.settings.localePreview
	choices := state.languageChoices()
	index := -1
	hovering := false
	for candidate, choice := range choices {
		if choice.id == event.Target {
			index = candidate
		}
		if choice.id == preview.hovered && choice.value != state.preferences.Language {
			hovering = true
		}
	}
	if event.Key == gfx.KeyEscape && (preview.value != "" || hovering && preview.hovered != preview.blocked) {
		if !event.Release {
			state.cancelLanguagePreview()
			preview.blocked = preview.hovered
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if index < 0 || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	if event.Release {
		return gfx.EventResult{Handled: true}
	}
	switch event.Key {
	case gfx.KeyLeft, gfx.KeyUp:
		index = (index + len(choices) - 1) % len(choices)
	case gfx.KeyRight, gfx.KeyDown:
		index = (index + 1) % len(choices)
	case gfx.KeyHome:
		index = 0
	case gfx.KeyEnd:
		index = len(choices) - 1
	case gfx.KeyEnter:
		value := choices[index].value
		if preview.value != "" {
			value = preview.value
		}
		state.commitLanguage(value)
		return gfx.EventResult{Handled: true, Repaint: true}
	default:
		return gfx.EventResult{}
	}
	preview.blocked = preview.hovered
	state.previewLanguage(choices[index].value)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: choices[index].id, FocusVisible: true}
}

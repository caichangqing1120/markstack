package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
)

func (state *model) onSettingsShortcut(event gfx.KeyEvent) gfx.EventResult {
	if state.settingsOpen && state.settings.capturing == keybindings.None && !state.settings.confirmingShortcuts() &&
		!event.Release && state.preferences.Shortcuts.Matches(keybindings.AppSettings, keybindingsEvent(event)) && state.pendingFormatCompositionFocus().IsZero() {
		state.dismissSettings()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if !state.settingsOpen || state.settings.section != settingsShortcuts || state.settings.capturing == keybindings.None || state.settings.confirmingShortcuts() {
		return gfx.EventResult{Handled: state.settingsOpen}
	}
	return state.captureSettingsShortcut(event)
}
func (state *model) onSettingsKey(event gfx.KeyEvent) gfx.EventResult {
	if result := state.onFontPickerKey(event); result.Handled {
		return result
	}
	if result := state.onLanguagePreviewKey(event); result.Handled {
		return result
	}
	if !state.settingsOpen || state.settings.section != settingsShortcuts {
		return gfx.EventResult{}
	}
	if state.settings.confirmingShortcuts() {
		// A confirmation owns the keyboard; Escape reaches its Cancel.
		state.settings.capturing = keybindings.None
		return gfx.EventResult{}
	}
	if state.settings.capturing == keybindings.None {
		return shortcutSettingsNavigationKey(state, event)
	}
	if event.Release {
		return gfx.EventResult{Handled: true}
	}
	if event.Key == gfx.KeyEscape {
		state.settings.capturing = keybindings.None
		state.settings.feedback = ""
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return state.captureSettingsShortcut(event)
}

// shortcutSettingsNavigationKey moves between the style options with the
// arrow, Home and End keys, applying each at once, and clears the shortcut
// search on Escape before Escape closes anything else.
func shortcutSettingsNavigationKey(state *model, event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	panel := &state.settings.shortcuts
	if event.Key == gfx.KeyEscape && event.Target == shortcutSearchID && panel.search != nil {
		if _, composing := panel.search.Composition(); composing {
			// The input method owns Escape while it composes; the page
			// stays open.
			return gfx.EventResult{Handled: true}
		}
	}
	if event.Key == gfx.KeyEscape && event.Target == shortcutSearchID && panel.query() != "" {
		panel.search = text.NewEditor("")
		return gfx.EventResult{Handled: true, Repaint: true, Focus: shortcutSearchID}
	}
	index, ok := event.Target.In(shortcutStyleButtons)
	if !ok {
		return gfx.EventResult{}
	}
	styles := keybindings.Styles()
	next := index
	switch event.Key {
	case gfx.KeyLeft:
		next = max(0, index-1)
	case gfx.KeyRight:
		next = min(len(styles)-1, index+1)
	case gfx.KeyHome:
		next = 0
	case gfx.KeyEnd:
		next = len(styles) - 1
	default:
		return gfx.EventResult{}
	}
	style := styles[next]
	if style != state.preferences.Shortcuts.Style() {
		state.settings.capturing = keybindings.None
		state.shortcutCtrl().setStyle(style)
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: shortcutStyleButtons.At(int(state.preferences.Shortcuts.Style()))}
}
func (state *model) captureSettingsShortcut(event gfx.KeyEvent) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if event.Release {
		return result
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	chord, ok := keymap.FromEvent(event)
	if !ok || chord.Modifiers&(gfx.ModifierControl|gfx.ModifierMeta|gfx.ModifierAlt) == 0 && (chord.Key < gfx.KeyF1 || chord.Key > gfx.KeyF12) {
		state.settings.feedback = state.local("需搭配修饰键（Cmd/Ctrl/Alt）或使用功能键 F1–F12", "Use a modifier (Cmd/Ctrl/Alt) or F1–F12")
		return result
	}
	// The binding is recorded over the newest stored bindings, so a key
	// another window saved meanwhile is checked against and kept.
	if err := state.shortcutCtrl().setBinding(state.settings.capturing, chord); err != nil {
		var conflict *keybindings.ConflictError
		switch {
		case errors.Is(err, errShortcutWrite):
		case errors.As(err, &conflict):
			zh, en, _ := conflict.With.Labels()
			state.settings.feedback = fmt.Sprintf(state.local("与“%s”冲突，未修改", "Conflicts with %s; unchanged"), state.local(zh, en))
		case errors.Is(err, keybindings.ErrReservedChord):
			state.settings.feedback = state.local("该组合键为系统或文本编辑保留快捷键（如复制/粘贴/关闭窗口），不可占用", "Reserved by system or text editing; choose another")
		default:
			state.settings.feedback = state.local("无法识别该快捷键组合，请重试", "Unrecognized key combination; try again")
		}
		return result
	}
	state.settings.capturing = keybindings.None
	state.settings.feedback = state.local("快捷键已更新", "Shortcut updated")
	return result
}

// shortcutMatchesQuery matches a search against an action. A query that
// parses as modifiers and a key matches the action's chords exactly;
// anything else matches the Chinese and English action names.
func shortcutMatchesQuery(state *model, action keybindings.Action, query string) bool {
	if chord, ok := parseShortcutQuery(query); ok {
		for _, candidate := range state.preferences.Shortcuts.Chords(action) {
			if keybindings.Normalize(candidate) == chord {
				return true
			}
		}
		return false
	}
	zh, en, _ := action.Labels()
	lower := strings.ToLower(query)
	return strings.Contains(strings.ToLower(zh), lower) || strings.Contains(strings.ToLower(en), lower) ||
		strings.Contains(strings.ToLower(state.local(zh, en)), lower)
}

// bareFunctionKey reports a query naming F1 to F12 alone.
func bareFunctionKey(name string) bool {
	chord, ok := keymap.Parse(0, name)
	return ok && chord.Key >= gfx.KeyF1 && chord.Key <= gfx.KeyF12
}

var shortcutQueryModifiers = map[string]gfx.Modifiers{
	"ctrl": gfx.ModifierControl, "control": gfx.ModifierControl, "⌃": gfx.ModifierControl,
	"cmd": gfx.ModifierMeta, "command": gfx.ModifierMeta, "⌘": gfx.ModifierMeta, "meta": gfx.ModifierMeta,
	"alt": gfx.ModifierAlt, "option": gfx.ModifierAlt, "opt": gfx.ModifierAlt, "⌥": gfx.ModifierAlt,
	"shift": gfx.ModifierShift, "⇧": gfx.ModifierShift,
}

// parseShortcutQuery reads "ctrl+b", "Ctrl B", "⌥⇧⌘T" or "ctrl++" as a
// chord. It needs at least one modifier, so a plain word stays a name search.
func parseShortcutQuery(query string) (keymap.Chord, bool) {
	query = strings.ToLower(strings.TrimSpace(query))
	var modifiers gfx.Modifiers
	var key string
	// Symbol form ("⌥⇧⌘T", "⌘+") is split by character; a trailing "+"
	// there is the plus key.
	if strings.ContainsAny(query, "⌃⌘⌥⇧") && !strings.ContainsAny(strings.TrimSuffix(query, "+"), "+ ") {
		for _, char := range query {
			if modifier, ok := shortcutQueryModifiers[string(char)]; ok {
				modifiers |= modifier
				continue
			}
			key += string(char)
		}
	} else {
		trimmed := query
		if strings.HasSuffix(trimmed, "++") {
			key = "+"
			trimmed = strings.TrimSuffix(trimmed, "++")
		}
		parts := strings.FieldsFunc(trimmed, func(char rune) bool { return char == '+' || char == ' ' })
		if key == "" {
			if len(parts) == 1 && bareFunctionKey(parts[0]) {
				// A function key alone, as "F8", is a chord too.
				chord, _ := keymap.Parse(0, parts[0])
				return chord, true
			}
			if len(parts) < 2 {
				return keymap.Chord{}, false
			}
			key = parts[len(parts)-1]
			parts = parts[:len(parts)-1]
		}
		for _, part := range parts {
			if part == "primary" {
				modifiers |= keymap.Primary
				continue
			}
			modifier, ok := shortcutQueryModifiers[part]
			if !ok {
				return keymap.Chord{}, false
			}
			modifiers |= modifier
		}
	}
	if modifiers == 0 || key == "" {
		return keymap.Chord{}, false
	}
	switch key {
	case "pgup", "pageup":
		key = "page_up"
	case "pgdn", "pagedown":
		key = "page_down"
	case "esc":
		key = "escape"
	case "del":
		key = "delete"
	case "↵", "return":
		key = "enter"
	case "⌫":
		key = "backspace"
	case "←":
		key = "left"
	case "→":
		key = "right"
	case "↑":
		key = "up"
	case "↓":
		key = "down"
	case "space":
		key = " "
	}
	chord, ok := keymap.Parse(modifiers, key)
	if !ok {
		return keymap.Chord{}, false
	}
	return keybindings.Normalize(chord), true
}

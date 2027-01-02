package keybindings

import (
	"strings"

	"github.com/vivaui/viva/keymap"
)

// bareFunctionKey reports a query naming F1 to F12 alone.
func bareFunctionKey(name string) bool {
	chord, ok := keymap.Parse(0, name)
	return ok && chord.Key >= keyF1 && chord.Key <= keyF12
}

var shortcutQueryModifiers = map[string]uint8{
	"ctrl": modControl, "control": modControl, "⌃": modControl,
	"cmd": modMeta, "command": modMeta, "⌘": modMeta, "meta": modMeta,
	"alt": modAlt, "option": modAlt, "opt": modAlt, "⌥": modAlt,
	"shift": modShift, "⇧": modShift,
}

// ParseShortcutQuery reads "ctrl+b", "Ctrl B", "⌥⇧⌘T" or "ctrl++" as a
// chord. Except for F1 to F12, a lone name stays a text search.
func ParseShortcutQuery(query string) (keymap.Chord, bool) {
	query = strings.ToLower(strings.TrimSpace(query))
	var modifiers uint8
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
				modifiers |= primaryFor(currentPlatform())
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
	chord, ok := parseChord(modifiers, key)
	if !ok {
		return keymap.Chord{}, false
	}
	return Normalize(chord), true
}

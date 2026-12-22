package keybindings

import (
	"runtime"
	"strings"
)

func (bindings *Overrides) Label(action Action) string {
	chords := bindings.Chords(action)
	if len(chords) == 0 {
		return ""
	}
	keys := chords[0].Keycaps(nil)
	if runtime.GOOS == "darwin" {
		return strings.Join(keys, "")
	}
	return strings.Join(keys, "+")
}

func (bindings *Overrides) Hint(label string, action Action) string {
	if shortcut := bindings.Label(action); shortcut != "" {
		return label + " · " + shortcut
	}
	return label
}

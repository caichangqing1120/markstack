package keybindings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

var (
	ErrUnknownAction = errors.New("unknown shortcut action")
	ErrInvalidChord  = errors.New("invalid shortcut chord")
	ErrReservedChord = errors.New("reserved shortcut chord")
)

type ConflictError struct {
	With Action
}

func (conflict *ConflictError) Error() string {
	return "shortcut conflicts with " + conflict.With.ID()
}

type override struct {
	set   bool
	chord keymap.Chord
}

// Overrides is a comparable, sparse set of user bindings. Its zero value uses
// all built-in shortcuts.
type Overrides struct {
	entries [actionCount]override
}

func Normalize(chord keymap.Chord) keymap.Chord {
	if chord.Char >= 'A' && chord.Char <= 'Z' {
		chord.Char += 'a' - 'A'
	}
	if chord.Modifiers&gfx.ModifierShift != 0 {
		const shifted = "!@#$%^&*()_+{}|:\"<>?~"
		const unshifted = "1234567890-=[]\\;',./`"
		if index := strings.IndexByte(shifted, chord.Char); index >= 0 {
			chord.Char = unshifted[index]
		}
	}
	return chord
}

func (bindings Overrides) IsZero() bool {
	for _, entry := range bindings.entries {
		if entry.set || entry.chord != (keymap.Chord{}) {
			return false
		}
	}
	return true
}

func (bindings Overrides) Chords(action Action) []keymap.Chord {
	if action == None || action >= actionCount {
		return nil
	}
	if entry := bindings.entries[action]; entry.set {
		if entry.chord == (keymap.Chord{}) {
			return nil
		}
		return []keymap.Chord{entry.chord}
	}
	var result []keymap.Chord
	for _, chord := range definitions[action].defaults {
		if chord != (keymap.Chord{}) && !bindings.defaultShadowed(action, Normalize(chord)) {
			result = append(result, chord)
		}
	}
	return result
}

func (bindings Overrides) matchesChord(action Action, chord keymap.Chord) bool {
	if action == None || action >= actionCount {
		return false
	}
	if entry := bindings.entries[action]; entry.set {
		return entry.chord != (keymap.Chord{}) && entry.chord == chord
	}
	for _, defaultChord := range definitions[action].defaults {
		if defaultChord != (keymap.Chord{}) && Normalize(defaultChord) == chord && !bindings.defaultShadowed(action, chord) {
			return true
		}
	}
	return false
}

// New default chords yield to saved overrides from older versions.
func overridableDefault(action Action) bool {
	return action == PastePlain || action == CopyPlain || action == InterfaceReset || action == FontReset
}

func (bindings Overrides) defaultShadowed(action Action, chord keymap.Chord) bool {
	if !overridableDefault(action) || bindings.entries[action].set {
		return false
	}
	for other := Action(1); other < actionCount; other++ {
		if entry := bindings.entries[other]; other != action && entry.set && entry.chord == chord {
			return true
		}
	}
	return false
}

func eventChord(event gfx.KeyEvent) (keymap.Chord, bool) {
	if event.Release {
		return keymap.Chord{}, false
	}
	chord, ok := keymap.FromEvent(event)
	return Normalize(chord), ok
}

func (bindings Overrides) Matches(action Action, event gfx.KeyEvent) bool {
	chord, ok := eventChord(event)
	return ok && bindings.matchesChord(action, chord)
}

func available(commandScope scope, context Context) bool {
	switch commandScope {
	case scopeGlobal:
		return true
	case scopeMarkdown:
		return context == ContextMarkdown || context == ContextRich || context == ContextTable || context == ContextCode
	case scopeRich:
		return context == ContextRich
	case scopeTable:
		return context == ContextTable
	case scopeCode:
		return context == ContextCode
	case scopeList:
		return context == ContextMarkdown || context == ContextRich
	case scopeHTML:
		return context == ContextHTML
	case scopeSource:
		return context == ContextSource
	}
	return false
}

func (bindings Overrides) Resolve(event gfx.KeyEvent, context Context) Action {
	chord, ok := eventChord(event)
	if !ok {
		return None
	}
	for _, priority := range [...]scope{scopeTable, scopeCode, scopeHTML, scopeSource, scopeRich, scopeList, scopeGlobal, scopeMarkdown} {
		if !available(priority, context) {
			continue
		}
		for action := Action(1); action < actionCount; action++ {
			if definitions[action].scope == priority && bindings.matchesChord(action, chord) {
				return action
			}
		}
	}
	return None
}

func defaultMatches(action Action, chord keymap.Chord) bool {
	for _, original := range definitions[action].defaults {
		if original != (keymap.Chord{}) && Normalize(original) == chord {
			return true
		}
	}
	return false
}

func allowed(chord keymap.Chord) error {
	if !chord.Valid() || chord == (keymap.Chord{}) {
		return ErrInvalidChord
	}
	modifiers := chord.Modifiers
	primary := keymap.Primary
	if chord.Key == gfx.KeyEscape || chord.Key == gfx.KeyTab || chord.Key == gfx.KeyEnter {
		if chord.Key == gfx.KeyEscape || modifiers&(gfx.ModifierControl|gfx.ModifierMeta|gfx.ModifierAlt) == 0 {
			return ErrReservedChord
		}
	}
	if chord.Char != 0 && modifiers&(gfx.ModifierControl|gfx.ModifierMeta|gfx.ModifierAlt) == 0 {
		return ErrReservedChord
	}
	if modifiers == primary || modifiers == primary|gfx.ModifierShift {
		switch chord.Char {
		case 'a', 'c', 'v', 'x', 'z', 'y':
			return ErrReservedChord
		}
	}
	if modifiers == primary {
		switch chord.Char {
		case 'q', 'w', 'h', 'm', ' ':
			return ErrReservedChord
		}
	}
	if chord.Char == ' ' && (modifiers == gfx.ModifierAlt || modifiers == gfx.ModifierControl ||
		modifiers == gfx.ModifierControl|gfx.ModifierShift) {
		return ErrReservedChord
	}
	if chord.Key == gfx.KeyTab && modifiers&(gfx.ModifierAlt|gfx.ModifierMeta) != 0 || chord.Key == gfx.KeyF4 && modifiers == gfx.ModifierAlt {
		return ErrReservedChord
	}
	if chord.Key == gfx.KeyDelete && modifiers == gfx.ModifierControl|gfx.ModifierAlt {
		return ErrReservedChord
	}
	if keymap.Primary != gfx.ModifierMeta && modifiers&gfx.ModifierMeta != 0 {
		return ErrReservedChord
	}
	if keymap.Primary == gfx.ModifierMeta && modifiers == primary|gfx.ModifierShift {
		switch chord.Char {
		case '3', '4', '5', 'q':
			return ErrReservedChord
		}
	}
	if keymap.Primary == gfx.ModifierMeta {
		if modifiers == primary|gfx.ModifierControl && (chord.Char == 'q' || chord.Char == 'f' || chord.Char == ' ') || modifiers == primary|gfx.ModifierAlt && chord.Char == ' ' {
			return ErrReservedChord
		}
	}
	return nil
}

func (bindings Overrides) Validate() error {
	if bindings.entries[None] != (override{}) {
		return ErrUnknownAction
	}
	seen := make(map[keymap.Chord]Action)
	for action := Action(1); action < actionCount; action++ {
		entry := bindings.entries[action]
		if !entry.set && entry.chord != (keymap.Chord{}) {
			return ErrInvalidChord
		}
		if entry.set && entry.chord != (keymap.Chord{}) {
			if entry.chord != Normalize(entry.chord) {
				return ErrInvalidChord
			}
			if err := allowed(entry.chord); err != nil && !defaultMatches(action, entry.chord) && !defaultMatches(PastePlain, entry.chord) {
				return err
			}
		}
		for _, chord := range bindings.Chords(action) {
			chord = Normalize(chord)
			if owner, exists := seen[chord]; exists && owner != action {
				if !defaultMatches(owner, chord) || !defaultMatches(action, chord) {
					return &ConflictError{With: owner}
				}
			} else {
				seen[chord] = action
			}
		}
	}
	return nil
}

func (bindings Overrides) Bind(action Action, chord keymap.Chord) (Overrides, error) {
	if action == None || action >= actionCount {
		return bindings, ErrUnknownAction
	}
	chord = Normalize(chord)
	if err := allowed(chord); err != nil && !defaultMatches(action, chord) && !defaultMatches(PastePlain, chord) {
		return bindings, err
	}
	for other := Action(1); other < actionCount; other++ {
		if other != action && bindings.matchesChord(other, chord) {
			if overridableDefault(other) && !bindings.entries[other].set {
				continue
			}
			if !defaultMatches(action, chord) || !defaultMatches(other, chord) {
				return bindings, &ConflictError{With: other}
			}
		}
	}
	bindings.entries[action] = override{set: true, chord: chord}
	return bindings, nil
}

func (bindings Overrides) Disable(action Action) (Overrides, error) {
	if action == None || action >= actionCount {
		return bindings, ErrUnknownAction
	}
	bindings.entries[action] = override{set: true}
	return bindings, nil
}

func (bindings Overrides) Reset(action Action) Overrides {
	if action != None && action < actionCount {
		bindings.entries[action] = override{}
	}
	return bindings
}

func savedChord(chord keymap.Chord) string {
	modifiers := chord.Modifiers
	parts := make([]string, 0, 5)
	if modifiers&keymap.Primary != 0 {
		parts = append(parts, "primary")
		modifiers &^= keymap.Primary
	}
	if modifiers&gfx.ModifierControl != 0 {
		parts = append(parts, "ctrl")
	}
	if modifiers&gfx.ModifierMeta != 0 {
		parts = append(parts, "meta")
	}
	if modifiers&gfx.ModifierAlt != 0 {
		parts = append(parts, "alt")
	}
	if modifiers&gfx.ModifierShift != 0 {
		parts = append(parts, "shift")
	}
	name := chord.Name()
	if name == "+" {
		name = "plus"
	}
	return strings.Join(append(parts, name), "+")
}

func parseSavedChord(saved string) (keymap.Chord, error) {
	parts := strings.Split(saved, "+")
	if len(parts) == 1 {
		chord, ok := keymap.Parse(0, saved)
		if !ok || chord.Key < gfx.KeyF1 || chord.Key > gfx.KeyF12 || allowed(chord) != nil {
			return keymap.Chord{}, ErrInvalidChord
		}
		return chord, nil
	}
	var modifiers gfx.Modifiers
	for _, part := range parts[:len(parts)-1] {
		var modifier gfx.Modifiers
		switch part {
		case "primary":
			modifier = keymap.Primary
		case "ctrl":
			modifier = gfx.ModifierControl
		case "meta":
			modifier = gfx.ModifierMeta
		case "alt":
			modifier = gfx.ModifierAlt
		case "shift":
			modifier = gfx.ModifierShift
		default:
			return keymap.Chord{}, ErrInvalidChord
		}
		if modifiers&modifier != 0 {
			return keymap.Chord{}, ErrInvalidChord
		}
		modifiers |= modifier
	}
	name := parts[len(parts)-1]
	if name == "plus" {
		name = "+"
	}
	chord, ok := keymap.Parse(modifiers, name)
	if !ok {
		return keymap.Chord{}, ErrInvalidChord
	}
	return Normalize(chord), nil
}

func (bindings Overrides) MarshalJSON() ([]byte, error) {
	if err := bindings.Validate(); err != nil {
		return nil, err
	}
	values := make(map[string]string)
	for action := Action(1); action < actionCount; action++ {
		if entry := bindings.entries[action]; entry.set {
			value := ""
			if entry.chord != (keymap.Chord{}) {
				value = savedChord(entry.chord)
			}
			values[action.ID()] = value
		}
	}
	return json.Marshal(values)
}

func (bindings *Overrides) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' {
		return ErrInvalidChord
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return ErrInvalidChord
	}
	var next Overrides
	seen := make(map[string]bool)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		id, ok := token.(string)
		if !ok || seen[id] {
			return ErrInvalidChord
		}
		seen[id] = true
		action, ok := ParseAction(id)
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownAction, id)
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return err
		}
		if len(raw) == 0 || raw[0] != '"' {
			return ErrInvalidChord
		}
		var saved string
		if err := json.Unmarshal(raw, &saved); err != nil {
			return err
		}
		entry := override{set: true}
		if saved != "" {
			chord, err := parseSavedChord(saved)
			if err != nil {
				return err
			}
			entry.chord = chord
		}
		next.entries[action] = entry
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return ErrInvalidChord
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err != nil {
			return err
		}
		return ErrInvalidChord
	}
	if err := next.Validate(); err != nil {
		return err
	}
	*bindings = next
	return nil
}

package keybindings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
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

// override is one user binding. chord is the stored form: its primary
// modifier is symPrimary, and Control or Command written literally stay
// literal, so a file synchronized between platforms keeps what was recorded.
type override struct {
	set   bool
	chord keymap.Chord
	// text is the stored text as read when it differs from the canonical
	// form (as "shift+ctrl+E"), so a binding not recorded again here is
	// written back exactly as it was read. It is empty otherwise.
	text string
}

// saved is the text the binding is written as.
func (entry override) saved() string {
	if entry.text != "" {
		return entry.text
	}
	if entry.chord == (keymap.Chord{}) {
		return ""
	}
	return savedChord(entry.chord)
}

// Overrides is a comparable, sparse set of user bindings together with the
// style they apply on top of. Its zero value uses the default style and all
// built-in shortcuts.
type Overrides struct {
	entries [actionCount]override
	style   Style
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

// IsZero reports that there are no user bindings; the style is stored apart.
func (bindings Overrides) IsZero() bool {
	for _, entry := range bindings.entries {
		if entry.set || entry.chord != (keymap.Chord{}) {
			return false
		}
	}
	return true
}

// WithStyle returns the same user bindings applied on top of another style.
func (bindings Overrides) WithStyle(style Style) Overrides {
	if style >= styleCount {
		style = StyleDefault
	}
	bindings.style = style
	return bindings
}

func (bindings Overrides) Style() Style { return bindings.style }

// SameBindings reports that two sets hold the same bindings and style,
// whatever text each binding was read from.
func (bindings Overrides) SameBindings(other Overrides) bool {
	if bindings.style != other.style {
		return false
	}
	for action := range bindings.entries {
		left, right := bindings.entries[action], other.entries[action]
		if left.set != right.set || left.chord != right.chord {
			return false
		}
	}
	return true
}

// Cleared removes every user binding and keeps the style.
func (bindings Overrides) Cleared() Overrides { return Overrides{style: bindings.style} }

// Chords is what the action responds to on this platform now.
func (bindings Overrides) Chords(action Action) []keymap.Chord {
	if action == None || action >= actionCount {
		return nil
	}
	return slices.Clone(bindings.table(currentPlatform()).chords[action])
}

func (bindings Overrides) matchesChord(action Action, chord keymap.Chord) bool {
	if action == None || action >= actionCount {
		return false
	}
	return containsChord(bindings.table(currentPlatform()).chords[action], chord)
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
	return bindings.ResolveChord(chord, context)
}

// ResolveChord is Resolve for a chord that is already normalized.
func (bindings Overrides) ResolveChord(chord keymap.Chord, context Context) Action {
	effective := bindings.table(currentPlatform())
	for _, priority := range [...]scope{scopeTable, scopeCode, scopeHTML, scopeSource, scopeRich, scopeList, scopeGlobal, scopeMarkdown} {
		if !available(priority, context) {
			continue
		}
		for action := Action(1); action < actionCount; action++ {
			if definitions[action].scope == priority && containsChord(effective.chords[action], chord) {
				return action
			}
		}
	}
	return None
}

// storageShared is the fixed list of stored chords that two user bindings
// may both hold; it is the list every earlier version accepted. The style
// entries of sharedChords are deliberately not part of it.
func storageShared(chord keymap.Chord, first, second Action) bool {
	for _, entry := range sharedChords {
		if entry.only == StyleDefault && Normalize(entry.chord) == chord && containsAction(entry.actions, first) && containsAction(entry.actions, second) {
			return true
		}
	}
	return false
}

// usableSomewhere reports that a stored chord can be pressed and is not
// reserved on at least one platform, so a file is valid or invalid the same
// way on every platform.
func usableSomewhere(action Action, chord keymap.Chord) bool {
	for _, platform := range [...]Platform{PlatformOther, PlatformDarwin} {
		if resolved, ok := resolve(platform, chord); ok && permitted(platform, action, Normalize(resolved)) {
			return true
		}
	}
	return false
}

// Validate is the storage check. It does not depend on the platform or the
// style: each binding is written in canonical form and usable on some
// platform, and no two bindings store the same chord outside the fixed
// shared list.
func (bindings Overrides) Validate() error {
	if bindings.entries[None] != (override{}) || bindings.style >= styleCount {
		return ErrUnknownAction
	}
	seen := make(map[keymap.Chord]Action)
	for action := Action(1); action < actionCount; action++ {
		entry := bindings.entries[action]
		if !entry.set || entry.chord == (keymap.Chord{}) && entry.text != "" {
			if entry.chord != (keymap.Chord{}) || entry.text != "" {
				return ErrInvalidChord
			}
			continue
		}
		if entry.chord == (keymap.Chord{}) {
			continue
		}
		if entry.chord != Normalize(entry.chord) || !bare(entry.chord).Valid() || entry.chord.Modifiers&^(symPrimary|gfx.ModifierShift|gfx.ModifierControl|gfx.ModifierAlt|gfx.ModifierMeta) != 0 {
			return ErrInvalidChord
		}
		if !usableSomewhere(action, entry.chord) {
			return ErrReservedChord
		}
		if owner, exists := seen[entry.chord]; exists {
			if !storageShared(entry.chord, owner, action) {
				return &ConflictError{With: owner}
			}
			continue
		}
		seen[entry.chord] = action
	}
	return nil
}

// Bind records a chord pressed on this platform for the action. The chord is
// checked against the reserved keys first, then against the other user
// bindings and every key the other actions respond to now. Only the
// inherited keys of the four yielding actions may be taken over.
func (bindings Overrides) Bind(action Action, chord keymap.Chord) (Overrides, error) {
	if action == None || action >= actionCount {
		return bindings, ErrUnknownAction
	}
	platform := currentPlatform()
	chord = Normalize(chord)
	if !permitted(platform, action, chord) {
		if err := allowedFor(platform, chord); err != nil {
			return bindings, err
		}
		return bindings, ErrReservedChord
	}
	before := bindings.table(platform)
	for other := Action(1); other < actionCount; other++ {
		if other == action {
			continue
		}
		if before.state[other] == entryActive && before.chords[other][0] == chord {
			// Two user bindings share a chord only on the fixed list that
			// storage accepts; style-only sharing covers inherited keys.
			if !storageShared(symbolic(platform, chord), action, other) {
				return bindings, &ConflictError{With: other}
			}
			continue
		}
		if containsChord(before.chords[other], chord) {
			// The keys of a yielding action may be taken when they are
			// inherited ones, also when its own user binding is paused here.
			if overridableDefault(other) && before.state[other] != entryActive {
				continue
			}
			if !shared(platform, bindings.style, true, chord, action, other) {
				return bindings, &ConflictError{With: other}
			}
		}
	}
	next := bindings
	next.entries[action] = override{set: true, chord: symbolic(platform, chord)}
	if err := next.Validate(); err != nil {
		return bindings, err
	}
	// The candidate is computed again: the new binding must be the one in
	// use here, as loading the result would show it.
	after := next.table(platform)
	if after.state[action] != entryActive || !containsChord(after.chords[action], chord) {
		if with := after.suspension[action].With; with != None {
			return bindings, &ConflictError{With: with}
		}
		return bindings, ErrReservedChord
	}
	return next, nil
}

// overridableDefault names the actions whose inherited keys a new recording
// may take without a conflict, as earlier versions allowed.
func overridableDefault(action Action) bool {
	return action == PastePlain || action == CopyPlain || action == InterfaceReset || action == FontReset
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

// ResetConflict reports the user binding that would hold one of the action's
// style keys after the reset, counting bindings that only become usable here
// because of the reset. ok is false when the reset is safe.
func (bindings Overrides) ResetConflict(action Action) (with Action, ok bool) {
	if action == None || action >= actionCount {
		return None, false
	}
	candidate := bindings.Reset(action)
	effective := candidate.table(currentPlatform())
	for _, chord := range base(candidate.style, currentPlatform()).chords[action] {
		for _, occupation := range effective.occupied[action] {
			if occupation.Chord == chord {
				return occupation.By, true
			}
		}
	}
	return None, false
}

func savedChord(chord keymap.Chord) string {
	modifiers := chord.Modifiers
	parts := make([]string, 0, 5)
	if modifiers&symPrimary != 0 {
		parts = append(parts, "primary")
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
	name := bare(chord).Name()
	if name == "+" {
		name = "plus"
	}
	return strings.Join(append(parts, name), "+")
}

// SavedChord is the stored text of a user binding, for display of a binding
// that cannot be used on this platform.
func SavedChord(chord keymap.Chord) string { return savedChord(chord) }

func parseSavedChord(saved string) (keymap.Chord, error) {
	parts := strings.Split(saved, "+")
	if len(parts) == 1 {
		// Without modifiers only a function key or Tab can be stored. Whether
		// an action may hold bare Tab is decided by its default-key exemption
		// and the fixed shared list, as for every other chord.
		chord, ok := keymap.Parse(0, saved)
		if !ok || (chord.Key < gfx.KeyF1 || chord.Key > gfx.KeyF12) && chord.Key != gfx.KeyTab {
			return keymap.Chord{}, ErrInvalidChord
		}
		return chord, nil
	}
	var modifiers, symbolicPrimary gfx.Modifiers
	for _, part := range parts[:len(parts)-1] {
		var modifier gfx.Modifiers
		switch part {
		case "primary":
			if symbolicPrimary != 0 {
				return keymap.Chord{}, ErrInvalidChord
			}
			symbolicPrimary = symPrimary
			continue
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
	chord = Normalize(chord)
	chord.Modifiers |= symbolicPrimary
	return chord, nil
}

func (bindings Overrides) MarshalJSON() ([]byte, error) {
	if err := bindings.Validate(); err != nil {
		return nil, err
	}
	values := make(map[string]string)
	for action := Action(1); action < actionCount; action++ {
		if entry := bindings.entries[action]; entry.set {
			values[action.ID()] = entry.saved()
		}
	}
	return json.Marshal(values)
}

// UnmarshalJSON reads the stored bindings and runs only the storage check.
// It keeps the current style, so the order of the preference fields does not
// matter.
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
	next := Overrides{style: bindings.style}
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
			if saved != savedChord(chord) {
				entry.text = saved
			}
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

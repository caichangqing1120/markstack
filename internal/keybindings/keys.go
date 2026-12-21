package keybindings

import "github.com/vivaui/viva/keymap"

// Modifier bits in the chord layout. They mirror the native input modifier
// flags so stored chords stay interchangeable without importing the GUI
// toolkit into this package.
const (
	modShift = 1 << iota
	modControl
	modAlt
	modMeta
	symPrimary = 1 << 4
)

// Named key values used by the default bindings. They mirror the native key
// enumeration; keys_test.go asserts they still match keymap.Parse.
const (
	keyTab       = 1
	keyEnter     = 2
	keySpace     = 3
	keyEscape    = 4
	keyLeft      = 5
	keyRight     = 6
	keyUp        = 7
	keyDown      = 8
	keyHome      = 9
	keyEnd       = 10
	keyBackspace = 11
	keyDelete    = 12
	keyPageUp    = 13
	keyPageDown  = 14
	keyInsert    = 15
	keyF1        = 16
	keyF2        = 17
	keyF3        = 18
	keyF4        = 19
	keyF5        = 20
	keyF6        = 21
	keyF7        = 22
	keyF8        = 23
	keyF9        = 24
	keyF10       = 25
	keyF11       = 26
	keyF12       = 27
)

// KeyEvent is the pure key-press description keybindings match against.
type KeyEvent struct {
	Key       uint16
	Modifiers uint8
	Text      string
	Release   bool
}

func typedU8[T ~uint8](zero T, value uint8) T { return T(value) }

func typedU16[T ~uint16](zero T, value uint16) T { return T(value) }

func makeChord(modifiers uint8, char byte, key uint16) keymap.Chord {
	var chord keymap.Chord
	chord.Modifiers = typedU8(chord.Modifiers, modifiers)
	chord.Char = char
	chord.Key = typedU16(chord.Key, key)
	return chord
}

func modifiersOf(chord keymap.Chord) uint8 { return uint8(chord.Modifiers) }

func setModifiers(chord keymap.Chord, modifiers uint8) keymap.Chord {
	chord.Modifiers = typedU8(chord.Modifiers, modifiers)
	return chord
}

func keyOf(chord keymap.Chord) uint16 { return uint16(chord.Key) }

func parseChord(modifiers uint8, name string) (keymap.Chord, bool) {
	var zero keymap.Chord
	return keymap.Parse(typedU8(zero.Modifiers, modifiers), name)
}

// namedKeyValue reports whether value names a key a chord can bind.
func namedKeyValue(value uint16) bool {
	switch value {
	case keyTab, keyPageUp, keyPageDown, keyLeft, keyRight, keyEnter, keyEscape,
		keyUp, keyDown, keyHome, keyEnd, keyBackspace, keyDelete, keyInsert,
		keyF1, keyF2, keyF3, keyF4, keyF5, keyF6, keyF7, keyF8, keyF9, keyF10, keyF11, keyF12:
		return true
	}
	return false
}

// chordFromEvent is the chord a key event presses: a named key, Space, or the
// one character of event.Text with the modifiers in effect. It mirrors
// keymap.FromEvent without depending on the GUI event type.
func chordFromEvent(event KeyEvent) (keymap.Chord, bool) {
	if event.Key != 0 {
		if namedKeyValue(event.Key) {
			chord := makeChord(event.Modifiers, 0, event.Key)
			return chord, chord.Valid()
		}
		if event.Key == keySpace {
			return makeChord(event.Modifiers, ' ', 0), true
		}
	}
	if len(event.Text) != 1 {
		return keymap.Chord{}, false
	}
	char := event.Text[0]
	if char >= 'A' && char <= 'Z' {
		char += 'a' - 'A'
	}
	chord := makeChord(event.Modifiers, char, 0)
	return chord, chord.Valid()
}

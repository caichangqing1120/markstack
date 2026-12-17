package keybindings

import (
	"sync/atomic"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// Platform selects the modifier and reserved-key rules a chord is read with.
type Platform uint8

const (
	// PlatformOther is Windows and Linux: the primary modifier is Control.
	PlatformOther Platform = iota
	// PlatformDarwin is macOS: the primary modifier is Command.
	PlatformDarwin
)

// symPrimary marks a stored chord's primary modifier. It sits above the four
// real modifier bits, so a stored chord keeps "primary" apart from a literal
// Control or Command until it is resolved on a platform.
const symPrimary gfx.Modifiers = 1 << 4

// native is the platform the program runs on.
var native = func() Platform {
	if keymap.Primary == gfx.ModifierMeta {
		return PlatformDarwin
	}
	return PlatformOther
}()

// testPlatform holds a platform a test asked for, plus one, or 0 for none. It is
// atomic so a test that switches rules never races with a background reader.
var testPlatform atomic.Uint32

// currentPlatform is the platform whose rules dispatch and recording use.
func currentPlatform() Platform {
	if value := testPlatform.Load(); value != 0 {
		return Platform(value - 1)
	}
	return native
}

// CurrentPlatform is the platform whose rules dispatch and recording use.
func CurrentPlatform() Platform { return currentPlatform() }

// UsePlatform makes dispatch and recording follow another platform's rules,
// so tests can check the Windows/Linux and macOS tables on one machine. It
// returns a function that restores the previous platform. It is for tests
// only: outside a test binary it panics, and so does an unknown platform.
func UsePlatform(platform Platform) (restore func()) {
	if !testing.Testing() {
		panic("keybindings: UsePlatform is only for tests")
	}
	if platform != PlatformOther && platform != PlatformDarwin {
		panic("keybindings: unknown platform")
	}
	previous := testPlatform.Swap(uint32(platform) + 1)
	return func() { testPlatform.Store(previous) }
}

func primaryFor(platform Platform) gfx.Modifiers {
	if platform == PlatformDarwin {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}

func (platform Platform) other() Platform {
	if platform == PlatformDarwin {
		return PlatformOther
	}
	return PlatformDarwin
}

// resolve turns a stored chord into the chord this platform delivers. A chord
// that names the primary modifier and also the modifier it stands for here
// (primary+ctrl on Windows) cannot be pressed, and ok is false.
func resolve(platform Platform, chord keymap.Chord) (keymap.Chord, bool) {
	if chord.Modifiers&symPrimary == 0 {
		return chord, true
	}
	primary := primaryFor(platform)
	if chord.Modifiers&primary != 0 {
		return keymap.Chord{}, false
	}
	chord.Modifiers = chord.Modifiers&^symPrimary | primary
	return chord, true
}

// symbolic is the stored form of a chord pressed on this platform: its
// primary modifier is written as primary.
func symbolic(platform Platform, chord keymap.Chord) keymap.Chord {
	if primary := primaryFor(platform); chord.Modifiers&primary != 0 {
		chord.Modifiers = chord.Modifiers&^primary | symPrimary
	}
	return chord
}

func bare(chord keymap.Chord) keymap.Chord {
	chord.Modifiers &^= symPrimary
	return chord
}

func defaultsFor(platform Platform, action Action) [3]keymap.Chord {
	if platform == PlatformDarwin {
		if chords, ok := darwinDefaults[action]; ok {
			return chords
		}
	}
	return definitions[action].defaults
}

func defaultMatches(platform Platform, action Action, chord keymap.Chord) bool {
	for _, original := range defaultsFor(platform, action) {
		if original == (keymap.Chord{}) {
			continue
		}
		if resolved, ok := resolve(platform, original); ok && Normalize(resolved) == chord {
			return true
		}
	}
	return false
}

// permitted applies the reserved-key rule with the existing exemptions: an
// action may keep its own default, and any action may take the plain-paste
// default that older versions let users record.
func permitted(platform Platform, action Action, chord keymap.Chord) bool {
	return allowedFor(platform, chord) == nil || defaultMatches(platform, action, chord) || defaultMatches(platform, PastePlain, chord)
}

func allowed(chord keymap.Chord) error { return allowedFor(currentPlatform(), chord) }

// allowedFor reports whether a resolved chord may be bound on the platform:
// it rejects text keys, editing and window chords, and system shortcuts.
func allowedFor(platform Platform, chord keymap.Chord) error {
	if !chord.Valid() || chord == (keymap.Chord{}) {
		return ErrInvalidChord
	}
	modifiers := chord.Modifiers
	primary := primaryFor(platform)
	darwin := platform == PlatformDarwin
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
	if !darwin && modifiers&gfx.ModifierMeta != 0 {
		return ErrReservedChord
	}
	if darwin && modifiers == primary|gfx.ModifierShift {
		switch chord.Char {
		case '3', '4', '5', 'q':
			return ErrReservedChord
		}
	}
	if darwin {
		if modifiers == primary|gfx.ModifierControl && (chord.Char == 'q' || chord.Char == 'f' || chord.Char == ' ') || modifiers == primary|gfx.ModifierAlt && chord.Char == ' ' {
			return ErrReservedChord
		}
	}
	return nil
}

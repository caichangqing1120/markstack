package keybindings

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

var (
	v5SearchDocumentChord = Normalize(char(P, 'f'))
	v5SearchFilenameChord = Normalize(char(P|gfx.ModifierAlt, 'f'))
)

// MigrateV4ToV5 upgrades user shortcut overrides saved under preferences
// version < 5 when StyleDefault swapped SearchFilename (Primary+F) and
// SearchDocument (Primary+Alt+F).
//
// Guarantees:
//   - StyleTypora and StyleVSCode are no-ops because their effective bindings
//     were already Primary+F for SearchDocument and Primary+Alt+F for SearchFilename.
//   - StyleDefault with no search-related overrides stays empty and cleanly
//     adopts the v5 defaults (S1).
//   - User overrides on SearchDocument or SearchFilename (including disabled "")
//     are preserved verbatim (S2, S3).
//   - When another override occupies the v5 default chord of an uncustomized
//     SearchFilename or SearchDocument while its counterpart was moved away
//     under v4, the uncustomized action preserves its v4 chord when unoccupied,
//     preventing key loss and new Occupied conflicts (S4, S5).
func (bindings Overrides) MigrateV4ToV5() Overrides {
	if bindings.style != StyleDefault {
		return bindings
	}

	docEntry := bindings.entries[SearchDocument]
	fileEntry := bindings.entries[SearchFilename]

	// S4: SearchFilename is not customized, SearchDocument was moved away in v4,
	// and SearchFilename's new v5 default (Primary+Alt+F) is occupied by an
	// existing override. Preserve SearchFilename's v4 chord (Primary+F) if free.
	if !fileEntry.set && docEntry.set &&
		bindings.chordOccupiedByOverride(v5SearchFilenameChord, SearchFilename) &&
		!bindings.chordOccupiedByOverride(v5SearchDocumentChord, None) {
		bindings.entries[SearchFilename] = override{
			set:   true,
			chord: v5SearchDocumentChord,
		}
		return bindings
	}

	// S5: SearchDocument is not customized, SearchFilename was moved away in v4,
	// and SearchDocument's new v5 default (Primary+F) is occupied by an
	// existing override. Preserve SearchDocument's v4 chord (Primary+Alt+F) if free.
	if !docEntry.set && fileEntry.set &&
		bindings.chordOccupiedByOverride(v5SearchDocumentChord, SearchDocument) &&
		!bindings.chordOccupiedByOverride(v5SearchFilenameChord, None) {
		bindings.entries[SearchDocument] = override{
			set:   true,
			chord: v5SearchFilenameChord,
		}
		return bindings
	}

	return bindings
}

// chordOccupiedByOverride reports whether any user override (other than except)
// occupies target directly or resolves to the same chord on any platform.
func (bindings Overrides) chordOccupiedByOverride(target keymap.Chord, except Action) bool {
	for action := Action(1); action < actionCount; action++ {
		if action == except {
			continue
		}
		entry := bindings.entries[action]
		if !entry.set || entry.chord == (keymap.Chord{}) {
			continue
		}
		if storedChordMatchesSymbolic(entry.chord, target) {
			return true
		}
	}
	return false
}

func storedChordMatchesSymbolic(stored, target keymap.Chord) bool {
	if stored == target {
		return true
	}
	for _, platform := range [...]Platform{PlatformOther, PlatformDarwin} {
		resolvedStored, okStored := resolve(platform, stored)
		resolvedTarget, okTarget := resolve(platform, target)
		if okStored && okTarget && Normalize(resolvedStored) == Normalize(resolvedTarget) {
			return true
		}
	}
	return false
}

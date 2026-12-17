package keybindings

import (
	"slices"
	"sync"

	"github.com/vivaui/viva/keymap"
)

type entryState uint8

const (
	entryInherited entryState = iota
	entryActive
	entryDisabled
	entrySuspended
)

// SuspendReason says why a user binding is not used on this platform.
type SuspendReason uint8

const (
	// SuspendUnexpressible: the stored chord names the primary modifier and
	// the modifier it stands for here, as primary+ctrl on Windows.
	SuspendUnexpressible SuspendReason = iota + 1
	// SuspendReserved: the chord is a system or text-editing key here.
	SuspendReserved
	// SuspendCollision: another binding resolves to the same chord here and
	// wins because it was written with primary.
	SuspendCollision
)

// Suspension describes a user binding kept in the file but not used here.
type Suspension struct {
	Reason SuspendReason
	// With is the winning binding for SuspendCollision.
	With Action
	// Saved is the stored text of the binding, as recorded on the other
	// computer.
	Saved string
	// Chord is the binding as stored, with primary unresolved.
	Chord keymap.Chord
}

// Recorded is the binding as a person pressed it: resolved on this platform
// when it can be pressed here, otherwise on the other platform, where it was
// recorded. Screens show this chord, not the stored text.
func (suspension Suspension) Recorded() (keymap.Chord, Platform) {
	platform := currentPlatform()
	if chord, ok := resolve(platform, suspension.Chord); ok {
		return Normalize(chord), platform
	}
	other := platform.other()
	chord, _ := resolve(other, suspension.Chord)
	return Normalize(chord), other
}

type effectiveTable struct {
	state      [actionCount]entryState
	chords     [actionCount][]keymap.Chord
	occupied   [actionCount][]Occupation
	suspension [actionCount]Suspension
}

type tableKey struct {
	bindings Overrides
	platform Platform
}

var (
	tableMu    sync.Mutex
	tableCache [8]struct {
		key   tableKey
		table *effectiveTable
	}
	tableNext int
)

// table is the effective table: the style base, the user bindings that can
// be used here, and the inherited keys those bindings take away.
func (bindings Overrides) table(platform Platform) *effectiveTable {
	key := tableKey{bindings, platform}
	tableMu.Lock()
	for _, cached := range tableCache {
		if cached.table != nil && cached.key == key {
			tableMu.Unlock()
			return cached.table
		}
	}
	tableMu.Unlock()
	table := bindings.compute(platform)
	tableMu.Lock()
	tableCache[tableNext].key, tableCache[tableNext].table = key, table
	tableNext = (tableNext + 1) % len(tableCache)
	tableMu.Unlock()
	return table
}

func (bindings Overrides) compute(platform Platform) *effectiveTable {
	style := bindings.style
	if style >= styleCount {
		style = StyleDefault
	}
	styleBase := base(style, platform)
	table := new(effectiveTable)
	var resolved [actionCount]keymap.Chord
	owners := make(map[keymap.Chord]Action)
	for action := Action(1); action < actionCount; action++ {
		entry := bindings.entries[action]
		if !entry.set {
			continue
		}
		if entry.chord == (keymap.Chord{}) {
			table.state[action] = entryDisabled
			continue
		}
		suspend := func(reason SuspendReason, with Action) {
			table.state[action] = entrySuspended
			table.suspension[action] = Suspension{Reason: reason, With: with, Saved: entry.saved(), Chord: entry.chord}
		}
		chord, ok := resolve(platform, entry.chord)
		if !ok {
			suspend(SuspendUnexpressible, None)
			continue
		}
		chord = Normalize(chord)
		if !permitted(platform, action, chord) {
			suspend(SuspendReserved, None)
			continue
		}
		resolved[action] = chord
		table.state[action] = entryActive
		owner, taken := owners[chord]
		if !taken || shared(platform, style, false, chord, owner, action) {
			if !taken {
				owners[chord] = action
			}
			continue
		}
		// Two bindings written differently resolve to one chord here. The
		// one written with primary is the one recorded for this key on
		// every platform, so it keeps the chord.
		ownerPrimary := bindings.entries[owner].chord.Modifiers&symPrimary != 0
		mine := entry.chord.Modifiers&symPrimary != 0
		if mine && !ownerPrimary {
			owners[chord] = action
			table.state[owner] = entrySuspended
			table.suspension[owner] = Suspension{Reason: SuspendCollision, With: action, Saved: bindings.entries[owner].saved(), Chord: bindings.entries[owner].chord}
			continue
		}
		suspend(SuspendCollision, owner)
	}
	for action := Action(1); action < actionCount; action++ {
		switch table.state[action] {
		case entryActive:
			table.chords[action] = []keymap.Chord{resolved[action]}
			continue
		case entryDisabled:
			continue
		}
		for _, chord := range styleBase.chords[action] {
			holder := None
			for other := Action(1); other < actionCount && holder == None; other++ {
				if other != action && table.state[other] == entryActive && resolved[other] == chord && !shared(platform, style, true, chord, action, other) {
					holder = other
				}
			}
			if holder != None {
				table.occupied[action] = append(table.occupied[action], Occupation{Chord: chord, By: holder})
				continue
			}
			table.chords[action] = append(table.chords[action], chord)
		}
	}
	return table
}

// Customized reports that the user set or disabled the action.
func (bindings Overrides) Customized(action Action) bool {
	return action != None && action < actionCount && bindings.entries[action].set
}

// Count is the number of user bindings, disabled ones included.
func (bindings Overrides) Count() int {
	count := 0
	for _, entry := range bindings.entries {
		if entry.set {
			count++
		}
	}
	return count
}

// Suspended reports a user binding that is kept but not used here.
func (bindings Overrides) Suspended(action Action) (Suspension, bool) {
	if action == None || action >= actionCount {
		return Suspension{}, false
	}
	table := bindings.table(currentPlatform())
	return table.suspension[action], table.state[action] == entrySuspended
}

// SuspendedCount is the number of user bindings not used here.
func (bindings Overrides) SuspendedCount() int {
	table := bindings.table(currentPlatform())
	count := 0
	for action := Action(1); action < actionCount; action++ {
		if table.state[action] == entrySuspended {
			count++
		}
	}
	return count
}

// Occupied lists the inherited keys of the action that user bindings of
// other actions hold. These are the conflicts the settings page reports.
func (bindings Overrides) Occupied(action Action) []Occupation {
	if action == None || action >= actionCount {
		return nil
	}
	return slices.Clone(bindings.table(currentPlatform()).occupied[action])
}

// ConflictCount is the number of inherited keys held by user bindings.
func (bindings Overrides) ConflictCount() int {
	table := bindings.table(currentPlatform())
	count := 0
	for action := Action(1); action < actionCount; action++ {
		count += len(table.occupied[action])
	}
	return count
}

// Yielded lists the default keys the current style gives to other actions.
func (bindings Overrides) Yielded(action Action) []Occupation {
	if action == None || action >= actionCount {
		return nil
	}
	return slices.Clone(base(bindings.style, currentPlatform()).yielded[action])
}

// Moved lists the default keys a rewritten action no longer uses in the
// current style because the style gives them to another action.
func (bindings Overrides) Moved(action Action) []Occupation {
	if action == None || action >= actionCount {
		return nil
	}
	return slices.Clone(base(bindings.style, currentPlatform()).moved[action])
}

// StyleChords is what the action responds to in the current style without
// any user binding.
func (bindings Overrides) StyleChords(action Action) []keymap.Chord {
	if action == None || action >= actionCount {
		return nil
	}
	return slices.Clone(base(bindings.style, currentPlatform()).chords[action])
}

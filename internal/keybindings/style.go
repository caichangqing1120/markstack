package keybindings

import (
	"sync"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// Style is a set of rewritten defaults that a user can switch to. The user's
// own bindings are kept apart and apply on top of every style.
type Style uint8

const (
	StyleDefault Style = iota
	StyleTypora
	StyleVSCode
	styleCount
)

// Styles lists the styles in the order the settings page offers them.
func Styles() []Style { return []Style{StyleDefault, StyleTypora, StyleVSCode} }

// ParseStyle reads the stored style name. The empty name is the default; a
// name from a newer version is not known here and reads as the default.
func ParseStyle(name string) (Style, bool) {
	switch name {
	case "":
		return StyleDefault, true
	case "typora":
		return StyleTypora, true
	case "vscode":
		return StyleVSCode, true
	}
	return StyleDefault, false
}

// Name is the stored style name; the default style stores no name.
func (style Style) Name() string {
	switch style {
	case StyleTypora:
		return "typora"
	case StyleVSCode:
		return "vscode"
	}
	return ""
}

// SourceToggleChord is the chord that, in the Typora style, both enters
// source mode and returns from it. ok is false for styles without it.
func (style Style) SourceToggleChord() (keymap.Chord, bool) {
	if style != StyleTypora {
		return keymap.Chord{}, false
	}
	chord, _ := resolve(current, char(P, '/'))
	return chord, true
}

func chords(values ...keymap.Chord) []keymap.Chord { return values }

// styleTables hold, per style and platform, the complete chord list of each
// action the style rewrites: the style's key first, then the kept defaults.
var styleTables = [styleCount][2]map[Action][]keymap.Chord{
	StyleTypora: {
		PlatformOther: {
			FormatInlineCode:     chords(char(P|gfx.ModifierShift, '`'), char(P, '`')),
			FormatStrike:         chords(char(gfx.ModifierAlt|gfx.ModifierShift, '5'), char(P|gfx.ModifierShift, 'x')),
			FormatQuote:          chords(char(P|gfx.ModifierShift, 'q'), char(P|gfx.ModifierAlt, 'q')),
			FormatOrdered:        chords(char(P|gfx.ModifierShift, '['), char(P|gfx.ModifierAlt, 'o')),
			FormatBullet:         chords(char(P|gfx.ModifierShift, ']'), char(P|gfx.ModifierAlt, 'u')),
			FormatCodeBlock:      chords(char(P|gfx.ModifierShift, 'k'), char(P|gfx.ModifierAlt, 'c')),
			FormatMathBlock:      chords(char(P|gfx.ModifierShift, 'm'), char(P|gfx.ModifierAlt, 'b')),
			FormatTable:          chords(char(P, 't'), char(P|gfx.ModifierAlt|gfx.ModifierShift, 't')),
			ViewSource:           chords(char(P, '/'), char(P|gfx.ModifierAlt, '1')),
			SlashOpen:            chords(char(P|gfx.ModifierAlt, '/')),
			WritingFocus:         chords(named(0, gfx.KeyF8), char(P|gfx.ModifierAlt, 'd')),
			WritingTypewriter:    chords(named(0, gfx.KeyF9), char(P|gfx.ModifierAlt, 't')),
			ViewSidebar:          chords(char(P|gfx.ModifierShift, 'l'), char(P|gfx.ModifierShift, 'b')),
			ViewOutline:          chords(char(P|gfx.ModifierShift, '1'), char(P|gfx.ModifierShift, 'o')),
			SearchDocument:       chords(char(P, 'f')),
			SearchFilename:       chords(char(P|gfx.ModifierAlt, 'f')),
			FormatHeadingPromote: chords(char(P, '='), char(P|gfx.ModifierAlt, ']')),
			FormatHeadingDemote:  chords(char(P, '-'), char(P|gfx.ModifierAlt, '[')),
			FontIncrease:         chords(char(P|gfx.ModifierShift, '='), char(P, '+')),
			FontDecrease:         chords(char(P|gfx.ModifierShift, '-')),
			TableRowBelow:        chords(named(P, gfx.KeyEnter), char(P|gfx.ModifierShift, 'j')),
			TableRowDelete:       chords(named(P|gfx.ModifierShift, gfx.KeyBackspace), char(P|gfx.ModifierShift, 'd')),
			FontReset:            chords(char(P|gfx.ModifierShift, '0'), char(P|gfx.ModifierAlt|gfx.ModifierShift, '0')),
		},
		PlatformDarwin: {
			FormatInlineCode:     chords(char(P|gfx.ModifierShift, '`'), char(P, '`')),
			FormatStrike:         chords(char(gfx.ModifierControl|gfx.ModifierShift, '`'), char(P|gfx.ModifierShift, 'x')),
			FormatImage:          chords(char(P|gfx.ModifierControl, 'i'), char(P|gfx.ModifierShift, 'i')),
			FormatTable:          chords(char(P|gfx.ModifierAlt, 't'), char(P|gfx.ModifierAlt|gfx.ModifierShift, 't')),
			ViewSource:           chords(char(P, '/'), char(P|gfx.ModifierAlt, '1')),
			SlashOpen:            chords(char(P|gfx.ModifierAlt, '/')),
			WritingFocus:         chords(named(0, gfx.KeyF8), char(P|gfx.ModifierAlt, 'd')),
			WritingTypewriter:    chords(named(0, gfx.KeyF9)),
			ViewSidebar:          chords(char(P|gfx.ModifierShift, 'l'), char(P|gfx.ModifierShift, 'b')),
			ViewOutline:          chords(char(P|gfx.ModifierControl, '1')),
			PaletteFiles:         chords(char(P|gfx.ModifierShift, 'o'), char(P, 'p')),
			SearchDocument:       chords(char(P, 'f')),
			SearchFilename:       chords(char(P|gfx.ModifierAlt, 'f')),
			FormatHeadingPromote: chords(char(P, '='), char(P|gfx.ModifierAlt, ']')),
			FormatHeadingDemote:  chords(char(P, '-'), char(P|gfx.ModifierAlt, '[')),
			FontIncrease:         chords(char(P|gfx.ModifierShift, '='), char(P, '+')),
			FontDecrease:         chords(char(P|gfx.ModifierShift, '-')),
			TableRowBelow:        chords(named(P, gfx.KeyEnter), char(P|gfx.ModifierShift, 'j')),
			TableRowDelete:       chords(named(P|gfx.ModifierShift, gfx.KeyBackspace), char(P|gfx.ModifierShift, 'd')),
		},
	},
	StyleVSCode: {
		PlatformOther: {
			PaletteCommands:  chords(char(P|gfx.ModifierShift, 'p'), named(0, gfx.KeyF1)),
			SearchDocument:   chords(char(P, 'f')),
			SearchFilename:   chords(char(P|gfx.ModifierAlt, 'f')),
			TabNext:          chords(named(P, gfx.KeyPageDown), char(P|gfx.ModifierShift, ']'), named(gfx.ModifierControl, gfx.KeyTab)),
			TabPrevious:      chords(named(P, gfx.KeyPageUp), char(P|gfx.ModifierShift, '['), named(gfx.ModifierControl|gfx.ModifierShift, gfx.KeyTab)),
			FormatStrike:     chords(char(gfx.ModifierAlt, 's'), char(P|gfx.ModifierShift, 'x')),
			FormatTaskToggle: chords(char(gfx.ModifierAlt, 'c'), char(P|gfx.ModifierShift, 't')),
		},
		PlatformDarwin: {
			PaletteCommands: chords(char(P|gfx.ModifierShift, 'p'), named(0, gfx.KeyF1)),
			SearchDocument:  chords(char(P, 'f')),
			SearchFilename:  chords(char(P|gfx.ModifierAlt, 'f')),
		},
	},
}

// sharedChord is one exact chord that a fixed set of actions may hold at the
// same time. Their scopes never overlap, so each context sees one owner.
type sharedChord struct {
	chord   keymap.Chord
	actions []Action
	// only limits the entry to one style; StyleDefault means every style.
	only Style
}

var sharedChords = []sharedChord{
	{chord: named(0, gfx.KeyTab), actions: []Action{SourceIndentSelection, ListIndent, TableCellNext, CodeIndent, HTMLTableCellNext}},
	{chord: named(gfx.ModifierShift, gfx.KeyTab), actions: []Action{SourceOutdent, ListOutdent, TableCellPrevious, CodeOutdent, HTMLTableCellPrevious}},
	{chord: char(P|gfx.ModifierShift, 'h'), actions: []Action{FormatHighlight, TableColumnLeft}},
	{chord: named(P, gfx.KeyEnter), actions: []Action{TableRowBelow, CodeExit}, only: StyleTypora},
}

func containsAction(actions []Action, action Action) bool {
	for _, candidate := range actions {
		if candidate == action {
			return true
		}
	}
	return false
}

// shared reports whether two actions may both hold the resolved chord. The
// storage check passes styleShared=false and so only sees the entries that
// every version of MarkStack has allowed; the style entries apply only when
// the inherited keys of that style are computed.
func shared(platform Platform, style Style, styleShared bool, chord keymap.Chord, first, second Action) bool {
	for _, entry := range sharedChords {
		if entry.only != StyleDefault && (!styleShared || entry.only != style) {
			continue
		}
		resolved, ok := resolve(platform, entry.chord)
		if ok && Normalize(resolved) == chord && containsAction(entry.actions, first) && containsAction(entry.actions, second) {
			return true
		}
	}
	return false
}

// Occupation names a chord an action lost and the action that holds it.
type Occupation struct {
	Chord keymap.Chord
	By    Action
}

type baseTable struct {
	chords  [actionCount][]keymap.Chord
	yielded [actionCount][]Occupation
	moved   [actionCount][]Occupation
}

var (
	baseMu     sync.Mutex
	baseTables [styleCount][2]*baseTable
)

// styleChords is the style's complete list for an action, or the default list
// when the style does not rewrite it. rewritten reports which one it is.
func styleChords(style Style, platform Platform, action Action) (list []keymap.Chord, rewritten bool) {
	if values, ok := styleTables[style][platform][action]; ok {
		return values, true
	}
	defaults := defaultsFor(platform, action)
	for _, chord := range defaults {
		if chord != (keymap.Chord{}) {
			list = append(list, chord)
		}
	}
	return list, false
}

// base is the style's table on the platform before any user binding: the
// style's keys over the defaults, with every default key that a style key
// takes removed. It depends only on the code's data.
func base(style Style, platform Platform) *baseTable {
	if style >= styleCount {
		style = StyleDefault
	}
	baseMu.Lock()
	defer baseMu.Unlock()
	if table := baseTables[style][platform]; table != nil {
		return table
	}
	table := new(baseTable)
	var rewritten [actionCount]bool
	for action := Action(1); action < actionCount; action++ {
		list, styled := styleChords(style, platform, action)
		rewritten[action] = styled
		for _, chord := range list {
			if resolved, ok := resolve(platform, chord); ok {
				table.chords[action] = append(table.chords[action], Normalize(resolved))
			}
		}
	}
	owner := func(chord keymap.Chord, except Action) Action {
		for other := Action(1); other < actionCount; other++ {
			if other != except && containsChord(table.chords[other], chord) {
				return other
			}
		}
		return None
	}
	for action := Action(1); action < actionCount; action++ {
		if !rewritten[action] {
			continue
		}
		// A rewritten action may drop a default key that the style gives to
		// another action, as Typewriter Mode gives ⌥⌘T to Insert Table.
		for _, chord := range defaultsFor(platform, action) {
			resolved, ok := resolve(platform, chord)
			if chord == (keymap.Chord{}) || !ok || containsChord(table.chords[action], Normalize(resolved)) {
				continue
			}
			if holder := owner(Normalize(resolved), action); holder != None && rewritten[holder] {
				table.moved[action] = append(table.moved[action], Occupation{Chord: Normalize(resolved), By: holder})
			}
		}
	}
	for action := Action(1); action < actionCount; action++ {
		if rewritten[action] {
			continue
		}
		kept := table.chords[action][:0:0]
		for _, chord := range table.chords[action] {
			owner := None
			for other := Action(1); other < actionCount && owner == None; other++ {
				if rewritten[other] && containsChord(table.chords[other], chord) && !shared(platform, style, true, chord, action, other) {
					owner = other
				}
			}
			if owner != None {
				table.yielded[action] = append(table.yielded[action], Occupation{Chord: chord, By: owner})
				continue
			}
			kept = append(kept, chord)
		}
		table.chords[action] = kept
	}
	baseTables[style][platform] = table
	return table
}

func containsChord(list []keymap.Chord, chord keymap.Chord) bool {
	for _, candidate := range list {
		if candidate == chord {
			return true
		}
	}
	return false
}

package keybindings

import "testing"

func TestShortcutQueryUsesPlatformAndLeavesNameSearchIntact(t *testing.T) {
	for _, platform := range []Platform{PlatformDarwin, PlatformOther} {
		restore := UsePlatform(platform)
		chord, ok := ParseShortcutQuery("primary+b")
		restore()
		if !ok || chord.Char != 'b' || modifiersOf(chord) != primaryFor(platform) {
			t.Errorf("platform %v primary+b = %+v %v", platform, chord, ok)
		}
	}
	for _, label := range []string{"dkwj", "打开文件", "open file", "ctrl+not-a-key"} {
		if chord, ok := ParseShortcutQuery(label); ok {
			t.Errorf("%q parsed as %+v", label, chord)
		}
	}
	for label, key := range map[string]uint16{"F8": keyF8, "Ctrl+PgDn": keyPageDown, "⌘←": keyLeft, "Shift+⌫": keyBackspace} {
		if chord, ok := ParseShortcutQuery(label); !ok || keyOf(chord) != key {
			t.Errorf("%q parsed as %+v %v", label, chord, ok)
		}
	}
}

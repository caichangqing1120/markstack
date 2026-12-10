package main

import "testing"

func TestWindowCloseCancelsUncommittedFontPreview(t *testing.T) {
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.settingsOpen = true
	state.settings.fontPicker = fontPickerState{open: true, preview: true, slot: fontUI, family: "Preview Family"}
	t.Cleanup(state.closeFontPicker)
	closed := false
	state.requestClose(func() { closed = true })
	if !closed || state.settings.fontPicker.open || state.settings.fontPicker.preview || state.fontFamily(fontUI) != state.preferences.UIFontFamily {
		t.Fatal("closing a window left an uncommitted process-wide UI font preview")
	}
}

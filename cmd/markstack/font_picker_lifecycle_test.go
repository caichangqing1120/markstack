package main

import (
	"testing"

	"markstack/internal/session"
)

func TestWindowCloseCancelsUncommittedFontPreview(t *testing.T) {
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.settingsOpen = true
	state.settings.fontPicker = fontPickerState{open: true, preview: true, slot: session.FontUI, family: "Preview Family"}
	t.Cleanup(state.closeFontPicker)
	closed := false
	state.requestClose(func() { closed = true })
	if !closed || state.settings.fontPicker.open || state.settings.fontPicker.preview || state.fontFamily(session.FontUI) != state.preferences.UIFontFamily {
		t.Fatal("closing a window left an uncommitted process-wide UI font preview")
	}
}

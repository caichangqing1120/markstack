package keybindings

import (
	"strings"
	"testing"
)

func TestOverrideLabelAndHint(t *testing.T) {
	var defaults Overrides
	disabled, err := defaults.Disable(FileSave)
	if err != nil {
		t.Fatal(err)
	}
	if disabled.Label(FileSave) != "" || disabled.Hint("Save", FileSave) != "Save" {
		t.Fatal("disabled shortcut leaked into a hint")
	}
	if got := defaults.Label(FileSave); got == "" || !strings.HasSuffix(defaults.Hint("Save", FileSave), " · "+got) {
		t.Fatal("default key name missing")
	}
}

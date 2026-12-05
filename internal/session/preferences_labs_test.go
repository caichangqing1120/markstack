package session

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPreferencesLabsDefaultsAndV1Migration(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	defaults, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Version != CurrentPreferencesVersion {
		t.Fatalf("Version = %d, want %d", defaults.Version, CurrentPreferencesVersion)
	}
	if defaults.Labs != (LabsFlags{}) {
		t.Fatalf("expected all Labs flags default false, got %+v", defaults.Labs)
	}
	if !defaults.SpellCheckEnabled() {
		t.Fatal("expected SpellCheckEnabled default true")
	}
	if defaults.EffectivePunctCompression() != "all" {
		t.Fatalf("EffectivePunctCompression = %q, want all", defaults.EffectivePunctCompression())
	}
	if defaults.SmartPunctuation {
		t.Fatal("expected SmartPunctuation default false")
	}
	if err := store.Save(defaults); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, omitted := range []string{`"labs"`, `"disableSpellCheck"`, `"punctCompression"`, `"smartPunctuation"`, `"aiGhostText"`} {
		if bytes.Contains(raw, []byte(omitted)) {
			t.Fatalf("default field %s should be omitted from JSON: %s", omitted, raw)
		}
	}

	// Legacy v1 file with aiGhostText=true migrates to Version=2 and Labs.GhostText=true.
	legacy := []byte(`{"version":1,"sourceSize":16,"readingSize":16,"readingTheme":"standard","aiGhostText":true}`)
	if err := os.WriteFile(store.Path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	migrated, err := store.Load()
	if err != nil {
		t.Fatalf("load legacy v1: %v", err)
	}
	if migrated.Version != CurrentPreferencesVersion || !migrated.Labs.GhostText || migrated.AIGhostText {
		t.Fatalf("unexpected migration result: %+v", migrated)
	}
	if migrated.Labs.Graph || migrated.Labs.MCPServer || migrated.Labs.CSVGrid || migrated.Labs.FocusTimer {
		t.Fatalf("unrelated labs flags flipped: %+v", migrated.Labs)
	}

	// Round-trip all Labs flags and typography/spell fields.
	migrated.Labs = LabsFlags{Graph: true, GhostText: true, MCPServer: true, CSVGrid: true, FocusTimer: true}
	migrated.DisableSpellCheck = true
	migrated.PunctCompression = "edges"
	migrated.SmartPunctuation = true
	migrated.RichCopyTheme = "zhihu"
	migrated.PDFPreset = "official"
	if err := store.Save(migrated); err != nil {
		t.Fatal(err)
	}
	reloaded, err := store.Load()
	if err != nil || reloaded != migrated {
		t.Fatalf("round-trip mismatch: got %+v err=%v want %+v", reloaded, err, migrated)
	}

	// Invalid punctCompression and richCopyTheme rejected.
	bad := DefaultPreferences()
	bad.PunctCompression = "invalid"
	if bad.Valid() || !errors.Is(store.Save(bad), ErrCorruptPreferences) {
		t.Fatal("accepted invalid punctCompression")
	}
	bad = DefaultPreferences()
	bad.RichCopyTheme = "unknown"
	if bad.Valid() || !errors.Is(store.Save(bad), ErrCorruptPreferences) {
		t.Fatal("accepted invalid richCopyTheme")
	}
}

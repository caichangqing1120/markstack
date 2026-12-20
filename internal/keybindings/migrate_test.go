package keybindings

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func unmarshalOverrides(t *testing.T, raw string, style Style) Overrides {
	t.Helper()
	var ov Overrides
	ov = ov.WithStyle(style)
	if err := json.Unmarshal([]byte(raw), &ov); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	return ov
}

// H50: All 91 actions are conflict-free on both platforms and all 3 presets,
// StyleDefault assigns Primary+F to SearchDocument, Primary+Alt+F to
// SearchFilename, Primary+Shift+F to SearchWorkspace, and keeps ViewOutline
// on Primary+Shift+O.
func TestH50DefaultSearchBindingsAndPresets(t *testing.T) {
	if len(Actions()) != int(actionCount)-1 {
		t.Fatalf("expected %d actions, got %d", int(actionCount)-1, len(Actions()))
	}
	for _, sample := range platforms {
		onPlatform(t, sample.platform)
		wantDoc := resolved(t, sample.platform, char(P, 'f'))
		wantFile := resolved(t, sample.platform, char(P|gfx.ModifierAlt, 'f'))
		wantWorkspace := resolved(t, sample.platform, char(P|gfx.ModifierShift, 'f'))
		wantOutline := resolved(t, sample.platform, char(P|gfx.ModifierShift, 'o'))
		wantPaletteFiles := resolved(t, sample.platform, char(P, 'p'))

		for _, style := range Styles() {
			ov := (Overrides{}).WithStyle(style)
			if err := ov.Validate(); err != nil {
				t.Fatalf("%s style %d Validate() = %v", sample.name, style, err)
			}
			if ov.ConflictCount() != 0 {
				t.Fatalf("%s style %d ConflictCount() = %d", sample.name, style, ov.ConflictCount())
			}
			if got := ov.Chords(SearchDocument); len(got) != 1 || got[0] != wantDoc {
				t.Fatalf("%s style %d SearchDocument = %v, want [%v]", sample.name, style, got, wantDoc)
			}
			if got := ov.Chords(SearchFilename); len(got) != 1 || got[0] != wantFile {
				t.Fatalf("%s style %d SearchFilename = %v, want [%v]", sample.name, style, got, wantFile)
			}
			if got := ov.Chords(SearchWorkspace); len(got) != 1 || got[0] != wantWorkspace {
				t.Fatalf("%s style %d SearchWorkspace = %v, want [%v]", sample.name, style, got, wantWorkspace)
			}
			if moved := ov.Moved(SearchDocument); len(moved) != 0 {
				t.Fatalf("%s style %d SearchDocument unexpectedly moved: %+v", sample.name, style, moved)
			}
			if moved := ov.Moved(SearchFilename); len(moved) != 0 {
				t.Fatalf("%s style %d SearchFilename unexpectedly moved: %+v", sample.name, style, moved)
			}
			if ov.ResolveChord(wantDoc, ContextGlobal) != SearchDocument {
				t.Fatalf("%s style %d %s did not resolve SearchDocument", sample.name, style, wantDoc.Label())
			}
			if ov.ResolveChord(wantFile, ContextGlobal) != SearchFilename {
				t.Fatalf("%s style %d %s did not resolve SearchFilename", sample.name, style, wantFile.Label())
			}
		}

		// StyleDefault invariants: ViewOutline stays on Primary+Shift+O, PaletteFiles on Primary+P.
		def := Overrides{}
		if got := def.Chords(ViewOutline); len(got) != 1 || got[0] != wantOutline {
			t.Fatalf("%s StyleDefault ViewOutline = %v, want [%v]", sample.name, got, wantOutline)
		}
		if def.ResolveChord(wantOutline, ContextGlobal) != ViewOutline {
			t.Fatalf("%s StyleDefault %s did not resolve ViewOutline", sample.name, wantOutline.Label())
		}
		if got := def.Chords(PaletteFiles); len(got) != 1 || got[0] != wantPaletteFiles {
			t.Fatalf("%s StyleDefault PaletteFiles = %v, want [%v]", sample.name, got, wantPaletteFiles)
		}
	}
}

// H50: MigrateV4ToV5 covers S1-S5 for StyleDefault across both platforms,
// explicit old-default pinning, cross-platform literal chords, both-occupied
// safety, idempotency, and Typora/VSCode no-op.
func TestH50MigrateV4ToV5Scenarios(t *testing.T) {
	for _, sample := range platforms {
		t.Run(sample.name, func(t *testing.T) {
			onPlatform(t, sample.platform)
			pf := resolved(t, sample.platform, char(P, 'f'))
			pAltF := resolved(t, sample.platform, char(P|gfx.ModifierAlt, 'f'))
			pAltK := resolved(t, sample.platform, char(P|gfx.ModifierAlt, 'k'))

			t.Run("S1_empty_and_unrelated", func(t *testing.T) {
				for _, raw := range []string{`{}`, `{"format.bold":"primary+alt+k"}`} {
					before := unmarshalOverrides(t, raw, StyleDefault)
					got := before.MigrateV4ToV5()
					if got != before {
						t.Fatalf("S1 %s mutated overrides: got=%+v want=%+v", raw, got, before)
					}
					if err := got.Validate(); err != nil {
						t.Fatalf("S1 %s Validate() = %v", raw, err)
					}
					if got.ConflictCount() != 0 {
						t.Fatalf("S1 %s ConflictCount() = %d", raw, got.ConflictCount())
					}
					if got.ResolveChord(pf, ContextGlobal) != SearchDocument {
						t.Fatalf("S1 %s Primary+F did not resolve SearchDocument", raw)
					}
					if got.ResolveChord(pAltF, ContextGlobal) != SearchFilename {
						t.Fatalf("S1 %s Primary+Alt+F did not resolve SearchFilename", raw)
					}
				}
			})

			t.Run("S2_custom_search_document", func(t *testing.T) {
				cases := []struct {
					name      string
					raw       string
					wantDoc   []keymap.Chord
					wantFile  []keymap.Chord
					keepExact bool
				}{
					{
						name:      "bound_to_primary_f",
						raw:       `{"search.document":"primary+f"}`,
						wantDoc:   []keymap.Chord{pf},
						wantFile:  []keymap.Chord{pAltF},
						keepExact: true,
					},
					{
						name:      "bound_to_custom_key",
						raw:       `{"search.document":"primary+alt+k"}`,
						wantDoc:   []keymap.Chord{pAltK},
						wantFile:  []keymap.Chord{pAltF},
						keepExact: true,
					},
					{
						name:      "disabled",
						raw:       `{"search.document":""}`,
						wantDoc:   nil,
						wantFile:  []keymap.Chord{pAltF},
						keepExact: true,
					},
					{
						name:      "pinned_to_v4_default_primary_alt_f",
						raw:       `{"search.document":"primary+alt+f"}`,
						wantDoc:   []keymap.Chord{pAltF},
						wantFile:  []keymap.Chord{pf},
						keepExact: false,
					},
				}
				for _, tc := range cases {
					t.Run(tc.name, func(t *testing.T) {
						before := unmarshalOverrides(t, tc.raw, StyleDefault)
						got := before.MigrateV4ToV5()
						if tc.keepExact && got != before {
							t.Fatalf("S2 %s changed overrides", tc.name)
						}
						if err := got.Validate(); err != nil {
							t.Fatalf("S2 %s Validate() = %v", tc.name, err)
						}
						if got.ConflictCount() != 0 {
							t.Fatalf("S2 %s ConflictCount() = %d", tc.name, got.ConflictCount())
						}
						if fmt.Sprint(got.Chords(SearchDocument)) != fmt.Sprint(tc.wantDoc) {
							t.Fatalf("S2 %s SearchDocument = %v, want %v", tc.name, got.Chords(SearchDocument), tc.wantDoc)
						}
						if fmt.Sprint(got.Chords(SearchFilename)) != fmt.Sprint(tc.wantFile) {
							t.Fatalf("S2 %s SearchFilename = %v, want %v", tc.name, got.Chords(SearchFilename), tc.wantFile)
						}
					})
				}
			})

			t.Run("S3_custom_or_disabled_search_filename", func(t *testing.T) {
				cases := []struct {
					name      string
					raw       string
					wantDoc   []keymap.Chord
					wantFile  []keymap.Chord
					keepExact bool
				}{
					{
						name:      "bound_to_custom_key",
						raw:       `{"search.filename":"primary+alt+k"}`,
						wantDoc:   []keymap.Chord{pf},
						wantFile:  []keymap.Chord{pAltK},
						keepExact: true,
					},
					{
						name:      "disabled",
						raw:       `{"search.filename":""}`,
						wantDoc:   []keymap.Chord{pf},
						wantFile:  nil,
						keepExact: true,
					},
					{
						name:      "bound_to_primary_alt_f",
						raw:       `{"search.filename":"primary+alt+f"}`,
						wantDoc:   []keymap.Chord{pf},
						wantFile:  []keymap.Chord{pAltF},
						keepExact: true,
					},
					{
						name:      "pinned_to_v4_default_primary_f",
						raw:       `{"search.filename":"primary+f"}`,
						wantDoc:   []keymap.Chord{pAltF},
						wantFile:  []keymap.Chord{pf},
						keepExact: false,
					},
				}
				for _, tc := range cases {
					t.Run(tc.name, func(t *testing.T) {
						before := unmarshalOverrides(t, tc.raw, StyleDefault)
						got := before.MigrateV4ToV5()
						if tc.keepExact && got != before {
							t.Fatalf("S3 %s changed overrides", tc.name)
						}
						if err := got.Validate(); err != nil {
							t.Fatalf("S3 %s Validate() = %v", tc.name, err)
						}
						if got.ConflictCount() != 0 {
							t.Fatalf("S3 %s ConflictCount() = %d", tc.name, got.ConflictCount())
						}
						if fmt.Sprint(got.Chords(SearchDocument)) != fmt.Sprint(tc.wantDoc) {
							t.Fatalf("S3 %s SearchDocument = %v, want %v", tc.name, got.Chords(SearchDocument), tc.wantDoc)
						}
						if fmt.Sprint(got.Chords(SearchFilename)) != fmt.Sprint(tc.wantFile) {
							t.Fatalf("S3 %s SearchFilename = %v, want %v", tc.name, got.Chords(SearchFilename), tc.wantFile)
						}
					})
				}
			})

			t.Run("S4_third_party_occupies_primary_alt_f", func(t *testing.T) {
				for _, raw := range []string{
					`{"search.document":"primary+alt+k","format.bold":"primary+alt+f"}`,
					`{"search.document":"","format.bold":"primary+alt+f"}`,
				} {
					before := unmarshalOverrides(t, raw, StyleDefault)
					got := before.MigrateV4ToV5()
					if err := got.Validate(); err != nil {
						t.Fatalf("S4 %s Validate() = %v", raw, err)
					}
					if got.ConflictCount() != 0 {
						t.Fatalf("S4 %s ConflictCount() = %d", raw, got.ConflictCount())
					}
					if got.ResolveChord(pAltF, ContextMarkdown) != FormatBold {
						t.Fatalf("S4 %s FormatBold lost Primary+Alt+F", raw)
					}
					if got.ResolveChord(pf, ContextGlobal) != SearchFilename {
						t.Fatalf("S4 %s SearchFilename did not preserve Primary+F", raw)
					}
					if !got.Customized(SearchFilename) {
						t.Fatalf("S4 %s SearchFilename override was not written", raw)
					}
					// Idempotent on second call.
					if again := got.MigrateV4ToV5(); again != got {
						t.Fatalf("S4 %s migration is not idempotent", raw)
					}
				}
				// When Primary+F is also occupied (by SearchDocument or another action), do not overwrite or collide.
				for _, raw := range []string{
					`{"search.document":"primary+f","format.bold":"primary+alt+f"}`,
					`{"search.document":"primary+alt+k","format.bold":"primary+alt+f","format.italic":"primary+f"}`,
				} {
					before := unmarshalOverrides(t, raw, StyleDefault)
					got := before.MigrateV4ToV5()
					if got != before {
						t.Fatalf("S4 occupied-fallback %s unexpectedly mutated overrides", raw)
					}
					if err := got.Validate(); err != nil {
						t.Fatalf("S4 occupied-fallback %s Validate() = %v", raw, err)
					}
				}
			})

			t.Run("S5_third_party_occupies_primary_f", func(t *testing.T) {
				for _, raw := range []string{
					`{"search.filename":"primary+alt+k","format.bold":"primary+f"}`,
					`{"search.filename":"","format.bold":"primary+f"}`,
				} {
					before := unmarshalOverrides(t, raw, StyleDefault)
					got := before.MigrateV4ToV5()
					if err := got.Validate(); err != nil {
						t.Fatalf("S5 %s Validate() = %v", raw, err)
					}
					if got.ConflictCount() != 0 {
						t.Fatalf("S5 %s ConflictCount() = %d", raw, got.ConflictCount())
					}
					if got.ResolveChord(pf, ContextMarkdown) != FormatBold {
						t.Fatalf("S5 %s FormatBold lost Primary+F", raw)
					}
					if got.ResolveChord(pAltF, ContextGlobal) != SearchDocument {
						t.Fatalf("S5 %s SearchDocument did not preserve Primary+Alt+F", raw)
					}
					if !got.Customized(SearchDocument) {
						t.Fatalf("S5 %s SearchDocument override was not written", raw)
					}
					// Idempotent on second call.
					if again := got.MigrateV4ToV5(); again != got {
						t.Fatalf("S5 %s migration is not idempotent", raw)
					}
				}
				// When Primary+Alt+F is also occupied, do not overwrite or collide.
				for _, raw := range []string{
					`{"search.filename":"primary+alt+f","format.bold":"primary+f"}`,
					`{"search.filename":"primary+alt+k","format.bold":"primary+f","format.italic":"primary+alt+f"}`,
				} {
					before := unmarshalOverrides(t, raw, StyleDefault)
					got := before.MigrateV4ToV5()
					if got != before {
						t.Fatalf("S5 occupied-fallback %s unexpectedly mutated overrides", raw)
					}
					if err := got.Validate(); err != nil {
						t.Fatalf("S5 occupied-fallback %s Validate() = %v", raw, err)
					}
				}
			})

			t.Run("literal_ctrl_and_meta_chords", func(t *testing.T) {
				// S4 with literal ctrl+alt+f: preserves SearchFilename -> primary+f without conflict on either platform.
				s4Literal := unmarshalOverrides(t, `{"search.document":"primary+alt+k","format.bold":"ctrl+alt+f"}`, StyleDefault)
				gotS4 := s4Literal.MigrateV4ToV5()
				if err := gotS4.Validate(); err != nil || gotS4.ConflictCount() != 0 || gotS4.ResolveChord(pf, ContextGlobal) != SearchFilename {
					t.Fatalf("S4 literal ctrl+alt+f failed: err=%v conflicts=%d file=%v", gotS4.Validate(), gotS4.ConflictCount(), gotS4.Chords(SearchFilename))
				}

				// S5 with literal ctrl+f: preserves SearchDocument -> primary+alt+f without conflict on either platform.
				s5Literal := unmarshalOverrides(t, `{"search.filename":"primary+alt+k","format.bold":"ctrl+f"}`, StyleDefault)
				gotS5 := s5Literal.MigrateV4ToV5()
				if err := gotS5.Validate(); err != nil || gotS5.ConflictCount() != 0 || gotS5.ResolveChord(pAltF, ContextGlobal) != SearchDocument {
					t.Fatalf("S5 literal ctrl+f failed: err=%v conflicts=%d doc=%v", gotS5.Validate(), gotS5.ConflictCount(), gotS5.Chords(SearchDocument))
				}

				// S4 where literal ctrl+f already occupies Primary+F on PlatformOther: must NOT assign primary+f and cause SuspendCollision.
				s4Blocked := unmarshalOverrides(t, `{"search.document":"primary+alt+k","format.bold":"primary+alt+f","format.italic":"ctrl+f"}`, StyleDefault)
				if got := s4Blocked.MigrateV4ToV5(); got != s4Blocked {
					t.Fatalf("S4 with literal ctrl+f unexpectedly assigned primary+f")
				}
			})

			t.Run("typora_and_vscode_are_noops", func(t *testing.T) {
				payloads := []string{
					`{}`,
					`{"search.document":"primary+alt+k","format.bold":"primary+alt+f"}`,
					`{"search.filename":"primary+alt+k","format.bold":"primary+f"}`,
					`{"search.document":"primary+alt+f"}`,
					`{"search.filename":"primary+f"}`,
				}
				for _, style := range []Style{StyleTypora, StyleVSCode} {
					for _, raw := range payloads {
						before := unmarshalOverrides(t, raw, style)
						got := before.MigrateV4ToV5()
						if got != before {
							t.Fatalf("style %d mutated %s", style, raw)
						}
						if err := got.Validate(); err != nil {
							t.Fatalf("style %d Validate() = %v", style, err)
						}
					}
				}
			})
		})
	}
}

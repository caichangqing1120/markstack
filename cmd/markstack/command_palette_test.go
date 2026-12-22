package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/workspace"
)

func TestParsePaletteQuery(t *testing.T) {
	mode, q := parsePaletteQuery(" > sync ")
	if mode != paletteModeCommands || q != "sync" {
		t.Fatalf("got (%v, %q), want commands/sync", mode, q)
	}
	mode, q = parsePaletteQuery("#Architecture")
	if mode != paletteModeHeadings || q != "Architecture" {
		t.Fatalf("got (%v, %q), want headings/Architecture", mode, q)
	}
	mode, q = parsePaletteQuery("readme")
	if mode != paletteModeDefault || q != "readme" {
		t.Fatalf("got (%v, %q), want default/readme", mode, q)
	}
}

func TestCommandPalettePrefixSwitchingAndRichHTMLFiles(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	mdPath := filepath.Join(root, "guide.md")
	mhPath := filepath.Join(root, "visual.mh")
	if err := os.WriteFile(mdPath, []byte("# Overview\n\nBody\n\n## Architecture\n\n### Subheading\n\n#### Deep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mhPath, []byte("<p>Rich doc</p>"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, root)
	state.openFile(mdPath)

	files := state.paletteCtrl().files()
	foundMH := false
	foundCurrentGuide := false
	for _, entry := range files {
		if entry.en == "visual.mh" {
			foundMH = true
			if entry.category != paletteCatFile || len(entry.icon.Commands) == 0 {
				t.Fatalf("expected file category and vector icon on visual.mh, got %+v", entry)
			}
		}
		if entry.en == "guide.md" && entry.current {
			foundCurrentGuide = true
		}
	}
	if !foundMH {
		t.Fatalf("expected visual.mh (RichHTMLKind) in paletteFiles, got %+v", files)
	}
	if !foundCurrentGuide {
		t.Fatalf("expected active document guide.md marked current in paletteFiles, got %+v", files)
	}

	state.paletteCtrl().open(true, gfx.ID{})
	if state.palette.mode != paletteModeFiles {
		t.Fatalf("initial mode = %v, want files", state.palette.mode)
	}

	state.palette.query = text.NewEditor("#arch")
	state.paletteCtrl().filter()
	if state.palette.mode != paletteModeHeadings {
		t.Fatalf("mode after '#arch' = %v, want headings", state.palette.mode)
	}
	if len(state.palette.results) != 1 {
		t.Fatalf("expected 1 heading match for #arch, got %d (%+v)", len(state.palette.results), state.palette.entries)
	}
	if got := state.palette.entries[state.palette.results[0]]; got.en != "Architecture" || got.badge != "H2" || got.indent != 1 || got.shortcut != "L5" || got.category != paletteCatOutline {
		t.Fatalf("matched heading = %+v, want title=Architecture badge=H2 indent=1 shortcut=L5 category=Outline", got)
	}
	if len(state.palette.entries) != 4 ||
		len(state.palette.entries[0].icon.Commands) != len(icons.Heading1.Commands) ||
		len(state.palette.entries[1].icon.Commands) != len(icons.Heading2.Commands) ||
		len(state.palette.entries[2].icon.Commands) != len(icons.Heading3.Commands) ||
		len(state.palette.entries[3].icon.Commands) != len(icons.Heading.Commands) {
		t.Fatalf("unexpected heading icons across H1..H4: %+v", state.palette.entries)
	}

	state.palette.query = text.NewEditor("> history")
	state.paletteCtrl().filter()
	if state.palette.mode != paletteModeCommands {
		t.Fatalf("mode after '> history' = %v, want commands", state.palette.mode)
	}
	if len(state.palette.results) == 0 {
		t.Fatal("expected at least 1 command matching '> history'")
	}

	state.palette.query = text.NewEditor("")
	state.paletteCtrl().filter()
	if state.palette.mode != paletteModeFiles {
		t.Fatalf("mode after clearing query = %v, want files", state.palette.mode)
	}
}

func TestCommandPaletteThemesFormatBarAnd540ModalLayout(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	var canvas gfx.Canvas
	hs, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hs.Close)
	driver := hs.Driver()
	if err := hs.Resize(960, 640); err != nil {
		t.Fatal(err)
	}

	// Verify all 8 paired builtinThemeFamilies and Toggle Formatting Toolbar exist in commands()
	cmds := state.paletteCtrl().commands()
	wantFormatShortcut := state.preferences.Shortcuts.Label(keybindings.ViewFormatBar)
	var formatBarEntry *paletteEntry
	seenThemes := make(map[string]paletteEntry)
	for i := range cmds {
		entry := cmds[i]
		if entry.zh == "切换格式工具栏" && entry.en == "Toggle Formatting Toolbar" {
			e := entry
			formatBarEntry = &e
		}
		for _, spec := range builtinThemeFamilies {
			if strings.HasSuffix(entry.zh, "："+spec.Zh) && strings.HasSuffix(entry.en, ": "+spec.En) {
				seenThemes[spec.Key] = entry
			}
		}
	}
	if formatBarEntry == nil {
		t.Fatal("Toggle Formatting Toolbar command missing from Command Palette")
	}
	if formatBarEntry.shortcut != wantFormatShortcut || formatBarEntry.category != paletteCatView {
		t.Fatalf("format bar entry = %+v, want shortcut=%q category=View", *formatBarEntry, wantFormatShortcut)
	}
	if !state.preferences.HideFormatBar {
		t.Fatal("expected default v3 HideFormatBar == true")
	}
	formatBarEntry.run()
	if state.preferences.HideFormatBar {
		t.Fatal("executing Toggle Formatting Toolbar did not show format bar")
	}
	formatBarEntry.run()
	if !state.preferences.HideFormatBar {
		t.Fatal("executing Toggle Formatting Toolbar second time did not hide format bar")
	}

	for _, spec := range builtinThemeFamilies {
		entry, ok := seenThemes[spec.Key]
		if !ok {
			t.Fatalf("theme family %q (%s/%s) missing from Command Palette", spec.Key, spec.Zh, spec.En)
		}
		if entry.category != paletteCatTheme {
			t.Fatalf("theme %q category = %v, want Theme", spec.Key, entry.category)
		}
		entry.run()
		if state.preferences.ReadingTheme != spec.Key {
			t.Fatalf("running palette theme %q set ReadingTheme=%q", spec.Key, state.preferences.ReadingTheme)
		}
	}

	// Verify 540px Spotlight geometry, Esc keycap, teaching footer, Current badge, and zero overlap at 960x640 & 740x500
	for _, vp := range []struct{ w, h int }{{960, 640}, {740, 500}} {
		if err := hs.Resize(vp.w, vp.h); err != nil {
			t.Fatal(err)
		}
		for _, filesMode := range []bool{false, true} {
			state.paletteCtrl().open(filesMode, gfx.ID{})
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			snap := hs.Snapshot()
			for _, problem := range headless.CheckLayout(snap) {
				if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
					t.Fatalf("%dx%d files=%v layout problem: %+v", vp.w, vp.h, filesMode, problem)
				}
			}
			expectedRowW := float32(540 - 16)
			foundRow := false
			for _, hit := range snap.Hits {
				if hit.ID == paletteRows.At(0) {
					foundRow = true
					if hit.Bounds.Width != expectedRowW || hit.Bounds.Height != paletteRowHeight {
						t.Fatalf("row bounds = %+v, want width=%v height=%v", hit.Bounds, expectedRowW, paletteRowHeight)
					}
				}
			}
			if !foundRow {
				t.Fatalf("%dx%d files=%v missing palette row 0", vp.w, vp.h, filesMode)
			}
			for _, token := range []string{"↑↓", "选择", "↵", "执行", "Esc", "关闭"} {
				if !hasText(driver, token) {
					t.Fatalf("%dx%d files=%v missing footer/header token %q", vp.w, vp.h, filesMode, token)
				}
			}
			if filesMode && !hasText(driver, "当前") {
				t.Fatalf("%dx%d filesMode expected '当前' badge on active document", vp.w, vp.h)
			}
			state.paletteCtrl().finish(-1)
		}
	}
}

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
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
	root := evalPathClean(t.TempDir())
	mdPath := filepath.Join(root, "guide.md")
	mhPath := filepath.Join(root, "visual.mh")
	if err := os.WriteFile(mdPath, []byte("# Overview\n\nBody\n\n## Architecture\n\nDetails\n"), 0o600); err != nil {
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
	for _, entry := range files {
		if entry.en == "visual.mh" {
			foundMH = true
			break
		}
	}
	if !foundMH {
		t.Fatalf("expected visual.mh (RichHTMLKind) in paletteFiles, got %+v", files)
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
	if got := state.palette.entries[state.palette.results[0]]; got.en != "Architecture" || got.badge != "H2" || got.indent != 1 || got.shortcut != "L5" {
		t.Fatalf("matched heading = %+v, want title=Architecture badge=H2 indent=1 shortcut=L5", got)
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

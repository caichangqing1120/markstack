package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/themepack"
	"markstack/internal/workspace"
)

func TestCobaltWindowSuppliesEmbeddedIcon(t *testing.T) {
	icon := newConfig(newModel()).Icon
	if icon.Size < 512 || len(icon.RGBA) != icon.Size*icon.Size*4 {
		t.Fatalf("running window has no production icon: size=%d bytes=%d", icon.Size, len(icon.RGBA))
	}
}

func TestCobaltChromeUsesVectorGlyphs(t *testing.T) {
	_, driver := testDriver(t)
	for _, text := range driver.Snapshot().Texts {
		switch text.Value {
		case "☰", "⌕", "↻", "▣", "✎", "⌫", "×":
			t.Errorf("chrome still paints font glyph %q", text.Value)
		}
	}
}

func TestCobaltModesDisableUnsupportedDocumentKinds(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Kind = workspace.PlainKind
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	for _, id := range []gfx.ID{renderedModeID, readModeID} {
		found := false
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == id {
				found = true
				if !hit.Disabled {
					t.Errorf("unsupported mode %v is enabled", id)
				}
			}
		}
		if !found {
			t.Errorf("mode %v disappeared instead of exposing disabled state", id)
		}
	}
}

func TestCobaltFileMenuArrowNavigationAndActivation(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, fileMenuID)
	if err := driver.Key(gfx.KeyHome, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != menuNewID {
		t.Fatalf("Home focus=%v, want new document", driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != controlTree.ID(page, "menu-new-window") {
		t.Fatalf("Down focus=%v, want new window", driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != menuDailyNoteID {
		t.Fatalf("Down focus=%v, want daily note", driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyHome, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.fileMenuOpen || len(state.session.Tabs) != 2 {
		t.Fatalf("file menu keyboard activation: menu=%v tabs=%d", state.chrome.fileMenuOpen, len(state.session.Tabs))
	}
}

func TestCobaltTitlebarActionsDoNotOverlap(t *testing.T) {
	for _, width := range []int{740, 999, 1000, 1200, 1605} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/dark=%v", width, dark), func(t *testing.T) {
				state := newModel()
				var canvas gfx.Canvas
				driver, err := app.NewDriver(newConfig(state), &canvas)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(driver.Close)
				state.dark = dark
				if err := driver.Resize(width, 500); err != nil {
					t.Fatal(err)
				}
				var actions []gfx.Hit
				actionIDs := map[gfx.ID]bool{
					sidebarToggleID: true, fileMenuID: true, newFileID: true,
					renderedModeID: true, editModeID: true, readModeID: true,
					findDocumentID: true, appearancePopoverID: true, topExportMenuID: true,
					settingsToggleID: true, outlineToggleID: true, aiChatToggleID: true,
				}
				leading, trailing := canvas.TitlebarInsets()
				for _, hit := range driver.Snapshot().Hits {
					if actionIDs[hit.ID] {
						actions = append(actions, hit)
						if hit.Bounds.X < leading || hit.Bounds.X+hit.Bounds.Width > float32(width)-trailing || hit.Bounds.Y < 0 || hit.Bounds.Y+hit.Bounds.Height > topBarHeight {
							t.Errorf("action %q outside safe titlebar: %+v", hit.Label, hit.Bounds)
						}
					}
				}
				if len(actions) != len(actionIDs) {
					t.Fatalf("titlebar actions=%d, want %d", len(actions), len(actionIDs))
				}
				for index, action := range actions {
					for _, other := range actions[index+1:] {
						if action.Bounds.X < other.Bounds.X+other.Bounds.Width && other.Bounds.X < action.Bounds.X+action.Bounds.Width {
							t.Errorf("overlapping actions %q and %q", action.Label, other.Label)
						}
					}
				}
			})
		}
	}
}

func TestCobaltWorkspaceSearchUsesVectorBackButton(t *testing.T) {
	_, driver := testDriver(t)
	clickID(t, driver, workspaceOpenID)
	for _, text := range driver.Snapshot().Texts {
		if text.Value == "←" {
			t.Fatal("workspace search still paints a font back arrow")
		}
	}
}

func TestCobaltMenuDismissalDoesNotActivateBackground(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, fileMenuID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.fileMenuOpen || driver.Snapshot().Focused != fileMenuID {
		t.Fatalf("Escape menu=%v focus=%v", state.chrome.fileMenuOpen, driver.Snapshot().Focused)
	}
	clickID(t, driver, fileMenuID)
	clickID(t, driver, newFileID)
	if state.chrome.fileMenuOpen || len(state.session.Tabs) != 1 {
		t.Fatalf("outside dismissal activated background: menu=%v tabs=%d", state.chrome.fileMenuOpen, len(state.session.Tabs))
	}
}

func TestCobaltMenuSkipsDisabledExports(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Kind = workspace.PlainKind
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// On non-Markdown documents, topbar Export Card trigger exposes disabled state cleanly.
	if hit, ok := findHitBounds(driver, topExportMenuID); !ok || !hit.Disabled {
		t.Fatalf("topExportMenuID on PlainKind: ok=%v disabled=%v", ok, hit.Disabled)
	}
	// Inside slimmed File menu, End lands on Settings and Up skips disabled Split View and Close Workspace.
	clickID(t, driver, fileMenuID)
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != menuSettingsID {
		t.Fatalf("End focus=%v, want settings", driver.Snapshot().Focused)
	}
	reachedSaveAs := false
	for range 8 {
		if err := driver.Key(gfx.KeyUp, 0); err != nil {
			t.Fatal(err)
		}
		focused := driver.Snapshot().Focused
		if focused == splitModeID || focused == menuCloseWorkspaceID {
			t.Fatalf("keyboard navigation landed on disabled item: %v", focused)
		}
		if focused == saveAsID {
			reachedSaveAs = true
			break
		}
	}
	if !reachedSaveAs {
		t.Fatalf("Up focus did not skip disabled split view to reach saveAsID (stuck at %v)", driver.Snapshot().Focused)
	}
	if hit, ok := findHitBounds(driver, splitModeID); !ok || !hit.Disabled {
		t.Fatalf("unsupported splitModeID on PlainKind: ok=%v disabled=%v", ok, hit.Disabled)
	}
}

func TestBrandMasterIconOpaqueAndInkstoneMark(t *testing.T) {
	icon := newConfig(newModel()).Icon
	if icon.Size < 512 || len(icon.RGBA) != icon.Size*icon.Size*4 {
		t.Fatalf("running window has no production icon: size=%d bytes=%d", icon.Size, len(icon.RGBA))
	}

	masterPath := filepath.Join("..", "..", "assets", "markstack-icon.png")
	f, err := os.Open(masterPath)
	if err != nil {
		t.Fatalf("open master icon: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode master icon: %v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != 1024 || bounds.Dy() != 1024 {
		t.Fatalf("master icon bounds = %dx%d, want 1024x1024", bounds.Dx(), bounds.Dy())
	}
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a != 0xffff {
				t.Fatalf("non-opaque pixel at (%d,%d): alpha=%d", x, y, a)
			}
		}
	}

	// Verify key Inkstone Stacked Sheets regions (inkstone corner, warm alabaster paper, vermilion ribbon, dark Ink M)
	rCorner, gCorner, bCorner, _ := img.At(16, 16).RGBA()
	if rCorner>>8 > 60 || gCorner>>8 > 64 || bCorner>>8 > 72 {
		t.Fatalf("top-left corner should be matte sumi-inkstone, got RGB(%d,%d,%d)", rCorner>>8, gCorner>>8, bCorner>>8)
	}
	rPaper, gPaper, bPaper, _ := img.At(420, 310).RGBA()
	if rPaper>>8 < 235 || gPaper>>8 < 230 || bPaper>>8 < 220 {
		t.Fatalf("front sheet should be luminous warm alabaster, got RGB(%d,%d,%d)", rPaper>>8, gPaper>>8, bPaper>>8)
	}
	rRibbon, gRibbon, bRibbon, _ := img.At(712, 310).RGBA()
	if int(rRibbon>>8) < 180 || int(rRibbon>>8)-int(gRibbon>>8) < 80 || int(rRibbon>>8)-int(bRibbon>>8) < 110 {
		t.Fatalf("top-right bookmark ribbon should be vermilion, got RGB(%d,%d,%d)", rRibbon>>8, gRibbon>>8, bRibbon>>8)
	}
	rInkM, gInkM, bInkM, _ := img.At(360, 560).RGBA()
	if rInkM>>8 > 55 || gInkM>>8 > 58 || bInkM>>8 > 65 {
		t.Fatalf("left stem of geometric Ink M should be deep ink, got RGB(%d,%d,%d)", rInkM>>8, gInkM>>8, bInkM>>8)
	}

	if icons.MarkstackMark.ViewBox != 24.0 || icons.MarkstackMark.Stroke != 1.65 || len(icons.MarkstackMark.Layers) != 5 {
		t.Fatalf("MarkstackMark unexpected metadata: ViewBox=%v Stroke=%v Layers=%d",
			icons.MarkstackMark.ViewBox, icons.MarkstackMark.Stroke, len(icons.MarkstackMark.Layers))
	}
}

func TestChromeIconsWorkbenchThemesWCAGContrast(t *testing.T) {
	// Verify themepack.CanonicalKey legacy aliases and 8 canonical theme keys
	aliases := map[string]string{
		"":            "paper",
		"standard":    "paper",
		"paper":       "paper",
		"soft":        "warm",
		"warm":        "warm",
		"github":      "mist",
		"mist":        "mist",
		"parchment":   "amber",
		"academic":    "amber",
		"amber":       "amber",
		"pine":        "pine",
		"graphite":    "graphite",
		"sakura":      "sakura",
		"nord":        "nord",
		"custom:demo": "custom:demo",
	}
	for in, want := range aliases {
		if got := themepack.CanonicalKey(in); got != want {
			t.Fatalf("themepack.CanonicalKey(%q) = %q, want %q", in, got, want)
		}
	}

	for _, dark := range []bool{false, true} {
		seenPapers := make(map[ui.Color]string)
		seenSidebars := make(map[ui.Color]string)
		for _, spec := range builtinThemeFamilies {
			t.Run(fmt.Sprintf("%s/dark=%v", spec.Key, dark), func(t *testing.T) {
				state := newModel()
				state.dark = dark
				state.preferences.ReadingTheme = spec.Key
				_, palette := state.look()
				appearance := state.markdownAppearance(palette)

				if prev := seenPapers[palette.background]; prev != "" {
					t.Fatalf("theme %q shares background %v with %q", spec.Key, palette.background, prev)
				}
				seenPapers[palette.background] = spec.Key
				if prev := seenSidebars[palette.sidebar]; prev != "" {
					t.Fatalf("theme %q shares sidebar %v with %q", spec.Key, palette.sidebar, prev)
				}
				seenSidebars[palette.sidebar] = spec.Key

				wantSelAlpha := float32(0.13)
				if dark {
					wantSelAlpha = 0.20
				}
				if diff := palette.selected.Alpha - wantSelAlpha; diff < -0.005 || diff > 0.005 {
					t.Fatalf("selected alpha = %v, want %v", palette.selected.Alpha, wantSelAlpha)
				}

				requireContrast := func(name string, fg, bg ui.Color, minRatio float64) {
					t.Helper()
					if got := wcagContrastRatio(fg, bg); got < minRatio {
						t.Errorf("%s contrast = %.2f (fg=%v bg=%v), want >= %.2f", name, got, fg, bg, minRatio)
					}
				}

				for _, surf := range []struct {
					name  string
					color ui.Color
				}{
					{"background", palette.background},
					{"sidebar", palette.sidebar},
					{"bar", palette.bar},
					{"elevated", palette.elevated},
				} {
					requireContrast("ink/"+surf.name, palette.ink, surf.color, 7.0)
					requireContrast("inkSecondary/"+surf.name, palette.inkSecondary, surf.color, 4.5)
					requireContrast("muted/"+surf.name, palette.muted, surf.color, 4.5)
					requireContrast("accent/"+surf.name, palette.accent, surf.color, 4.5)
				}
				requireContrast("ink/well", palette.ink, palette.well, 6.0)
				requireContrast("accentInk/accentFill", palette.accentInk, palette.accentFill, 4.5)
				requireContrast("primaryInk/primaryFill", palette.primaryInk, palette.primaryFill, 4.5)

				// Document surface & syntax contrast
				requireContrast("doc/body", appearance.palette.ink, appearance.palette.background, 7.0)
				requireContrast("doc/muted", appearance.palette.muted, appearance.palette.background, 4.5)
				requireContrast("doc/quoteText", appearance.palette.muted, appearance.quoteFill, 4.5)
				requireContrast("doc/quoteBar", appearance.quoteBar, appearance.quoteFill, 3.0)
				requireContrast("doc/tableHeader", appearance.palette.ink, appearance.tableHeader, 4.5)
				requireContrast("doc/tableBorder", appearance.tableBorder, appearance.tableHeader, 3.0)
				requireContrast("doc/codeText", appearance.palette.ink, appearance.codeFill, 4.5)
				for _, surf := range []ui.Color{appearance.palette.background, appearance.quoteFill, appearance.tableHeader, appearance.tableStripe, appearance.codeFill} {
					requireContrast("doc/link", appearance.link, surf, 4.5)
				}
				var look components.MarkdownLook
				appearance.applyCodeLook(&look, dark)
				for _, class := range []components.MarkdownCodeClass{
					components.CodeComment, components.CodeKeyword, components.CodeString, components.CodeNumber, components.CodeFunction,
				} {
					requireContrast(fmt.Sprintf("code/class-%d", class), look.Code[class], appearance.codeFill, 4.5)
				}
			})
		}
	}

	// Custom theme whole-workbench synchronization & AppearanceMode resolution
	root := t.TempDir()
	themeDir := filepath.Join(root, ".markstack", "themes")
	if err := os.MkdirAll(themeDir, 0700); err != nil {
		t.Fatal(err)
	}
	customJSON := `{"name":"Atelier","light":{"paper":"#F7F3EB","ink":"#211D18","muted":"#665C50","accent":"#9E3D22"},"dark":{"paper":"#1D1A17","ink":"#EFE9DF","muted":"#A89D8E","accent":"#F29B80"}}`
	if err := os.WriteFile(filepath.Join(themeDir, "atelier.json"), []byte(customJSON), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	state.session.Root = root
	state.preferences.ReadingTheme = "custom:atelier"
	state.dark = false
	state.preferences.AppearanceMode = "dark"
	if !effectiveDarkMode(state) {
		t.Fatal("AppearanceMode=dark should override state.dark=false")
	}
	_, darkCustom := state.look()
	if darkCustom.background != ui.RGB(0x1d, 0x1a, 0x17) || wcagContrastRatio(darkCustom.ink, darkCustom.background) < 4.5 {
		t.Fatalf("custom dark workbench palette not applied: %+v", darkCustom.background)
	}
	state.dark = true
	state.preferences.AppearanceMode = "light"
	if effectiveDarkMode(state) {
		t.Fatal("AppearanceMode=light should override state.dark=true")
	}
	_, lightCustom := state.look()
	if lightCustom.background != ui.RGB(0xf7, 0xf3, 0xeb) || wcagContrastRatio(lightCustom.ink, lightCustom.background) < 4.5 {
		t.Fatalf("custom light workbench palette not applied: %+v", lightCustom.background)
	}
}

func TestChromeIconsSharedUIPrimitives(t *testing.T) {
	cases := []struct {
		title   string
		showExt bool
		want    string
	}{
		{"README.md", false, "README"},
		{"Notes.MARKDOWN", false, "Notes"},
		{"docs/guide.Md", false, "docs/guide"},
		{"README.md", true, "README.md"},
		{".md", false, ".md"},
		{"dir/.markdown", false, "dir/.markdown"},
		{"main.go", false, "main.go"},
		{"Untitled", false, "Untitled"},
	}
	for _, tc := range cases {
		if got := session.DisplayDocumentTitle(tc.title, tc.showExt); got != tc.want {
			t.Fatalf("session.DisplayDocumentTitle(%q, %v) = %q, want %q", tc.title, tc.showExt, got, tc.want)
		}
	}

	state := newModel()
	_, palette := state.look()
	var canvas gfx.Canvas
	if got := kbdWidth(&canvas, "", false, palette); got != 0 {
		t.Fatalf("empty kbdWidth = %v, want 0", got)
	}
	wNormal := kbdWidth(&canvas, "⌘⇧M", false, palette)
	wCompact := kbdWidth(&canvas, "⌘⇧M", true, palette)
	if wNormal < 19 || wCompact < 17.5 || wCompact > wNormal {
		t.Fatalf("unexpected kbd widths: normal=%v compact=%v", wNormal, wCompact)
	}
	if wRight := paintKbdRight(&canvas, "⌘K", 240, 20, false, true, palette); wRight != kbdWidth(&canvas, "⌘K", false, palette) {
		t.Fatalf("paintKbdRight width = %v, want %v", wRight, kbdWidth(&canvas, "⌘K", false, palette))
	}
	for _, spec := range builtinThemeFamilies {
		paintThemePreviewCard(&canvas, gfx.ID{}, ui.Rect{X: 10, Y: 10, Width: 120, Height: 68}, spec, false, spec.Key == "paper", true, spec.Zh, palette, nil)
		paintThemePreviewCard(&canvas, gfx.ID{}, ui.Rect{X: 10, Y: 90, Width: 92, Height: 52}, spec, true, spec.Key == "nord", true, spec.En, palette, nil)
	}
	iconButton(&canvas, sidebarToggleID, icons.Appearance, "", "Appearance", ui.Rect{X: 0, Y: 0, Width: 28, Height: 28}, true, false, palette, nil)
}

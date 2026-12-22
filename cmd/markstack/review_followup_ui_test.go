package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/desktopintegration"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownmedia"
	"markstack/internal/portablemode"
	"markstack/internal/session"
)

func TestPortableExistingDirectoryBecomesPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permissions")
	}
	dir := filepath.Join(t.TempDir(), "portable-data")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKSTACK_PORTABLE_DIR", dir)
	resetPortableEnvironment(t)
	portablemode.ApplyEnvironmentIfPresent("")
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("portable directory remains public: %v %v", info, err)
	}
	if err := (session.PreferencesStore{Path: filepath.Join(dir, "settings.json")}).Save(session.DefaultPreferences()); err != nil {
		t.Fatalf("portable settings unusable: %v", err)
	}
}

func TestPortableEnvironmentAppliedBeforeStdio(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MARKSTACK_PORTABLE_DIR", dir)
	resetPortableEnvironment(t)
	stdin, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	oldArgs, oldStdin := os.Args, os.Stdin
	t.Cleanup(func() { os.Args = oldArgs; os.Stdin = oldStdin })
	os.Args = []string{"markstack", "--mcp-stdio"}
	os.Stdin = stdin
	if err := runMain(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("MARKSTACK_MCP_RUNTIME_PATH"); got != filepath.Join(dir, "mcp-runtime.json") {
		t.Fatalf("stdio used host paths: %q", got)
	}
}

func TestCLIFileURILocalHostsAndSeparators(t *testing.T) {
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"LOCALHOST", strings.ToUpper(hostname)} {
		paths, _ := desktopintegration.WindowCLIArgs([]string{"FILE://" + host + "/tmp/a%20b.md"})
		if paths[0] != filepath.FromSlash("/tmp/a b.md") {
			t.Errorf("local URI not decoded: %q", paths)
		}
	}
	for _, uri := range []string{"file:///tmp/a%2Fb.md", "file:///tmp/a%5Cb.md", "file://elsewhere.invalid/a.md"} {
		paths, _ := desktopintegration.WindowCLIArgs([]string{uri})
		if paths[0] != uri {
			t.Errorf("ambiguous/nonlocal URI decoded: %q", paths)
		}
	}
}

func TestFindTranslatedSecondRowFits(t *testing.T) {
	for _, language := range []string{"ja", "ko", "en", "zh-TW"} {
		t.Run(language, func(t *testing.T) {
			state, driver := testDriver(t)
			state.preferences.Language = language
			state.preferences.UITextSize = "large"
			state.mode = editMode
			state.find.open = true
			if err := driver.Resize(740, 500); err != nil {
				t.Fatal(err)
			}
			seen := false
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == replaceAllID {
					seen = true
					if hit.Bounds.X+hit.Bounds.Width > state.find.rect.X+state.find.rect.Width-6 {
						t.Fatalf("replacement button exceeds bar: %v bar=%v", hit.Bounds, state.find.rect)
					}
				}
			}
			if !seen {
				t.Fatal("replace all not painted")
			}
		})
	}
}

func TestColorTranslatedActionsFit(t *testing.T) {
	for _, language := range []string{"ja", "ko"} {
		t.Run(language, func(t *testing.T) {
			state, driver := testDriver(t)
			state.preferences.Language = language
			state.session.Current().Replace("Alpha beta\n")
			state.mode = editMode
			state.session.Current().Editor.SetSelection(text.Range{End: 5})
			openForegroundColor(state)
			if err := driver.Resize(740, 500); err != nil {
				t.Fatal(err)
			}
			var canvas gfx.Canvas
			_, palette := state.look()
			actions := 0
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == selectionColorResetID || hit.ID == selectionColorClearID {
					actions++
					caption := state.local("重置此颜色", "Reset color")
					if hit.ID == selectionColorClearID {
						caption = state.local("清除全部颜色", "Clear colors")
					}
					needed := canvas.TextWidthWeight(caption, palette.textSize(12), gfx.WeightMedium) + 46
					if hit.Bounds.Width < needed {
						t.Fatalf("translated action clipped: width=%v needed=%v", hit.Bounds.Width, needed)
					}
				}
			}
			if actions != 2 {
				t.Fatalf("color actions unreachable: %d", actions)
			}
		})
	}
}

func TestMediaTranslatedTopActionsDoNotOverlap(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "ja"
	var canvas gfx.Canvas
	config := newConfig(state)
	config.MinWidth = 0
	config.Paint = func(canvas *gfx.Canvas, _ gfx.Size) {
		_, palette := state.look()
		state.paintMediaManager(canvas, palette, ui.Rect{Width: 440, Height: 500})
	}
	driver, err := app.NewDriver(config, &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	state.session.Root = t.TempDir()
	state.media.manager = mediaManager{open: true, root: state.session.Root, orphans: true, result: markdownmedia.AuditResult{Orphans: []markdownmedia.AuditedImage{{Relative: "assets/a.png"}}}}
	if err := driver.Resize(500, 500); err != nil {
		t.Fatal(err)
	}
	var category, selectAll ui.Rect
	for _, hit := range driver.Snapshot().Hits {
		switch hit.ID {
		case mediaOrphansID:
			category = hit.Bounds
		case mediaSelectAllOrphansID:
			selectAll = hit.Bounds
		}
	}
	if selectAll.Width == 0 || category.Width == 0 {
		t.Fatal("missing top actions")
	}
	if category.X+category.Width > selectAll.X && category.Y < selectAll.Y+selectAll.Height && selectAll.Y < category.Y+category.Height {
		t.Fatalf("top actions overlap: category=%v select=%v", category, selectAll)
	}
}

func resetPortableEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{"MARKSTACK_SETTINGS_PATH", "MARKSTACK_SESSION_PATH", "MARKSTACK_RECOVERY_PATH", "MARKSTACK_RECENT_PATH", "MARKSTACK_SNAPSHOTS_DIR", "MARKSTACK_AI_CONFIG_PATH", "MARKSTACK_IMAGEHOST_PATH", "MARKSTACK_SYNC_CONFIG_PATH", "MARKSTACK_MCP_RUNTIME_PATH", "MARKSTACK_REMOTE_IMAGE_CACHE"} {
		t.Setenv(key, "")
	}
}

func TestTableDraftStaleGeometryDoesNotPanic(t *testing.T) {
	for _, column := range []int{-1, 1} {
		t.Run(string(rune('a'+column+1)), func(t *testing.T) {
			state := newModel()
			t.Cleanup(state.shutdownBackground)
			state.selection.first = 0
			state.selection.tableText = &tableTextSelection{block: markdownedit.Block{Cells: []markdownedit.Cell{{Row: 0, Column: column, Visible: "x"}}}}
			state.preview.blocks = append(state.preview.blocks, previewBlock{})
			state.preview.blocks[0].table.rows = []float32{20}
			state.preview.blocks[0].table.columns = []float32{40, 40}
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("stale table layout panicked: %v", err)
				}
			}()
			paintTableSelectionDraft(state, nil, colors{})
		})
	}
}

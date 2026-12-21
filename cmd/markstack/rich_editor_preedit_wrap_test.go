package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestRenderedNativeSurfaceStaysStableWhileCompositionWraps(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	for _, virtual := range []bool{false, true} {
		name := "heading"
		if virtual {
			name = "new-paragraph"
		}
		t.Run(name, func(t *testing.T) {
			state := newModel()
			source := "# 甲乙丙丁戊己庚辛壬癸子丑\n\nTail\n"
			if virtual {
				source = "# Title\n\nBody\n\nTail\n"
			}
			state.session.Current().Replace(source)
			var canvas gfx.Canvas
			canvas.SetTextEngine(engine)
			driver, err := app.NewDriver(newConfig(state), &canvas)
			if err != nil {
				t.Fatal(err)
			}
			defer driver.Close()
			if err := driver.Resize(740, 520); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			index := 0
			if virtual {
				index = 1
			}
			clickID(t, driver, renderedRows.At(index))
			if virtual {
				if err := driver.Key(gfx.KeyEnd, 0); err != nil {
					t.Fatal(err)
				}
				if err := driver.Key(gfx.KeyEnter, 0); err != nil {
					t.Fatal(err)
				}
			}
			hit := func() (gfx.Hit, gfx.HitText) {
				t.Helper()
				snapshot := driver.Snapshot()
				for i, item := range snapshot.Hits {
					if item.ID == richInputID {
						text, ok := snapshot.HitTextAt(i)
						if !ok {
							t.Fatal("rendered native input has no text geometry")
						}
						return item, text
					}
				}
				t.Fatal("rendered native input missing")
				return gfx.Hit{}, gfx.HitText{}
			}
			before, beforeText := hit()
			beforeHeight := state.rich.rect.Height
			beforeSource := state.session.Current().Text()
			if beforeText.Color.Alpha != 0 || !before.HideNativeOverlays {
				t.Errorf("initial native surface still owns visible glyphs/overlays: %+v", before)
			}
			if _, ok := beforeText.Placement.CaretBounds(); !ok {
				t.Error("initial native surface has no application caret placement")
			}
			if err := driver.Compose(strings.Repeat("nihao", 20)); err != nil {
				t.Fatal(err)
			}
			after, afterText := hit()
			if state.rich.rect.Height <= beforeHeight || state.session.Current().Text() != beforeSource {
				t.Fatalf("composition did not reflow without source mutation: rect=%+v source=%q", state.rich.rect, state.session.Current().Text())
			}
			if beforeText.Bounds != afterText.Bounds || beforeText.Color != afterText.Color || before.HideNativeOverlays != after.HideNativeOverlays {
				t.Errorf("composition changed native binding presentation: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestRenderedPlainCaretUsesVisualRTLBoundary(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	state := newModel()
	const value = "אבגד"
	state.session.Current().Replace(value + "\n")
	var canvas gfx.Canvas
	canvas.SetTextEngine(engine)
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(0, 0); err != nil {
		t.Fatal(err)
	}
	caret, ok := state.rich.CaretBounds()
	want := state.rich.rect.X + canvas.TextWidthWeight(value, 16, gfx.WeightRegular)
	if !ok || math.Abs(float64(caret.X-want)) > 0.1 {
		t.Fatalf("RTL logical start caret=%+v visible=%v, want visual right edge %v", caret, ok, want)
	}
}

func TestRenderedVirtualPreeditCannotBeDiscardedByBlockActivation(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	before := state.session.Current().Text()
	state.activateRendered(2)
	_, composing := state.rich.input.Composition()
	if !state.rich.virtual || state.rich.input.String() != "pin" || !composing || state.session.Current().Text() != before {
		t.Fatalf("block activation discarded pending virtual input: virtual=%v value=%q composing=%v source=%q", state.rich.virtual, state.rich.input.String(), composing, state.session.Current().Text())
	}
}

func TestRenderedVirtualPreeditKeepsFollowingContentAndSourceIdentity(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	for _, test := range []struct {
		name      string
		following string
		label     string
	}{
		{"paragraph", "Untouched", "Untouched"},
		{"heading", "## Untouched", "Untouched"},
		{"code", "```go\nuntouched()\n```", "untouched()"},
		{"table", "| Untouched |\n| --- |\n| Cell |", "Untouched"},
		{"end", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := "# Title\n\nBody\n"
			want := "# Title\n\nBody\n\n新\n"
			if test.following != "" {
				source += "\n" + test.following + "\n"
				want += "\n" + test.following + "\n"
			}
			path := filepath.Join(t.TempDir(), "Virtual.md")
			original := []byte("\ufeff" + strings.ReplaceAll(source, "\n", "\r\n"))
			if err := os.WriteFile(path, original, 0644); err != nil {
				t.Fatal(err)
			}
			state := newModel()
			state.openFile(path)
			var canvas gfx.Canvas
			canvas.SetTextEngine(engine)
			driver, err := app.NewDriver(newConfig(state), &canvas)
			if err != nil {
				t.Fatal(err)
			}
			defer driver.Close()
			if err := driver.Resize(740, 520); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			var followingStyle gfx.TextStyle
			var followingY float32
			var bodyBounds ui.Rect
			for _, label := range driver.Snapshot().Texts {
				if label.Value == test.label {
					followingStyle = label.Style
					followingY = label.Bounds.Y
				}
				if label.Value == "Body" {
					bodyBounds = label.Bounds
				}
			}
			clickID(t, driver, renderedRows.At(1))
			if err := driver.Key(gfx.KeyEnd, 0); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if !state.rich.virtual {
				t.Fatal("Enter did not create a virtual paragraph")
			}
			slotY := state.rich.rect.Y
			before := state.session.Current().Text()
			if err := driver.Compose(strings.Repeat("文", 80)); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != before || state.rich.wrapSize != 16 || !state.rich.wrapped || state.rich.rect.Height < 78 {
				t.Errorf("virtual preedit inherited following block geometry: rect=%+v size=%v wrapped=%v source=%q", state.rich.rect, state.rich.wrapSize, state.rich.wrapped, state.session.Current().Text())
			}
			if test.label != "" {
				gap := followingY - bodyBounds.Y - bodyBounds.Height
				wantY := state.rich.rect.Y + state.rich.rect.Height + gap
				found := false
				for _, label := range driver.Snapshot().Texts {
					if label.Value != test.label {
						continue
					}
					found = true
					if label.Style != followingStyle || math.Abs(float64(label.Bounds.Y-wantY)) > 0.1 {
						t.Errorf("virtual preedit changed following content: %+v", label)
					}
				}
				if !found {
					t.Error("virtual preedit hid following content")
				}
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, original) {
				t.Fatalf("virtual preedit reached disk: %q, %v", saved, err)
			}
			if err := driver.Type("新"); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != strings.ReplaceAll(want, "\n", "\r\n") {
				t.Fatalf("virtual commit changed following source: %q", state.session.Current().Text())
			}
			staticCopies := 0
			for _, label := range driver.Snapshot().Texts {
				if label.Value == "新" && label.Style.Color.Alpha > 0 {
					staticCopies++
					if label.Bounds.Y != slotY || label.Bounds.Height != 26 || label.Style.Size != 16 {
						t.Errorf("virtual commit moved its visible text: %+v", label)
					}
				}
			}
			nativeFound := false
			snapshot := driver.Snapshot()
			for i, hit := range snapshot.Hits {
				text, _ := snapshot.HitTextAt(i)
				if hit.ID == richInputID && hit.Value == "新" && text.Bounds == state.previewRect && text.Size == 16 && text.Color.Alpha == 0 && hit.HideNativeOverlays {
					nativeFound = true
				}
			}
			if staticCopies != 1 || !nativeFound || strings.Contains(state.message, "finish text composition") {
				t.Errorf("virtual commit lost its native surface or left duplicate text/error: static=%d native=%v message=%q", staticCopies, nativeFound, state.message)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, []byte("\ufeff"+strings.ReplaceAll(want, "\n", "\r\n"))) {
				t.Fatalf("virtual Save changed BOM/CRLF: %q, %v", saved, err)
			}
			for range 2 {
				if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, original) {
				t.Fatalf("virtual Undo/Save did not restore original: %q, %v", saved, err)
			}
		})
	}
}

func TestRenderedWrappedHeadingPaintsOnlyMarkedCompositionUnderlines(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	state := newModel()
	source := "# 甲乙\n\nTail\n"
	state.session.Current().Replace(source)
	var canvas gfx.Canvas
	canvas.SetTextEngine(engine)
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Compose(strings.Repeat("文", 20)); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || len(state.rich.wrapCache.rows) != 2 {
		t.Fatalf("unexpected heading composition: source=%q rows=%d", state.session.Current().Text(), len(state.rich.wrapCache.rows))
	}
	want := mc2MarkedLabelRectangles(t, state, &canvas)
	near := func(first, second ui.Rect) bool {
		return math.Abs(float64(first.X-second.X)) < 0.01 && math.Abs(float64(first.Y-second.Y)) < 0.01 &&
			math.Abs(float64(first.Width-second.Width)) < 0.01 && first.Height == second.Height
	}
	for _, underline := range want {
		found := false
		for _, primitive := range driver.Snapshot().Primitives {
			if near(primitive.Bounds, underline) {
				found = true
			}
		}
		if !found {
			t.Errorf("missing marked-only underline at %+v", underline)
		}
	}
	if err := driver.Type("好"); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "# 甲乙好\n\nTail\n" {
		t.Fatalf("heading composition commit changed unexpected bytes: %q", state.session.Current().Text())
	}
	for _, primitive := range driver.Snapshot().Primitives {
		for _, underline := range want {
			if near(primitive.Bounds, underline) {
				t.Errorf("composition underline survived commit: %+v", underline)
			}
		}
	}
}

func TestRenderedWrappedHeadingsKeepReaderLineGeometry(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	const title = "Alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november oscar papa quebec romeo sierra tango uniform victor whiskey xray yankee zulu"
	for level := 1; level <= 6; level++ {
		t.Run(strings.Repeat("#", level), func(t *testing.T) {
			state := newModel()
			prefix := strings.Repeat("#", level) + " "
			source := prefix + title + "\n\nTail\n"
			state.session.Current().Replace(source)
			var canvas gfx.Canvas
			canvas.SetTextEngine(engine)
			driver, err := app.NewDriver(newConfig(state), &canvas)
			if err != nil {
				t.Fatal(err)
			}
			defer driver.Close()
			if err := driver.Resize(740, 520); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			rows := func() []gfx.Text {
				var result []gfx.Text
				for _, label := range driver.Snapshot().Texts {
					value := strings.TrimSpace(label.Value)
					if value != "" && strings.Contains(title, value) && label.Style.Color.Alpha > 0 {
						result = append(result, label)
					}
				}
				return result
			}
			reading := rows()
			if len(reading) < 3 {
				t.Fatalf("heading needs three visible reader rows, got %+v", reading)
			}
			clickID(t, driver, renderedRows.At(0))
			editing := rows()
			if len(editing) < len(reading) || len(editing) > len(reading)+1 {
				t.Fatalf("focus changed wrapped row count: reading=%d editing=%d", len(reading), len(editing))
			}
			for index, row := range editing {
				wantY := reading[0].Bounds.Y + float32(index)*(reading[1].Bounds.Y-reading[0].Bounds.Y)
				if math.Abs(float64(row.Bounds.Y-wantY)) > .1 {
					t.Errorf("expanded row %d has unstable line height: %+v want Y=%v", index, row.Bounds, wantY)
				}
			}
			if caret, ok := state.rich.CaretBounds(); !ok || caret.Height > reading[1].Bounds.Y-reading[0].Bounds.Y+0.1 {
				t.Errorf("heading caret exceeds its reader line: %+v, visible=%v", caret, ok)
			}
			target := editing[2]
			offset := strings.Index(title, strings.TrimSpace(target.Value))
			if offset < 0 {
				t.Fatal("reader row has no source identity")
			}
			if err := driver.Click(target.Bounds.X+2, target.Bounds.Y+8); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type("X"); err != nil {
				t.Fatal(err)
			}
			want := prefix + title[:offset] + "X" + title[offset:] + "\n\nTail\n"
			if got := state.session.Current().Text(); got != want {
				t.Errorf("third-row click patched wrong source: got %q want %q", got, want)
			}
		})
	}
}

func TestRenderedLongMixedHeadingFitsNarrowInput(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	state := newModel()
	state.session.Current().Replace("# Title续**粗** " + strings.Repeat("多行段落需要按视觉位置选择文字。", 8) + "\n")
	var canvas gfx.Canvas
	canvas.SetTextEngine(engine)
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if state.mode != renderedMode || !state.rich.active {
		t.Fatalf("long mixed heading mode=%v active=%v", state.mode, state.rich.active)
	}
	if state.previewScroll <= 0 {
		caret, ok := state.rich.CaretBounds()
		t.Fatalf("mixed heading did not reveal its last-line caret: mixed=%v wrapped=%v focus=%v caret=%+v visible=%v viewport=%+v", state.rich.wrapCache.mixed, state.rich.wrapped, driver.Snapshot().Focused, caret, ok, state.previewRect)
	}
	if caret, ok := state.rich.CaretBounds(); !ok || caret.Y+caret.Height > state.previewRect.Y+state.previewRect.Height+1 {
		t.Fatalf("mixed heading caret %+v visible=%v exceeds viewport %+v", caret, ok, state.previewRect)
	}
	snapshot := driver.Snapshot()
	var input ui.Rect
	for _, hit := range snapshot.Hits {
		if hit.ID == richInputID {
			input = hit.Bounds
			break
		}
	}
	if input.Width == 0 {
		t.Fatal("rendered input hit missing")
	}
	if caret, ok := state.rich.CaretBounds(); !ok || caret.Y+caret.Height > input.Y+input.Height+1 {
		t.Errorf("last-line caret %+v visible=%v extends past input %+v", caret, ok, input)
	}
	checked := 0
	for _, label := range snapshot.Texts {
		if label.Value == "" || label.Style.Mono || label.Bounds.X < input.X-1 || label.Bounds.X > input.X+input.Width+1 || label.Bounds.Y < input.Y-1 || label.Bounds.Y > input.Y+input.Height+1 {
			continue
		}
		width := canvas.TextWidthStyle(label.Value, label.Style)
		if label.Bounds.X+width > input.X+input.Width+1 || label.Bounds.Y+label.Bounds.Height > input.Y+input.Height+1 {
			t.Errorf("native line %q at %+v measured %gpx outside input %+v", label.Value, label.Bounds, width, input)
		}
		checked++
	}
	if checked < 5 {
		t.Fatalf("only %d native heading pieces checked", checked)
	}
	for _, problem := range nativeTextOverlapProblems(&canvas, snapshot) {
		t.Fatalf("long mixed heading layout=%+v", problem)
	}
	for _, problem := range headless.CheckLayout(snapshot) {
		if problem.Kind == headless.LayoutCollide {
			t.Fatalf("long mixed heading layout=%+v", problem)
		}
	}
}

func TestRenderedNestedATXHeadingRefusesWithoutSwitching(t *testing.T) {
	state, driver := testDriver(t)
	source := "# ***nested*** tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if state.mode != renderedMode || state.session.Current().Text() != source || driver.Snapshot().Focused == sourceID || state.sourceLocation == nil {
		t.Fatalf("nested heading did not refuse: mode=%v source=%q focus=%v", state.mode, state.session.Current().Text(), driver.Snapshot().Focused)
	}
}

func TestRenderedHeadingKeepsReadingWeightWhileEditing(t *testing.T) {
	for _, test := range []struct {
		name   string
		body   string
		weight float32
	}{
		{"h1", "# Heading\n", gfx.WeightBold},
		{"h2", "## Section\n", gfx.WeightSemibold},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(test.body)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if editor := driver.Snapshot().Editor; editor == nil || editor.Weight != test.weight {
				t.Fatalf("editing weight = %+v, want %v", editor, test.weight)
			}
		})
	}
}

func TestRenderedFirstClickPlacesCaretAtVisibleText(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Heading\n")
	clickID(t, driver, renderedModeID)
	x, _ := state.markdownColumn(state.previewRect)
	y := state.previewRect.Y + 46 + state.preview.blocks[0].top + 18
	if err := driver.Click(x+2, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# XHeading\n" {
		t.Fatalf("first click ignored text position: %q", got)
	}
}

func TestRenderedArrowDownMovesToNextEditableBlock(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# 标题\n\n正文\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || state.rich.index != 1 || driver.Snapshot().Focused != richInputID {
		t.Fatalf("down stayed on row %d, focus=%v", state.rich.index, driver.Snapshot().Focused)
	}
	if err := driver.Type("续"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# 标题\n\n正文续\n" {
		t.Fatalf("typing after down = %q", got)
	}
}

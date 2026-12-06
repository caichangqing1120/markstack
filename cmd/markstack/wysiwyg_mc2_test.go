package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// These checks deliberately use the native editor's visible coordinates. Adding
// decorative syntax must not reinterpret a find match, selection or history as
// a range in a replacement editor.
func TestMC2FindSelectionAndStyledTyping(t *testing.T) {
	state, driver := compositionDriver(t, "# Heading\r\n\r\n前 **Needle** 中 **Needle** 后\r\n")
	clickID(t, driver, findDocumentID)
	if err := driver.Type("Needle"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.rich.input.Selection(); got != (text.Range{Start: 11, End: 17}) {
		t.Fatalf("find selection=%+v", got)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Heading\r\n\r\n前 **Needle** 中 **新** 后\r\n" {
		t.Fatalf("find replacement=%q", got)
	}
	state.rich.input.MoveTo(4, false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	before, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok || before.Head != 21 {
		t.Fatalf("source caret=%+v ok=%v", before, ok)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Heading\r\n\r\n前 **NeXedle** 中 **新** 后\r\n" {
		t.Fatalf("styled typing=%q", got)
	}
}

func TestMC2NavigationHistoryKeepsSourceCaret(t *testing.T) {
	state, driver := compositionDriver(t, "ab **cd** ef\n\nTail\n")
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(4, false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(1))
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "ab **cd** ef\n\nTail\n" {
		t.Fatalf("undo=%q", got)
	}
	if !state.rich.active || state.rich.index != 0 || state.rich.input.Caret() != 4 {
		t.Fatalf("undo target index=%d caret=%d", state.rich.index, state.rich.input.Caret())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "ab **cXd** ef\n\nTail\n" {
		t.Fatalf("redo=%q", got)
	}
}

func mc2MarkerCount(driver *app.Driver, marker string) int {
	n := 0
	for _, label := range driver.Snapshot().Texts {
		if strings.TrimSpace(label.Value) == marker && label.Style.Color.Alpha < .5 {
			n++
		}
	}
	return n
}

// Derive the expected marked-only underline from painted content and the native
// IME range. Marker glyphs consume screen space but no native text positions.
func mc2MarkedLabelRectangles(t *testing.T, state *model, canvas *gfx.Canvas) []ui.Rect {
	t.Helper()
	input := state.rich.input
	marked, ok := input.Composition()
	if !ok {
		t.Fatal("no marked range")
	}
	start, end := byteOffsetOfRune(input.String(), marked.Start), byteOffsetOfRune(input.String(), marked.End)
	at := 0
	var value strings.Builder
	var rectangles []ui.Rect
	for _, label := range canvas.Texts() {
		if label.Style.Color.Alpha <= .45 || !label.HasClip || label.ClipOf != state.previewRect || label.Bounds.Y < state.rich.rect.Y || label.Bounds.Y >= state.rich.rect.Y+state.rich.rect.Height {
			continue
		}
		from, to := max(0, start-at), min(len(label.Value), end-at)
		if from < to {
			for _, span := range canvas.TextSelectionStyle(nil, label.Value, label.Style, from, to) {
				rectangles = append(rectangles, ui.Rect{X: label.Bounds.X + span.X, Y: label.Bounds.Y + state.rich.wrapCache.lineHeight - 2, Width: span.Width, Height: 1})
			}
		}
		at += len(label.Value)
		value.WriteString(label.Value)
	}
	if value.String() != input.String() {
		t.Fatalf("painted content differs from native preedit: %q != %q", value.String(), input.String())
	}
	return rectangles
}

func TestMC2AutomaticInlineNavigationAndCollapse(t *testing.T) {
	for _, tc := range []struct {
		name, body, marker string
		caret              int
	}{
		{"strong", "**bold**", "**", 2}, {"emphasis", "*em*", "*", 1},
		{"strike", "~~gone~~", "~~", 2}, {"highlight", "==lit==", "==", 2},
		{"code", "`code`", "`", 2}, {"link", "[label](https://example.test)", "[", 2},
		{"math", "$x+y$", "$", 3}, {"sub", "<sub>low</sub>", "<sub>", 2},
		{"super", "<sup>high</sup>", "<sup>", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "a " + tc.body + " z\n\nTail\n"
			state, driver := compositionDriver(t, src)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.MoveTo(2+tc.caret, false)
			before, ok := state.markdownCommandSelection(app.TextEvent{})
			if !ok {
				t.Fatal("no native source selection")
			}
			input := state.rich.input
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if mc2MarkerCount(driver, tc.marker) == 0 {
				t.Fatalf("active %s marker not in text flow; input=%q", tc.name, state.rich.input.String())
			}
			after, ok := state.markdownCommandSelection(app.TextEvent{})
			if !ok || after != before || state.rich.input != input {
				t.Fatalf("navigation changed native/source selection: before=%+v after=%+v", before, after)
			}
			state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if mc2MarkerCount(driver, tc.marker) != 0 {
				t.Fatal("inactive marker left in frame")
			}
			if state.session.Current().Text() != src {
				t.Fatal("display changed source")
			}
		})
	}
}

func TestMC2HeadingActivationAndIMEFreeze(t *testing.T) {
	state, driver := compositionDriver(t, "###### head **bold** tail\r\n\r\nTail\r\n")
	clickID(t, driver, renderedRows.At(0))
	if mc2MarkerCount(driver, "######") == 0 {
		t.Fatal("active heading prefix missing")
	}
	state.rich.input.MoveTo(7, false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if mc2MarkerCount(driver, "**") != 2 {
		t.Fatal("active strong delimiters missing")
	}
	if err := driver.Compose("中文pin"); err != nil {
		t.Fatal(err)
	}
	if mc2MarkerCount(driver, "**") != 2 || mc2MarkerCount(driver, "######") == 0 {
		t.Fatal("composition changed marker visibility")
	}
	if state.session.Current().Text() != "###### head **bold** tail\r\n\r\nTail\r\n" {
		t.Fatal("preedit reached source")
	}
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(1))
	if mc2MarkerCount(driver, "######") != 0 {
		t.Fatal("inactive heading prefix remains")
	}
}

func TestMC2SoftWrapAffinitySurvivesReveal(t *testing.T) {
	state, driver := compositionDriver(t, "lead **"+strings.Repeat("word ", 80)+"end** tail\n")
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(12, false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	up, ok := state.rich.CaretBounds()
	if !ok || !state.rich.caretState.upstream {
		t.Fatal("End lost upstream wrap affinity")
	}
	sel, valid := state.markdownCommandSelection(app.TextEvent{})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	after, _ := state.markdownCommandSelection(app.TextEvent{})
	if !valid || after != sel || !state.rich.caretState.upstream {
		t.Fatal("frame changed source caret/affinity")
	}
	state.rich.caretState.upstream = false
	down, ok := state.rich.CaretBounds()
	if !ok || down.Y <= up.Y {
		t.Fatalf("soft boundary lost its two visual sides: up=%+v down=%+v", up, down)
	}
}

func TestMC2RapidNavigationPaintsOnlyFinalInnermostMarkers(t *testing.T) {
	state, driver := compositionDriver(t, "a **outer *inner* tail** b ==lit== c\n")
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(10, false) // inside the nested emphasis
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if mc2MarkerCount(driver, "*") != 2 || mc2MarkerCount(driver, "**") != 0 {
		t.Fatal("did not reveal only the innermost inline")
	}
	// Several navigation events arrive before one paint. No intermediate
	// projection may be carried over into the final frame or a later timer.
	state.onKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyHome})
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextSetSelection, Selection: app.TextRange{Start: 23, End: 23}})
	state.onKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyEnd})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"*", "**", "=="} {
		if mc2MarkerCount(driver, marker) != 0 {
			t.Fatalf("intermediate %q left in frame", marker)
		}
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"*", "**", "=="} {
		if mc2MarkerCount(driver, marker) != 0 {
			t.Fatalf("delayed %q left in frame", marker)
		}
	}
}

func TestMC2TaskAndListSlotsAndNightTokens(t *testing.T) {
	for _, src := range []string{"- [ ] task plain tail\n\nTail\n", "- list **bold** tail\n\nTail\n", "# head **bold** tail\n\nTail\n"} {
		t.Run(src, func(t *testing.T) {
			state, driver := compositionDriver(t, src)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.MoveTo(7, false)
			for _, dark := range []bool{false, true} {
				state.dark = dark
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				if state.rich.markers == nil {
					t.Fatal("no automatic marker view")
				}
				_, palette := state.look()
				palette = state.markdownAppearance(palette).palette
				found := false
				for _, label := range driver.Snapshot().Texts {
					if label.Value == "**" || strings.HasPrefix(src, "- [ ]") && strings.TrimSpace(label.Value) == "- [ ]" {
						c := label.Style.Color
						if c.Red != palette.muted.Red || c.Green != palette.muted.Green || c.Blue != palette.muted.Blue || c.Alpha > .45 {
							t.Fatalf("marker did not use theme token: %+v", c)
						}
						found = true
					}
				}
				if !found {
					t.Fatal("marker missing")
				}
			}
			if strings.HasPrefix(src, "- [ ]") {
				for _, label := range driver.Snapshot().Texts {
					if label.Value == "☐" {
						t.Fatal("duplicate checkbox over expanded task prefix")
					}
				}
				clickID(t, driver, taskChecks.At(0))
				if state.session.Current().Text() != "- [x] task plain tail\n\nTail\n" {
					t.Fatal("task slot lost its existing toggle action")
				}
			}
		})
	}
}

func TestMC2UnsupportedMultilineKeepsExistingSourceInspector(t *testing.T) {
	const src = "first **one\r\n二** tail\r\n\r\nTail\r\n"
	state, driver := compositionDriver(t, src)
	clickID(t, driver, renderedRows.At(0))
	if state.rich.active || state.sourceLocation == nil || state.mode != renderedMode || state.session.Current().Text() != src {
		t.Fatal("unsupported multiline surface lost its source inspection fallback")
	}
}

func TestMC2PrefixReplacementRangeUsesSourceCoordinates(t *testing.T) {
	for _, src := range []string{"###### title\r\n\r\nTail\r\n", "- [ ] title\r\n\r\nTail\r\n"} {
		t.Run(src, func(t *testing.T) {
			state, driver := compositionDriver(t, src)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.MoveTo(0, false)
			state.onRenderedTextEvent(app.TextEvent{Kind: app.TextInsert, Text: " ", HasReplacement: true, Replacement: app.TextRange{Start: 0, End: 0}})
			want := strings.Replace(src, "title", " title", 1)
			if state.session.Current().Text() != want {
				t.Fatalf("native replacement range hit the prefix instead of body: %q", state.session.Current().Text())
			}
			state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
			if state.session.Current().Text() != src {
				t.Fatal("prefix space was not one atomic edit")
			}
		})
	}
}

func TestMC2PaddedCodeNeverChangesDisplayedWhitespace(t *testing.T) {
	state, driver := compositionDriver(t, "a ` code ` z\n")
	clickID(t, driver, renderedRows.At(0))
	if state.rich.active || state.sourceLocation == nil || state.session.Current().Text() != "a ` code ` z\n" {
		t.Fatal("normalization-sensitive code lost its protected source inspector")
	}
}

func TestMC2IMEAtStyledEndKeepsTheReplacedStyle(t *testing.T) {
	for _, body := range []string{"**ab**", "*ab*"} {
		t.Run(body, func(t *testing.T) {
			src := "pre " + body + " tail\n"
			state, driver := compositionDriver(t, src)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(5, 6); err != nil {
				t.Fatal(err)
			}
			if err := driver.Compose("中"); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, label := range driver.Snapshot().Texts {
				if strings.Contains(label.Value, "中") {
					found = true
					if body == "**ab**" && label.Style.Weight != gfx.WeightSemibold || body == "*ab*" && !label.Style.Italic {
						t.Fatalf("marked replacement lost its inline style: %+v", label.Style)
					}
				}
			}
			if !found || state.session.Current().Text() != src {
				t.Fatal("marked replacement disappeared or reached source")
			}
		})
	}
}

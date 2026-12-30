package main

import (
	"github.com/vivaui/viva/gfx"
	"strings"
	"testing"
)

func TestListTemplateMainAndPickerAreIndependent(t *testing.T) {
	state, d := testDriver(t)
	defer state.shutdownBackground()
	state.preferences.HideFormatBar = false
	doc := state.session.Current()
	doc.Replace("采访计划")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	clickID(t, d, formatOrderedPickerID)
	if doc.Text() != "采访计划" || state.chrome.formatMenu.trigger != formatOrderedPickerID {
		t.Fatalf("picker edited source: %q", doc.Text())
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, formatOrderedListID)
	if doc.Text() != "1. 采访计划" || !state.chrome.formatMenu.trigger.IsZero() {
		t.Fatalf("main action: %q menu=%v", doc.Text(), state.chrome.formatMenu.trigger)
	}
	clickID(t, d, formatOrderedListID)
	if doc.Text() != "采访计划" {
		t.Fatalf("second click must flatten item: %q", doc.Text())
	}
}

func TestListTemplateGroupOnlyAndCancel(t *testing.T) {
	state, d := testDriver(t)
	defer state.shutdownBackground()
	state.preferences.HideFormatBar = false
	doc := state.session.Current()
	const src = "1. 早班\n   1. 追问\n2. 老街\n\n说明\n\n1. 夜班\n\n- 设备\n  - 电池\n"
	doc.Replace(src)
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(1))
	if err := d.SelectText(0, 1); err != nil {
		t.Fatal(err)
	}
	before := state.rich.input.Selection()
	clickID(t, d, formatOrderedPickerID)
	for i := 0; i < 8; i++ {
		hitBounds(t, d, listStyleCards.At(i))
	}
	clickID(t, d, listStyleCards.At(1))
	if doc.Text() != src || !state.rich.active || state.rich.input.Selection() != before {
		t.Fatalf("style lost source or selection: %q", doc.Text())
	}
	if got := state.preferences.OrderedListStyle; got != "" {
		t.Fatal("changed the global default", got)
	}
	for i, want := range []string{"一、", "（一）", "二、", "", "1.", "•", "◦"} {
		if got := state.preview.lists.Label(i); got != want {
			t.Fatalf("row %d: got %q want %q", i, got, want)
		}
	}
	clickID(t, d, listMarkerButtons.At(4))
	clickID(t, d, listSequenceID)
	if !strings.Contains(doc.Text(), "3. 夜班") || state.preview.lists.Label(4) != "三、" {
		t.Fatalf("continued: %q %q", doc.Text(), state.preview.lists.Label(4))
	}
	clickID(t, d, listMarkerButtons.At(4))
	clickID(t, d, listSequenceID)
	if doc.Text() != src || state.preview.lists.Label(4) != "一、" {
		t.Fatalf("restart: %q", doc.Text())
	}
	clickID(t, d, listMarkerButtons.At(5))
	if err := d.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.lists.Label(5); got != "▸" {
		t.Fatalf("key preview: %q", got)
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.lists.Label(5); got != "•" || doc.Text() != src {
		t.Fatalf("cancel should restore original bullets %q", got)
	}
}

func TestListTemplateCreateAndContinue(t *testing.T) {
	state, d := testDriver(t)
	defer state.shutdownBackground()
	state.preferences.HideFormatBar = false
	doc := state.session.Current()
	doc.Replace("第一班船")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	clickID(t, d, formatOrderedPickerID)
	clickID(t, d, listStyleCards.At(1))
	if doc.Text() != "1. 第一班船" || state.preview.lists.Label(0) != "一、" {
		t.Fatalf("new: %q", doc.Text())
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("码头"); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.lists.Label(1); got != "（一）" {
		t.Fatalf("child %q: %q", got, doc.Text())
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.lists.Label(2); got != "（二）" {
		t.Fatalf("continued %q: %q", got, doc.Text())
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.lists.Label(2); got != "二、" {
		t.Fatalf("empty return %q: %q", got, doc.Text())
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("正文"); err != nil {
		t.Fatal(err)
	}
	// An empty nested item cannot interrupt the parent paragraph. The verified
	// indent command uses a loose list to keep the marker structural.
	if got := doc.Text(); got != "1. 第一班船\n\n   1. 码头\n\n正文" {
		t.Fatalf("exit %q", got)
	}
}

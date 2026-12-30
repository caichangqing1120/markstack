package main

import (
	"testing"

	"markstack/internal/liststyle"
)

func TestListStyleMarkersStayInRenderingLayer(t *testing.T) {
	if got := liststyle.Marker("diamond", 1); got != "◆" {
		t.Fatal(got)
	}
	if got := liststyle.Marker("circle", 1, 1); got != "◦" {
		t.Fatal(got)
	}
	if got := liststyle.Marker("lower-paren", 2); got != "b)" {
		t.Fatal(got)
	}
	if got := liststyle.Marker("chinese", 3); got != "三、" {
		t.Fatal(got)
	}
	if got := liststyle.Marker("chinese-paren", 3); got != "（三）" {
		t.Fatal(got)
	}
	state := newModel()
	state.preferences.UnorderedListStyle = "star"
	if got := listMarkerStyle(state, false); got != "star" {
		t.Fatal(got)
	}
}

func TestListStylePopoverPersistsChoiceWithoutRewritingSource(t *testing.T) {
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	state.preferences.HideFormatBar = false
	state.session.Current().Replace("- item\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	clickID(t, driver, formatBulletPickerID)
	before := state.session.Current().Text()
	cards := controlTree.Sub(page, controlTree.Name("list-style-card"))
	clickID(t, driver, listSetDefaultID)
	clickID(t, driver, cards.At(1))
	if state.preferences.UnorderedListStyle != "triangle" {
		t.Fatalf("style choice was not saved: %q", state.preferences.UnorderedListStyle)
	}
	if state.session.Current().Text() != before {
		t.Fatalf("style choice rewrote Markdown: %q", state.session.Current().Text())
	}
}

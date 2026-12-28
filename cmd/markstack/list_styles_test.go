package main

import "testing"

func TestListStyleMarkersStayInRenderingLayer(t *testing.T) {
	if got := unorderedMarker(listStyleDiamond, 0); got != "◆" {
		t.Fatal(got)
	}
	if got := unorderedMarker(listStyleCircle, 1); got != "◦" {
		t.Fatal(got)
	}
	if got := orderedMarker(listStyleLowerParen, 2, 0); got != "b)" {
		t.Fatal(got)
	}
	if got := orderedMarker(listStyleChinese, 3, 0); got != "3、" {
		t.Fatal(got)
	}
	if got := orderedMarker(listStyleChineseParen, 3, 0); got != "3)" {
		t.Fatal(got)
	}
	state := newModel()
	state.preferences.UnorderedListStyle = string(listStyleStar)
	if got := listMarkerStyle(state, false); got != listStyleStar {
		t.Fatal(got)
	}
}

func TestListStylePopoverPersistsChoiceWithoutRewritingSource(t *testing.T) {
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	state.preferences.HideFormatBar = false
	state.session.Current().Replace("- item\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, formatBulletListID)
	before := state.session.Current().Text()
	cards := controlTree.Sub(page, controlTree.Name("list-style-card"))
	clickID(t, driver, cards.At(3))
	if state.preferences.UnorderedListStyle != string(listStyleTriangle) {
		t.Fatalf("style choice was not saved: %q", state.preferences.UnorderedListStyle)
	}
	if state.session.Current().Text() != before {
		t.Fatalf("style choice rewrote Markdown: %q", state.session.Current().Text())
	}
}

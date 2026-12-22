package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
)

func TestInterfaceWheelZoomIndependentAndPersisted(t *testing.T) {
	s, d := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "prefs", "settings.json")}
	if err := s.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	s.session.Current().Replace("正文\n\n第二段")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	viewport := s.previewRect
	wheel := gfx.ScrollEvent{X: viewport.X + 5, Y: viewport.Y + 8, Modifiers: primaryModifier() | gfx.ModifierAlt, DeltaY: -48}
	if err := d.Scroll(wheel); err != nil {
		t.Fatal(err)
	}
	if !typographyNear(s.preferences.UISize(13), 14) || float32(s.preferences.ReadingSize) != 16 || float32(s.preferences.SourceSize) != 16 {
		t.Fatalf("interface zoom moved wrong size: UI=%v document=%v source=%v", s.preferences.UISize(13), float32(s.preferences.ReadingSize), float32(s.preferences.SourceSize))
	}
	if loaded, err := store.Load(); err != nil || loaded != s.preferences {
		t.Fatalf("interface scale is not persisted: %v", err)
	}
	wheel.X = 5
	for range 8 {
		if err := d.Scroll(wheel); err != nil {
			t.Fatal(err)
		}
	}
	if !typographyNear(s.preferences.UISize(13), 18) {
		t.Fatalf("max = %v", s.preferences.UISize(13))
	}
	wheel.DeltaY = 48
	for range 9 {
		if err := d.Scroll(wheel); err != nil {
			t.Fatal(err)
		}
	}
	if !typographyNear(s.preferences.UISize(13), 11) {
		t.Fatalf("min = %v", s.preferences.UISize(13))
	}
	s.zoomFont(2)
	m1Shortcut(t, d, primaryModifier()|gfx.ModifierAlt, '0')
	if s.preferences.UISize(13) != 13 || float32(s.preferences.ReadingSize) != 18 {
		t.Fatalf("UI reset changed body: %v %v", s.preferences.UISize(13), float32(s.preferences.ReadingSize))
	}
	if s.session.Current().Text() != "正文\n\n第二段" {
		t.Fatal("zoom changed document")
	}
}

func TestInterfaceZoomSeparatesTrackpadDeltasAndProtectsIME(t *testing.T) {
	s, d := testDriver(t)
	s.session.Current().Replace("正文")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	now := time.Now()
	s.chrome.view.FontWheelClock = func() time.Time { return now }
	ev := gfx.ScrollEvent{X: s.previewRect.X + 20, Y: s.previewRect.Y + 55, Modifiers: primaryModifier(), Precise: true, DeltaY: -20}
	s.onScroll(ev)
	ev.Modifiers |= gfx.ModifierAlt
	s.onScroll(ev)
	if float32(s.preferences.ReadingSize) != 16 || s.preferences.UISize(13) != 13 {
		t.Fatal("trackpad deltas leaked across zoom targets")
	}
	s.onScroll(ev)
	if !typographyNear(s.preferences.UISize(13), 14) {
		t.Fatalf("interface step=%v", s.preferences.UISize(13))
	}
	if err := d.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	ev.Precise = false
	s.onScroll(ev)
	if !typographyNear(s.preferences.UISize(13), 14) || s.session.Current().Text() != "正文" {
		t.Fatal("IME preedit changed")
	}
}

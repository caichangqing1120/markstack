package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTMLCardREADMEThemeReadWriteAndSaveKeepOriginalBytes(t *testing.T) {
	const body = "Editable body\r\n\r\n" +
		`<div align="center"><a href="https://example.com"><img src="https://example.com/badge.svg" alt="Build"></a><br><picture><source media="(prefers-color-scheme: dark)" srcset="assets/dark.png 1x"><source media="(prefers-color-scheme: light)" srcset="assets/light.png 1x"><img src="assets/fallback.png" alt="README"></picture></div>` + "\r\n\r\n" +
		`<details open><summary>Outer</summary><details><summary>Inner</summary>Keep nested bytes</details></details>` + "\r\n\r\n" +
		`<table><tr><th>A</th></tr><tr><td>value</td></tr></table>` + "\r\n\r\n" +
		`<figure><figcaption>Caption</figcaption><dl><dt>Term</dt><dd>Definition</dd></dl><video src="movie.mp4"></video></figure>` + "\r\n\r\n" +
		`<x-unknown strange="preserve">opaque</x-unknown>` + "\r\n\r\n<!-- comment remains exactly -->\r\n"
	filename := filepath.Join(t.TempDir(), "README.md")
	original := []byte("\ufeff" + body)
	if err := os.WriteFile(filename, original, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(filename) {
		t.Fatal(state.message)
	}
	for _, theme := range []struct {
		name string
		dark bool
	}{{"paper", false}, {"graphite", true}, {"warm", false}} {
		state.preferences.ReadingTheme = theme.name
		state.preferences.Dark, state.dark = theme.dark, theme.dark
		state.preferences.AppearanceMode = "light"
		if theme.dark {
			state.preferences.AppearanceMode = "dark"
		}
		for _, mode := range []viewMode{readMode, renderedMode, editMode} {
			state.cmdReg().setViewMode(mode)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != body || state.session.Current().Dirty() {
				t.Fatalf("theme=%s mode=%v rewrote HTML", theme.name, mode)
			}
		}
	}
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(filename); err != nil || !bytes.Equal(saved, original) {
		t.Fatalf("unmodified HTML bytes changed: err=%v", err)
	}
	state.cmdReg().setViewMode(renderedMode)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	pastePlainText(state, " **literal**")
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	want := []byte("\ufeff" + strings.Replace(body, "Editable body", "Editable body \\*\\*literal\\*\\*", 1))
	if saved, err := os.ReadFile(filename); err != nil || !bytes.Equal(saved, want) {
		t.Fatalf("editing body changed unrelated HTML: saved=%q err=%v", saved, err)
	}
}

func TestHTMLCardPictureThemePaintsSelectedLocalImageWithoutRewritingHTML(t *testing.T) {
	directory := t.TempDir()
	if err := os.Mkdir(filepath.Join(directory, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, image := range []struct {
		name  string
		width int
	}{{"light.png", 2}, {"dark.png", 4}} {
		if err := os.WriteFile(filepath.Join(directory, "assets", image.name), imagePNG(t, image.width, 2), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const raw = `<figure><picture><source media="(prefers-color-scheme: dark)" srcset="assets/dark.png 1x"><source media="(prefers-color-scheme: light)" srcset="assets/light.png 1x"><img src="assets/fallback.png" alt="README"></picture><figcaption>说明</figcaption></figure>`
	original := []byte("\ufeff" + raw + "\r\n")
	filename := filepath.Join(directory, "README.md")
	if err := os.WriteFile(filename, original, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(filename) {
		t.Fatal(state.message)
	}
	for _, dark := range []bool{false, true, false} {
		state.preferences.AppearanceMode = "light"
		if dark {
			state.preferences.AppearanceMode = "dark"
		}
		state.preferences.Dark, state.dark = dark, dark
		state.cmdReg().setViewMode(readMode)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		card := &state.preview.blocks[0].card
		want := 2
		if dark {
			want = 4
		}
		got := 0
		if card.content != nil && len(card.content.blocks) > 0 {
			got = card.content.blocks[0].image.Width
		}
		if got != want {
			t.Fatalf("dark=%v picture bitmap width=%d want=%d", dark, got, want)
		}
		if state.session.Current().Dirty() {
			t.Fatal("theme image projection made HTML dirty")
		}
	}
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(filename); err != nil || !bytes.Equal(saved, original) {
		t.Fatal("local picture display changed original source bytes")
	}
}

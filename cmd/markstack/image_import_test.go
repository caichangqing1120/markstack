package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"markstack/internal/imagehost"
)

func TestMultiImageImportFailureRetryAndSingleUndo(t *testing.T) {
	state, driver, _, data := imageHostPasteFixture(t)
	current := state.session.Current()
	before := current.Text()
	var failed atomic.Bool
	state.imageHost.upload = func(_ context.Context, _ imagehost.Config, name string, _ []byte, _ string) (string, error) {
		if name == "second.png" && !failed.Swap(true) {
			return "", errors.New("offline private-token")
		}
		return "https://cdn.example/" + name, nil
	}
	items := []imageImportItem{{data: data, alt: "first", name: "first.png", ext: ".png"}, {data: data, alt: "second", name: "second.png", ext: ".png"}, {data: data, alt: "third", name: "third.png", ext: ".png"}}
	if err := startImageImport(state, current, 3, 6, items, "", "", false); err != nil {
		t.Fatal(err)
	}
	waitImageHost(t, driver, func() bool { return state.imageHost.batch != nil && state.imageHost.batch.items[2].remoteURL != "" })
	if current.Text() != before || state.imageHost.batch.items[1].err == nil {
		t.Fatal("partial batch modified the source or lost failure")
	}
	state.imageHost.batch.selected = 1
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, imageImportButtons.At(2))
	waitImageHost(t, driver, func() bool { return state.imageHost.batch == nil })
	if strings.Index(current.Text(), "first.png") > strings.Index(current.Text(), "second.png") || strings.Count(current.Text(), "https://cdn.example/") != 3 {
		t.Fatalf("batch order changed: %q", current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || current.Text() != before {
		t.Fatalf("batch was not one Undo: %q %v", current.Text(), err)
	}
}

func TestMultiImageImportTypingCannotRetargetCapturedBatch(t *testing.T) {
	state, driver, path, data := imageHostPasteFixture(t)
	finish := make(chan struct{})
	state.imageHost.upload = func(ctx context.Context, _ imagehost.Config, _ string, _ []byte, _ string) (string, error) {
		select {
		case <-finish:
			return "https://cdn.example/a.png", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	current := state.session.Current()
	if err := startImageImport(state, current, 0, 0, []imageImportItem{{data: data, alt: "first", name: "first.png", ext: ".png"}}, "", "", false); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("new"); err != nil {
		t.Fatal(err)
	}
	changed := current.Text()
	close(finish)
	waitImageHost(t, driver, func() bool { return state.imageHost.batch != nil && state.imageHost.batch.items[0].remoteURL != "" })
	applyImageImport(state)
	if current.Text() != changed || state.imageHost.batch == nil {
		t.Fatal("late upload changed the new source")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "assets")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale batch wrote local assets")
	}
}

func TestMultiImageImportConfiguredLayoutNameCollision(t *testing.T) {
	state, driver, path, data := imageHostPasteFixture(t)
	state.imageHost.cfg = imagehost.DefaultConfig()
	state.imageHost.cfg.Local = imagehost.LocalConfig{Layout: imagehost.LayoutDocument, Naming: imagehost.NamingOriginal}
	current := state.session.Current()
	before := current.Text()
	other := imagePNG(t, 3, 1)
	items := []imageImportItem{{data: data, alt: "A", name: "same name.png", ext: ".png"}, {data: other, alt: "B", name: "same name.png", ext: ".png"}}
	if err := startImageImport(state, current, 0, 0, items, "", "", false); err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + ".assets"
	for _, name := range []string{"same name.png", "same name-2.png"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), base, name)); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(current.Text(), "same name-2.png>") {
		t.Fatalf("space/collision link is not portable Markdown: %q", current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || current.Text() != before {
		t.Fatalf("local batch Undo: %q %v", current.Text(), err)
	}
}

func TestMultiImageImportTabChangeRequiresExplicitApplyAndCloseCancels(t *testing.T) {
	state, driver, _, data := imageHostPasteFixture(t)
	finish := make(chan struct{})
	state.imageHost.upload = func(ctx context.Context, _ imagehost.Config, _ string, _ []byte, _ string) (string, error) {
		select {
		case <-finish:
			return "https://cdn.example/a.png", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	current, index := state.session.Current(), state.session.Active
	before := current.Text()
	if err := startImageImport(state, current, 0, 0, []imageImportItem{{data: data, alt: "one", name: "one.png", ext: ".png"}}, "", "", false); err != nil {
		t.Fatal(err)
	}
	state.session.NewDocument()
	close(finish)
	waitImageHost(t, driver, func() bool { return state.imageHost.batch != nil && state.imageHost.batch.awaitingApply })
	state.session.Active = index
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if current.Text() != before || state.imageHost.batch == nil {
		t.Fatal("returning to the tab silently applied the waiting batch")
	}
	applyImageImport(state)
	if state.imageHost.batch != nil || current.Text() == before {
		t.Fatal("explicit batch apply was not available")
	}
	if err := startImageImport(state, current, 0, 0, []imageImportItem{{data: data, alt: "two", name: "two.png", ext: ".png"}}, "", "", false); err != nil {
		t.Fatal(err)
	}
	state.session.Tabs = append(state.session.Tabs[:index], state.session.Tabs[index+1:]...)
	state.session.Active = 0
	drainImageImport(state)
	if state.imageHost.batch != nil {
		t.Fatal("closing the owning tab did not cancel its batch")
	}
}

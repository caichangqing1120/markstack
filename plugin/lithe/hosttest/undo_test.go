//go:build markstackintegration && vivahead

package workbench

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func markStackEditField(t *testing.T, h *harness, name string) {
	t.Helper()
	h.clickLabeled(name)
	h.await("field", func() bool { return h.controlNamed("Edit paragraph") })
	h.clickLabeled("Edit paragraph")
}

func markStackUndo(t *testing.T, h *harness, extra gfx.Modifiers) {
	t.Helper()
	if _, err := h.driver.ShortcutChord(primaryModifier()|extra, 'z'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
}

func TestMarkStackCrossPageUndo(t *testing.T) {
	for _, last := range []string{"changed", "sixty-fifth"} {
		t.Run(last, func(t *testing.T) {
			src := "first\n\n" + strings.Repeat("filler\n\n", 63) + last + "\n"
			h, d, _ := openMarkStack(t, src, "light", "en")
			h.app.settings.DisableAutoSave = true
			markStackEditField(t, h, "Edit 1")
			if err := h.driver.SelectText(0, 5); err != nil {
				t.Fatal(err)
			}
			h.typeText("changed")
			updated := strings.Replace(src, "first", "changed", 1)
			h.await("edit", func() bool { return h.shows("Modified") && d.view.TextSnapshot().String() == updated })
			h.clickLabeled("Done")
			h.await("done", func() bool { return h.controlNamed("Edit 1") })
			h.clickLabeled("›")
			h.await("second page", func() bool { return h.controlNamed("Edit 65") })
			markStackEditField(t, h, "Edit 65")
			markStackUndo(t, h, 0)
			h.await("same paragraph", func() bool { return h.shows(last) && !h.shows("Updating…") })
			h.clickLabeled("Save")
			h.await("save after undo", func() bool { return h.shows("Saved") && !d.dirty() })
			if got := d.view.TextSnapshot().String(); got != updated || readText(t, d.path) != updated {
				t.Fatalf("changed another paragraph: %q", got)
			}
		})
	}
}

func TestMarkStackUndoInitialSeed(t *testing.T) {
	for _, src := range []string{"abc\n", "# first\n", "\x60\x60\x60go\ncode..\n\x60\x60\x60\n", "item\n\nrest\n"} {
		t.Run(src, func(t *testing.T) {
			h, d, _ := openMarkStack(t, src, "light", "en")
			h.app.settings.DisableAutoSave = true
			markStackEditField(t, h, "Edit 1")
			for range 3 {
				markStackUndo(t, h, 0)
				h.await("original text intact", func() bool {
					return h.shows(strings.TrimPrefix(strings.Split(strings.TrimPrefix(src, "\x60\x60\x60go\n"), "\n")[0], "# ")) && h.controlNamed("Edit paragraph")
				})
			}
			h.clickLabeled("Save")
			h.await("save after initial undo", func() bool { return h.shows("Saved") && !d.dirty() })
			if got := d.view.TextSnapshot().String(); got != src || readText(t, d.path) != src || h.shows("Unable to preserve") {
				t.Fatalf("undo changed initial text: %q", got)
			}
		})
	}
}

func TestMarkStackConfirmClearCode(t *testing.T) {
	const src = "\x60\x60\x60go\ncode..\n\x60\x60\x60\n"
	const cleared = "\x60\x60\x60go\n\x60\x60\x60\n"
	h, d, _ := openMarkStack(t, src, "light", "en")
	h.app.settings.DisableAutoSave = true
	markStackEditField(t, h, "Edit 1")
	if err := h.driver.SelectText(0, 6); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	h.await("explicit clear", func() bool { return h.controlNamed("Clear code") })
	if d.dirty() || readText(t, d.path) != src || d.view.TextSnapshot().String() != src {
		t.Fatal("unconfirmed deletion")
	}
	h.clickLabeled("Clear code")
	h.await("clear body only", func() bool { return d.view.TextSnapshot().String() == cleared && h.shows("Modified") })
	h.clickLabeled("Save")
	h.await("confirmed clear saved", func() bool { return readText(t, d.path) == cleared && !d.dirty() })
	h.clickLabeled("Source")
	h.await("original source tab", func() bool { return h.app.project.selectedDocument(h.app.project.docs.group) == d })
	if !d.view.Undo() || d.view.TextSnapshot().String() != src {
		t.Fatal("could not undo explicit clear")
	}
	if !d.view.Redo() || d.view.TextSnapshot().String() != cleared {
		t.Fatal("could not redo explicit clear")
	}
}

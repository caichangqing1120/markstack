//go:build markstackintegration && vivahead

package workbench

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkStackWriting(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
		start, end      int
		key             gfx.Key
	}{
		{"enter", "hello\n\nworld\n", "hel\nlo\n\nworld\n", 3, 3, gfx.KeyEnter},
		{"end", "hello\n\nworld\n", "hello\n\n\nworld\n", 5, 5, gfx.KeyEnter},
		{"list", "- hello\n\nworld\n", "- hello\n- \n\nworld\n", 5, 5, gfx.KeyEnter},
		{"delete", "hello\n\nworld\n", "world\n", 0, 5, gfx.KeyBackspace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, d, _ := openMarkStack(t, tc.src, "light", "en")
			h.app.settings.DisableAutoSave = true
			markStackEditField(t, h, "Edit 1")
			if err := h.driver.SelectText(tc.start, tc.end); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Key(tc.key, 0); err != nil {
				t.Fatal(err)
			}
			h.await("writing", func() bool { return d.view.TextSnapshot().String() == tc.want && h.shows("Modified") })
			if h.shows("Source changed") {
				t.Fatal("false source conflict")
			}
			h.clickLabeled("Save")
			h.await("saved", func() bool { return h.shows("Saved") && readText(t, d.path) == tc.want })
			h.clickLabeled("Source")
			h.await("source", func() bool { return h.app.project.selectedDocument(h.app.project.docs.group) == d })
			if !d.view.Undo() || d.view.TextSnapshot().String() != tc.src {
				t.Fatal("expected a single undo")
			}
			if !d.view.Redo() || d.view.TextSnapshot().String() != tc.want {
				t.Fatal("expected a single redo")
			}
		})
	}
}

func TestMarkStackContinueWriting(t *testing.T) {
	for _, tc := range []struct{ src, after, continued string }{
		{"hello\n\nworld\n", "hello\n\n\nworld\n", "hello\n新\n\nworld\n"},
		{"- hello\n\nworld\n", "- hello\n- \n\nworld\n", "- hello\n- 新\n\nworld\n"},
	} {
		h, d, _ := openMarkStack(t, tc.src, "light", "en")
		h.app.settings.DisableAutoSave = true
		markStackEditField(t, h, "Edit 1")
		if err := h.driver.SelectText(5, 5); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		h.await("enter", func() bool {
			return d.view.TextSnapshot().String() == tc.after && h.shows("Modified") && h.controlNamed("Edit paragraph")
		})
		h.typeText("新")
		h.await("continued", func() bool { return d.view.TextSnapshot().String() == tc.continued && h.shows("Modified") })
	}
}

func TestMarkStackCompositionEnter(t *testing.T) {
	const src = "hello\n\nworld\n"
	h, d, _ := openMarkStack(t, src, "light", "en")
	h.app.settings.DisableAutoSave = true
	markStackEditField(t, h, "Edit 1")
	if err := h.driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Compose("nihao"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if d.view.TextSnapshot().String() != src {
		t.Fatal("preedit escaped")
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	// The headless driver delivers a raw Return without an OS candidate.
	// It must not write either the marked text or an extra paragraph.
	if got := d.view.TextSnapshot().String(); got != src {
		t.Fatalf("Return during preedit wrote %q", got)
	}
	h.await("field after Return", func() bool { return h.controlNamed("Edit paragraph") })
	if err := h.driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Compose("nihao"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	// Simulate a platform delivering its committed candidate and Return together.
	if err := h.driver.Type("你好\n"); err != nil {
		t.Fatal(err)
	}
	h.await("commit without split", func() bool { return d.view.TextSnapshot().String() == "你好\n\nworld\n" && h.shows("Modified") })
}

func TestMarkStackMarkdownInput(t *testing.T) {
	for _, input := range []string{"**hello**", "# hello", "hello\n\nnew", "[a](http://b.c)"} {
		t.Run(input, func(t *testing.T) {
			h, d, _ := openMarkStack(t, "hello\n\nworld\n", "light", "en")
			h.app.settings.DisableAutoSave = true
			markStackEditField(t, h, "Edit 1")
			if err := h.driver.SelectText(0, 5); err != nil {
				t.Fatal(err)
			}
			h.typeText(input)
			want := input + "\n\nworld\n"
			h.await("projected", func() bool {
				return d.view.TextSnapshot().String() == want && h.shows("Modified") && h.controlNamed("Edit paragraph")
			})
			h.clickLabeled("Done")
			h.await("finish", func() bool { return h.controlNamed("Edit 1") && !h.controlNamed("Edit paragraph") })
			h.clickLabeled("Save")
			h.await("saved", func() bool { return h.shows("Saved") && readText(t, d.path) == want })
		})
	}
}

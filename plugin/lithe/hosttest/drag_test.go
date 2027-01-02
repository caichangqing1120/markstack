//go:build markstackintegration && vivahead

package workbench

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkStackDragParagraphs(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		reverse                       bool
		start, end, src, copied, want string
	}{
		{"forward", false, "编辑 1", "编辑 2", "中文正文\n\n下一段落\n\n保留", "正文\n\n下一", "中文新段落\n\n保留"},
		{"reverse", true, "编辑 1", "编辑 2", "中文正文\n\n下一段落\n\n保留", "正文\n\n下一", "中文新段落\n\n保留"},
		{"three", false, "编辑 1", "编辑 3", "中文正文\r\n\r\n中间文字\r\n\r\n下一段落\r\n\r\n保留", "正文\n\n中间文字\n\n下一", "中文新段落\r\n\r\n保留"},
		{"formatted", false, "编辑 1", "编辑 2", "**中文**正文\n\n下一**段落**\n\n保留", "正文\n\n下一", "**中文**新**段落**\n\n保留"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, d, shot := launchMarkStack(t, tc.src, "light", "zh-Hans", true)
			a, b := h.hitLabeled(tc.start), h.hitLabeled(tc.end)
			if tc.reverse {
				a, b = b, a
			}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(h.driver.Press(a.X+34, a.Y+a.Height/2, gfx.PointerButtonPrimary))
			must(h.driver.Move(b.X+34, b.Y+b.Height/2))
			must(h.driver.Release(b.X+34, b.Y+b.Height/2, gfx.PointerButtonPrimary))
			h.settle()
			shot("drag-" + tc.name)
			if _, err := h.driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Clipboard(); got != tc.copied {
				t.Fatalf("copy %q want %q", got, tc.copied)
			}
			must(h.driver.Compose("xin"))
			must(h.driver.Paint())
			must(h.driver.CancelComposition())
			h.settle()
			if d.dirty() || readText(t, d.path) != tc.src {
				t.Fatal("preedit changed document")
			}
			must(h.driver.Type("新"))
			h.clickLabeled("保存")
			h.await("save drag", func() bool { return h.shows("已保存") && !d.dirty() })
			shot("drag-saved-" + tc.name)
			if got := readText(t, d.path); got != tc.want {
				t.Fatalf("disk %q want %q", got, tc.want)
			}
			if !d.view.Undo() || d.view.TextSnapshot().String() != tc.src {
				t.Fatalf("undo %q", d.view.TextSnapshot().String())
			}
		})
	}
}

func TestMarkStackDragContinuedInput(t *testing.T) {
	for _, action := range []string{"type", "cancel", "paste", "backspace"} {
		t.Run(action, func(t *testing.T) {
			const src = "中文正文\n\n下一段落\n\n保留"
			h, d, shot := launchMarkStack(t, src, "dark", "zh-Hans", true)
			a, b := h.hitLabeled("编辑 1"), h.hitLabeled("编辑 2")
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(h.driver.Press(a.X+34, a.Y+a.Height/2, gfx.PointerButtonPrimary))
			must(h.driver.Move(b.X+34, b.Y+b.Height/2))
			must(h.driver.Release(b.X+34, b.Y+b.Height/2, gfx.PointerButtonPrimary))
			h.settle()
			want := "中文新文字段落\n\n保留"
			switch action {
			case "type":
				must(h.driver.Type("新"))
				must(h.driver.Paint())
				must(h.driver.Type("文字"))
			case "cancel":
				must(h.driver.Click(a.X+34, a.Y+a.Height/2))
				h.settle()
				must(h.driver.Type("新"))
				want = "中文新正文\n\n下一段落\n\n保留"
			case "paste":
				h.driver.SetClipboard("新文字")
				_, err := h.driver.ShortcutChord(primaryModifier(), 'v')
				must(err)
			case "backspace":
				must(h.driver.Key(gfx.KeyBackspace, 0))
				want = "中文段落\n\n保留"
			}
			h.clickLabeled("保存")
			h.await("persist replacement", func() bool { return h.shows("已保存") && !d.dirty() })
			shot("drag-" + action)
			if got := readText(t, d.path); got != want || d.view.TextSnapshot().String() != want {
				t.Fatalf("disk %q buffer %q want %q", got, d.view.TextSnapshot().String(), want)
			}
		})
	}
}

func TestMarkStackDragConflict(t *testing.T) {
	// The host test helper replaces the first five UTF-16 units.
	const src = "中文正文段\n\n下一段落\n\n保留"
	h, d, shot := openMarkStack(t, src, "light", "en")
	h.app.settings.DisableAutoSave = true
	a, b := h.hitLabeled("Edit 1"), h.hitLabeled("Edit 2")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(h.driver.Press(a.X+34, a.Y+a.Height/2, gfx.PointerButtonPrimary))
	must(h.driver.Move(b.X+34, b.Y+b.Height/2))
	must(h.driver.Release(b.X+34, b.Y+b.Height/2, gfx.PointerButtonPrimary))
	h.settle()
	pluginEdit(t, h, h.app.project.root, d, "External")
	other := d.view.TextSnapshot().String()
	must(h.driver.Type("草稿"))
	must(h.driver.Paint())
	h.await("retained draft", func() bool { return h.shows("Source changed") })
	shot("drag-conflict")
	if d.view.TextSnapshot().String() != other || readText(t, d.path) != src {
		t.Fatal("overwrote concurrent edit")
	}
	if !h.controlNamed("Unsynced draft") {
		t.Fatal("conflict draft is covered by the original paragraph")
	}
	h.clickLabeled("Unsynced draft")
	must(h.driver.SelectText(0, 6))
	_, err := h.driver.ShortcutChord(primaryModifier(), 'c')
	must(err)
	h.settle()
	if got := h.driver.Clipboard(); got != "中文草稿段落" {
		t.Fatalf("clipboard %q", got)
	}
}

func TestMarkStackDragInitialUndo(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bound bool
	}{{"file", true}, {"tab", false}} {
		t.Run(tc.name, func(t *testing.T) {
			const src = "中文正文\n\n下一段落\n\n保留"
			var h *harness
			var d *document
			if tc.bound {
				h, d, _ = launchMarkStack(t, src, "light", "en", true)
			} else {
				h, d, _ = openMarkStack(t, src, "light", "en")
			}
			h.app.settings.DisableAutoSave = true
			a, b := h.hitLabeled("Edit 1"), h.hitLabeled("Edit 2")
			if err := h.driver.Press(a.X+1, a.Y+a.Height/2, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Move(b.X+180, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Release(b.X+180, b.Y+b.Height/2, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if _, err := h.driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if h.driver.Clipboard() != "中文正文\n\n下一段落" {
				t.Fatalf("selection %q", h.driver.Clipboard())
			}
			markStackUndo(t, h, 0)
			h.clickLabeled("Save")
			h.await("save after initial undo", func() bool { return h.shows("Saved") && !d.dirty() })
			if got := d.view.TextSnapshot().String(); got != src || readText(t, d.path) != src {
				t.Fatalf("initial undo removed selected paragraphs: %q", got)
			}
			// An intended full deletion still works after confirmation.
			if !h.controlNamed("Delete selected paragraphs") {
				t.Fatal("missing confirmation for ambiguous full deletion")
			}
			h.clickLabeled("Delete selected paragraphs")
			h.clickLabeled("Save")
			h.await("confirmed deletion", func() bool { return h.shows("Saved") && !d.dirty() && readText(t, d.path) == "\n\n保留" })
			if !d.view.Undo() || d.view.TextSnapshot().String() != src {
				t.Fatal("confirmed deletion was not one undoable edit")
			}
		})
	}
}

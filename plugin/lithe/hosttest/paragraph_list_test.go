//go:build markstackintegration && vivahead

package workbench

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkStackListFromParagraph(t *testing.T) {
	const prefix = "# Project\n\n充电服务"
	for _, mode := range []string{"rapid", "by-key", "acknowledged", "trailing-newline", "crlf", "existing"} {
		t.Run(mode, func(t *testing.T) {
			src, want := prefix, prefix+"\n- 1\n- 2"
			if mode == "existing" {
				src += "\n- 1"
			}
			if mode == "trailing-newline" {
				src += "\n"
				want += "\n"
			}
			if mode == "crlf" {
				src = "\ufeff" + strings.ReplaceAll(src, "\n", "\r\n") + "\r\n"
				want = "\ufeff" + strings.ReplaceAll(want, "\n", "\r\n") + "\r\n"
			}
			h, d, capture := launchMarkStack(t, src, "dark", "zh-Hans", true)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			target, n := "编辑 2", 4
			if mode == "existing" {
				target, n = "编辑 3", 1
			}
			h.clickLabeled(target)
			h.await("paragraph field", func() bool {
				return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
			})
			must(h.driver.SelectText(n, n))
			if mode != "existing" {
				must(h.driver.Key(gfx.KeyEnter, 0))
				if mode == "by-key" || mode == "acknowledged" {
					h.await("paragraph break", func() bool { return h.shows("已修改") && d.view.TextSnapshot().String() == prefix+"\n" })
				}
				if mode == "by-key" {
					for _, key := range []string{"-", " ", "1"} {
						must(h.driver.Type(key))
						h.settle()
					}
				} else {
					must(h.driver.Type("- 1"))
				}
				if mode == "by-key" || mode == "acknowledged" {
					h.await("first list item", func() bool {
						return h.controlNamed("编辑段落") && h.shows("已修改") && d.view.TextSnapshot().String() == prefix+"\n- 1" && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
					})
				}
			}
			must(h.driver.Key(gfx.KeyEnter, 0))
			must(h.driver.Type("2"))
			h.clickLabeled("保存")
			h.await("save the entire draft", func() bool { return h.shows("已保存") && !d.dirty() })
			if got := readText(t, d.path); got != want {
				t.Fatalf("saved %q, want %q", got, want)
			}
			if d.view.TextSnapshot().String() != strings.TrimPrefix(want, "\ufeff") {
				t.Fatal("buffer differs from disk")
			}
			h.await("edit second item", func() bool { return h.controlNamed("编辑段落") })
			h.clickLabeled("完成")
			h.await("both list items", func() bool { return h.controlNamed("编辑 3") && h.controlNamed("编辑 4") })
			t.Logf("saved %q", want)
			capture("list-from-paragraph-" + mode)
		})
	}
}

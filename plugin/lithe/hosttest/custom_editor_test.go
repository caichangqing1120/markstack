//go:build markstackintegration && vivahead

package workbench

import (
	"github.com/vivaui/viva/gfx"
	"runtime"
	"testing"
)

func TestMarkStackCustomEditor(t *testing.T) {
	const src = "# charging-platform\n\n充电服务\n\n- 1123"
	const want = src + "\n- esa"
	h, d, capture := launchMarkStack(t, src, "light", "zh-Hans", true)
	capture("custom-open")
	h.clickLabeled("编辑 3")
	h.await("one-click editing", func() bool { return h.controlNamed("编辑段落") })
	if err := h.driver.SelectText(4, 4); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("esa"); err != nil {
		t.Fatal(err)
	}
	h.await("instant continuation", func() bool { return d.view.TextSnapshot().String() == want && h.shows("已修改") })
	capture("custom-list-edit")
	h.clickLabeled("完成")
	h.await("finish", func() bool { return h.controlNamed("编辑 4") })
	capture("custom-list")
	h.clickLabeled("保存")
	h.await("persist both items", func() bool { return readText(t, d.path) == want && !d.dirty() })
	h.clickNamed("打开方式：MarkStack")
	h.popupClick("文本编辑器")
	h.await("original text editor", func() bool { return d.custom.view == nil && h.app.project.selectedDocument(d.group) == d })
	if d.view.TextSnapshot().String() != want {
		t.Fatal("switch lost the changed text")
	}
}

func TestMarkStackDefaultOpensAnotherFile(t *testing.T) {
	h, first, _ := launchMarkStack(t, "# 第一份\n", "dark", "en", true)
	h.openWith("MarkStack", "Always open *.md with MarkStack")
	if choices := h.app.settings.CustomEditorChoices; len(choices) != 1 || choices[0].EditorID != msPluginID+".markdown" {
		t.Fatalf("choices: %v", choices)
	}
	second := h.openMarkdown("docs/README.md")
	h.await("default opening", func() bool { return second.custom.view != nil && h.shows("Title") && h.shows("In sync") })
	if first.custom.view == nil || h.app.project.selectedPluginViewTab(h.app.project.docs.group) != nil {
		t.Fatal("extra tab or first editor closed")
	}
	insertFirst(t, second, "第二份\n\n")
	h.app.invalidator.Invalidate()
	h.await("second file changed", func() bool { return h.shows("第二份") && h.shows("Modified") })
	h.app.selectDocument(h.app.project, first.id)
	h.await("switch back", func() bool { return h.shows("第一份") && !h.shows("第二份") && !first.dirty() })
}

func TestMarkStackBoundUndoRedoAndSave(t *testing.T) {
	const src = "中文草稿\n"
	const want = "中文标题\n"
	h, d, _ := launchMarkStack(t, src, "light", "en", true)
	h.clickLabeled("Edit 1")
	h.await("focused", func() bool {
		return h.controlNamed("Edit paragraph") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
	})
	if err := h.driver.SelectText(2, 4); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Compose("biaoti"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if d.dirty() {
		t.Fatal("committed preedit")
	}
	if err := h.driver.CancelComposition(); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.SelectText(2, 4); err != nil {
		t.Fatal(err)
	}
	h.typeText("标题")
	h.await("edited", func() bool { return d.view.TextSnapshot().String() == want && h.shows("Modified") })
	chord := func(ch rune, extra gfx.Modifiers) {
		t.Helper()
		if _, err := h.driver.ShortcutChord(primaryModifier()|extra, ch); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	chord('z', 0)
	h.await("undo reflected", func() bool {
		return d.view.TextSnapshot().String() == src && h.shows("In sync") && h.controlNamed("Edit paragraph")
	})
	if runtime.GOOS == "darwin" {
		chord('z', gfx.ModifierShift)
	} else {
		chord('y', 0)
	}
	h.await("redo reflected", func() bool { return d.view.TextSnapshot().String() == want && h.shows("Modified") })
	chord('s', 0)
	h.await("host save reflected", func() bool { return !d.dirty() && readText(t, d.path) == want && !h.shows("Modified") })
}

func TestMarkStackBoundImmediateToolbarSave(t *testing.T) {
	for _, tc := range []struct{ src, typed, want string }{
		{"- 1123", "esa", "- 1123\n- esa"},
		{"- 1123", "甲\n乙\n丙", "- 1123\n- 甲\n- 乙\n- 丙"},
		{"- 1123", "- 一\n- 二", "- 1123\n- 一\n- 二"},
		{"9. 1123", "续写", "9. 1123\n10. 续写"},
		{"- [x] 1123", "下一项", "- [x] 1123\n- [ ] 下一项"},
	} {
		t.Run(tc.src+"_"+tc.typed, func(t *testing.T) {
			h, d, _ := launchMarkStack(t, tc.src, "light", "en", true)
			h.clickLabeled("Edit 1")
			h.await("ready for typing", func() bool {
				return h.controlNamed("Edit paragraph") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
			})
			if err := h.driver.SelectText(4, 4); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Type(tc.typed); err != nil {
				t.Fatal(err)
			}
			h.clickLabeled("Save")
			h.await("save including the last keystrokes", func() bool {
				return !d.dirty() && d.view.TextSnapshot().String() == tc.want && readText(t, d.path) == tc.want && h.shows("Saved")
			})
			t.Logf("saved %q", readText(t, d.path))
		})
	}
}

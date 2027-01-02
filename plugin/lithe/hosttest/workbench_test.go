//go:build markstackintegration && vivahead

// This test is compiled as a go -overlay file inside the pinned Lithe workbench.
// The IDE, plugin store, workspace, trust decisions and document are isolated.
package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const msPluginID = "io.github.caichangqing1120.markstack"
const msWindow = msPluginID + ".editor"

func openMarkStack(t *testing.T, src, theme, locale string) (*harness, *document, func(string)) {
	t.Helper()
	h, d, capture := startMarkStack(t, src, theme, locale)
	ready := "In sync"
	if locale == "zh-Hans" {
		ready = "已同步"
	}
	h.await("central editor", func() bool {
		return h.app.project.selectedPluginViewTab(h.app.project.docs.group) != nil && h.shows(ready)
	})
	return h, d, capture
}

func startMarkStack(t *testing.T, src, theme, locale string) (*harness, *document, func(string)) {
	t.Helper()
	return launchMarkStack(t, src, theme, locale, false)
}

func launchMarkStack(t *testing.T, src, theme, locale string, bound bool) (*harness, *document, func(string)) {
	t.Helper()
	archive := os.Getenv("MARKSTACK_LITHE_TEST_ARCHIVE")
	if archive == "" {
		t.Skip("set MARKSTACK_LITHE_TEST_ARCHIVE to a locally built plugin")
	}
	if _, err := os.Stat(archive); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	const id = msPluginID
	const window = msWindow
	root := filepath.Join(t.TempDir(), "MarkStack")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "README.md")
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	k := &testKernel{Client: core.NewClient()}
	var session *headless.Session
	h := newHarnessWithDriver(t, Options{Kernel: k, PluginKernel: k, PluginRoot: t.TempDir(), Store: themedTestStore(t, theme), Languages: []string{locale}}, func(cfg app.Config) (*app.Driver, func(), error) {
		cfg.Width, cfg.Height = 1360, 848
		var err error
		session, err = headless.Open(cfg, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	capture := func(name string) {
		dir := os.Getenv("MARKSTACK_LITHE_PICTURES")
		if dir == "" {
			return
		}
		img, err := session.Image()
		if err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(filepath.Join(dir, "markstack-"+name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err = png.Encode(file, img); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if h.app.plugins != nil {
			h.app.plugins.DetachWorkspaces()()
		}
	})
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		var labels []string
		for _, l := range h.driver.Snapshot().Labels {
			labels = append(labels, l.Value)
		}
		t.Logf("last frame %.2048s", strings.Join(labels, " | "))
	})
	h.open(root)
	h.app.installPluginFromFile(archive, approvingPluginInstall(t))
	awaitStateWithin(t, h, 20*time.Second, "MarkStack installation", func() bool {
		states := h.app.pluginState.Load()
		return states != nil && (*states)[id].Enabled
	})
	h.app.reloadPluginLanguages()
	h.settle()
	h.app.openFile(h.app.project, path)
	h.settle()
	d := h.app.project.docs.byPath(path)
	if d == nil {
		t.Fatal("missing README")
	}
	t.Logf("Opened version %d", d.view.Revision())
	if bound {
		h.app.settings.DisableAutoSave = true
		if locale == "zh-Hans" {
			h.clickNamed("打开方式：文本编辑器")
			h.popupClick("MarkStack")
		} else {
			h.openWith("Text Editor", "MarkStack")
		}
	} else {
		h.chromeAction(core.SetChromeOpen(pluginItemPrefix+window, true))
	}
	allow := i18n.Shared(h.app.language(), "desktop.nativeView.session")
	h.await("native consent", func() bool { return h.shows(allow) })
	h.clickLabeled(allow)
	if bound {
		ready := "In sync"
		if locale == "zh-Hans" {
			ready = "已同步"
		}
		h.awaitWithin(10*time.Second, "original file tab", func() bool { return d.custom.view != nil && d.custom.view.native != nil && h.shows(ready) })
		if h.app.project.selectedPluginViewTab(h.app.project.docs.group) != nil || h.app.project.selectedDocument(h.app.project.docs.group) != d || len(h.app.settings.CustomEditorChoices) != 0 {
			t.Fatal("wrong tab or changed default")
		}
		return h, d, capture
	}
	open := "Open in MarkStack"
	if locale == "zh-Hans" {
		open = "打开排版页"
	}
	h.await("MarkStack entry", func() bool { return h.controlNamed(open) })
	return h, d, capture
}

func TestMarkStackPlugin(t *testing.T) {
	const src = "\ufeff# 墨栈\r\n\r\n😀中文 **原样**\r\n\r\n- [ ] 继续\r\n"

	h, d, capture := openMarkStack(t, src, "dark", "en")
	path := d.path
	initial := d.view.TextSnapshot().String()
	if !h.shows("中文") {
		t.Fatal("missing rendered text")
	}
	capture("opened")
	h.clickLabeled("Edit 2")
	h.await("paragraph field", func() bool { return h.controlNamed("Edit paragraph") })
	h.clickLabeled("Edit paragraph")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(h.driver.SelectText(1, 3))
	must(h.driver.Compose("nihao"))
	must(h.driver.Paint())
	if d.view.TextSnapshot().String() != initial || readText(t, path) != src {
		t.Fatal("composition escaped to document")
	}
	capture("composing")
	must(h.driver.CancelComposition())
	must(h.driver.Paint())
	if d.view.TextSnapshot().String() != initial {
		t.Fatal("cancel changed host buffer")
	}
	must(h.driver.SelectText(1, 3))
	must(h.driver.Compose("nihao"))
	must(h.driver.Paint())
	must(h.driver.Type("你好"))
	must(h.driver.Paint())
	h.await("committed edit", func() bool { return strings.Contains(d.view.TextSnapshot().String(), "你好") })
	if readText(t, path) != src || !d.dirty() {
		t.Fatal("editing wrote before Save")
	}
	h.await("apply acknowledgement", func() bool { return h.shows("Modified") })
	capture("modified")
	h.clickLabeled("Save")
	h.await("save acknowledgement", func() bool { return h.shows("Saved") && !d.dirty() })
	capture("saved")
	t.Logf("saved %q", readText(t, path))
	if got := readText(t, path); got != strings.Replace(src, "中文", "你好", 1) {
		t.Fatalf("byte mismatch %x", got)
	}
	h.clickLabeled("Source")
	h.await("original source", func() bool { return h.app.project.selectedDocument(h.app.project.docs.group) == d })
	if !d.view.Undo() || d.view.TextSnapshot().String() != initial {
		t.Fatal("not one undo step")
	}
	if !d.view.Redo() || d.view.TextSnapshot().String() != strings.Replace(initial, "中文", "你好", 1) {
		t.Fatal("redo did not restore precisely the committed edit")
	}
	t.Log("Host Undo and Redo each restored the expected version in one step")
}

func TestMarkStackUnsavedBufferAndDiskConflict(t *testing.T) {
	const src = "alpha\n"
	h, d, capture := startMarkStack(t, src, "light", "zh-Hans")
	// The default host saves when leaving a source tab. Disable it in this
	// isolated profile to exercise a dirty snapshot and an external write.
	h.app.settings.DisableAutoSave = true
	pluginEdit(t, h, h.app.project.root, d, "尚未保存的正文")
	h.clickLabeled("打开排版页")
	h.await("dirty buffer", func() bool { return h.shows("已修改") && h.shows("尚未保存的正文") })
	if readText(t, d.path) != src {
		t.Fatal("opening the plugin implicitly saved the original buffer")
	}
	const external = "changed on disk\n"
	if err := os.WriteFile(d.path, []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	h.clickLabeled("保存")
	h.await("disk conflict", func() bool { return h.shows("磁盘文件有变化") })
	capture("disk-conflict-zh")
	if readText(t, d.path) != external || d.view.TextSnapshot().String() != "尚未保存的正文\n" || !d.dirty() {
		t.Fatal("conflict altered an independently changed file or lost unsaved text")
	}
}

func TestMarkStackMixedLineEndings(t *testing.T) {
	const src = "😀甲\r\n\n- [ ] 原文\n# 后一行别动\r\n"
	h, d, _ := openMarkStack(t, src, "light", "zh-Hans")
	h.app.settings.DisableAutoSave = true
	if got := d.view.TextSnapshot().String(); got != src {
		t.Fatalf("fixture changed at open: %q", got)
	}
	h.clickLabeled("勾选")
	h.await("task toggle", func() bool { return h.shows("已修改") || h.shows("原文已改变") || h.shows("请求未确认") })
	want := strings.Replace(src, "[ ]", "[x]", 1)
	if got := d.view.TextSnapshot().String(); got != want {
		t.Fatalf("wrong line changed: got %q want %q", got, want)
	}
	h.clickLabeled("保存")
	h.await("saved task", func() bool { return h.shows("已保存") && !d.dirty() })
	if got := readText(t, d.path); got != want {
		t.Fatalf("unexpected line ending conversion: got %q want %q", got, want)
	}
}

func TestMarkStackRespectsHostAutoSave(t *testing.T) {
	const src = "alpha\n"
	h, d, _ := openMarkStack(t, src, "light", "en")
	h.app.settings.DisableAutoSave = false
	h.app.editorPreferences.AutoSaveDelayMilliseconds = 150
	h.clickLabeled("Edit 1")
	h.await("paragraph", func() bool { return h.controlNamed("Edit paragraph") })
	h.clickLabeled("Edit paragraph")
	if err := h.driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	h.typeText("中文输入")
	h.await("host auto-save", func() bool {
		return !d.dirty() && readText(t, d.path) == "中文输入\n"
	})
	// The project tree also exposes a Refresh control. Use the one to
	// the right of Source in the MarkStack toolbar.
	source := h.hitLabeled("Source")
	refresh := h.hitLabeled("Refresh")
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == "Refresh" && !hit.IsLabel && hit.Bounds.X > source.X && hit.Bounds.Y == source.Y {
			t.Logf("project refresh %v, Markdown refresh %v", refresh, hit.Bounds)
			refresh = hit.Bounds
			break
		}
	}
	if refresh.X <= source.X || refresh.Y != source.Y {
		t.Fatal("Markdown refresh not found in editor toolbar")
	}
	h.click(center(refresh))
	h.await("refresh after host save", func() bool { return h.shows("In sync") && h.shows("中文输入") })
}

func TestMarkStackRejectsOversizeDocument(t *testing.T) {
	src := strings.Repeat("a regular line\n", 17500)
	h, d, _ := startMarkStack(t, src, "light", "en")

	h.await("size limit notice", func() bool { return h.shows("exceeds the host limit") })
	if h.app.project.selectedPluginViewTab(h.app.project.docs.group) != nil || d.dirty() || readText(t, d.path) != src {
		t.Fatal("oversized document was opened as a partial view or changed")
	}
}

func TestMarkStackOversizePasteKeepsDraftEditable(t *testing.T) {
	const src = "Original\n"
	h, d, _ := openMarkStack(t, src, "light", "en")
	h.clickLabeled("Format")
	h.clickLabeled("+ New paragraph")
	h.await("add paragraph", func() bool { return h.controlNamed("Edit paragraph") })
	h.clickLabeled("Edit paragraph")
	h.typeText("Prior draft")
	if err := h.driver.Type(strings.Repeat("文", 21846)); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	h.await("recover from oversized paste", func() bool {
		return h.shows("limit") && h.controlNamed("Edit paragraph") && h.shows("Prior draft")
	})
	if d.dirty() || readText(t, d.path) != src {
		t.Fatal("oversize input became a partial commit")
	}
	h.clickLabeled("Edit paragraph")
	if err := h.driver.SelectText(0, 11); err != nil {
		t.Fatal(err)
	}
	h.typeText("Final draft")
	h.clickLabeled("Save")
	h.await("save after corrected paste", func() bool { return h.shows("Saved") && !d.dirty() })
	if got := readText(t, d.path); got != src+"\nFinal draft\n" {
		t.Fatalf("unexpected size or content after correction: %d bytes", len(got))
	}
}

func TestMarkStackChinese(t *testing.T) {
	const src = "# 墨栈写作指南\n\n中文排版让技术文档更易读。\n\n## 开始写作\n\n在 Lithe 中直接修改段落，所有变更都会回到原来的 Markdown 文件。\n\n> 一份原稿，同时用于阅读与编辑。\n\n- [ ] 校对第一段\n\n```go\nfmt.Println(\"你好，墨栈\")\n```\n"
	h, d, capture := openMarkStack(t, src, "light", "zh-Hans")
	capture("zh")
	h.chromeAction(core.SetChromeOpen(pluginItemPrefix+msWindow, false))
	h.settle()
	h.clickLabeled("阅读")
	h.await("continuous preview", func() bool { return h.controlNamed("排版编辑") && h.shows("墨栈写作指南") })
	capture("reading-zh")
	h.clickLabeled("排版编辑")
	h.await("finish preview", func() bool { return h.controlNamed("编辑 2") })
	h.clickLabeled("编辑 2")
	h.await("paragraph", func() bool { return h.controlNamed("编辑段落") })
	h.clickLabeled("编辑段落")
	if err := h.driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	h.clickLabeled("格式")
	h.await("selection toolbar", func() bool { return h.controlNamed("粗体") })
	h.clickLabeled("粗体")
	h.await("bold applied", func() bool {
		return strings.Contains(d.view.TextSnapshot().String(), "**中文排版**") && h.shows("已修改")
	})
	capture("bold-zh")
	h.clickLabeled("完成")
	h.await("layout", func() bool { return h.controlNamed("勾选") })
	h.clickLabeled("勾选")
	h.await("checkbox", func() bool { return h.controlNamed("取消勾选") })
	h.clickLabeled("保存")
	h.await("saved", func() bool { return h.shows("已保存") && !d.dirty() })
	expected := strings.Replace(strings.Replace(src, "中文排版", "**中文排版**", 1), "[ ]", "[x]", 1)
	if got := readText(t, d.path); got != expected {
		t.Fatalf("format/task changed other bytes: %s", got)
	}
	capture("formatted-zh")
	h.clickLabeled("格式")
	h.clickLabeled("＋ 新段落")
	h.await("new text field", func() bool { return h.controlNamed("编辑段落") })
	h.clickLabeled("编辑段落")
	h.typeText("本段通过墨栈追加。")
	h.clickLabeled("保存")
	h.await("append and save", func() bool { return h.shows("已保存") && h.controlNamed("编辑 8") && !d.dirty() })
	expected += "\n本段通过墨栈追加。\n"
	if got := readText(t, d.path); got != expected {
		t.Fatalf("appending changed other bytes %q", got)
	}
	h.clickLabeled("编辑 8")
	h.clickLabeled("格式")
	h.await("format controls", func() bool { return h.controlNamed("H2") })
	h.clickLabeled("H2")
	h.await("heading applied", func() bool {
		return h.shows("已修改") && strings.HasSuffix(d.view.TextSnapshot().String(), "## 本段通过墨栈追加。\n")
	})
	h.clickLabeled("保存")
	h.await("saved H2", func() bool { return !d.dirty() && h.shows("已保存") })
}

func TestMarkStackStaleSource(t *testing.T) {
	const src = "# Title\n\nOriginal\n"
	h, d, capture := openMarkStack(t, src, "dark", "en")
	h.clickLabeled("Edit 2")
	h.await("paragraph", func() bool { return h.controlNamed("Edit paragraph") })
	// Edit the source while the plugin holds an older snapshot.
	pluginEdit(t, h, h.app.project.root, d, "External")
	other := d.view.TextSnapshot().String()
	h.clickLabeled("Edit paragraph")
	if err := h.driver.SelectText(0, 8); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("local draft"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	h.await("version conflict", func() bool { return h.shows("Source changed") && h.shows("local draft") })
	capture("conflict")
	if d.view.TextSnapshot().String() != other || readText(t, d.path) != src {
		t.Fatal("conflict overwrote source")
	}
	tab := h.app.project.selectedPluginViewTab(h.app.project.docs.group)
	h.app.closePluginViewTab(h.app.project, tab)
	h.settle()
	h.app.selectDocument(h.app.project, d.id)
	h.settle()

	h.clickLabeled("Open in MarkStack")
	h.await("recover draft", func() bool { return h.shows("Recovered") && h.shows("local draft") })
	if d.view.TextSnapshot().String() != other {
		t.Fatal("recovery overwrote source")
	}
	h.clickLabeled("Discard draft and reload")
	h.await("confirm refresh", func() bool { return h.shows("External") && !h.shows("local draft") })
}

func TestMarkStackFirstWindow(t *testing.T) {
	src := strings.Repeat("One paragraph.\n\n", 63) + "Last paragraph.\n"
	h, d, _ := openMarkStack(t, src, "light", "en")
	if h.controlNamed("›") || h.controlNamed("‹") || !h.controlNamed("Edit 1") {
		t.Fatal("a document of 64 blocks should fit on one scroll surface")
	}
	if d.dirty() || readText(t, d.path) != src {
		t.Fatal("opening the document changed it")
	}
}

func TestMarkStackContinuousScroll(t *testing.T) {
	const src = "# Readme\n\n"
	text := src + strings.Repeat("A simple paragraph.\n\n", 63) + "Last page\n"
	h, d, _ := openMarkStack(t, text, "light", "en")
	if h.controlNamed("›") || h.controlNamed("‹") {
		t.Fatal("unexpected pagination")
	}
	scrollMarkStack(t, h, "Edit 1", 20000)
	h.await("last block", func() bool { return h.shows("Last page") && h.controlNamed("Edit 65") })
	h.clickLabeled("Edit 65")
	h.await("last block field", func() bool { return h.controlNamed("Edit paragraph") })
	h.clickLabeled("Edit paragraph")
	if err := h.driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	h.typeText("Final")
	h.await("correct edit", func() bool {
		return h.shows("Modified") && strings.HasSuffix(d.view.TextSnapshot().String(), "Final page\n")
	})
	h.clickLabeled("Save")
	h.await("saved", func() bool { return h.shows("Saved") && !d.dirty() })
	h.clickLabeled("Read")
	h.await("preview", func() bool { return h.controlNamed("Edit") && (h.shows("Readme") || h.shows("Final page")) })
	h.clickLabeled("Edit")
	h.await("returned to document", func() bool { return h.controlNamed("Edit 1") || h.controlNamed("Edit 65") })
	if !h.controlNamed("Edit 65") {
		scrollMarkStack(t, h, "Edit 1", 20000)
	}
	h.await("last block retained", func() bool { return h.shows("Final page") && h.controlNamed("Edit 65") })
	scrollMarkStack(t, h, "Edit 65", -20000)
	h.await("first block", func() bool { return h.shows("Readme") && h.controlNamed("Edit 1") })
	if got := readText(t, d.path); got != strings.Replace(text, "Last page", "Final page", 1) {
		t.Fatalf("wrong block saved: %q", got)
	}
}

func TestMarkStackReadme(t *testing.T) {
	file := os.Getenv("MARKSTACK_LITHE_TEST_README")
	if file == "" {
		t.Skip("optional local README fixture")
	}
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	h, d, capture := openMarkStack(t, string(src), "light", "zh-Hans")
	h.chromeAction(core.SetChromeOpen(pluginItemPrefix+msWindow, false))
	h.settle()
	capture("readme")
	h.clickLabeled("阅读")
	h.await("rendered", func() bool { return h.controlNamed("排版编辑") })
	capture("readme-reading")
	if readText(t, d.path) != string(src) || d.dirty() {
		t.Fatal("reading modified source")
	}
}

func TestMarkStackFocusedShortcuts(t *testing.T) {
	const src = "# Title\n\nabc\n"
	const updated = "# Title\n\nchanged\n"
	h, d, _ := openMarkStack(t, src, "dark", "en")
	h.app.settings.DisableAutoSave = true
	h.clickLabeled("Edit 2")
	h.await("paragraph field", func() bool { return h.controlNamed("Edit paragraph") })
	h.clickLabeled("Edit paragraph")
	if err := h.driver.SelectText(0, 3); err != nil {
		t.Fatal(err)
	}
	h.typeText("changed")
	h.await("synchronized", func() bool { return h.shows("Modified") && d.dirty() })
	stroke := func(ch rune, extra gfx.Modifiers) {
		t.Helper()
		handled, err := h.driver.ShortcutChord(primaryModifier()|extra, ch)
		if err != nil || !handled {
			t.Fatalf("key %c, handled=%t err=%v", ch, handled, err)
		}
		h.settle()
	}
	stroke('z', 0)
	h.await("undo", func() bool { return d.view.TextSnapshot().String() == src })
	stroke('z', gfx.ModifierShift)
	h.await("redo", func() bool { return d.view.TextSnapshot().String() == updated && h.shows("Modified") })
	stroke('s', 0)
	h.await("saved in paragraph", func() bool { return !d.dirty() && h.shows("Saved") })
	if readText(t, d.path) != updated {
		t.Fatal("save did not persist the focused paragraph")
	}
	h.clickLabeled("Source")
	h.await("selected", func() bool { return h.app.project.selectedDocument(h.app.project.docs.group) == d })
	h.app.focusDocument(d.id)
	h.settleUntil("focused", func() bool { return h.app.focusedDocument(h.driver.Snapshot().Focused) == d.view })
	stroke('z', 0)
	h.await("host undo", func() bool { return d.dirty() && d.view.TextSnapshot().String() == src })
	stroke('s', 0)
	h.await("saved from source", func() bool { return !d.dirty() && readText(t, d.path) == src })
	stroke('f', 0)
	h.await("source find", func() bool { return d.find.open })
}

func TestMarkStackBareCRStaysInSource(t *testing.T) {
	const src = "😀\r甲\r\n\n- [ ] 原文\n# 后一行别动\r\n"
	h, d, _ := startMarkStack(t, src, "light", "en")

	h.await("unsupported CR", func() bool { return h.shows("standalone CR") })
	if h.app.project.selectedPluginViewTab(h.app.project.docs.group) != nil || d.dirty() || d.view.TextSnapshot().String() != src || readText(t, d.path) != src {
		t.Fatal("opened or changed a document with ambiguous line numbers")
	}
}

func TestMarkStackFindInParagraph(t *testing.T) {
	const src = "写作😀校对文档\n"
	h, d, _ := openMarkStack(t, src, "light", "en")
	h.app.settings.DisableAutoSave = true
	h.clickLabeled("Edit 1")
	h.await("field", func() bool { return h.controlNamed("Edit paragraph") })
	h.clickLabeled("Edit paragraph")
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); !handled || err != nil {
		t.Fatalf("find handled=%t err=%v", handled, err)
	}
	h.await("paragraph search", func() bool { return h.controlNamed("Find in document") })
	h.clickLabeled("Find in document")
	h.typeText("校对")
	h.clickLabeled("Find next")
	h.settle()
	if d.dirty() || d.view.TextSnapshot().String() != src || readText(t, d.path) != src {
		t.Fatal("find mutated document")
	}
	h.typeText("检查")
	h.await("selected hit", func() bool { return d.view.TextSnapshot().String() == "写作😀检查文档\n" })
}

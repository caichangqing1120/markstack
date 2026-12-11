package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/markdownmedia"
)

func TestMediaReferenceDoubleClickOpensDocument(t *testing.T) {
	root := t.TempDir()
	path := m5File(t, root, "notes/引用.md", "# 引用\n")
	state, driver := testDriver(t)
	state.session.Root = root
	state.media.manager = mediaManager{open: true, root: root, detail: &markdownmedia.AuditedImage{
		Relative: "assets/a.png", Documents: []string{"notes/引用.md"},
	}}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label != "notes/引用.md" {
			continue
		}
		x, y := hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2
		if err := driver.Click(x, y); err != nil {
			t.Fatal(err)
		}
		if !state.media.manager.open {
			t.Fatal("single click closed the manager")
		}
		if err := driver.DoubleClick(x, y); err != nil {
			t.Fatal(err)
		}
		if state.session.Current().Path != path || state.media.manager.open {
			t.Fatalf("double click did not open reference: current=%q open=%v", state.session.Current().Path, state.media.manager.open)
		}
		return
	}
	t.Fatal("reference document has no interactive row")
}

func TestMediaInsertReferencesExistingImageAndUndo(t *testing.T) {
	for _, orphans := range []bool{false, true} {
		t.Run(map[bool]string{false: "referenced", true: "unreferenced"}[orphans], func(t *testing.T) {
			root := t.TempDir()
			original := "\ufeff中文正文\r\n"
			path := m5File(t, root, "notes/note.md", original)
			imagePath := m5File(t, root, "assets/图 #1.png", "existing image")
			state, driver := testDriver(t)
			state.session.Root = root
			if !state.openFile(path) {
				t.Fatal(state.message)
			}
			state.mode = editMode
			state.session.Current().Editor.MoveTo(2, false)
			image := markdownmedia.AuditedImage{Relative: "assets/图 #1.png"}
			state.media.manager = mediaManager{open: true, root: root, orphans: orphans,
				result: markdownmedia.AuditResult{Referenced: []markdownmedia.AuditedImage{image}, Orphans: []markdownmedia.AuditedImage{image}},
			}
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, hit := range driver.Snapshot().Hits {
				if hit.Label == "插入当前文档" && !hit.Disabled {
					clickID(t, driver, hit.ID)
					found = true
					break
				}
			}
			if !found {
				t.Fatal("no enabled insert action for image")
			}
			want := "中文![图 #1](<../assets/%E5%9B%BE%20%231.png>)正文\r\n"
			if got := state.session.Current().Text(); got != want || state.media.manager.open {
				t.Fatalf("inserted=%q open=%v message=%q", got, state.media.manager.open, state.message)
			}
			if err := state.session.Save(state.session.Active, ""); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != "\ufeff"+want {
				t.Fatalf("saved=%q err=%v", got, err)
			}
			audit, err := markdownmedia.Audit(context.Background(), root)
			if err != nil || len(audit.Referenced) != 1 || len(audit.Orphans) != 0 {
				t.Fatalf("inserted reference does not resolve: %+v err=%v", audit, err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != "中文正文\r\n" {
				t.Fatalf("undo=%q err=%v", state.session.Current().Text(), err)
			}
			if got, err := os.ReadFile(imagePath); err != nil || string(got) != "existing image" {
				t.Fatalf("image changed: %q %v", got, err)
			}
			entries, err := os.ReadDir(filepath.Dir(imagePath))
			if err != nil || len(entries) != 1 {
				t.Fatalf("image duplicated: %v %v", entries, err)
			}
		})
	}
}

func TestMediaInsertAtRenderedCaret(t *testing.T) {
	root := t.TempDir()
	path := m5File(t, root, "note.md", "Simple paragraph\n")
	m5File(t, root, "assets/hero.svg", `<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
	state, driver := testDriver(t)
	state.session.Root = root
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(6, false)
	state.openMediaManager()
	m5Wait(t, driver, func() bool { return state.media.manager.scan.ready == nil })
	clickID(t, driver, mediaOrphansID)
	clickID(t, driver, mediaInsertID)
	if got := state.session.Current().Text(); got != "Simple![hero](<assets/hero.svg>) paragraph\n" {
		t.Fatalf("inserted=%q message=%q", got, state.message)
	}
	if state.mode != renderedMode || driver.Snapshot().Focused == sourceID {
		t.Fatal("insertion switched away from rendered editing")
	}
}

func TestMediaInsertFailureKeepsDraftAndManager(t *testing.T) {
	root := t.TempDir()
	path := m5File(t, root, "note.md", "unchanged\n")
	state, _ := testDriver(t)
	state.session.Root = root
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.mode = editMode
	state.media.manager = mediaManager{open: true, root: root}
	for _, relative := range []string{"assets/missing.png", "../outside.png"} {
		if err := state.insertMediaImage(relative); err == nil {
			t.Fatalf("accepted unavailable image %q", relative)
		}
		if current := state.session.Current(); current.Dirty() || current.Text() != "unchanged\n" || !state.media.manager.open {
			t.Fatalf("failed insertion changed document or closed manager: %q", current.Text())
		}
	}
	state.mode = readMode
	if state.canInsertMediaImage() {
		t.Fatal("read mode allows insertion")
	}
}

package session

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/liststyle"
)

func TestListStylePerGroupUndoDoesNotTouchFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	before := []byte("\xef\xbb\xbf1. 甲\r\n   1. 追问\r\n2. 乙\r\n\r\n说明\r\n\r\n1. 夜班\r\n\r\n- 设备\r\n")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	store := &PreferencesStore{Path: filepath.Join(dir, "local", "preferences.json")}
	s := New()
	d, err := s.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	prefs := DefaultPreferences()
	view := d.ListView(store, prefs, nil)
	expect := func(group int, id string) {
		t.Helper()
		if got := view.Style(group); got != id {
			t.Fatalf("group %d style=%s want %s", group, got, id)
		}
	}
	expect(0, liststyle.Decimal)
	rev := d.Editor.TrackEdits()
	d.Editor.SetSelection(Range{Start: 4, End: 3})
	sel := d.Editor.Selection()
	if err := d.ChooseList(view, 0, "chinese", false, false); err != nil {
		t.Fatal(err)
	}
	expect(0, "chinese")
	expect(1, liststyle.Decimal)
	expect(2, liststyle.Disc)
	if d.Dirty() || d.Editor.TrackEdits() != rev || d.Editor.Selection() != sel || d.Editor.CanUndo() {
		t.Fatalf("a display preference touched the source")
	}
	if !d.StepListStyle(true) {
		t.Fatal("missing style undo")
	}
	expect(0, liststyle.Decimal)
	if !d.StepListStyle(false) {
		t.Fatal("missing style redo")
	}
	expect(0, "chinese")
	if err := d.ChooseList(view, 2, "diamond", false, false); err != nil {
		t.Fatal(err)
	}
	expect(2, "diamond")
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(before, got) {
		t.Fatalf("changed file %q", got)
	}
	reopened, err := New().Open(path)
	if err != nil {
		t.Fatal(err)
	}
	view = reopened.ListView(store, prefs, nil)
	expect(0, "chinese")
	expect(1, liststyle.Decimal)
	expect(2, "diamond")
	if err := os.WriteFile(path, []byte("1. different\n"), 0600); err != nil {
		t.Fatal(err)
	}
	other, err := New().Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if other.ListView(store, prefs, nil).Style(0) != "ordered-dot" {
		t.Fatal("restored on externally changed source")
	}
}

func TestListStyleConnectedGroupHistory(t *testing.T) {
	d := New().Current()
	src := "1. A\n   1. detail\n2. B\n\n正文\n\n1. C\n\n- gear"
	d.Replace(src)
	v := d.ListView(nil, DefaultPreferences(), nil)
	if err := d.ChooseList(v, 0, "chinese", false, false); err != nil {
		t.Fatal(err)
	}
	if err := d.ChooseList(v, 1, "", true, false); err != nil {
		t.Fatal(err)
	}
	if v.Style(1) != "chinese" || !v.Linked(1) || !strings.Contains(d.Text(), "3. C") {
		t.Fatalf("not continued: %q %+v", d.Text(), v)
	}
	if d.StepListStyle(true) || !d.Editor.Undo() || d.Text() != src {
		t.Fatal("a structural command must undo in one step")
	}
	v = d.ListView(nil, DefaultPreferences(), nil)
	if v.Linked(1) || v.Style(1) != "ordered-dot" || v.Style(0) != "chinese" {
		t.Fatal("style not restored after undo")
	}
	if !d.Editor.Redo() {
		t.Fatal("redo")
	}
	v = d.ListView(nil, DefaultPreferences(), nil)
	if !v.Linked(1) || v.Style(1) != "chinese" {
		t.Fatal("redo lost linked style")
	}
	at := strings.Index(d.Text(), "\n\n")
	if err := d.ApplyPatches([]Patch{{Start: at, End: at, Text: "\n3. added"}}, Range{}, Range{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Text(), "4. C") {
		t.Fatalf("adding parent didn't update continuation: %q", d.Text())
	}
	v = d.ListView(nil, DefaultPreferences(), nil)
	if err := d.ChooseList(v, 1, "", true, false); err != nil {
		t.Fatal(err)
	}
	if v.Linked(1) || !strings.Contains(d.Text(), "1. C") || v.Style(1) != "chinese" {
		t.Fatal("restart should keep style")
	}
}

func TestListStyleDefaultsAndCaretProtection(t *testing.T) {
	d := New().Current()
	d.Replace("1. outline\n\nOther\n\n- first")
	prefs := DefaultPreferences()
	v := d.ListView(nil, prefs, nil)
	if err := d.ChooseList(v, 0, "upper-dot", false, false); err != nil {
		t.Fatal(err)
	}
	prefs.OrderedListStyle = "ordered-padded"
	at := len(d.Text())
	if err := d.EditRange(at, at, "\n\nOutro\n\n1. new"); err != nil {
		t.Fatal(err)
	}
	v = d.ListView(nil, prefs, nil)
	if v.Style(0) != "upper-dot" || v.Style(1) != "disc" || v.Style(2) != "ordered-padded" {
		t.Fatalf("style drift %+v", v)
	}
	if d.StepListStyle(true) {
		t.Fatal("undo must first apply to typing")
	}
	if !d.Editor.Undo() {
		t.Fatal("undo text")
	}
	v = d.ListView(nil, prefs, nil)
	if !d.StepListStyle(true) || v.Style(0) != "ordered-dot" {
		t.Fatal("style undo after typing")
	}
	d.Editor.SetMarkedText("拼", Range{})
	if err := d.ChooseList(v, 0, "chinese", false, false); err == nil {
		t.Fatal("IME mutation accepted")
	}
	d.Editor.CancelComposition()
}

func TestListStyleOnlyNewListsTakeDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outline.md")
	if err := os.WriteFile(path, []byte("1. existing"), 0600); err != nil {
		t.Fatal(err)
	}
	s := New()
	d, err := s.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	prefs := DefaultPreferences()
	prefs.OrderedListStyle = "chinese"
	store := &PreferencesStore{Path: filepath.Join(t.TempDir(), "local", "preferences.json")}
	v := d.ListView(store, prefs, nil)
	if v.Style(0) != "ordered-dot" {
		t.Fatal("new default changed a pre-existing document")
	}
	at := len(d.Text())
	if err := d.EditRange(at, at, "\n\nnote\n\n1. new"); err != nil {
		t.Fatal(err)
	}
	v = d.ListView(store, prefs, nil)
	if v.Style(1) != "chinese" || v.Style(0) != "ordered-dot" {
		t.Fatalf("per-group apply: %+v", v.Choices)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	other, err := New().Open(path)
	if err != nil {
		t.Fatal(err)
	}
	v = other.ListView(store, DefaultPreferences(), nil)
	if v.Style(0) != "ordered-dot" || v.Style(1) != "chinese" {
		t.Fatal("did not persist new default on save")
	}
}

func TestListStyleRestartsAfterUndoAndReferenceEdits(t *testing.T) {
	d := New().Current()
	d.Replace("8. A\n9. B\n\n说明\n\n1. C\n   1. detail\n2. D\n\n再说明\n\n1. E")
	v := d.ListView(nil, DefaultPreferences(), nil)
	if err := d.ChooseList(v, 1, "", true, false); err != nil {
		t.Fatal(err)
	}
	if err := d.ChooseList(v, 2, "", true, false); err != nil {
		t.Fatal(err)
	}
	original := d.Text()
	if !strings.Contains(original, "10. C\n    1. detail\n11. D") || !strings.Contains(original, "12. E") {
		t.Fatalf("bad chain %q", original)
	}
	at := strings.Index(original, "\n\n")
	if err := d.ApplyPatches([]Patch{{Start: at, End: at, Text: "\n10. extra"}}, Range{}, Range{}); err != nil {
		t.Fatal(err)
	}
	after := d.Text()
	if !strings.Contains(after, "11. C\n    1. detail\n12. D") || !strings.Contains(after, "13. E") {
		t.Fatalf("unlinked chain: %q", after)
	}
	v = d.ListView(nil, DefaultPreferences(), nil)
	if !v.Linked(1) || !v.Linked(2) {
		t.Fatal("cascade broke links")
	}
	if !d.Editor.Undo() || d.Text() != original {
		t.Fatalf("failed to undo in one transaction: %q", d.Text())
	}
	v = d.ListView(nil, DefaultPreferences(), nil)
	if !v.Linked(1) || !v.Linked(2) {
		t.Fatal("undo unlinked chain")
	}
	if !d.Editor.Redo() || d.Text() != after {
		t.Fatal("redo")
	}
}

func TestListStyleFirstSaveAndRepeatedHistory(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "记录.md")
	store := &PreferencesStore{Path: filepath.Join(root, "private", "settings.json")}
	s := New()
	d := s.Current()
	const source = "1. 计划\n\n说明文字\n\n1. 执行\n\n- 装备\n"
	d.Replace(source)
	view := d.ListView(store, DefaultPreferences(), nil)
	if err := d.ChooseList(view, 0, "chinese", false, false); err != nil {
		t.Fatal(err)
	}
	if err := d.ChooseList(view, 1, "", true, false); err != nil {
		t.Fatal(err)
	}
	if err := d.ChooseList(view, 2, "diamond", false, false); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 3; n++ {
		if !d.StepListStyle(true) || view.Style(2) != liststyle.Disc {
			t.Fatal("bullet undo")
		}
		if d.StepListStyle(true) || !d.Editor.Undo() || d.Text() != source {
			t.Fatal("connection undo")
		}
		view = d.ListView(store, DefaultPreferences(), nil)
		if !d.StepListStyle(true) || view.Style(0) != liststyle.Decimal {
			t.Fatal("number undo")
		}
		if !d.StepListStyle(false) || view.Style(0) != "chinese" {
			t.Fatal("number redo")
		}
		if d.StepListStyle(false) || !d.Editor.Redo() {
			t.Fatal("connection redo")
		}
		view = d.ListView(store, DefaultPreferences(), nil)
		if !d.StepListStyle(false) || view.Style(2) != "diamond" {
			t.Fatal("bullet redo")
		}
	}
	if err := s.Save(s.Active, path); err != nil {
		t.Fatal(err)
	}
	check := func(path string) {
		t.Helper()
		x, err := New().Open(path)
		if err != nil {
			t.Fatal(err)
		}
		v := x.ListView(store, DefaultPreferences(), nil)
		if x.Dirty() || !v.Linked(1) || v.Style(0) != "chinese" || v.Style(1) != "chinese" || v.Style(2) != "diamond" || x.Text() != strings.Replace(source, "1. 执行", "2. 执行", 1) {
			t.Fatalf("style or source changed: %q %+v", x.Text(), v.Choices)
		}
	}
	check(path)
	copyName := filepath.Join(root, "记录副本.md")
	if err := s.Save(s.Active, copyName); err != nil {
		t.Fatal(err)
	}
	check(copyName)
	for _, p := range []string{"private"} {
		entries, err := os.ReadDir(filepath.Join(root, p))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			raw, err := os.ReadFile(filepath.Join(root, p, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte("记录")) || bytes.Contains(raw, []byte("执行")) || bytes.Contains(raw, []byte(root)) {
				t.Fatal("metadata included private text or path")
			}
		}
	}
}

func TestListStyleDoNotLoseWhenFirstItemDeleted(t *testing.T) {
	d := New().Current()
	d.Replace("1. first\n2. next\n3. last\n")
	v := d.ListView(nil, DefaultPreferences(), nil)
	if err := d.ChooseList(v, 0, "chinese", false, false); err != nil {
		t.Fatal(err)
	}
	if err := d.EditRange(0, len("1. first\n"), ""); err != nil {
		t.Fatal(err)
	}
	v = d.ListView(nil, DefaultPreferences(), nil)
	if v.Style(0) != "chinese" {
		t.Fatal("lost group style after deleting the first of three items")
	}
}

func TestListStyleNoCrossFileAfterReplacingAll(t *testing.T) {
	d := New().Current()
	d.Replace("1. old topic\n\nKeep\n\n1. first")
	v := d.ListView(nil, DefaultPreferences(), nil)
	if err := d.ChooseList(v, 0, "chinese", false, false); err != nil {
		t.Fatal(err)
	}
	d.Replace("1. unrelated draft\n\nNew\n\n1. second")
	v = d.ListView(nil, DefaultPreferences(), nil)
	if v.Style(0) == "chinese" {
		t.Fatal("a replacement draft inherited the removed list's format")
	}
}

func TestListStylePrependingNewGroupPreservesOldOwner(t *testing.T) {
	for _, prefix := range []string{"1. 新组\n\n说明\n\n", "1. 旧组\n\n说明\n\n"} {
		for _, usePatch := range []bool{false, true} {
			d := New().Current()
			d.Replace("1. 旧组")
			v := d.ListView(nil, DefaultPreferences(), nil)
			if err := d.ChooseList(v, 0, "chinese", false, false); err != nil {
				t.Fatal(err)
			}
			var err error
			if usePatch {
				err = d.ApplyPatches([]Patch{{Start: 0, End: 0, Text: prefix}}, Range{}, Range{})
			} else {
				err = d.EditRange(0, 0, prefix)
			}
			if err != nil {
				t.Fatal(err)
			}
			v = d.ListView(nil, DefaultPreferences(), nil)
			if v.Style(0) != "ordered-dot" || v.Style(1) != "chinese" {
				t.Fatalf("prepended %q, misplaced styles %+v", prefix, v.Choices)
			}
			if !d.Editor.Undo() {
				t.Fatal("undo")
			}
			v = d.ListView(nil, DefaultPreferences(), nil)
			if v.Style(0) != "chinese" {
				t.Fatal("undo lost original group style")
			}
			if !d.Editor.Redo() {
				t.Fatal("redo")
			}
			v = d.ListView(nil, DefaultPreferences(), nil)
			if v.Style(1) != "chinese" {
				t.Fatal("redo lost original group style")
			}
		}
	}
}

func TestListStyleRedoBranchDiscardedWhenTyping(t *testing.T) {
	d := New().Current()
	d.Replace("1. A")
	v := d.ListView(nil, DefaultPreferences(), nil)
	if err := d.ChooseList(v, 0, "chinese", false, false); err != nil {
		t.Fatal(err)
	}
	if !d.StepListStyle(true) {
		t.Fatal("undo style")
	}
	if err := d.EditRange(4, 4, "B"); err != nil {
		t.Fatal(err)
	}
	if !d.Editor.Undo() {
		t.Fatal("undo typing")
	}
	if d.StepListStyle(false) {
		t.Fatal("discarded style intercepted redo")
	}
	if !d.Editor.Redo() || d.Text() != "1. AB" {
		t.Fatal("typing redo missing")
	}
}

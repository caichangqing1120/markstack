package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func csvFixture(t *testing.T, state *model, name, raw string) *session.Document {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := state.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Labs.CSVGrid = true
	return doc
}

func TestCSVGridKeepsDirtySourceCloseRecoveryAndUndo(t *testing.T) {
	state := newModel()
	state.session.Current().Replace("# Markdown draft")
	doc := csvFixture(t, state, "test.csv", "\ufeffname,val\r\none,1\r\n")
	before := doc.Text()
	draft := strings.Replace(before, "one", "two", 1)
	doc.Replace(draft)
	if !state.openCSVFileAsMarkdownTable(doc.Path) {
		t.Fatal(state.message)
	}
	if !doc.Dirty() || doc.Kind != workspace.PlainKind || doc.Text() != draft || doc.SavedText() != before {
		t.Fatalf("grid changed source/saved baseline: %q / %q dirty=%v", doc.Text(), doc.SavedText(), doc.Dirty())
	}
	if state.session.RequestClose(state.session.Active) {
		t.Fatal("closed unsaved grid without confirmation")
	}
	if _, err := state.session.Resolve(session.Cancel, ""); err != nil {
		t.Fatal(err)
	}
	store := session.RecoveryStore{Path: filepath.Join(t.TempDir(), "MarkStack", "recovery.json")}
	if err := store.Save(state.session.RecoverySnapshot()); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	restarted := session.New()
	if err := restarted.RestoreRecovery(snapshot); err != nil {
		t.Fatal(err)
	}
	if len(restarted.Tabs) != 2 || restarted.Tabs[0].Text() != "# Markdown draft" || restarted.Tabs[1].Text() != draft || !restarted.Tabs[1].Dirty() {
		t.Fatalf("recovered tabs: %+v", restarted.Tabs)
	}
	if !state.switchCSVTableBackToRaw() {
		t.Fatal(state.message)
	}
	doc.Editor.Undo()
	if doc.Text() != before || doc.Dirty() {
		t.Fatalf("undo after view switch = %q", doc.Text())
	}
}

func TestCSVGridSavesKeepDiskBaselineAndExternalEdits(t *testing.T) {
	state, now := autoSaveTestModel(t)
	doc := csvFixture(t, state, "test.tsv", "\ufeffname\tval\r\none\t1\r\n")
	if !state.openCSVFileAsMarkdownTable(doc.Path) {
		t.Fatal(state.message)
	}
	assertDisk := func(want string) {
		t.Helper()
		b, err := os.ReadFile(doc.Path)
		if err != nil || string(b) != want {
			t.Fatalf("on disk %q, want %q, err=%v", b, want, err)
		}
	}
	raw := func(v string) string { return "name\tval\r\none\t" + v + "\r\n" }
	doc.Replace(raw("2"))
	state.scheduleAutoSave()
	advanceAutoSave(state, now)
	assertDisk("\ufeff" + raw("2"))
	doc.Replace(raw("3"))
	state.saveActive(false)
	assertDisk("\ufeff" + raw("3"))
	if doc.Dirty() || doc.VerifyDisk() != nil {
		t.Fatal("manual save left stale baseline")
	}
	doc.Replace(raw("4"))
	if state.session.RequestQuit() {
		t.Fatal("missing quit confirmation")
	}
	if _, err := state.session.Resolve(session.Save, ""); err != nil {
		t.Fatal(err)
	}
	assertDisk("\ufeff" + raw("4"))
	doc.Replace(raw("5"))
	if err := os.WriteFile(doc.Path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	state.saveActive(false)
	assertDisk("external")
	if !doc.Dirty() || state.message == "" {
		t.Fatal("lost conflict or unsaved grid")
	}
}

func TestCSVGridCellEditPreservesLiteralFieldsAndUndo(t *testing.T) {
	state := newModel()
	const original = " name ,description\r\n\"first\",\"  row1\r\nrow2  \"\r\n,\r\n\r\nlast,\"---\""
	doc := csvFixture(t, state, "test.csv", "\ufeff"+original)
	if !state.openCSVFileAsMarkdownTable(doc.Path) {
		t.Fatal(state.message)
	}
	activateTableCell(state, 3)
	if state.table.input == nil || state.table.input.String() != "  row1\nrow2  " {
		t.Fatalf("multiline field lost: %+v", state.table.cell)
	}
	state.table.input.SetSelection(text.Range{End: state.table.input.RuneCount()})
	_, err := state.onTableCellTextEvent(app.TextEvent{Kind: app.TextInsert, Text: " next, \"cell\" "})
	if err != nil {
		t.Fatal(err)
	}
	syncTableCell(state, doc)
	want := strings.Replace(original, "\"  row1\r\nrow2  \"", "\" next, \"\"cell\"\" \"", 1)
	if doc.Text() != want {
		t.Fatalf("cell edit = %q, want %q", doc.Text(), want)
	}
	state.saveActive(false)
	raw, err := os.ReadFile(doc.Path)
	if err != nil || string(raw) != "\ufeff"+want {
		t.Fatalf("disk = %q, err=%v", raw, err)
	}
	_, err = state.onTableCellTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
	if err != nil || doc.Text() != original {
		t.Fatalf("grid undo = %q err=%v", doc.Text(), err)
	}
}

func TestCSVGridSummaryUpdatesWithoutCountingItself(t *testing.T) {
	state := newModel()
	doc := csvFixture(t, state, "prices.csv", "item,val\n\"b\",2\nsum,4")
	if !state.openCSVFileAsMarkdownTable(doc.Path) {
		t.Fatal(state.message)
	}
	activateTableCell(state, 3)
	grid, _ := state.csvGridFor(doc)
	applyCSVAction(state, doc, grid, markdownedit.TableAppendSumRow, 1)
	if want := "item,val\n\"b\",2\nsum,4\n合计,6"; doc.Text() != want {
		t.Fatalf("sum = %q want %q", doc.Text(), want)
	}
	grid, _ = state.csvGridFor(doc)
	applyCSVAction(state, doc, grid, markdownedit.TableAppendAvgRow, 1)
	if want := "item,val\n\"b\",2\nsum,4\n平均,3"; doc.Text() != want {
		t.Fatalf("avg = %q want %q", doc.Text(), want)
	}
	grid, _ = state.csvGridFor(doc)
	applyCSVAction(state, doc, grid, markdownedit.ColumnSortDesc, 1)
	if want := "item,val\nsum,4\n\"b\",2\n平均,3"; doc.Text() != want {
		t.Fatalf("sort = %q want %q", doc.Text(), want)
	}
}

func TestCSVGridUnsupportedSourceRemainsRaw(t *testing.T) {
	for _, raw := range []string{"head,val\na,\"unclosed", "head,val\nfoo,bar\r", "head,val\r\na,2\n"} {
		state := newModel()
		doc := csvFixture(t, state, "test.csv", raw)
		if state.openCSVFileAsMarkdownTable(doc.Path) || doc.Text() != raw || doc.Dirty() || state.message == "" || state.mode != editMode {
			t.Errorf("source=%q grid mode=%v message=%q", raw, state.mode, state.message)
		}
	}
}

func TestCSVGridNativeCellNavigationContextAndComposition(t *testing.T) {
	state, driver := testDriver(t)
	doc := csvFixture(t, state, "test.csv", "name,value\na,1\nb,3\n")
	state.resetDocumentView()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, csvOpenTableViewBtnID)
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if !state.table.active || state.table.column != 1 || state.table.row != 1 {
		t.Fatalf("Tab selected (%d,%d)", state.table.row, state.table.column)
	}
	openTableContext(t, driver)
	trigger := tableContextItem(t, driver, state.local("表格操作", "Table operations"))
	if trigger.Disabled || !trigger.Expandable {
		t.Fatal("CSV table context menu disabled")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	before := doc.Text()
	if _, err := state.onTableCellTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "pin", MarkedSelection: app.TextRange{End: 3}}); err != nil {
		t.Fatal(err)
	}
	state.saveActive(false)
	if !state.documentComposing(doc) || doc.Text() != before || state.switchCSVTableBackToRaw() || doc.Dirty() {
		t.Fatalf("preedit reached document or view changed: %q", doc.Text())
	}
	if _, err := state.onTableCellTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
		t.Fatal(err)
	}
	if doc.Text() != before || doc.Dirty() {
		t.Fatal("cancel wrote a source edit")
	}
	if _, err := state.onTableCellTextEvent(app.TextEvent{Kind: app.TextInsert, Text: "字"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Text(), "字") || strings.Contains(doc.Text(), "pin") {
		t.Fatalf("commit = %q", doc.Text())
	}
}

func TestCSVGridLabToggleKeepsCommittedDataAndPendingIME(t *testing.T) {
	state, _ := testDriver(t)
	doc := csvFixture(t, state, "test.csv", "a,b\nx,y")
	if !state.openCSVFileAsMarkdownTable(doc.Path) {
		t.Fatal(state.message)
	}
	activateTableCell(state, 3)
	if _, err := state.onTableCellTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "pin"}); err != nil {
		t.Fatal(err)
	}
	off := state.preferences
	off.Labs.CSVGrid = false
	if err := state.applyPreferences(off); err == nil || !state.table.tableComposing() {
		t.Fatal("disabled CSV grid with pending IME")
	}
	if _, err := state.onTableCellTextEvent(app.TextEvent{Kind: app.TextInsert, Text: "字"}); err != nil {
		t.Fatal(err)
	}
	if err := state.applyPreferences(off); err != nil {
		t.Fatal(err)
	}
	if state.mode != editMode || len(state.cards.csvGridTabs) != 0 || !strings.Contains(doc.Text(), "字") || strings.Contains(doc.Text(), "pin") {
		t.Fatalf("disabled state mode=%v bindings=%d source=%q", state.mode, len(state.cards.csvGridTabs), doc.Text())
	}
}

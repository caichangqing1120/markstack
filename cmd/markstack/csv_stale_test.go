package main

import (
	"testing"

	"markstack/internal/markdownedit"
)

func TestCSVActionRefusesAnOutdatedSource(t *testing.T) {
	s := newModel()
	defer s.shutdownBackground()
	d := csvFixture(t, s, "fresh.csv", "key,amount\nold,1\n")
	if !s.openCSVFileAsMarkdownTable(d.Path) {
		t.Fatal(s.message)
	}
	activateTableCell(s, 2)
	grid, ok := s.csvGridFor(d)
	if !ok {
		t.Fatal("no grid")
	}
	at := len("key,amount\n")
	if err := d.EditRange(at, at+3, "new"); err != nil {
		t.Fatal(err)
	}
	before := d.Text()
	applyCSVAction(s, d, grid, markdownedit.RowDuplicate, 0)
	if d.Text() != before {
		t.Fatalf("stale command replaced %q with %q", before, d.Text())
	}
}

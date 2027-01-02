package main

import (
	"errors"
	"path/filepath"
	"strings"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	csvOpenTableViewBtnID = controlTree.ID(page, "csv-open-table-view")
	csvSwitchRawBtnID     = controlTree.ID(page, "csv-switch-raw-view")
)

type csvGridBinding struct {
	path string
	grid *markdownedit.CSVGrid
}

func isTabularDataFile(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".csv", ".tsv":
		return true
	default:
		return false
	}
}

func (state *model) csvBinding(doc *session.Document) (csvGridBinding, bool) {
	if doc == nil || doc.ReadOnly() || doc.Kind != workspace.PlainKind || !state.labEnabled(labCSVGrid) {
		return csvGridBinding{}, false
	}
	binding, ok := state.cards.csvGridTabs[doc.ID]
	return binding, ok && binding.path == doc.Path
}

func (state *model) csvGridFor(doc *session.Document) (*markdownedit.CSVGrid, bool) {
	binding, ok := state.csvBinding(doc)
	if !ok {
		return nil, false
	}
	if binding.grid.Source != doc.Text() {
		grid, err := binding.grid.Reparse(doc.Text())
		if err != nil {
			delete(state.cards.csvGridTabs, doc.ID)
			state.mode = editMode
			state.table = tableEditor{}
			state.message = state.local("已切回 CSV 原文：", "Showing raw CSV: ") + err.Error()
			return nil, false
		}
		binding.grid = grid
		state.cards.csvGridTabs[doc.ID] = binding
	}
	return binding.grid, true
}

func (state *model) openCSVFileAsMarkdownTable(path string) bool {
	if !state.labEnabled(labCSVGrid) || !isTabularDataFile(path) || !state.prepareDocumentNavigation() {
		return false
	}
	doc, err := state.session.Open(path)
	if err != nil {
		state.message = err.Error()
		return false
	}
	if doc.ReadOnly() {
		state.resetDocumentView()
		state.message = largeFilePreviewLabel(state.local)
		return false
	}
	comma := byte(',')
	if strings.EqualFold(filepath.Ext(path), ".tsv") {
		comma = '\t'
	}
	grid, err := markdownedit.ParseCSVGrid(doc.Text(), comma)
	if err != nil {
		state.resetDocumentView()
		state.message = state.local("保留 CSV 原文：", "Showing raw CSV: ") + err.Error()
		return false
	}
	if state.cards.csvGridTabs == nil {
		state.cards.csvGridTabs = make(map[int]csvGridBinding)
	}
	state.cards.csvGridTabs[doc.ID] = csvGridBinding{path: doc.Path, grid: grid}
	state.resetDocumentView()
	state.mode = renderedMode
	state.message = state.local("已切换至 CSV 表格视图：", "Showing CSV grid: ") + doc.Title
	state.invalidator.Invalidate()
	return true
}

func (state *model) switchCSVTableBackToRaw() bool {
	cur := state.session.Current()
	if _, ok := state.csvBinding(cur); !ok || !state.prepareDocumentNavigation() {
		return false
	}
	delete(state.cards.csvGridTabs, cur.ID)
	state.resetDocumentView()
	state.mode = editMode
	state.invalidator.Invalidate()
	return true
}

func (state *model) importCSVFromPicker() {
	if !state.labEnabled(labCSVGrid) {
		return
	}
	paths, err := vivaapp.OpenFiles(vivaapp.OpenFileOptions{InitialDirectory: state.session.PickerDirectory(), Title: state.local("选择 CSV / TSV 表格文件", "Choose CSV / TSV file")})
	if errors.Is(err, vivaapp.ErrCanceled) || len(paths) == 0 {
		return
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	state.openCSVFileAsMarkdownTable(paths[0])
}

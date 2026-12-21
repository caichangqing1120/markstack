package main

import (
	"encoding/csv"
	"errors"
	"io"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/markdown"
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
	grid *csvGrid
}

func isTabularDataFile(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".csv", ".tsv":
		return true
	default:
		return false
	}
}

// The grid stores byte ranges into the session document. Its parsed values are
// display-only; saving, recovery and Undo always operate on that document.
type csvGrid struct {
	source  string
	comma   byte
	columns int
	rows    [][]markdownedit.Cell
	align   []markdown.Align
	summary string // Last summary generated in this view; a user record named "total" remains data.
}

func parseCSVGrid(source string, comma byte) (*csvGrid, error) {
	grid := &csvGrid{source: source, comma: comma}
	if len(source) > 8<<20 {
		return nil, errors.New("CSV/TSV 超出网格显示范围 / File too large for grid view")
	}
	plainNewlines := strings.ReplaceAll(source, "\r\n", "")
	if strings.ContainsRune(plainNewlines, '\r') || len(plainNewlines) != len(source) && strings.ContainsRune(plainNewlines, '\n') {
		return nil, errors.New("换行符不一致，请在原文中编辑 / Use raw text to preserve mixed or standalone CR line endings")
	}
	lines := []int{0}
	for i := 0; i < len(source); i++ {
		if source[i] == '\n' {
			lines = append(lines, i+1)
		}
	}
	reader := csv.NewReader(strings.NewReader(source))
	reader.Comma = rune(comma)
	reader.FieldsPerRecord = -1
	pos := 0
	addRow := func(cells []markdownedit.Cell) error {
		grid.columns = max(grid.columns, len(cells))
		if grid.columns > 100000/(len(grid.rows)+1) {
			return errors.New("CSV/TSV 单元格过多，请使用原文 / Too many cells for grid view")
		}
		grid.rows = append(grid.rows, cells)
		return nil
	}
	for {
		values, err := reader.Read()
		if err != nil && err != io.EOF {
			return nil, err
		}
		start := len(source)
		if err != io.EOF {
			line, col := reader.FieldPos(0)
			start = lines[line-1] + col - 1
		}
		// encoding/csv skips physical empty records. Keep them and their byte ranges.
		for pos < start {
			end := strings.IndexByte(source[pos:start], '\n')
			if end < 0 {
				return nil, errors.New("CSV/TSV 无法映射原文 / Cannot map record to source")
			}
			if err := addRow([]markdownedit.Cell{{Start: pos, End: pos, Editable: true, Row: len(grid.rows)}}); err != nil {
				return nil, err
			}
			pos += end + 1
		}
		if err == io.EOF {
			break
		}
		pos = int(reader.InputOffset())
		end := pos
		if strings.HasSuffix(source[:end], "\n") {
			end--
			if end > start && source[end-1] == '\r' {
				end--
			}
		}
		cells := make([]markdownedit.Cell, len(values))
		for i := len(values) - 1; i >= 0; i-- {
			line, col := reader.FieldPos(i)
			fieldStart := lines[line-1] + col - 1
			cells[i] = markdownedit.Cell{Start: fieldStart, End: end, Visible: values[i], Row: len(grid.rows), Column: i, Editable: true}
			end = fieldStart - 1
		}
		if err := addRow(cells); err != nil {
			return nil, err
		}
	}
	if len(grid.rows) == 0 {
		return nil, errors.New("CSV/TSV 没有记录 / No records for grid view")
	}
	return grid, nil
}

func (state *model) csvBinding(doc *session.Document) (csvGridBinding, bool) {
	if doc == nil || doc.ReadOnly() || doc.Kind != workspace.PlainKind || !state.labEnabled(labCSVGrid) {
		return csvGridBinding{}, false
	}
	binding, ok := state.cards.csvGridTabs[doc.ID]
	return binding, ok && binding.path == doc.Path
}

func (state *model) csvGridFor(doc *session.Document) (*csvGrid, bool) {
	binding, ok := state.csvBinding(doc)
	if !ok {
		return nil, false
	}
	if binding.grid.source != doc.Text() {
		grid, err := parseCSVGrid(doc.Text(), binding.grid.comma)
		if err != nil {
			delete(state.cards.csvGridTabs, doc.ID)
			state.mode = editMode
			state.table = tableEditor{}
			state.message = state.local("已切回 CSV 原文：", "Showing raw CSV: ") + err.Error()
			return nil, false
		}
		grid.align = binding.grid.align
		grid.summary = binding.grid.summary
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
	grid, err := parseCSVGrid(doc.Text(), comma)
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
	paths, err := vivaapp.OpenFiles(vivaapp.OpenFileOptions{Title: state.local("选择 CSV / TSV 表格文件", "Choose CSV / TSV file")})
	if errors.Is(err, vivaapp.ErrCanceled) || len(paths) == 0 {
		return
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	state.openCSVFileAsMarkdownTable(paths[0])
}

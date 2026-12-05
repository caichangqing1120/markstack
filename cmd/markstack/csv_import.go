package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
)

var csvOpenTableViewBtnID = controlTree.ID(page, "csv-open-table-view")

func isTabularDataFile(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".csv", ".tsv":
		return true
	default:
		return false
	}
}

func convertTabularBytesToMarkdown(raw []byte, comma rune, headingTitle string) (string, error) {
	clean := bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if bytes.IndexByte(clean, 0) >= 0 || !utf8.Valid(clean) {
		return "", errors.New("CSV/TSV 文件不是有效的 UTF-8 文本")
	}
	r := csv.NewReader(bytes.NewReader(clean))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return "", err
	}
	var nonEmpty [][]string
	maxCols := 0
	for _, rec := range records {
		hasContent := false
		for _, cell := range rec {
			if strings.TrimSpace(cell) != "" {
				hasContent = true
				break
			}
		}
		if !hasContent {
			continue
		}
		nonEmpty = append(nonEmpty, rec)
		if len(rec) > maxCols {
			maxCols = len(rec)
		}
	}
	if len(nonEmpty) == 0 || maxCols == 0 {
		return "", errors.New("CSV/TSV 文件不包含有效表格数据")
	}

	escapeCell := func(s string) string {
		s = strings.ReplaceAll(s, "\r\n", " ")
		s = strings.ReplaceAll(s, "\n", " ")
		s = strings.ReplaceAll(s, "\r", " ")
		s = strings.ReplaceAll(s, "|", `\|`)
		return strings.TrimSpace(s)
	}

	var b strings.Builder
	if strings.TrimSpace(headingTitle) != "" {
		b.WriteString("# ")
		b.WriteString(strings.TrimSpace(headingTitle))
		b.WriteString("\n\n")
	}
	writeRow := func(rec []string) {
		b.WriteByte('|')
		for c := 0; c < maxCols; c++ {
			val := ""
			if c < len(rec) {
				val = escapeCell(rec[c])
			}
			b.WriteByte(' ')
			b.WriteString(val)
			b.WriteString(" |")
		}
		b.WriteByte('\n')
	}

	writeRow(nonEmpty[0])
	b.WriteByte('|')
	for c := 0; c < maxCols; c++ {
		b.WriteString(" --- |")
	}
	b.WriteByte('\n')
	for _, rec := range nonEmpty[1:] {
		writeRow(rec)
	}
	return b.String(), nil
}

func (state *model) openCSVFileAsMarkdownTable(path string) bool {
	if !state.prepareDocumentNavigation() {
		return false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		state.message = err.Error()
		return false
	}
	if len(raw) > 8<<20 {
		state.message = state.local("CSV 文件过大，无法直接转为 Markdown 表格", "CSV file is too large to convert into a Markdown table")
		return false
	}
	comma := ','
	if strings.EqualFold(filepath.Ext(path), ".tsv") {
		comma = '\t'
	}
	baseName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	mdTable, err := convertTabularBytesToMarkdown(raw, comma, baseName)
	if err != nil {
		state.message = err.Error()
		return false
	}
	doc := state.session.NewDocument()
	doc.Title = baseName + ".md"
	doc.Replace(mdTable)
	state.mode = renderedMode
	state.resetDocumentView()
	msg := state.local("已将表格数据导入为 Markdown 表格：", "Imported tabular file as Markdown table: ") + filepath.Base(path)
	state.message = msg
	state.showToast(msg, msg)
	state.invalidator.Invalidate()
	return true
}

func (state *model) importCSVFromPicker() {
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: state.local("选择 CSV / TSV 表格文件", "Choose CSV / TSV file")})
	if errors.Is(err, app.ErrCanceled) || len(paths) == 0 {
		return
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	state.openCSVFileAsMarkdownTable(paths[0])
}

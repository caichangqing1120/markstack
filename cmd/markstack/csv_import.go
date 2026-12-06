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

	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	csvOpenTableViewBtnID = controlTree.ID(page, "csv-open-table-view")
	csvSwitchRawBtnID     = controlTree.ID(page, "csv-switch-raw-view")
)

type csvGridBinding struct {
	path    string
	comma   rune
	hasBOM  bool
	newline string
}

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

// serializeMarkdownTableToCSV converts an edited GFM pipe table back to RFC-4180 CSV/TSV bytes,
// preserving UTF-8 BOM and CRLF/LF line endings for lossless bidirectional editing.
func serializeMarkdownTableToCSV(mdText string, comma rune, newline string, hasBOM bool) ([]byte, error) {
	lines := strings.Split(strings.ReplaceAll(mdText, "\r\n", "\n"), "\n")
	var tableRows [][]string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") || !strings.HasSuffix(trimmed, "|") {
			continue
		}
		cells := splitMarkdownPipeRow(trimmed)
		if isMarkdownDelimiterRow(cells) {
			continue
		}
		tableRows = append(tableRows, cells)
	}
	if len(tableRows) == 0 {
		return nil, errors.New("当前文档未包含有效的 Markdown 表格行，无法序列化为 CSV")
	}
	var buf bytes.Buffer
	if hasBOM {
		buf.Write([]byte("\xef\xbb\xbf"))
	}
	w := csv.NewWriter(&buf)
	w.Comma = comma
	w.UseCRLF = newline == "\r\n"
	for _, row := range tableRows {
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func splitMarkdownPipeRow(trimmed string) []string {
	inner := trimmed[1 : len(trimmed)-1]
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) && inner[i+1] == '|' {
			cur.WriteByte('|')
			i++
			continue
		}
		if inner[i] == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(inner[i])
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

func isMarkdownDelimiterRow(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		clean := strings.Trim(c, " :-")
		if clean != "" || !strings.ContainsRune(c, '-') {
			return false
		}
	}
	return true
}

// openCSVFileAsMarkdownTable converts the active .csv/.tsv tab in-place (preserving its disk path
// for direct Cmd+S writeback) or opens path into a bound bidirectional CSV table tab.
func (state *model) openCSVFileAsMarkdownTable(path string) bool {
	if !state.labEnabled(labCSVGrid) {
		return false
	}
	if !state.prepareDocumentNavigation() {
		return false
	}
	var targetDoc *session.Document
	var rawBytes []byte
	hasBOM := false
	newline := "\n"

	if cur := state.session.Current(); cur != nil && cur.Path != "" && evalPathClean(cur.Path) == evalPathClean(path) {
		targetDoc = cur
		rawBytes = []byte(cur.Text())
		hasBOM = cur.HasBOM()
		newline = cur.Newline()
	} else {
		var err error
		rawBytes, err = os.ReadFile(path)
		if err != nil {
			state.message = err.Error()
			return false
		}
		if len(rawBytes) > 8<<20 {
			state.message = state.local("CSV 文件过大，无法直接转为表格视图", "CSV file is too large for table view")
			return false
		}
		hasBOM = bytes.HasPrefix(rawBytes, []byte("\xef\xbb\xbf"))
		if bytes.Contains(rawBytes, []byte("\r\n")) {
			newline = "\r\n"
		}
		if _, openErr := state.session.Open(path); openErr == nil {
			targetDoc = state.session.Current()
		}
	}
	if targetDoc == nil {
		return false
	}
	comma := ','
	if strings.EqualFold(filepath.Ext(path), ".tsv") {
		comma = '\t'
	}
	mdTable, err := convertTabularBytesToMarkdown(rawBytes, comma, "")
	if err != nil {
		state.message = err.Error()
		return false
	}
	if newline == "\r\n" {
		mdTable = strings.ReplaceAll(strings.ReplaceAll(mdTable, "\r\n", "\n"), "\n", "\r\n")
	}
	if state.cards.csvGridTabs == nil {
		state.cards.csvGridTabs = make(map[int]csvGridBinding)
	}
	state.cards.csvGridTabs[targetDoc.ID] = csvGridBinding{
		path:    path,
		comma:   comma,
		hasBOM:  hasBOM,
		newline: newline,
	}
	targetDoc.Kind = workspace.MarkdownKind
	targetDoc.ResetCleanContent(filepath.Base(path), mdTable)
	state.mode = renderedMode
	state.resetDocumentView()
	msg := state.local("已切换至 CSV 原位表格视图（保存将直接写回原文件）：", "Switched to in-place CSV table view: ") + filepath.Base(path)
	state.message = msg
	state.showToast(msg, msg)
	state.invalidator.Invalidate()
	return true
}

func (state *model) switchCSVTableBackToRaw() bool {
	cur := state.session.Current()
	if cur == nil || state.cards.csvGridTabs == nil {
		return false
	}
	binding, ok := state.cards.csvGridTabs[cur.ID]
	if !ok {
		return false
	}
	if !state.flushCardDraft() {
		return false
	}
	wasDirty := cur.Dirty()
	csvBytes, err := serializeMarkdownTableToCSV(cur.Text(), binding.comma, binding.newline, false)
	if err != nil {
		state.message = err.Error()
		return false
	}
	delete(state.cards.csvGridTabs, cur.ID)
	cur.Kind = workspace.PlainKind
	state.mode = editMode
	if wasDirty {
		cur.Replace(string(csvBytes))
	} else {
		cur.ResetCleanContent(filepath.Base(binding.path), string(csvBytes))
	}
	state.resetDocumentView()
	state.invalidator.Invalidate()
	return true
}

func (state *model) saveBoundCSVGridDocument(doc *session.Document) (bool, error) {
	if doc == nil || state.cards.csvGridTabs == nil {
		return false, nil
	}
	binding, ok := state.cards.csvGridTabs[doc.ID]
	if !ok || binding.path == "" {
		return false, nil
	}
	csvBytes, err := serializeMarkdownTableToCSV(doc.Text(), binding.comma, binding.newline, binding.hasBOM)
	if err != nil {
		return true, err
	}
	if err := writeCSVAtomically(binding.path, csvBytes); err != nil {
		return true, err
	}
	doc.ResetCleanContent(doc.Title, doc.Text())
	state.syncDiskWatch()
	return true, nil
}

func writeCSVAtomically(path string, data []byte) error {
	perm := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	tmp := path + ".markstack-csv.tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (state *model) importCSVFromPicker() {
	if !state.labEnabled(labCSVGrid) {
		return
	}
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

package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

var statusUTF8CopyID = controlTree.ID(page, "status-utf8-copy")

const documentEncodingControlsHeight = float32(113)

func documentEncodingLabel(document *session.Document) string {
	label := document.Encoding().String()
	if document.HasBOM() {
		label += " BOM"
	}
	return label
}

func (chrome *chromePopoverState) noteEncodingSaveFailure(document *session.Document, err error) {
	if errors.Is(err, workspace.ErrUnrepresentableEncoding) || errors.Is(err, workspace.ErrSourceProvenance) {
		chrome.view.EncodingFailureID = document.ID
	}
}

func (state *model) openDocumentEncoding() {
	if state.session.Current() == nil {
		return
	}
	dismissOtherPopoversForFileContext(state)
	state.tree.dismissMenu()
	state.chrome.statsOpen = true
}

func (state *model) reopenDocumentEncoding(kind workspace.TextEncoding) {
	if !state.flushCardDraft() {
		return
	}
	if err := state.session.ReopenEncoding(state.session.Active, kind); err != nil {
		state.message = err.Error()
		return
	}
	state.persistence.sessionWriter.markDirty()
	state.chrome.view.EncodingFailureID = 0
	state.resetDocumentView()
	state.message = state.local("已按所选编码重新打开，原文件未修改", "Reopened with the selected encoding; the original file is unchanged")
}

func (state *model) convertDocumentLineEndings(newline string) error {
	document := state.session.Current()
	if document == nil {
		return nil
	}
	if state.documentComposing(document) {
		state.message = session.ErrCompositionPending.Error()
		return session.ErrCompositionPending
	}
	if !state.flushCardDraft() {
		state.message = state.local("当前卡片尚未写回原文，请先完成或取消编辑", "Finish or cancel the current card edit before changing source")
		return errors.New(state.message)
	}
	changed, err := document.ConvertLineEndings(newline)
	if changed {
		state.rich, state.table, state.codeBlock = renderedEditor{}, tableEditor{}, codeBlockEditor{}
		state.selection, state.html = renderedSelection{}, richHTMLView{}
	}
	if err != nil {
		state.message = err.Error()
		if errors.Is(err, text.ErrUndoBudget) {
			state.message = state.local("这次转换会超出撤销容量，原文未修改", "This conversion would exceed the Undo budget; the source is unchanged")
		}
		return err
	}
	if changed {
		state.message = state.local("换行符已转换，可撤销；保存后才会修改磁盘文件", "Line endings converted; Undo is available. Save to update the file on disk")
	}
	state.invalidator.Invalidate()
	return nil
}

func (state *model) saveUTF8CopyWithPicker(picker func(vivaapp.SaveFileOptions) (string, error)) {
	document := state.session.Current()
	if document == nil || document.ReadOnly() {
		return
	}
	if state.documentComposing(document) {
		state.message = session.ErrCompositionPending.Error()
		return
	}
	if !state.flushCardDraft() {
		return
	}
	extension := saveExtension(document)
	name := strings.TrimSuffix(document.Title, filepath.Ext(document.Title)) + "-utf8." + extension
	path, err := picker(vivaapp.SaveFileOptions{Title: state.local("另存 UTF-8 副本", "Save UTF-8 Copy"), SuggestedName: name, DefaultExtension: extension})
	if errors.Is(err, vivaapp.ErrCanceled) {
		return
	}
	if err == nil {
		err = state.session.SaveUTF8Copy(state.session.Active, path)
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	state.message = state.local("UTF-8 副本已保存，原文档仍保留当前草稿", "UTF-8 copy saved; the original document keeps its current draft")
}

func (state *model) paintDocumentEncodingControls(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	document := state.session.Current()
	note := state.local("按编码重新打开（不转码）", "Reopen with encoding (no conversion)")
	if document.Encoding() == workspace.EncodingGB18030 && !document.EncodingExplicit() {
		note = state.local("当前为 GB18030 兼容识别", "Detected as GB18030-compatible")
	}
	if document.Dirty() || state.hasCardDraft() {
		note = state.local("保存或撤销修改后可重新打开", "Save or undo changes before reopening")
	}
	canvas.Label(ellipsize(canvas, note, bounds.Width, palette.textSize(10)), ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: 20}, gfx.TextStyle{Size: palette.textSize(10), Color: palette.muted})
	choices := []struct {
		label string
		kind  workspace.TextEncoding
	}{
		{"UTF-8", workspace.EncodingUTF8}, {"UTF-16 LE", workspace.EncodingUTF16LE}, {"UTF-16 BE", workspace.EncodingUTF16BE},
		{"GB18030", workspace.EncodingGB18030}, {"GBK", workspace.EncodingGBK},
	}
	width := (bounds.Width - 8) / 3
	disabled := document.Path == "" || document.Dirty() || state.hasCardDraft() || state.documentComposing(document) || state.session.Pending() != nil
	for index, choice := range choices {
		rect := ui.Rect{X: bounds.X + float32(index%3)*(width+4), Y: bounds.Y + 21 + float32(index/3)*29, Width: width, Height: 25}
		paintStyledButton(canvas, controlTree.ID(page, "reopen-encoding-"+choice.kind.String()), choice.label, note+": "+choice.label, gfx.Icon{}, rect, btnSecondary, document.Encoding() == choice.kind, disabled, palette, func() { state.reopenDocumentEncoding(choice.kind) })
	}
	rect := ui.Rect{X: bounds.X + 2*(width+4), Y: bounds.Y + 50, Width: width, Height: 25}
	paintStyledButton(canvas, controlTree.ID(page, "document-utf8-copy"), state.local("UTF-8 副本", "UTF-8 Copy"), state.local("另存 UTF-8 副本", "Save UTF-8 Copy"), gfx.Icon{}, rect, btnSecondary, false, document.ReadOnly() || state.documentComposing(document), palette, state.saveUTF8Copy)
	canvas.Label(state.local("转换换行", "Convert EOL"), ui.Rect{X: bounds.X, Y: bounds.Y + 80, Width: width, Height: 25}, gfx.TextStyle{Size: palette.textSize(10), Color: palette.muted})
	for index, newline := range []string{"\n", "\r\n"} {
		caption, name := "LF", "lf"
		if newline == "\r\n" {
			caption, name = "CRLF", "crlf"
		}
		rect := ui.Rect{X: bounds.X + float32(index+1)*(width+4), Y: bounds.Y + 80, Width: width, Height: 25}
		paintStyledButton(canvas, controlTree.ID(page, "convert-eol-"+name), caption, state.local("显式转换换行符", "Explicitly convert line endings")+": "+caption, gfx.Icon{}, rect, btnSecondary, document.Newline() == newline, document.ReadOnly() || state.documentComposing(document) || state.session.Pending() != nil, palette, func() { _ = state.convertDocumentLineEndings(newline) })
	}
}

func (state *model) saveUTF8Copy() {
	state.saveUTF8CopyWithPicker(vivaapp.SaveFile)
}

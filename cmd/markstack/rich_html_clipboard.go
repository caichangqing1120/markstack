package main

import (
	"strings"

	"markstack/internal/editing"
	htmlcommand "markstack/internal/richedit/command"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/richedit"
	"markstack/internal/workspace"
)

func (state *model) pasteHTMLClipboardImage() (vivaapp.TextState, error) {
	view := &state.html
	current := state.session.Current()
	if current == nil || view.input == nil {
		return vivaapp.TextState{}, nil
	}
	result := func() (vivaapp.TextState, error) { return vivaapp.TextStateOf(view.input), nil }
	if !view.active || current.ID != view.documentID || current.Text() != view.source || view.crossSelection != nil || view.blockedSelection {
		state.message = state.local("当前 HTML 选区无法安全插入图片；原文未改", "An image cannot be inserted safely in this HTML selection; the source is unchanged")
		return result()
	}
	selection := view.input.Selection()
	if selection.Start != selection.End {
		state.message = state.local("请先将光标定位到单个文字位置再粘贴图片", "Place the caret at a single text position before pasting an image")
		return result()
	}
	if _, composing := view.input.Composition(); composing {
		return result()
	}
	if current.Path == "" {
		state.message = state.local("请先保存富文本文件，再粘贴图片", "Save the rich text file before pasting an image")
		return result()
	}
	if err := current.VerifyDisk(); err != nil {
		state.message = err.Error()
		return result()
	}
	image, err := vivaapp.ClipboardImagePNG()
	if err != nil {
		state.message = err.Error()
		return result()
	}
	if _, err := decodeRichImage(image); err != nil {
		state.message = err.Error()
		return result()
	}
	relative := workspace.PNGAssetPath(image)
	before := current.Text()
	caret := byteOffsetOfRune(view.input.String(), view.input.Caret())
	block := view.parsed.Blocks[view.blockIndex]
	leafIndex, localCaret := htmlLeafAtVisible(block, caret)
	leaf := block.Leaves[leafIndex]
	next, err := richedit.InsertImage([]byte(before), leaf, byteOffsetOfRune(leaf.Visible, localCaret), relative)
	if err != nil || !current.FitsSavedSize(len(next)) {
		state.message = state.local("无法安全插入图片；原文未改", "Could not insert the image safely; the source is unchanged")
		return result()
	}
	if err := current.WriteClipboardImage(image, ".png"); err != nil {
		state.message = err.Error()
		return result()
	}
	if err := current.VerifyDisk(); err != nil {
		state.message = err.Error()
		return result()
	}
	imageTag := `<img src="` + relative + `" alt="">`
	position := leaf.Start + strings.Index(string(next[leaf.Start:]), imageTag)
	gap, e := editing.GapCursor(string(next), position, position+len(imageTag), editing.GapAfterBlock)
	if e == nil {
		e = state.applyHTMLCommand(htmlcommand.Result{Patches: htmlcommand.Diff([]byte(before), next), Sel: gap})
	}
	if e != nil {
		state.message = e.Error()
		return result()
	}
	view.atomicStart, view.atomicEnd = position, position+len(imageTag)
	state.message = ""
	updated := view.nativeTextState()
	updated.Redraw = true
	return updated, nil
}

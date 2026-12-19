package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editorcore"
	"markstack/internal/exportdocx"
	"markstack/internal/exportpdf"
	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	manuscriptBinderScope       = controlTree.ID(page, "manuscript-binder-scope")
	manuscriptBinderBackdropID  = controlTree.ID(page, "manuscript-binder-backdrop")
	manuscriptBinderCloseID     = controlTree.ID(page, "manuscript-binder-close")
	manuscriptBinderTitleID     = controlTree.ID(page, "manuscript-binder-title")
	manuscriptBinderSelectAllID = controlTree.ID(page, "manuscript-binder-select-all")
	manuscriptBinderClearAllID  = controlTree.ID(page, "manuscript-binder-clear-all")
	manuscriptBinderExportPDFID = controlTree.ID(page, "manuscript-binder-export-pdf")
	manuscriptBinderExportDocID = controlTree.ID(page, "manuscript-binder-export-docx")
	manuscriptBinderToggleIDs   = controlTree.Sub(page, controlTree.Name("manuscript-binder-toggle"))
	manuscriptBinderUpIDs       = controlTree.Sub(page, controlTree.Name("manuscript-binder-up"))
	manuscriptBinderDownIDs     = controlTree.Sub(page, controlTree.Name("manuscript-binder-down"))
)

type manuscriptBinderState struct {
	open       bool
	chapters   []workspace.BinderChapter
	title      *text.Editor
	titleInput app.TextInput
	titleRect  ui.Rect
	rowsRect   ui.Rect
	scroll     float32
	extent     float32
	status     string
}

func (state *model) ensureManuscriptTitle() *text.Editor {
	if state.panels.manuscriptBinder.title == nil {
		defaultTitle := state.local("项目技术文集", "Project Manuscript")
		if state.session.Root != "" {
			defaultTitle = filepath.Base(state.session.Root)
		}
		state.panels.manuscriptBinder.title = text.NewEditor(defaultTitle)
	}
	return state.panels.manuscriptBinder.title
}

func (state *model) expandWorkspaceBibTeXForExport(doc *session.Document, raw []byte) []byte {
	return expandWorkspaceBibTeXWithPreset(state, doc, raw, state.preferences.PDFPreset)
}

func expandWorkspaceBibTeXWithPreset(state *model, doc *session.Document, raw []byte, preset string) []byte {
	if state.session.Root == "" || doc == nil || doc.Kind != workspace.MarkdownKind || !strings.Contains(string(raw), "[@") {
		return raw
	}
	root, _ := workspace.DocumentReferenceRoot(state.session.Root, doc.Path)
	if root != state.session.Root {
		return raw
	}
	entries, err := workspace.LoadWorkspaceBibTeX(root)
	if err != nil || len(entries) == 0 {
		return raw
	}
	style := "default"
	lang := editorcore.DetectDocumentLanguage(string(raw))
	if preset == "academic" {
		if lang == "zh" {
			style = "gbt7714"
		} else {
			style = "apa"
		}
	}
	heading := state.local("参考文献", "References")
	if lang == "en" {
		heading = "References"
	}
	return workspace.ExpandCitationsWithStyle(raw, entries, heading, style)
}

func (state *model) openManuscriptBinderModal() {
	if state.session.Root == "" {
		msg := state.local("请先打开工作区文件夹再使用多章合订导出", "Open a workspace folder before compiling a multi-chapter manuscript")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	chapters, err := workspace.DiscoverBinderChapters(state.session.Root)
	if err != nil {
		state.message = err.Error()
		return
	}
	state.settingsOpen = false
	state.panels.manuscriptBinder.chapters = chapters
	state.panels.manuscriptBinder.scroll = 0
	state.panels.manuscriptBinder.status = ""
	state.ensureManuscriptTitle()
	state.panels.manuscriptBinder.open = true
	state.focusRequest = manuscriptBinderCloseID
	state.invalidator.Invalidate()
}

func (state *model) closeManuscriptBinderModal() {
	state.panels.manuscriptBinder.open = false
	state.panels.manuscriptBinder.titleRect = ui.Rect{}
	state.panels.manuscriptBinder.rowsRect = ui.Rect{}
	state.invalidator.Invalidate()
}

func (state *studioPanelsState) includedBinderCount() int {
	n := 0
	for _, ch := range state.manuscriptBinder.chapters {
		if ch.Included {
			n++
		}
	}
	return n
}

func (state *model) loadWorkspaceRootAsset(relative string) ([]byte, error) {
	if state.session.Root == "" {
		return nil, os.ErrNotExist
	}
	anchor := filepath.Join(state.session.Root, "_binder_anchor.md")
	data, err := workspace.ReadAsset(state.session.Root, anchor, anchor, relative)
	if err == nil {
		return data, nil
	}
	if resolved, ok := workspace.ResolveWikiLinkTarget(state.session.Root, "", relative); ok && resolved != "" {
		return workspace.ReadAsset(state.session.Root, anchor, anchor, resolved)
	}
	return nil, err
}

func (state *model) exportManuscriptWithPicker(asDOCX bool, pick func(app.SaveFileOptions) (string, error)) error {
	if state.session.Root == "" {
		return os.ErrNotExist
	}
	if state.panels.includedBinderCount() == 0 {
		msg := state.local("请至少勾选一个章节再导出", "Select at least one chapter to export")
		state.panels.manuscriptBinder.status = msg
		state.message = msg
		return errors.New(msg)
	}
	bookTitle := strings.TrimSpace(state.ensureManuscriptTitle().String())
	if bookTitle == "" {
		bookTitle = filepath.Base(state.session.Root)
	}
	compiled, err := workspace.CompileManuscript(state.session.Root, state.panels.manuscriptBinder.chapters, bookTitle, state.local("参考文献", "References"))
	if err != nil {
		state.panels.manuscriptBinder.status = err.Error()
		return err
	}

	if asDOCX {
		ref, err := loadWordTemplate(state.preferences.ExportTemplates.Set("docx").Current())
		if err != nil {
			state.panels.manuscriptBinder.status = err.Error()
			return err
		}
		data, err := exportdocx.RenderMarkdownWithOptions(compiled, state.loadWorkspaceRootAsset, exportdocx.Options{Reference: ref, FooterPageNumbers: true})
		if err != nil {
			state.panels.manuscriptBinder.status = err.Error()
			return err
		}
		outPath, err := pick(app.SaveFileOptions{
			Title:            state.local("导出多章合订 DOCX", "Export Compiled DOCX"),
			SuggestedName:    bookTitle + ".docx",
			DefaultExtension: "docx",
		})
		if errors.Is(err, app.ErrCanceled) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := checkTemplateOutput(state, outPath); err != nil {
			state.panels.manuscriptBinder.status = err.Error()
			return err
		}
		if err := workspace.WriteExportDOCX(outPath, data); err != nil {
			state.panels.manuscriptBinder.status = err.Error()
			return err
		}
		msg := state.local("已导出多章合订 DOCX：", "Exported compiled DOCX: ") + filepath.Base(outPath)
		state.panels.manuscriptBinder.status = msg
		state.message = msg
		state.showToast(msg, msg)
		return nil
	}

	font, err := loadPDFFont()
	if err != nil {
		state.panels.manuscriptBinder.status = err.Error()
		return err
	}
	pdfOpts, _ := buildPDFExportOptions(state.preferences, bookTitle, true, state.preferences.PDFHeader, true, state.preferences.PDFPreset)
	pdfOpts.Template, err = loadPDFTemplate(state.preferences.ExportTemplates.Set("pdf").Current())
	if err != nil {
		state.panels.manuscriptBinder.status = err.Error()
		return err
	}
	data, err := exportpdf.RenderMarkdownWithOptions(compiled, state.loadWorkspaceRootAsset, font, pdfOpts)
	if err != nil {
		state.panels.manuscriptBinder.status = err.Error()
		return err
	}
	outPath, err := pick(app.SaveFileOptions{
		Title:            state.local("导出多章合订 PDF", "Export Compiled PDF"),
		SuggestedName:    bookTitle + ".pdf",
		DefaultExtension: "pdf",
	})
	if errors.Is(err, app.ErrCanceled) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := checkTemplateOutput(state, outPath); err != nil {
		state.panels.manuscriptBinder.status = err.Error()
		return err
	}
	if err := workspace.WriteExportPDF(outPath, data); err != nil {
		state.panels.manuscriptBinder.status = err.Error()
		return err
	}
	msg := state.local("已导出多章合订 PDF：", "Exported compiled PDF: ") + filepath.Base(outPath)
	state.panels.manuscriptBinder.status = msg
	state.message = msg
	state.showToast(msg, msg)
	return nil
}

func (state *model) paintManuscriptBinderModal(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	mb := &state.panels.manuscriptBinder
	if !mb.open {
		mb.titleRect = ui.Rect{}
		mb.rowsRect = ui.Rect{}
		return
	}
	local := state.local
	titleEd := state.ensureManuscriptTitle()

	canvas.PushLayer(layerManuscriptBinder)
	defer canvas.PopLayer()
	canvas.PushFocusScope(manuscriptBinderScope)
	defer func() {
		canvas.SetEscapeTarget(manuscriptBinderCloseID)
		canvas.TrapFocus(manuscriptBinderScope)
		canvas.PopFocusScope()
	}()

	w := min(float32(720), max(float32(480), viewport.Width-48))
	h := min(float32(540), max(float32(360), viewport.Height-48))
	dialog, clickedBackdrop := paintModalSurface(canvas, palette, viewport, manuscriptBinderBackdropID, local("关闭多章合订窗口", "Close manuscript binder"), true, w, h, palette.elevated)
	if clickedBackdrop {
		state.closeManuscriptBinderModal()
		return
	}

	header := ui.Rect{X: dialog.X, Y: dialog.Y, Width: dialog.Width, Height: 46}
	closeRect := ui.Rect{X: dialog.Right() - 38, Y: dialog.Y + 9, Width: 28, Height: 28}
	iconButton(canvas, manuscriptBinderCloseID, icons.X, "", local("关闭", "Close"), closeRect, false, false, palette, state.closeManuscriptBinderModal)

	hdrTitle := fmt.Sprintf(local("多章成书合订导出 · 已选 %d / %d 章", "Manuscript Binder · %d / %d chapters"), state.panels.includedBinderCount(), len(mb.chapters))
	canvas.Label(ellipsizeWeight(canvas, hdrTitle, closeRect.X-(header.X+18)-8, 14, gfx.WeightSemibold), ui.Rect{
		X: header.X + 18, Y: header.Y + 12, Width: closeRect.X - (header.X + 18) - 8, Height: 22,
	}, gfx.TextStyle{Size: 14, Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Fill(ui.Rect{X: dialog.X, Y: header.Bottom(), Width: dialog.Width, Height: 1}, palette.border)

	// Book title + Select All / Clear All
	barY := header.Bottom() + 10
	clearRect := ui.Rect{X: dialog.Right() - 16 - 58, Y: barY, Width: 58, Height: 26}
	selAllRect := ui.Rect{X: clearRect.X - 6 - 58, Y: barY, Width: 58, Height: 26}
	button(canvas, manuscriptBinderClearAllID, local("清空", "None"), clearRect, false, palette, func() {
		for i := range mb.chapters {
			mb.chapters[i].Included = false
		}
	})
	button(canvas, manuscriptBinderSelectAllID, local("全选", "All"), selAllRect, false, palette, func() {
		for i := range mb.chapters {
			mb.chapters[i].Included = true
		}
	})

	lblW := float32(64)
	canvas.Label(local("书稿标题", "Book Title"), ui.Rect{X: dialog.X + 18, Y: barY + 3, Width: lblW, Height: 20}, gfx.TextStyle{Size: 12, Color: palette.inkSecondary})
	mb.titleRect = ui.Rect{X: dialog.X + 18 + lblW + 6, Y: barY, Width: max(120, selAllRect.X-(dialog.X+18+lblW+6)-10), Height: 26}
	tVal := titleEd.String()
	focused := canvas.Focused() == manuscriptBinderTitleID
	inTheme := theme
	inTheme.Metrics.FontSizeM = 12
	components.PaintInput(canvas, inTheme, mb.titleRect, components.InputSnapshot{
		ID:              manuscriptBinderTitleID,
		Label:           local("书稿标题", "Book title"),
		Value:           tVal,
		Placeholder:     local("输入导出封面标题…", "Enter manuscript title…"),
		Focused:         focused,
		PlatformEditing: focused && tVal != "",
		ShowCaret:       focused && tVal == "",
	})

	// Chapter list
	const rowH = float32(36)
	listTop := barY + 36
	footerH := float32(52)
	listBox := ui.Rect{X: dialog.X + 16, Y: listTop, Width: dialog.Width - 32, Height: max(60, dialog.Bottom()-listTop-footerH)}
	mb.rowsRect = listBox
	canvas.RoundedBorder(listBox, radiusMD, 1, palette.border, palette.background)

	totalH := float32(len(mb.chapters)) * rowH
	mb.extent = max(0, totalH-(listBox.Height-8))
	mb.scroll = max(0, min(mb.scroll, mb.extent))

	inner := listBox.Inset(gfx.All(4))
	canvas.Clip(inner)
	y := inner.Y - mb.scroll
	for i := range mb.chapters {
		ch := mb.chapters[i]
		row := ui.Rect{X: inner.X, Y: y, Width: inner.Width, Height: rowH}
		y += rowH
		if row.Y >= inner.Bottom() {
			break
		}
		if row.Bottom() <= inner.Y {
			continue
		}
		idx := i
		upRect := ui.Rect{X: row.Right() - 56, Y: row.Y + 6, Width: 24, Height: 24}
		dnRect := ui.Rect{X: row.Right() - 28, Y: row.Y + 6, Width: 24, Height: 24}
		iconButton(canvas, manuscriptBinderUpIDs.At(idx), icons.ArrowUp, "", local("上移章节", "Move chapter up"), upRect, false, idx == 0, palette, func() {
			if idx > 0 {
				mb.chapters[idx-1], mb.chapters[idx] = mb.chapters[idx], mb.chapters[idx-1]
			}
		})
		iconButton(canvas, manuscriptBinderDownIDs.At(idx), icons.ArrowDown, "", local("下移章节", "Move chapter down"), dnRect, false, idx+1 >= len(mb.chapters), palette, func() {
			if idx+1 < len(mb.chapters) {
				mb.chapters[idx+1], mb.chapters[idx] = mb.chapters[idx], mb.chapters[idx+1]
			}
		})

		checkBox := ui.Rect{X: row.X + 8, Y: row.Y + 10, Width: 16, Height: 16}
		paintCheckboxVisual(canvas, checkBox, ch.Included, false, palette)
		textRect := ui.Rect{X: row.X + 30, Y: row.Y + 8, Width: max(60, upRect.X-(row.X+30)-8), Height: 20}
		caption := fmt.Sprintf("%d. %s  (%s)", idx+1, ch.Title, ch.RelSlash)
		canvas.Label(ellipsize(canvas, caption, textRect.Width, 12), textRect, gfx.TextStyle{Size: 12, Color: palette.ink})
		toggleArea := ui.Rect{X: row.X + 2, Y: row.Y + 2, Width: max(80, upRect.X-row.X-6), Height: rowH - 4}
		canvas.HitWithOptions(manuscriptBinderToggleIDs.At(idx), toggleArea, ch.Title, gfx.HitOptions{Role: gfx.RoleCheckbox, Selected: ch.Included})
		if canvas.Clicked(manuscriptBinderToggleIDs.At(idx)) {
			mb.chapters[idx].Included = !mb.chapters[idx].Included
		}
	}
	canvas.Unclip()

	// Footer actions
	fy := listBox.Bottom() + 10
	docxW := float32(132)
	pdfW := float32(132)
	docxRect := ui.Rect{X: dialog.Right() - 16 - docxW, Y: fy, Width: docxW, Height: 30}
	pdfRect := ui.Rect{X: docxRect.X - 8 - pdfW, Y: fy, Width: pdfW, Height: 30}

	paintStyledButton(canvas, manuscriptBinderExportDocID, local("导出合订 DOCX…", "Export DOCX…"), local("合并所选章节并导出为单个 DOCX", "Compile selected chapters to DOCX"), gfx.Icon{}, docxRect, btnSecondary, false, false, palette, func() {
		_ = state.exportManuscriptWithPicker(true, app.SaveFile)
	})
	paintStyledButton(canvas, manuscriptBinderExportPDFID, local("导出合订 PDF…", "Export PDF…"), local("合并所选章节并导出为带总目录的 PDF", "Compile selected chapters to PDF with TOC"), gfx.Icon{}, pdfRect, btnPrimary, false, false, palette, func() {
		_ = state.exportManuscriptWithPicker(false, app.SaveFile)
	})

	statusText := mb.status
	if statusText == "" {
		statusText = local("自动识别 SUMMARY.md 编排与工作区 .bib 文献尾注", "Auto-reads SUMMARY.md order & workspace .bib citations")
	}
	stW := max(60, pdfRect.X-(dialog.X+18)-10)
	canvas.Label(ellipsize(canvas, statusText, stW, 11), ui.Rect{X: dialog.X + 18, Y: fy + 6, Width: stW, Height: 18}, gfx.TextStyle{Size: 11, Color: palette.muted})
}

func (state *model) onManuscriptBinderKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !state.panels.manuscriptBinder.open {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if event.Key == gfx.KeyEscape {
		state.closeManuscriptBinderModal()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	if event.Target == manuscriptBinderTitleID {
		return gfx.EventResult{}, true
	}
	switch event.Key {
	case gfx.KeyTab, gfx.KeyEnter, gfx.KeySpace:
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true}, true
}

func (state *studioPanelsState) onManuscriptBinderScroll(event gfx.ScrollEvent) gfx.EventResult {
	mb := &state.manuscriptBinder
	if !mb.open {
		return gfx.EventResult{}
	}
	if contains(mb.rowsRect, ui.Point{X: event.X, Y: event.Y}) && mb.extent > 0 {
		next := max(0, min(mb.extent, mb.scroll+event.StepY(32)))
		changed := next != mb.scroll
		mb.scroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

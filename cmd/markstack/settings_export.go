package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/exporttemplate"
	"markstack/internal/i18n"
	"markstack/internal/icons"
	"markstack/internal/session"
)

var (
	settingsExportID  = controlTree.ID(page, "settings-export")
	templateFormats   = controlTree.Sub(page, controlTree.Name("export-template-formats"))
	templateUse       = controlTree.Sub(page, controlTree.Name("export-template-use"))
	templateEdit      = controlTree.Sub(page, controlTree.Name("export-template-edit"))
	templateDelete    = controlTree.Sub(page, controlTree.Name("export-template-delete"))
	templateNameID    = controlTree.ID(page, "export-template-name")
	templateHeaderID  = controlTree.ID(page, "export-template-header")
	templateFooterID  = controlTree.ID(page, "export-template-footer")
	templateAuthorID  = controlTree.ID(page, "export-template-author")
	templateExtraID   = controlTree.ID(page, "export-template-extra")
	templateFileID    = controlTree.ID(page, "export-template-file")
	templateCSSID     = controlTree.ID(page, "export-template-css")
	templateBreakID   = controlTree.ID(page, "export-template-h1")
	templateSaveID    = controlTree.ID(page, "export-template-save")
	templateNewID     = controlTree.ID(page, "export-template-new")
	templateCancelID  = controlTree.ID(page, "export-template-cancel")
	templateDefaultID = controlTree.ID(page, "export-template-default")
)

type templateManager struct {
	picking  bool
	format   string
	deleting string
	original string
	item     session.ExportTemplate
	fields   map[gfx.ID]*vivaapp.TextInput
}

func (m *templateManager) begin(s *model, item session.ExportTemplate) {
	m.deleting = ""
	m.original, m.item = item.Name, item
	m.fields = map[gfx.ID]*vivaapp.TextInput{}
	for id, value := range map[gfx.ID]string{templateNameID: item.Name, templateFileID: item.File, templateCSSID: item.CSSFile, templateHeaderID: item.Header, templateFooterID: item.Footer, templateAuthorID: item.Author, templateExtraID: item.ExtraHTML} {
		m.fields[id] = &vivaapp.TextInput{Editor: text.NewEditor(value)}
	}
	s.settings.scroll, s.settings.feedback = 0, ""
	s.focusRequest = templateNameID
	s.invalidator.Invalidate()
}

func (m *templateManager) composing() bool {
	for _, field := range m.fields {
		if _, active := field.Editor.Composition(); active {
			return true
		}
	}
	return false
}

func (m *templateManager) store(s *model, set session.TemplateSet) {
	next := s.preferences
	next.ExportTemplates = next.ExportTemplates.With(m.format, set)
	if err := s.applyPreferences(next); err != nil {
		s.settings.feedback = session.PreferencesErrorText(s.effectiveLocale(), err)
		return
	}
	s.settings.templates = templateManager{format: m.format}
	s.settings.feedback = s.effectiveLocale().ExportTemplate("saved")
	s.settings.scroll = 0
	s.focusRequest = settingsExportID
	s.invalidator.Invalidate()
}

func (m *templateManager) save(s *model) {
	if m.fields == nil || m.composing() {
		return
	}
	value := func(id gfx.ID) string { return strings.TrimSpace(m.fields[id].Editor.CommittedString()) }
	item := m.item
	item.Name = value(templateNameID)
	item.File = value(templateFileID)
	item.CSSFile = value(templateCSSID)
	item.Header = value(templateHeaderID)
	item.Footer = value(templateFooterID)
	item.Author = value(templateAuthorID)
	item.ExtraHTML = value(templateExtraID)
	set := s.preferences.ExportTemplates.Set(m.format)
	if item.Name == "" || len(item.Name) > 256 || slices.ContainsFunc(set.Items, func(other session.ExportTemplate) bool {
		return other.Name != m.original && strings.EqualFold(other.Name, item.Name)
	}) {
		s.settings.feedback = s.effectiveLocale().ExportTemplate("badname")
		return
	}
	if err := exporttemplate.ValidateTemplate(m.format, item); err != nil {
		s.settings.feedback = s.effectiveLocale().ExportTemplate("failed") + " · " + err.Error()
		return
	}
	set.Items = slices.Clone(set.Items)
	if index := slices.IndexFunc(set.Items, func(t session.ExportTemplate) bool { return t.Name == m.original }); index >= 0 {
		set.Items[index] = item
	} else {
		set.Items = append(set.Items, item)
	}
	set.Active = item.Name
	m.store(s, set)
}

func (m *templateManager) pickFile(s *model, id gfx.ID, ext string) {
	field := m.fields[id]
	if m.picking || field == nil || m.composing() || !s.settingsOpen || s.settings.section != settingsExport {
		return
	}
	m.picking = true
	defer func() { m.picking = false; s.invalidator.Invalidate() }()
	pattern := "*." + ext
	if ext == "html" {
		pattern += ";*.htm"
	}
	files, err := vivaapp.OpenFiles(vivaapp.OpenFileOptions{InitialDirectory: s.session.PickerDirectory(), Title: s.effectiveLocale().ExportTemplate("choose"), Filters: []vivaapp.FileFilter{{Name: strings.ToUpper(ext), Pattern: pattern}}})
	if !s.settingsOpen || s.settings.section != settingsExport || m.fields[id] != field || errors.Is(err, vivaapp.ErrCanceled) {
		return
	}
	if err != nil {
		s.settings.feedback = err.Error()
		return
	}
	if len(files) != 1 {
		return
	}
	if m.composing() {
		s.settings.feedback = s.local("请先完成输入法组合", "Finish composing text first")
		return
	}
	field.Editor = text.NewEditor(files[0])
	s.settings.feedback = ""
}

func (view settingsView) templateHeight() float32 {
	m := &view.state.settings.templates
	if m.fields == nil {
		return view.rowH() + view.groupGap() + view.groupHeight(0, 1+len(view.state.preferences.ExportTemplates.Set(m.format).Items))
	}
	rows := map[string]int{"docx": 2, "pdf": 8, "html": 7}[m.format]
	return view.rowH() + view.groupGap() + view.groupHeight(rows, 1)
}

func (view settingsView) paintTemplates(bounds ui.Rect) {
	s := view.state
	m := &s.settings.templates
	if m.format == "" {
		m.format = "docx"
	}
	if m.fields != nil {
		view.paintTemplateForm(bounds)
		return
	}
	tr := func(key string) string { return s.effectiveLocale().ExportTemplate(key) }
	row := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: view.btnH()}
	add := row
	add.Width = min(row.Width*.4, view.palette.scaled(146))
	add.X = row.Right() - add.Width
	row.Width = min(330, add.X-row.X-12)
	view.segments(row, m.format, []settingOption{{templateFormats.At(0), "docx", "DOCX", ""}, {templateFormats.At(1), "pdf", "PDF", ""}, {templateFormats.At(2), "html", "HTML", ""}}, true, func(format string) {
		m.format, m.deleting = format, ""
		s.settings.feedback = ""
		s.settings.scroll = 0
		s.invalidator.Invalidate()
	})
	view.buttonVariant(templateNewID, tr("new"), icons.Plus, add, btnPrimary, true, func() { m.begin(s, session.ExportTemplate{}) })
	bounds.Y += view.rowH() + view.groupGap()
	set := s.preferences.ExportTemplates.Set(m.format)
	card := view.groupSized(bounds, strings.ToUpper(m.format), float32(len(set.Items)+1)*view.subRowH())
	for i := -1; i < len(set.Items); i++ {
		item := session.ExportTemplate{}
		name := tr("standard")
		useID := templateDefaultID
		if i >= 0 {
			item = set.Items[i]
			name = item.Name
			useID = templateUse.At(i)
		}
		y := card.Y + float32(i+1)*view.subRowH()
		row := view.cardRowAt(card, y, view.subRowH(), i >= 0)
		btn := ui.Rect{X: row.Right() - 32, Y: y + (row.Height-30)/2, Width: 32, Height: 30}
		if i >= 0 {
			if m.deleting == name {
				btn.Width = view.palette.scaled(106)
				btn.X = row.Right() - btn.Width
				view.buttonVariant(templateDelete.At(i), tr("confirm"), gfx.Icon{}, btn, btnDangerSubtle, true, func() {
					next := set
					next.Items = slices.Delete(slices.Clone(set.Items), i, i+1)
					if next.Active == name {
						next.Active = ""
					}
					m.store(s, next)
				})
			} else {
				iconButton(view.canvas, templateDelete.At(i), icons.Trash2, "", tr("del"), btn, false, false, view.palette, func() { m.deleting = name; s.invalidator.Invalidate() })
			}
			btn.X -= 36
			btn.Width = 32
			iconButton(view.canvas, templateEdit.At(i), icons.Pencil, "", tr("edit"), btn, false, false, view.palette, func() { m.begin(s, item) })
		} else {
			btn.X = row.Right() + 8
		}
		btn.Width = view.palette.scaled(88)
		btn.X -= btn.Width + 8
		if set.Active == item.Name {
			view.center("✓ "+tr("active"), btn, 12, gfx.WeightMedium, view.palette.accent)
		} else {
			view.button(useID, i18n.Text(s.effectiveLocale(), "ui.use"), btn, false, true, func() {
				if i >= 0 {
					if err := exporttemplate.ValidateTemplate(m.format, item); err != nil {
						s.settings.feedback = tr("failed") + " · " + err.Error()
						return
					}
				}
				set.Active = item.Name
				m.store(s, set)
			})
		}
		row.Width = max(0, btn.X-row.X-8)
		file := item.File
		if file == "" {
			file = item.CSSFile
		}
		if file != "" {
			row.Height /= 2
			view.label(name, row, 13, gfx.WeightMedium, view.palette.ink)
			row.Y += row.Height
			view.label(filepath.Base(file), row, 11, gfx.WeightRegular, view.palette.muted)
		} else {
			view.label(name, row, 13, gfx.WeightMedium, view.palette.ink)
		}
	}
}

func (view settingsView) paintTemplateForm(bounds ui.Rect) {
	s := view.state
	m := &s.settings.templates
	tr := func(key string) string { return s.effectiveLocale().ExportTemplate(key) }
	enabled := !m.composing() && !m.picking
	h := view.rowH()
	back := ui.Rect{X: bounds.X, Y: bounds.Y, Width: view.palette.scaled(110), Height: view.btnH()}
	view.buttonVariant(templateCancelID, i18n.Text(s.effectiveLocale(), "common.cancel"), icons.ArrowLeft, back, btnGhost, enabled, func() { s.dismissSettings() })
	save := back
	save.Width = min(bounds.Width/2, view.palette.scaled(162))
	save.X = bounds.Right() - save.Width
	view.buttonVariant(templateSaveID, tr("save"), icons.Check, save, btnPrimary, enabled, func() { m.save(s) })
	if m.fields == nil {
		return
	}
	bodyH := view.templateHeight() - h - view.groupGap() - view.headingH()
	bounds.Y += h + view.groupGap()
	card := view.groupSized(bounds, strings.ToUpper(m.format), bodyH)
	y := card.Y
	field := func(id gfx.ID, name, placeholder, ext string, multi bool) {
		height := h
		if multi {
			height = 2 * h
		}
		caption := tr(name)
		var filename string
		if ext != "" {
			if path := strings.TrimSpace(m.fields[id].Editor.CommittedString()); path != "" {
				filename = filepath.Base(path)
			}
		}
		area := view.rowAt(card, y, height, y > card.Y, caption, filename, card.Width*.62)
		if multi {
			area.Y, area.Height = y+6, height-12
		}
		if ext != "" {
			pickID := controlTree.ID(page, "export-browse-"+ext)
			clearID := controlTree.ID(page, "export-clear-"+ext)
			btn := ui.Rect{X: area.Right() - 30, Y: area.Y, Width: 30, Height: area.Height}
			iconButton(view.canvas, clearID, icons.X, "", tr("clear"), btn, false, !enabled || m.fields[id].Editor.String() == "", view.palette, func() { m.fields[id].Editor = text.NewEditor(""); s.invalidator.Invalidate() })
			btn.X -= 34
			iconButton(view.canvas, pickID, icons.FolderOpen, "", tr("choose"), btn, false, !enabled, view.palette, func() {
				// End click delivery before the modal file dialog starts a nested event loop.
				view.canvas.AfterPaint(func() { m.pickFile(s, id, ext) })
			})
			area.Width -= 68
		}
		view.paintTextField(area, id, m.fields[id], caption, placeholder, false, multi)
		y += height
	}
	field(templateNameID, "name", tr("name"), "", false)
	var hint string
	switch m.format {
	case "docx":
		field(templateFileID, "word", ".docx", "docx", false)
		hint = tr("wordhelp")
	case "html":
		field(templateFileID, "html", ".html", "html", false)
		field(templateCSSID, "css", ".css", "css", false)
		field(templateHeaderID, "before", i18n.Text(s.effectiveLocale(), "ui.optional"), "", true)
		field(templateFooterID, "after", i18n.Text(s.effectiveLocale(), "ui.optional"), "", true)
		hint = tr("htmlhelp")
	case "pdf":
		field(templateHeaderID, "head", "{{title}}", "", false)
		field(templateFooterID, "foot", "{{page}} / {{pages}}", "", false)
		field(templateAuthorID, "author", "{{author}}", "", false)
		label := tr("break")
		if view.switchControl(templateBreakID, view.rowAt(card, y, h, true, label, "", 48), label, m.item.BreakH1, enabled) {
			m.item.BreakH1 = !m.item.BreakH1
		}
		y += h
		field(templateCSSID, "css", ".css", "css", false)
		field(templateExtraID, "extra", i18n.Text(s.effectiveLocale(), "ui.optional"), "", true)
		hint = tr("csshelp")
	}
	textRow := view.cardRowAt(card, y, view.subRowH(), true)
	view.label(hint, textRow, 11.5, gfx.WeightRegular, view.palette.muted)
}

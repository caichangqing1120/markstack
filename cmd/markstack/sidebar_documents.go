package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
)

func (state *model) standaloneDocuments() []*session.Document {
	var documents []*session.Document
	for _, document := range state.session.Tabs {
		if document.Path != "" && state.session.Root != "" {
			relative, err := filepath.Rel(state.session.Root, document.Path)
			if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative) {
				continue
			}
		}
		documents = append(documents, document)
	}
	return documents
}

func (state *model) paintStandaloneDocuments(canvas *gfx.Canvas, palette colors, bounds ui.Rect) float32 {
	documents := state.standaloneDocuments()
	if len(documents) == 0 {
		return bounds.Y
	}
	local := state.local
	heading := local("打开的文档", "Open Documents")
	canvas.Label(heading, ui.Rect{X: bounds.X + 8, Y: bounds.Y, Width: bounds.Width - 16, Height: 22}, gfx.TextStyle{Size: palette.textSize(10.5), Weight: gfx.WeightMedium, Color: palette.muted})
	y := bounds.Y + 23
	labels := session.TabDisplayLabels(documents, local)
	for index, document := range documents[:min(3, len(documents))] {
		row := ui.Rect{X: bounds.X, Y: y, Width: bounds.Width, Height: 27}
		id := controlTree.ID(page, "standalone-document-"+strconv.Itoa(document.ID))
		active := document == state.session.Current()
		if active {
			canvas.Rounded(row, radiusSM, palette.selected)
		} else if canvas.Hovered() == id {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		if canvas.FocusVisible() == id {
			canvas.RoundedBorder(row, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		canvas.DrawIcon(icons.FileText, ui.Rect{X: row.X + 8, Y: row.Y + 7, Width: 13, Height: 13}, palette.muted)
		label := state.preferences.NavigationDocumentTitle(labels[index])
		if document.Dirty() {
			label += " •"
		}
		canvas.Label(ellipsize(canvas, label, max(0, row.Width-34), palette.textSize(12)), ui.Rect{X: row.X + 28, Y: row.Y, Width: max(0, row.Width-34), Height: row.Height}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.ink})
		canvas.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: active, Hint: session.TabTooltipHint(document, local)})
		if canvas.Clicked(id) && !active && state.prepareDocumentNavigation() {
			if tab := slices.Index(state.session.Tabs, document); tab >= 0 {
				state.session.Active = tab
				state.resetDocumentView()
				state.deferEditingFocus()
			}
		}
		y += 28
	}
	if len(documents) > 3 {
		paintStyledButton(canvas, controlTree.ID(page, "standalone-documents-more"), local("所有打开的文档…", "All Open Documents…"), "", gfx.Icon{}, ui.Rect{X: bounds.X + 4, Y: y, Width: bounds.Width - 8, Height: 25}, btnGhost, false, false, palette, func() {
			state.paletteCtrl().open(true, gfx.ID{})
			state.focusRequest = paletteInputID
		})
		y += 27
	}
	canvas.Fill(ui.Rect{X: bounds.X + 8, Y: y + 4, Width: bounds.Width - 16, Height: 1}, palette.border)
	return y + 13
}

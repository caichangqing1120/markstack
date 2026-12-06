package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *studioAux) currentDailyClock() time.Time {
	if !state.dailyNoteClock.IsZero() {
		return state.dailyNoteClock
	}
	return time.Now()
}

func (state *model) renderDailyNoteInitialBody(now time.Time) string {
	zh := state.local("zh", "en") == "zh"
	dateTitle := now.Format("2006-01-02")
	if state.session.Root != "" {
		if templates, err := session.LoadWorkspaceTemplates(state.session.Root); err == nil {
			for _, tpl := range templates {
				if strings.EqualFold(tpl.Name, "daily") {
					return session.ExpandTemplateVariables(tpl.Body, session.TemplateVars{
						Title: dateTitle,
						Now:   now,
						ZH:    zh,
					})
				}
			}
		}
	}
	return session.DefaultDailyNoteMarkdown(now, zh)
}

func (state *model) openDailyNote() {
	if !state.prepareDocumentNavigation() {
		return
	}
	now := state.aux.currentDailyClock()
	dateName := now.Format("2006-01-02") + ".md"
	if state.session.Root == "" {
		for index, tab := range state.session.Tabs {
			if tab.Path == "" && tab.Title == dateName {
				state.session.Active = index
				state.setViewMode(renderedMode)
				state.resetDocumentView()
				state.invalidator.Invalidate()
				return
			}
		}
		body := state.renderDailyNoteInitialBody(now)
		doc, err := state.session.NewFromExpandedTemplate(now.Format("2006-01-02"), body)
		if err != nil {
			state.message = err.Error()
			return
		}
		doc.Title = dateName
		state.setViewMode(renderedMode)
		state.resetDocumentView()
		msg := state.local("已打开今日日记（未绑定工作区）", "Opened today's daily note")
		state.message = msg
		state.showToast(msg, msg)
		state.invalidator.Invalidate()
		return
	}

	rel := session.DailyNoteRelativePath(now)
	fullPath := filepath.Join(state.session.Root, rel)
	created := false
	if _, statErr := os.Stat(fullPath); errors.Is(statErr, os.ErrNotExist) {
		if wsRoot, rootErr := os.OpenRoot(state.session.Root); rootErr == nil {
			_ = wsRoot.Mkdir(session.DailyNotesDir, 0755)
			_ = wsRoot.Close()
		}
		body := state.renderDailyNoteInitialBody(now)
		snapshot, createErr := workspace.CreateMarkdown(state.session.Root, rel, []byte(body))
		if createErr != nil {
			state.message = createErr.Error()
			return
		}
		fullPath = snapshot.Path
		created = true
	}
	if created {
		state.refresh()
	}
	if state.openFile(fullPath) {
		if current := state.session.Current(); current != nil && current.Kind == workspace.MarkdownKind {
			state.setViewMode(renderedMode)
		}
		msg := state.local("已打开今日日记 ", "Opened daily note ") + now.Format("2006-01-02")
		state.message = msg
		state.showToast(msg, msg)
	}
	state.invalidator.Invalidate()
}

func (state *model) workspaceCustomTemplates() []session.WorkspaceTemplate {
	if state.session.Root == "" {
		return nil
	}
	list, err := session.LoadWorkspaceTemplates(state.session.Root)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(list, func(t session.WorkspaceTemplate) bool {
		return strings.EqualFold(t.Name, "daily")
	})
}

func (state *model) newFromWorkspaceTemplate(tpl session.WorkspaceTemplate) {
	if !state.prepareDocumentNavigation() {
		return
	}
	now := state.aux.currentDailyClock()
	zh := state.local("zh", "en") == "zh"
	expanded := session.ExpandTemplateVariables(tpl.Body, session.TemplateVars{
		Title: tpl.Name,
		Now:   now,
		ZH:    zh,
	})
	if _, err := state.session.NewFromExpandedTemplate(tpl.Name, expanded); err != nil {
		state.message = err.Error()
		return
	}
	state.setViewMode(renderedMode)
	state.resetDocumentView()
	state.chrome.fileMenuOpen = false
	state.invalidator.Invalidate()
}

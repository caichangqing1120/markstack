package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"markstack/internal/editorcore"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *studioAux) currentDailyClock() time.Time {
	if !state.dailyNoteClock.IsZero() {
		return state.dailyNoteClock
	}
	return time.Now()
}

func globalDailyTemplateDir(state *model) (string, bool) {
	var (
		store session.PreferencesStore
		err   error
	)
	if state.settingsStore != nil {
		store = *state.settingsStore
	} else {
		store, err = defaultPreferencesStore()
	}
	if err != nil {
		return "", false
	}
	dir, err := store.Directory()
	if err != nil || strings.TrimSpace(dir) == "" {
		return "", false
	}
	return dir, true
}

func workspaceDailyTemplateFile(root string) (string, string, bool) {
	if strings.TrimSpace(root) == "" {
		return "", "", false
	}
	templates, err := session.LoadWorkspaceTemplates(root)
	if err != nil {
		return "", "", false
	}
	for _, tpl := range templates {
		if strings.EqualFold(tpl.Name, "daily") {
			return tpl.Filename, tpl.Body, true
		}
	}
	return "", "", false
}

func activeDailyTemplateState(state *model) (hasWorkspace, hasGlobal bool) {
	if _, _, ok := workspaceDailyTemplateFile(state.session.Root); ok {
		hasWorkspace = true
	}
	if dir, ok := globalDailyTemplateDir(state); ok {
		if _, found, err := session.LoadDailyTemplateFile(dir, session.GlobalDailyTemplateName); err == nil && found {
			hasGlobal = true
		}
	}
	return hasWorkspace, hasGlobal
}

func openDailyTemplateForEdit(state *model, global bool) {
	zh := state.effectiveLocale().Chinese()
	seed := editorcore.NormalizeMarkdownNewlines(session.DefaultDailyNoteTemplate(zh), state.preferences.NewlineForNewFiles())
	var (
		path    string
		created bool
		err     error
	)
	if !global && state.session.Root != "" {
		if existingName, _, ok := workspaceDailyTemplateFile(state.session.Root); ok {
			path = filepath.Join(state.session.Root, filepath.FromSlash(session.TemplatesRelDir), existingName)
		} else {
			path, created, err = session.EnsureWorkspaceDailyTemplate(state.session.Root, seed)
		}
	} else {
		dir, ok := globalDailyTemplateDir(state)
		if !ok {
			err = errors.New("configuration directory unavailable")
		} else {
			path, created, err = session.EnsureDailyTemplateFile(dir, session.GlobalDailyTemplateName, seed)
		}
	}
	if err != nil {
		msg := state.local("无法打开日记模板：", "Couldn't open daily note template: ") + err.Error()
		state.settings.feedback = msg
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	state.settingsOpen = false
	state.chrome.fileMenuOpen = false
	if state.openFile(path) {
		state.cmdReg().setViewMode(editMode)
		state.resetDocumentView()
		state.settings.feedback = ""
		var msg string
		if created {
			msg = state.local("已创建自定义日记模板（支持 {{date}} / {{weekday}}，保存即生效）", "Created daily note template (supports {{date}} / {{weekday}}; save to apply)")
		} else {
			msg = state.local("已打开自定义日记模板（保存后新建今日日记生效）", "Opened daily note template (applies to new daily notes after save)")
		}
		state.message = msg
		state.showToast(msg, msg)
	}
	state.invalidator.Invalidate()
}

func resetDailyTemplate(state *model, global bool) {
	var (
		removed bool
		err     error
	)
	if !global && state.session.Root != "" {
		tplDir := filepath.Join(state.session.Root, filepath.FromSlash(session.TemplatesRelDir))
		name := "daily.md"
		if existingName, _, ok := workspaceDailyTemplateFile(state.session.Root); ok {
			name = existingName
		}
		removed, err = session.RemoveDailyTemplateFile(tplDir, name)
	} else if dir, ok := globalDailyTemplateDir(state); ok {
		removed, err = session.RemoveDailyTemplateFile(dir, session.GlobalDailyTemplateName)
	} else {
		err = errors.New("configuration directory unavailable")
	}
	if err != nil {
		msg := state.local("无法恢复默认日记模板：", "Couldn't reset daily note template: ") + err.Error()
		state.settings.feedback = msg
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	state.settings.feedback = ""
	if removed {
		msg := state.local("已移除自定义日记模板", "Custom daily note template removed")
		state.message = msg
		state.showToast(msg, msg)
	}
	state.invalidator.Invalidate()
}

func (state *model) renderDailyNoteInitialBody(now time.Time) string {
	zh := state.effectiveLocale().Chinese()
	vars := session.TemplateVars{
		Title: now.Format("2006-01-02"),
		Now:   now,
		ZH:    zh,
	}
	if _, body, ok := workspaceDailyTemplateFile(state.session.Root); ok {
		return session.ExpandTemplateVariables(body, vars)
	}
	if dir, ok := globalDailyTemplateDir(state); ok {
		if body, found, err := session.LoadDailyTemplateFile(dir, session.GlobalDailyTemplateName); err == nil && found {
			return session.ExpandTemplateVariables(body, vars)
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
				if state.mode != splitMode {
					state.cmdReg().setViewMode(renderedMode)
				}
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
		if state.mode != splitMode {
			state.cmdReg().setViewMode(renderedMode)
		}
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
		body := editorcore.NormalizeMarkdownNewlines(state.renderDailyNoteInitialBody(now), state.preferences.NewlineForNewFiles())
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
		if current := state.session.Current(); current != nil && current.Kind == workspace.MarkdownKind && state.mode != splitMode {
			state.cmdReg().setViewMode(renderedMode)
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
	zh := state.effectiveLocale().Chinese()
	expanded := session.ExpandTemplateVariables(tpl.Body, session.TemplateVars{
		Title: tpl.Name,
		Now:   now,
		ZH:    zh,
	})
	if _, err := state.session.NewFromExpandedTemplate(tpl.Name, expanded); err != nil {
		state.message = err.Error()
		return
	}
	if state.mode != splitMode {
		state.cmdReg().setViewMode(renderedMode)
	}
	state.resetDocumentView()
	state.chrome.fileMenuOpen = false
	state.invalidator.Invalidate()
}

package session

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func DefaultPreferencesStore() (PreferencesStore, error) {
	if path := os.Getenv("MARKSTACK_SETTINGS_PATH"); path != "" {
		return PreferencesStore{Path: path}, nil
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return PreferencesStore{}, err
	}
	return PreferencesStore{Path: filepath.Join(root, "MarkStack", "settings.json")}, nil
}

func GlobalDailyTemplateDir(settings *PreferencesStore) (string, bool) {
	var (
		store PreferencesStore
		err   error
	)
	if settings != nil {
		store = *settings
	} else {
		store, err = DefaultPreferencesStore()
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

func WorkspaceDailyTemplateFile(root string) (string, string, bool) {
	if strings.TrimSpace(root) == "" {
		return "", "", false
	}
	templates, err := LoadWorkspaceTemplates(root)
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

func DailyTemplateState(root string, settings *PreferencesStore) (hasWorkspace, hasGlobal bool) {
	if _, _, ok := WorkspaceDailyTemplateFile(root); ok {
		hasWorkspace = true
	}
	if dir, ok := GlobalDailyTemplateDir(settings); ok {
		if _, found, err := LoadDailyTemplateFile(dir, GlobalDailyTemplateName); err == nil && found {
			hasGlobal = true
		}
	}
	return hasWorkspace, hasGlobal
}

func DailyNoteBody(root string, settings *PreferencesStore, now time.Time, zh bool) string {
	vars := TemplateVars{
		Title: now.Format("2006-01-02"),
		Now:   now,
		ZH:    zh,
	}
	if _, body, ok := WorkspaceDailyTemplateFile(root); ok {
		return ExpandTemplateVariables(body, vars)
	}
	if dir, ok := GlobalDailyTemplateDir(settings); ok {
		if body, found, err := LoadDailyTemplateFile(dir, GlobalDailyTemplateName); err == nil && found {
			return ExpandTemplateVariables(body, vars)
		}
	}
	return DefaultDailyNoteMarkdown(now, zh)
}

func CustomTemplates(root string) []WorkspaceTemplate {
	if root == "" {
		return nil
	}
	list, err := LoadWorkspaceTemplates(root)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(list, func(t WorkspaceTemplate) bool {
		return strings.EqualFold(t.Name, "daily")
	})
}

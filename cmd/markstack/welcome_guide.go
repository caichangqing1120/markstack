package main

import (
	"os"

	"markstack/internal/onboarding"
	"markstack/internal/session"
)

// initFirstLaunchStarterWorkspace creates (without overwriting) the localized starter
// folder and 3-minute welcome guide, then opens it directly in rendered mode with zero wizard popups.
func initFirstLaunchStarterWorkspace(state *model, docsDir string) (wsRoot, welcomePath string, created bool) {
	if state == nil || docsDir == "" {
		return "", "", false
	}
	zh := state.effectiveLocale().Chinese()
	wsRoot, welcomePath = onboarding.StarterWorkspacePaths(docsDir, zh)
	if err := os.MkdirAll(wsRoot, 0o755); err != nil {
		return wsRoot, welcomePath, false
	}
	if _, err := os.Stat(welcomePath); os.IsNotExist(err) {
		if writeErr := os.WriteFile(welcomePath, []byte(onboarding.WelcomeGuideMarkdown(zh)), 0o644); writeErr != nil {
			return wsRoot, welcomePath, false
		}
		created = true
	}
	if changed, err := state.session.RequestWorkspace(wsRoot); err == nil && changed {
		resetTreeForWorkspace(state)
		state.recordRecentWorkspace(state.session.Root)
	}
	if err := state.session.OpenMany([]string{welcomePath}); err == nil {
		state.recordRecentFiles([]string{welcomePath})
		state.cmdReg().setViewMode(renderedMode)
		state.resetDocumentView()
		state.previewScroll = 0
		state.focusRequest = renderedModeID
		state.invalidator.Invalidate()
	}
	return wsRoot, welcomePath, created
}

func (state *model) openWelcomeGuide() {
	if !state.prepareDocumentNavigation() {
		return
	}
	zh := state.effectiveLocale().Chinese()
	wantTitle := state.local("欢迎使用 MarkStack.md", "Welcome to MarkStack.md")
	body := onboarding.WelcomeGuideMarkdown(zh)
	var cur *session.Document
	for index, tab := range state.session.Tabs {
		if tab.Path == "" && !tab.Dirty() && (tab.Title == "欢迎使用 MarkStack.md" || tab.Title == "Welcome to MarkStack.md") {
			state.session.Active = index
			cur = tab
			break
		}
	}
	if cur == nil {
		// Reuse the initial blank untitled tab if untouched, otherwise open a new tab.
		if active := state.session.Current(); active != nil && active.Path == "" && !active.Dirty() && active.Text() == "" {
			cur = active
		} else {
			state.newDocument()
			cur = state.session.Current()
		}
		if cur == nil {
			return
		}
	}
	cur.ResetCleanContent(wantTitle, body)
	state.cmdReg().setViewMode(renderedMode)
	state.resetDocumentView()
	state.previewScroll = 0
	state.focusRequest = renderedModeID
	state.invalidator.Invalidate()
}

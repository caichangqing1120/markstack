package main

import (
	"os"
	"path/filepath"

	"markstack/internal/desktopintegration"
)

func openStartupCLIArgs(state *model, args []string) error {
	paths, newWindow := desktopintegration.WindowCLIArgs(args)
	var files []string
	var workspaceDir string
	for _, arg := range paths {
		target, err := filepath.Abs(arg)
		if err != nil {
			return err
		}
		info, statErr := os.Stat(target)
		if statErr == nil && info.IsDir() {
			if workspaceDir == "" {
				workspaceDir = target
			}
			continue
		}
		if statErr == nil && !info.IsDir() {
			files = append(files, target)
			continue
		}
		// Preserve historical RequestWorkspace error for missing single target.
		if len(paths) == 1 {
			workspaceDir = target
		} else {
			return statErr
		}
	}
	if workspaceDir != "" {
		changed, err := state.session.RequestWorkspace(workspaceDir)
		if err != nil {
			return err
		}
		if changed {
			resetTreeForWorkspace(state)
			state.recordRecentWorkspace(state.session.Root)
		}
	}
	if len(files) > 0 {
		if _, err := state.openDocumentsFrom(files, openFromExternal); err != nil {
			return err
		}
	}
	if newWindow {
		if current := state.session.Current(); current.Path != "" || current.Dirty() || current.Text() != "" {
			state.session.NewDocument()
			state.resetDocumentView()
		}
	}
	return nil
}
func openForwardedCLIArgs(state *model, args []string) {
	state = activeWindowModel(state)
	paths, newWindow := desktopintegration.WindowCLIArgs(args)
	var files []string
	for _, arg := range paths {
		target, err := filepath.Abs(arg)
		if err != nil {
			continue
		}
		info, statErr := os.Stat(target)
		if statErr != nil {
			continue
		}
		if info.IsDir() {
			switchWorkspaceRoot(state, target)
		} else {
			files = append(files, target)
		}
	}
	if len(files) > 0 {
		state.openDocumentsFrom(files, openFromExternal)
	}
	if newWindow {
		if err := state.openNewEmptyWindow(); err != nil {
			state.message = err.Error()
		}
	} else {
		reopenNativeWindow(state)
	}
}

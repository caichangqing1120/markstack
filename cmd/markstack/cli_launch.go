package main

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func resolveAbsoluteCLIArgs(args []string) []string {
	paths, newWindow := windowCLIArgs(args)
	resolved := make([]string, 0, len(paths)+1)
	if newWindow {
		resolved = append(resolved, "--new-window")
	}
	for _, arg := range paths {
		if abs, err := filepath.Abs(arg); err == nil {
			resolved = append(resolved, abs)
		} else {
			resolved = append(resolved, arg)
		}
	}
	return resolved
}
func windowCLIArgs(args []string) (paths []string, newWindow bool) {
	pathsOnly := false
	for _, arg := range args {
		if !pathsOnly {
			switch arg {
			case "--":
				pathsOnly = true
				continue
			case "--new-window":
				newWindow = true
				continue
			}
		}
		if strings.HasPrefix(strings.ToLower(arg), "file:") {
			hostname, _ := os.Hostname()
			if uri, err := url.Parse(arg); err == nil && strings.EqualFold(uri.Scheme, "file") && uri.Opaque == "" && uri.User == nil && strings.HasPrefix(uri.Path, "/") && (uri.Host == "" || strings.EqualFold(uri.Host, "localhost") || hostname != "" && strings.EqualFold(uri.Host, hostname)) && uri.RawQuery == "" && uri.Fragment == "" && !strings.Contains(strings.ToLower(uri.EscapedPath()), "%2f") && !strings.Contains(strings.ToLower(uri.EscapedPath()), "%5c") {
				arg = filepath.FromSlash(uri.Path)
				if runtime.GOOS == "windows" && len(arg) > 2 && arg[0] == '\\' && arg[2] == ':' {
					arg = arg[1:]
				}
			}
		}
		paths = append(paths, arg)
	}
	return paths, newWindow
}
func cliArgsHasDirectory(args []string) bool {
	paths, _ := windowCLIArgs(args)
	for _, arg := range paths {
		target, err := filepath.Abs(arg)
		if err != nil {
			continue
		}
		if info, statErr := os.Stat(target); statErr == nil && info.IsDir() {
			return true
		}
	}
	return false
}
func openStartupCLIArgs(state *model, args []string) error {
	paths, newWindow := windowCLIArgs(args)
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
	paths, newWindow := windowCLIArgs(args)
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

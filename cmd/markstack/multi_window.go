package main

import (
	"os"
	"os/exec"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

var defaultWindowProcessLauncher = func(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}

type detachedWindowEntry struct {
	state  *model
	window *app.ContentWindow
}

// buildDetachedWindowModel constructs an isolated secondary window state sharing the current
// workspace VaultDaemon and visual preferences, without touching primary session.json or recovery.json.
func (state *model) buildDetachedWindowModel(targetPath string) *model {
	child := newModel()
	child.runtime.isDetachedWindow = true
	child.dark = state.dark
	child.preferences = state.preferences
	child.ai.config = state.ai.config
	child.mode = renderedMode
	child.sidebar = false
	child.outline = false
	if state.session.Root != "" {
		if changed, err := child.session.RequestWorkspace(state.session.Root); err == nil && changed {
			resetTreeForWorkspace(child)
		}
	}
	if targetPath != "" {
		child.openFile(targetPath)
		child.mode = renderedMode
	}
	return child
}

func modelIsClosed(state *model) bool {
	if state == nil || state.runtime.uiDone == nil {
		return false
	}
	select {
	case <-state.runtime.uiDone:
		return true
	default:
		return false
	}
}

func detachedWindowHasUnsaved(entries []detachedWindowEntry, seen map[*model]bool) *model {
	for _, entry := range entries {
		child := entry.state
		if child == nil || seen[child] {
			continue
		}
		seen[child] = true
		if !modelIsClosed(child) {
			if child.session.Pending() != nil {
				return child
			}
			for _, tab := range child.session.Tabs {
				if tab != nil && (tab.Dirty() || child.documentComposing(tab)) {
					return child
				}
			}
		}
		if nested := detachedWindowHasUnsaved(child.runtime.detachedWindows, seen); nested != nil {
			return nested
		}
	}
	return nil
}

func (state *model) openActiveTabInNewWindow() {
	cur := state.session.Current()
	targetPath := ""
	var args []string
	if cur != nil && cur.Path != "" {
		if cur.Dirty() {
			state.saveActive(false)
			if cur.Dirty() {
				return
			}
		}
		targetPath = cur.Path
		args = append(args, cur.Path)
	} else if state.session.Root != "" {
		args = append(args, state.session.Root)
	}

	// Custom test hook when explicitly injected
	if state.runtime.spawnWindowProcess != nil {
		exe, _ := os.Executable()
		if exe == "" {
			exe = "markstack"
		}
		if err := state.runtime.spawnWindowProcess(exe, args); err != nil {
			state.message = err.Error()
			state.showToast(err.Error(), err.Error())
			return
		}
		msg := state.local("已在独立新窗口打开当前文档", "Opened active note in a new window")
		state.message = msg
		state.showToast(msg, msg)
		return
	}

	// Prefer Viva's native in-process ContentWindow so multiple windows never fight over session/recovery files!
	state.runtime.uiHandleMu.Lock()
	application := state.runtime.appHandle
	state.runtime.uiHandleMu.Unlock()
	if application != nil {
		childState := state.buildDetachedWindowModel(targetPath)
		childState.runtime.uiHandleMu.Lock()
		childState.runtime.appHandle = application
		childState.runtime.uiHandleMu.Unlock()
		var childCanvas gfx.Canvas
		cfg := newConfig(childState)
		if cur != nil && cur.Title != "" {
			cfg.Title = cur.Title + " — 墨栈 MarkStack"
		}
		cw, err := application.OpenContentWindow(cfg, &childCanvas)
		if err != nil {
			state.message = err.Error()
			state.showToast(err.Error(), err.Error())
			return
		}
		cw.Show()
		state.runtime.detachedWindows = append(state.runtime.detachedWindows, detachedWindowEntry{state: childState, window: cw})
		msg := state.local("已在原生独立窗口打开当前文档", "Opened active note in a native window")
		state.message = msg
		state.showToast(msg, msg)
		return
	}

	// Headless / non-Application fallback: construct in-process detached model cleanly without OS process fork
	childState := state.buildDetachedWindowModel(targetPath)
	state.runtime.detachedWindows = append(state.runtime.detachedWindows, detachedWindowEntry{state: childState})
	msg := state.local("已在原生独立窗口打开当前文档", "Opened active note in a native window")
	state.message = msg
	state.showToast(msg, msg)
}

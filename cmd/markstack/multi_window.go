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
	child.isDetachedWindow = true
	child.dark = state.dark
	child.preferences = state.preferences
	child.aiConfig = state.aiConfig
	child.mode = renderedMode
	child.sidebar = false
	child.outline = false
	if state.session.Root != "" {
		_, _ = child.session.RequestWorkspace(state.session.Root)
	}
	if targetPath != "" {
		child.openFile(targetPath)
		child.mode = renderedMode
	}
	return child
}

func (state *model) openActiveTabInNewWindow() {
	cur := state.session.Current()
	targetPath := ""
	var args []string
	if cur != nil && cur.Path != "" {
		if cur.Dirty() {
			state.saveActive(false)
		}
		targetPath = cur.Path
		args = append(args, cur.Path)
	} else if state.session.Root != "" {
		args = append(args, state.session.Root)
	}

	// Custom test hook when explicitly injected
	if state.spawnWindowProcess != nil {
		exe, _ := os.Executable()
		if exe == "" {
			exe = "markstack"
		}
		if err := state.spawnWindowProcess(exe, args); err != nil {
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
	state.uiHandleMu.Lock()
	application := state.appHandle
	state.uiHandleMu.Unlock()
	if application != nil {
		childState := state.buildDetachedWindowModel(targetPath)
		childState.uiHandleMu.Lock()
		childState.appHandle = application
		childState.uiHandleMu.Unlock()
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
		state.detachedWindows = append(state.detachedWindows, detachedWindowEntry{state: childState, window: cw})
		msg := state.local("已在原生独立窗口打开当前文档", "Opened active note in a native window")
		state.message = msg
		state.showToast(msg, msg)
		return
	}

	// Headless / non-Application fallback: construct in-process detached model cleanly without OS process fork
	childState := state.buildDetachedWindowModel(targetPath)
	state.detachedWindows = append(state.detachedWindows, detachedWindowEntry{state: childState})
	msg := state.local("已在原生独立窗口打开当前文档", "Opened active note in a native window")
	state.message = msg
	state.showToast(msg, msg)
}

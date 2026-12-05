package main

import (
	"os"
	"os/exec"
)

var defaultWindowProcessLauncher = func(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}

func (state *model) openActiveTabInNewWindow() {
	cur := state.session.Current()
	var args []string
	if cur != nil && cur.Path != "" {
		if cur.Dirty() {
			state.saveActive(false)
		}
		args = append(args, cur.Path)
	} else if state.session.Root != "" {
		args = append(args, state.session.Root)
	}

	exe, err := os.Executable()
	if err != nil || exe == "" {
		msg := state.local("无法定位当前可执行程序路径", "Could not resolve executable path for new window")
		state.message = msg
		return
	}
	launcher := state.spawnWindowProcess
	if launcher == nil {
		launcher = defaultWindowProcessLauncher
	}
	if err := launcher(exe, args); err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return
	}
	msg := state.local("已在独立新窗口打开当前文档", "Opened active note in a new window")
	state.message = msg
	state.showToast(msg, msg)
}

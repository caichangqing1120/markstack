package main

import (
	"fmt"
	"os"

	"markstack/internal/desktopintegration"
)

var installCLICommandID = controlTree.ID(page, "install-cli-command")

func (state *model) installCLICommand() {
	execPath, err := os.Executable()
	if err != nil {
		msg := state.local("无法定位当前可执行文件：", "Cannot locate executable: ") + err.Error()
		state.settings.feedback = msg
		state.showToast(msg, msg)
		return
	}
	binDir, err := desktopintegration.TargetCLIBinDir()
	if err != nil {
		msg := state.local("无法解析命令安装目录：", "Cannot resolve bin directory: ") + err.Error()
		state.settings.feedback = msg
		state.showToast(msg, msg)
		return
	}
	installed, err := desktopintegration.InstallCLICommandTo(execPath, binDir)
	if err != nil {
		msg := state.local("安装终端命令失败：", "Failed to install CLI command: ") + err.Error()
		state.settings.feedback = msg
		state.showToast(msg, msg)
		return
	}
	msg := fmt.Sprintf(state.local("已安装终端命令：%s", "Installed CLI command: %s"), installed)
	state.settings.feedback = msg
	state.message = msg
	state.showToast(msg, msg)
	state.invalidator.Invalidate()
}

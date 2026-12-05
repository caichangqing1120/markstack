package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var installCLICommandID = controlTree.ID(page, "install-cli-command")

// resolveTargetCLIBinDir chooses a user-writable PATH bin directory (or MARKSTACK_CLI_BIN_DIR override).
func resolveTargetCLIBinDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("MARKSTACK_CLI_BIN_DIR")); override != "" {
		return filepath.Abs(override)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			winApps := filepath.Join(localApp, "Microsoft", "WindowsApps")
			if info, statErr := os.Stat(winApps); statErr == nil && info.IsDir() {
				return winApps, nil
			}
		}
		return filepath.Join(home, ".local", "bin"), nil
	}
	// Prefer /usr/local/bin on macOS/Linux only when already writable by current user without sudo.
	if runtime.GOOS == "darwin" {
		const usrLocal = "/usr/local/bin"
		if f, err := os.CreateTemp(usrLocal, ".markstack-probe-*"); err == nil {
			name := f.Name()
			_ = f.Close()
			_ = os.Remove(name)
			return usrLocal, nil
		}
	}
	return filepath.Join(home, ".local", "bin"), nil
}

func installCLICommandTo(execPath, binDir string) (string, error) {
	if strings.TrimSpace(execPath) == "" {
		return "", fmt.Errorf("executable path is empty")
	}
	absExec, err := filepath.Abs(execPath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		launcher := filepath.Join(binDir, "markstack.cmd")
		script := fmt.Sprintf("@echo off\r\nstart \"\" \"%s\" %%*\r\n", absExec)
		if err := os.WriteFile(launcher, []byte(script), 0o755); err != nil {
			return "", err
		}
		return launcher, nil
	}
	launcher := filepath.Join(binDir, "markstack")
	escaped := strings.ReplaceAll(absExec, `'`, `'\''`)
	var script string
	if runtime.GOOS == "darwin" {
		script = fmt.Sprintf("#!/usr/bin/env sh\nnohup '%s' \"$@\" >/dev/null 2>&1 &\n", escaped)
	} else {
		script = fmt.Sprintf("#!/usr/bin/env sh\nnohup '%s' \"$@\" >/dev/null 2>&1 &\n", escaped)
	}
	tmp := launcher + ".tmp"
	if err := os.WriteFile(tmp, []byte(script), 0o755); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, launcher); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return launcher, nil
}

func (state *model) installCLICommand() {
	execPath, err := os.Executable()
	if err != nil {
		msg := state.local("无法定位当前可执行文件：", "Cannot locate executable: ") + err.Error()
		state.settings.feedback = msg
		state.showToast(msg, msg)
		return
	}
	binDir, err := resolveTargetCLIBinDir()
	if err != nil {
		msg := state.local("无法解析命令安装目录：", "Cannot resolve bin directory: ") + err.Error()
		state.settings.feedback = msg
		state.showToast(msg, msg)
		return
	}
	installed, err := installCLICommandTo(execPath, binDir)
	if err != nil {
		msg := state.local("安装终端命令失败：", "Failed to install CLI command: ") + err.Error()
		state.settings.feedback = msg
		state.showToast(msg, msg)
		return
	}
	zh := fmt.Sprintf("已安装终端命令：%s", installed)
	en := fmt.Sprintf("Installed CLI command: %s", installed)
	state.settings.feedback = state.local(zh, en)
	state.message = state.local(zh, en)
	state.showToast(zh, en)
	state.invalidator.Invalidate()
}

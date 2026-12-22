package desktopintegration

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// resolveTargetCLIBinDir chooses a user-writable PATH bin directory (or MARKSTACK_CLI_BIN_DIR override).
func TargetCLIBinDir() (string, error) {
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
				if f, err := os.CreateTemp(winApps, ".markstack-probe-*"); err == nil {
					name := f.Name()
					_ = f.Close()
					_ = os.Remove(name)
					return winApps, nil
				}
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

func InstallCLICommandTo(execPath, binDir string) (string, error) {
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
		script := WindowsCLILauncher(absExec)
		if err := os.WriteFile(launcher, []byte(script), 0o755); err != nil {
			return "", err
		}
		return launcher, nil
	}
	launcher := filepath.Join(binDir, "markstack")
	escaped := strings.ReplaceAll(absExec, `'`, `'\''`)
	script := fmt.Sprintf("#!/usr/bin/env sh\nnohup '%s' \"$@\" >/dev/null 2>&1 &\n", escaped)
	file, err := os.CreateTemp(binDir, ".markstack-cli-*")
	if err != nil {
		return "", err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if _, err := file.WriteString(script); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Chmod(0o755); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, launcher); err != nil {
		return "", err
	}
	return launcher, nil
}

func WindowsCLILauncher(execPath string) string {
	return fmt.Sprintf("@echo off\r\nsetlocal DisableDelayedExpansion\r\nstart \"\" \"%s\" %%*\r\n", strings.ReplaceAll(execPath, "%", "%%"))
}

func ResolveAbsoluteCLIArgs(args []string) []string {
	paths, newWindow := WindowCLIArgs(args)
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

func WindowCLIArgs(args []string) (paths []string, newWindow bool) {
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

func HasDirectoryArg(args []string) bool {
	paths, _ := WindowCLIArgs(args)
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

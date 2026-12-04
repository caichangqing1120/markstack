package aiclient

import (
	"os"
	"path/filepath"
	"runtime"
)

func claudeManagedConfigAbsent(home string) bool {
	paths := claudeSystemPolicyPaths(home)
	for _, path := range paths {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return false
		}
	}
	return !claudeRegistryPolicyPresent()
}

func claudeSystemPolicyPaths(home string) []string {
	var roots, paths []string
	switch runtime.GOOS {
	case "darwin":
		roots = append(roots, "/Library/Application Support/ClaudeCode")
		const preferences = "/Library/Managed Preferences"
		const policy = "com.anthropic.claudecode.plist"
		paths = append(paths, filepath.Join(preferences, policy))
		if home != "" {
			paths = append(paths, filepath.Join(preferences, filepath.Base(home), policy), filepath.Join(home, "Library", "Managed Preferences", policy))
		}
	case "windows":
		for _, variable := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
			if directory := os.Getenv(variable); filepath.IsAbs(directory) {
				roots = append(roots, filepath.Join(directory, "ClaudeCode"))
			}
		}
		roots = append(roots, `C:\Program Files\ClaudeCode`)
	default:
		roots = append(roots, "/etc/claude-code")
	}
	for _, root := range roots {
		paths = append(paths, filepath.Join(root, "managed-settings.json"), filepath.Join(root, "managed-settings.d"), filepath.Join(root, "managed-mcp.json"))
	}
	return paths
}

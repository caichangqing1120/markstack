package main

import (
	"os"
	"path/filepath"
	"strings"
)

// resolvePortableDataDir checks MARKSTACK_PORTABLE_DIR first, then checks whether a
// "portable-data" directory exists next to execPath. Document state and configuration
// files stay there; system-vault credentials still belong to the current machine.
func resolvePortableDataDir(execPath string) (string, bool) {
	if explicit := strings.TrimSpace(os.Getenv("MARKSTACK_PORTABLE_DIR")); explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err == nil {
			return abs, true
		}
	}
	if strings.TrimSpace(execPath) == "" {
		return "", false
	}
	candidate := filepath.Join(filepath.Dir(execPath), "portable-data")
	info, err := os.Stat(candidate)
	if err == nil && info.IsDir() {
		return candidate, true
	}
	return "", false
}

// applyPortableEnvironmentIfPresent redirects default settings, session, recovery,
// recent, and snapshot locations into <portableDir> whenever portable mode is active
// and explicit per-file MARKSTACK_*_PATH environment variables were not already set.
func applyPortableEnvironmentIfPresent(execPath string) (string, bool) {
	dir, ok := resolvePortableDataDir(execPath)
	if !ok {
		return "", false
	}
	_ = os.MkdirAll(dir, 0o700)
	setDefaultEnv := func(key, file string) {
		if os.Getenv(key) == "" {
			_ = os.Setenv(key, filepath.Join(dir, file))
		}
	}
	setDefaultEnv("MARKSTACK_SETTINGS_PATH", "settings.json")
	setDefaultEnv("MARKSTACK_SESSION_PATH", "session.json")
	setDefaultEnv("MARKSTACK_RECOVERY_PATH", "recovery.json")
	setDefaultEnv("MARKSTACK_RECENT_PATH", "recent.json")
	setDefaultEnv("MARKSTACK_SNAPSHOTS_DIR", "snapshots")
	setDefaultEnv("MARKSTACK_AI_CONFIG_PATH", "ai.json")
	setDefaultEnv("MARKSTACK_IMAGEHOST_PATH", "imagehost.json")
	return dir, true
}

package syncbackup

import (
	"path"
	"strings"
	"time"

	"markstack/internal/workspace"
)

// IncludesPath uses the same file kinds as the collectors; notes and media share
// workspace/, so that prefix alone cannot identify an enabled scope.
func (cfg Config) IncludesPath(name string) bool {
	switch name {
	case "preferences/settings.json":
		return cfg.SyncPreferences
	case "config/ai.json", "config/imagehost.json":
		return cfg.SyncAIConfig
	}
	rel, ok := strings.CutPrefix(name, "workspace/")
	if !ok {
		return false
	}
	if workspace.IsMarkdown(rel) {
		return cfg.SyncWorkspace
	}
	return cfg.SyncMediaAndRich && syncMediaExtensions[strings.ToLower(path.Ext(rel))]
}

func mergeEnabledScopes(cfg Config, baseline map[string]string, local, remote map[string][]byte, remoteExists bool, meta RemoteTreeMeta, now time.Time) MergeResult {
	base := make(map[string]string)
	loc := make(map[string][]byte)
	rem := make(map[string][]byte)
	for name, hash := range baseline {
		if cfg.IncludesPath(name) {
			base[name] = hash
		}
	}
	for name, data := range local {
		if cfg.IncludesPath(name) {
			loc[name] = data
		}
	}
	for name, data := range remote {
		if cfg.IncludesPath(name) {
			rem[name] = data
		}
	}
	result := MergeTrees(base, loc, rem, remoteExists, meta, cfg.DeviceID, cfg.DeviceName, now)
	// Both transports publish a complete tree. Preserve entries outside this
	// device's enabled scopes instead of publishing only the filtered merge.
	for name, data := range remote {
		if !cfg.IncludesPath(name) {
			result.MergedRemote[name] = data
		}
	}
	for name, hash := range baseline {
		if !cfg.IncludesPath(name) {
			result.NextBaseline[name] = hash
		}
	}
	return result
}

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"

	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func syncTargetKey(root string, cfg syncbackup.Config) string {
	cfg.AutoSync = false
	cfg.SyncPreferences, cfg.SyncAIConfig, cfg.SyncWorkspace, cfg.SyncMediaAndRich = false, false, false, false
	cfg.DeviceID, cfg.DeviceName, cfg.LastSyncAt, cfg.LastSyncStatus = "", "", "", ""
	data, _ := json.Marshal(struct {
		Root   string
		Config syncbackup.Config
	}{workspace.CleanResolvedPath(root), cfg})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func syncOperationKey(state *model) string {
	cfg := state.sync.cfg
	cfg.LastSyncAt, cfg.LastSyncStatus = "", ""
	data, _ := json.Marshal(struct {
		Target  string
		Config  syncbackup.Config
		Secrets syncbackup.Secrets
	}{syncTargetKey(state.session.Root, cfg), cfg, state.sync.secrets})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func syncBaseline(state *model) map[string]string {
	key := syncTargetKey(state.session.Root, state.sync.cfg)
	if state.sync.syncStateData.Target != key {
		if state.sync.syncStateData.Baselines == nil {
			state.sync.syncStateData.Baselines = make(map[string]map[string]string)
		}
		if state.sync.syncStateData.Target != "" {
			state.sync.syncStateData.Baselines[state.sync.syncStateData.Target] = state.sync.syncStateData.Baseline
		}
		state.sync.syncStateData.Target = key
		state.sync.syncStateData.Baseline = state.sync.syncStateData.Baselines[key]
		if state.sync.syncStateData.Baseline == nil {
			state.sync.syncStateData.Baseline = make(map[string]string)
		}
		state.sync.syncStateData.Devices = nil
	}
	return state.sync.syncStateData.Baseline
}

func scopedSyncConfig(state *model) syncbackup.Config {
	cfg := state.sync.cfg
	if state.session.Root == "" {
		cfg.SyncWorkspace, cfg.SyncMediaAndRich = false, false
	}
	return cfg
}

func syncGitCacheDir(state *model) string {
	return filepath.Join(state.sync.syncCacheDir(), syncTargetKey("", state.sync.cfg))
}

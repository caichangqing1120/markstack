package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"markstack/internal/aiclient"
	"markstack/internal/assetledger"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
	"markstack/internal/secrets"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

const defaultAutoSyncDelay = 15 * time.Second

type syncState struct {
	cfg            syncbackup.Config
	secrets        syncbackup.Secrets
	syncStateData  syncbackup.SyncState
	conflicts      []syncbackup.ConflictRecord
	conflictModal  syncConflictModal
	store          *syncbackup.Store
	loadErr        error
	form           *syncForm
	scan           panelScan[syncOpResult]
	feedback       string
	feedbackTone   feedbackTone
	autoDirty      bool
	autoDue        time.Time
	autoTimer      *time.Timer
	autoDelay      time.Duration
	autoClock      func() time.Time
	autoInHeadless bool
	exportDialog   func([]byte) error
	importDialog   func() ([]byte, error)
	pendingRestore map[string][]byte
}

type syncOpResult struct {
	key   string
	local map[string][]byte
	// baseline is the synchronization baseline when the run started.
	baseline map[string]string
	status   string
	restored map[string][]byte
	merged   *syncbackup.MergeResult
	meta     syncbackup.RemoteTreeMeta
	silent   bool
}

func (s *syncState) busy() bool {
	return s.scan.ready != nil
}

// closeForm clears form state without aborting any active background sync.
func (s *syncState) closeForm() {
	if s.feedbackTone == feedbackSuccess {
		s.setSyncFeedback("", feedbackInfo)
	}
	s.form = nil
}

func (s *syncState) shutdown() {
	if s.autoTimer != nil {
		s.autoTimer.Stop()
		s.autoTimer = nil
	}
	s.autoDirty = false
	s.scan.stop()
	s.form = nil
}

func (state *syncState) loadSyncBackup() {
	if os.Getenv("VIVA_HEADLESS") == "1" && os.Getenv(syncbackup.EnvConfigPath) == "" {
		state.cfg = syncbackup.DefaultConfig()
		return
	}
	store, err := syncbackup.DefaultStore()
	if err == nil {
		err = state.enableSyncBackup(store)
	}
	state.loadErr = err
}

func (state *syncState) enableSyncBackup(store syncbackup.Store) error {
	state.store = &store
	cfg, sec, err := store.Load()
	cfg, _ = syncbackup.EnsureDeviceIdentity(cfg)
	state.cfg, state.secrets, state.loadErr = cfg, sec, err
	state.syncStateData = store.LoadSyncState()
	return err
}

func (state *syncState) syncNow() time.Time {
	if state.autoClock != nil {
		return state.autoClock()
	}
	return time.Now()
}

func (state *syncState) syncAutoDelay() time.Duration {
	if state.autoDelay > 0 {
		return state.autoDelay
	}
	return defaultAutoSyncDelay
}

func (state *syncState) canAutoSync() bool {
	if !state.cfg.AutoSync || state.cfg.Provider == syncbackup.ProviderNone || state.secrets.Passphrase == "" {
		return false
	}
	return state.autoInHeadless || os.Getenv("VIVA_HEADLESS") != "1"
}

func (c syncCoordinator) scheduleAutoSync() {
	state := c.state
	if !state.sync.canAutoSync() {
		return
	}
	now := state.sync.syncNow()
	delay := state.sync.syncAutoDelay()
	state.sync.autoDirty = true
	state.sync.autoDue = now.Add(delay)
	if state.sync.autoTimer != nil {
		state.sync.autoTimer.Stop()
	}
	state.sync.autoTimer = time.AfterFunc(delay, func() {
		state.invalidator.Invalidate()
	})
}

func (state *syncState) setSyncFeedback(msg string, tone feedbackTone) {
	state.feedback = msg
	state.feedbackTone = tone
	if state.form != nil {
		state.form.feedback = msg
	}
}

func (state *syncState) syncCacheDir() string {
	if state.store != nil {
		if dir, err := state.store.Directory(); err == nil {
			return filepath.Join(dir, "git-sync-cache")
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "markstack-git-sync-cache")
	}
	return filepath.Join(dir, "markstack", "git-sync-cache")
}

func (c syncCoordinator) collectBackupFiles(cfg syncbackup.Config) (map[string][]byte, error) {
	files, _, err := c.collectSyncInputs(cfg)
	return files, err
}

func (c syncCoordinator) collectSyncInputs(cfg syncbackup.Config) (map[string][]byte, map[string][]byte, error) {
	files, err := c.collectRawBackupFiles(cfg)
	if err != nil {
		return nil, nil, err
	}
	before := make(map[string][]byte, len(files))
	for name, data := range files {
		before[name] = data
	}
	if cfg.SyncMediaAndRich {
		root, roots := c.state.session.Root, c.state.imageHost.cfg.Local.AuthorizedRoots
		if err := assetledger.CollectAuthorizedAssets(files, assetledger.AuthorizedBackupOptions{
			Root: root, AuthorizedRoots: roots, IsRemote: markdownmedia.IsRemoteImage,
			ReadImage: func(documentPath, savedLocation, destination string, authorized []string) ([]byte, string, error) {
				return markdownmedia.ReadImageAt(root, documentPath, savedLocation, destination, authorized)
			},
		}); err != nil {
			return nil, nil, err
		}
	}
	return files, before, nil
}

// collectRestoreInputs is the local state a remote restore checks before
// it applies: preferences and workspace files. Local AI and image host
// settings are not exported, so a corrupt file or a missing credential
// there does not stop a restore that replaces them; applyRestoredFiles
// snapshots them itself.
func (c syncCoordinator) collectRestoreInputs(cfg syncbackup.Config) (map[string][]byte, error) {
	cfg.SyncAIConfig = false
	_, local, err := c.collectSyncInputs(cfg)
	return local, err
}

func (c syncCoordinator) collectRawBackupFiles(cfg syncbackup.Config) (map[string][]byte, error) {
	state := c.state
	files := make(map[string][]byte)
	if cfg.SyncPreferences {
		raw, err := c.preferenceSnapshot()
		if err != nil {
			return nil, err
		}
		files[syncPreferencesPath] = raw
	}
	if cfg.SyncAIConfig {
		if state.ai.store != nil {
			raw, err := state.ai.store.ExportPortable(state.ai.config)
			if err != nil {
				return nil, err
			}
			files["config/ai.json"] = raw
		}
		if state.imageHost.store != nil {
			raw, err := state.imageHost.store.ExportPortable(state.imageHost.cfg)
			if err != nil {
				return nil, err
			}
			files["config/imagehost.json"] = raw
		}
	}
	if cfg.SyncWorkspace && state.session.Root != "" {
		incomplete, err := workspace.ScanReferenceFiles(context.Background(), state.session.Root, false, func(file workspace.ReferenceFile) error {
			files["workspace/"+file.Relative] = file.Source
			return nil
		})
		if err != nil {
			return nil, err
		}
		if incomplete {
			return nil, errors.New("workspace scan is incomplete; synchronization was not started")
		}
	}
	if cfg.SyncMediaAndRich && state.session.Root != "" {
		extra, err := syncbackup.CollectWorkspaceRichAndMedia(state.session.Root, syncbackup.MaxSyncAssetFileBytes, syncbackup.MaxSyncAssetsTotalBytes)
		if err != nil {
			return nil, err
		}
		for name, data := range extra {
			if _, exists := files[name]; !exists {
				files[name] = data
			}
		}
	}
	for name := range state.sync.syncStateData.Baseline {
		if !cfg.IncludesPath(name) {
			continue
		}
		if _, collected := files[name]; collected {
			continue
		}
		rel, isWorkspace := strings.CutPrefix(name, "workspace/")
		if !isWorkspace {
			return nil, fmt.Errorf("sync input unavailable: %s", name)
		}
		if state.session.Root == "" {
			continue
		}
		root, err := os.OpenRoot(state.session.Root)
		if err != nil {
			return nil, err
		}
		_, err = root.Lstat(filepath.FromSlash(rel))
		_ = root.Close()
		if err == nil {
			return nil, fmt.Errorf("sync input was skipped: %s", name)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return files, nil
}

const syncPreferencesPath = "preferences/settings.json"

// preferenceSnapshot is the preferences a sync uploads and compares: the
// newest stored preferences with the window group's shortcut fields, so a
// detached window never uploads an older copy. Collection and the check
// before applying use this one function and serialization.
func (c syncCoordinator) preferenceSnapshot() ([]byte, error) {
	prefs, err := c.state.shortcutCtrl().latest()
	if err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// preferencesChangedSince reports that the preferences changed after the
// sync collected them, or can no longer be read, so remote preferences must
// not be applied over them.
func (c syncCoordinator) preferencesChangedSince(collected map[string][]byte) bool {
	before, had := collected[syncPreferencesPath]
	if !had {
		return false
	}
	now, err := c.preferenceSnapshot()
	return err != nil || !bytes.Equal(before, now)
}

// reportSkippedPreferences says that a sync finished without applying the
// remote preferences, because the local ones changed or could not be read,
// and that the next sync compares them again.
func (c syncCoordinator) reportSkippedPreferences(silent bool) {
	state := c.state
	msg := state.local("同步完成，偏好设置本轮已跳过，将在下次同步重试", "Sync finished; preferences were skipped and will be retried next time")
	state.sync.setSyncFeedback(msg, feedbackWarning)
	if !silent {
		state.showToast(msg, msg)
	}
}

// keepPreferenceBaseline puts the preference entry of the next baseline back
// to its value when the run started, or removes it when there was none, so
// the next sync compares local and remote preferences again.
func keepPreferenceBaseline(next, started map[string]string) {
	if previous, ok := started[syncPreferencesPath]; ok {
		next[syncPreferencesPath] = previous
	} else {
		delete(next, syncPreferencesPath)
	}
}

// applyRestoredFiles applies restored preferences, AI and image host
// settings and workspace files as one transaction; see applyRemoteChanges.
func (c syncCoordinator) applyRestoredFiles(files map[string][]byte) error {
	return c.applyRemoteChanges(files, nil)
}

// applyRemoteChanges applies restored preferences, AI and image host
// settings and workspace files, then deletes the workspace files in
// deletions. Every part is decoded and checked first; then each store is
// read as it is on disk before anything is written. A store that cannot be
// read, such as a corrupt file the restore is meant to repair, does not
// stop the restore: it is noted as one a failure cannot put back exactly.
// A failure in any later step puts every part already written back in
// reverse order: deleted and replaced workspace files and the windows that
// reloaded them, then the preferences, image host and AI settings.
func (c syncCoordinator) applyRemoteChanges(files map[string][]byte, deletions []string) error {
	state := c.state
	if err := c.checkWorkspaceRestore(files); err != nil {
		return err
	}
	var prefs *session.Preferences
	if raw, ok := files[syncPreferencesPath]; ok {
		var decoded session.Preferences
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return err
		}
		checked, err := decoded.Restorable()
		if err != nil {
			return err
		}
		prefs = &checked
	}
	aiRaw, hasAI := files["config/ai.json"]
	if hasAI {
		if _, err := aiclient.PreparePortable(aiRaw); err != nil && !errors.Is(err, secrets.ErrCleanup) {
			return err
		}
	}
	hostRaw, hasHost := files["config/imagehost.json"]
	if hasHost {
		if _, err := imagehost.PreparePortable(hostRaw); err != nil && !errors.Is(err, secrets.ErrCleanup) {
			return err
		}
	}
	undo := restoreUndo{state: state}
	if prefs != nil {
		snapshot := session.PreferencesSnapshot{}
		if state.settingsStore != nil {
			snapshot = state.settingsStore.Snapshot()
		}
		// Without a store, or with one that cannot be read, the windows'
		// preferences are the state to keep.
		previous := snapshot.Preferences()
		if state.settingsStore == nil || snapshot.Unreadable() != nil {
			previous = state.shortcutCtrl().withShared(state.preferences)
		}
		undo.prefs = &prefsUndo{snapshot: snapshot, previous: previous, inexact: inexact("preferences", snapshot.Unreadable(), snapshot.Exact())}
	}
	if hasAI {
		store := state.ai.store
		if store == nil {
			path, err := aiclient.DefaultPath()
			if err != nil {
				return err
			}
			store = &aiclient.Store{Path: path, Secrets: applicationSecretStore()}
		}
		snapshot := store.Snapshot()
		undo.ai = &aiUndo{store: store, snapshot: snapshot, inexact: inexact("AI", snapshot.Unreadable(), snapshot.Exact()), memStore: state.ai.store, config: state.ai.config, loadErr: state.ai.loadErr}
	}
	if hasHost {
		store := state.imageHost.store
		if store == nil {
			def, err := imagehost.DefaultStore()
			if err != nil {
				return err
			}
			def.Secrets = applicationSecretStore()
			store = &def
		}
		snapshot := store.Snapshot()
		undo.host = &hostUndo{store: store, snapshot: snapshot, inexact: inexact("image host", snapshot.Unreadable(), snapshot.Exact()), memStore: state.imageHost.store, config: state.imageHost.cfg, loadErr: state.imageHost.loadErr}
	}
	if hasAI {
		// A file changed since the snapshot is left alone.
		if err := undo.ai.store.PrepareRestore(undo.ai.snapshot); err != nil {
			return undo.rollback(err)
		}
		undo.ai.written = true
		aiCfg, err := undo.ai.store.ImportPortable(aiRaw)
		if err != nil && !errors.Is(err, secrets.ErrCleanup) {
			return undo.rollback(err)
		}
		warning := err
		if warning != nil {
			if aiCfg, err = undo.ai.store.Load(); err != nil {
				return undo.rollback(err)
			}
		}
		state.ai.store, state.ai.config, state.ai.loadErr = undo.ai.store, aiCfg, warning
		mcpCoordinator{state: state}.syncResources()
		if state.ai.form != nil {
			state.aiCtrl().initAIMCPForm()
		}
	}
	if hasHost {
		// A file changed since the snapshot is left alone.
		if err := undo.host.store.PrepareRestore(undo.host.snapshot); err != nil {
			return undo.rollback(err)
		}
		undo.host.written = true
		hostCfg, err := undo.host.store.ImportPortable(hostRaw)
		if err != nil && !errors.Is(err, secrets.ErrCleanup) {
			return undo.rollback(err)
		}
		warning := err
		if warning != nil {
			if hostCfg, err = undo.host.store.Load(); err != nil {
				return undo.rollback(err)
			}
		}
		state.imageHost.store, state.imageHost.cfg, state.imageHost.loadErr = undo.host.store, hostCfg, warning
		if state.imageHost.form != nil {
			state.initImageHostForm()
		}
	}
	if prefs != nil {
		if state.settingsStore != nil {
			if err := state.settingsStore.PrepareRestore(undo.prefs.snapshot); err != nil {
				return undo.rollback(err)
			}
		}
		undo.prefs.written = true
		if err := state.commitPreferences(*prefs, true); err != nil {
			return undo.rollback(err)
		}
	}
	if err := c.applyWorkspaceRestore(files, &undo.workspace); err != nil {
		return undo.rollback(err)
	}
	if err := c.applySyncDeletions(deletions, &undo.workspace); err != nil {
		return undo.rollback(err)
	}
	return nil
}

func (c syncCoordinator) startSyncNow() {
	c.state.runtime.desktop.ensureCredentialsReady(c.state)
	if !c.saveConfig() {
		return
	}
	c.runSyncPush(false)
}

func (c syncCoordinator) runSyncPush(silent bool) {
	state := c.state
	state.runtime.desktop.ensureCredentialsReady(state)
	if state.sync.busy() {
		return
	}
	cfg, sec := scopedSyncConfig(state), state.sync.secrets
	if cfg.Provider == syncbackup.ProviderNone {
		if !silent {
			state.sync.setSyncFeedback(state.local("请先选择一种云同步服务（WebDAV / S3 / Git）", "Select a sync provider (WebDAV, S3, or Git) first"), feedbackWarning)
		}
		return
	}
	if sec.Passphrase == "" {
		if !silent {
			state.sync.setSyncFeedback(state.local("请先设定端到端加密口令", "Set an end-to-end encryption passphrase first"), feedbackWarning)
		}
		return
	}
	baseline := syncBaseline(state)
	files, before, err := c.collectSyncInputs(cfg)
	if err != nil {
		state.sync.setSyncFeedback(state.local("打包同步内容失败：", "Could not package sync data: ")+err.Error(), feedbackError)
		return
	}
	cfg, idChanged := syncbackup.EnsureDeviceIdentity(cfg)
	if idChanged {
		state.sync.cfg.DeviceID, state.sync.cfg.DeviceName = cfg.DeviceID, cfg.DeviceName
	}
	baseCopy := make(map[string]string, len(baseline))
	for k, v := range baseline {
		baseCopy[k] = v
	}
	now := state.sync.syncNow()
	cacheDir := syncGitCacheDir(state)
	key := syncOperationKey(state)
	state.sync.setSyncFeedback(state.local("正在增量比对与端到端加密同步…", "Syncing encrypted delta…"), feedbackInfo)
	state.sync.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (syncOpResult, error) {
		merged, syncErr := syncbackup.SyncBidirectional(ctx, cfg, sec, cacheDir, baseCopy, files, now)
		if syncErr != nil {
			return syncOpResult{}, syncbackup.RedactError(syncErr, sec)
		}
		return syncOpResult{
			key:      key,
			local:    before,
			baseline: baseCopy,
			status:   "synced " + now.Format("15:04:05"),
			merged:   &merged,
			silent:   silent,
		}, nil
	})
}

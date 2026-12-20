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

	"github.com/vivaui/viva/app"
	"markstack/internal/aiclient"
	"markstack/internal/imagehost"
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
		if err := collectAuthorizedImageAssets(c.state, files); err != nil {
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

// restoreUndo holds what a restore read before writing, so a failure can
// put each written part back.
type restoreUndo struct {
	state     *model
	prefs     *prefsUndo
	ai        *aiUndo
	host      *hostUndo
	workspace workspaceJournal
}

// inexact is why a rollback cannot put a part back as it was: its stored
// state could not be read and its bytes were not kept. It is nil when the
// part can be put back.
func inexact(part string, unreadable error, exact bool) error {
	if unreadable == nil || exact {
		return nil
	}
	return fmt.Errorf("%s: %w", part, unreadable)
}

// errRestoreNotReverted marks a failed restore that could not put every part
// back as it was before.
var errRestoreNotReverted = errors.New("the state before the restore could not be put back")

type prefsUndo struct {
	snapshot session.PreferencesSnapshot
	previous session.Preferences
	inexact  error
	written  bool
}

type aiUndo struct {
	store    *aiclient.Store
	snapshot aiclient.Snapshot
	inexact  error
	written  bool
	memStore *aiclient.Store
	config   aiclient.Config
	loadErr  error
}

type hostUndo struct {
	store    *imagehost.ConfigStore
	snapshot imagehost.Snapshot
	inexact  error
	written  bool
	memStore *imagehost.ConfigStore
	config   imagehost.Config
	loadErr  error
}

// rollback puts the written parts and their in-memory state back in the
// reverse order of writing, and returns cause together with every error
// from doing so. A credential cleanup that failed is returned as
// secrets.ErrCleanup; its references stay in the file for a later retry.
func (undo restoreUndo) rollback(cause error) error {
	state := undo.state
	failure := cause
	var reverted error
	// incomplete is set when a part waits for a credential cleanup before
	// it is back.
	incomplete := false
	if err := undo.workspace.rollback(state); err != nil {
		reverted = errors.Join(reverted, err)
	}
	if prefs := undo.prefs; prefs != nil && prefs.written {
		reverted = errors.Join(reverted, prefs.inexact)
		// The preferences go back to what was on disk, for every window
		// of the group; a file the restore created is removed again and
		// one it could not read gets its bytes back.
		if err := state.commitPreferences(prefs.previous, true); err != nil {
			reverted = errors.Join(reverted, err)
		}
		if state.settingsStore != nil {
			if err := state.settingsStore.RestoreSnapshot(prefs.snapshot); err != nil {
				reverted = errors.Join(reverted, err)
			}
		}
	}
	if host := undo.host; host != nil && host.written {
		reverted = errors.Join(reverted, host.inexact)
		err := host.store.RestoreSnapshot(host.snapshot)
		if errors.Is(err, secrets.ErrCleanup) {
			// Restored credentials wait for cleanup in the file's journal.
			failure = errors.Join(failure, err)
			incomplete = incomplete || !host.snapshot.KeptOnCleanupFailure()
		} else {
			reverted = errors.Join(reverted, err)
		}
		state.imageHost.store, state.imageHost.cfg, state.imageHost.loadErr = host.memStore, host.config, host.loadErr
		if errors.Is(err, secrets.ErrCleanup) {
			state.imageHost.loadErr = err
		}
		if state.imageHost.form != nil {
			state.initImageHostForm()
		}
	}
	if ai := undo.ai; ai != nil && ai.written {
		reverted = errors.Join(reverted, ai.inexact)
		err := ai.store.RestoreSnapshot(ai.snapshot)
		if errors.Is(err, secrets.ErrCleanup) {
			// Restored credentials wait for cleanup in the file's journal.
			failure = errors.Join(failure, err)
			incomplete = incomplete || !ai.snapshot.KeptOnCleanupFailure()
		} else {
			reverted = errors.Join(reverted, err)
		}
		state.ai.store, state.ai.config, state.ai.loadErr = ai.memStore, ai.config, ai.loadErr
		if errors.Is(err, secrets.ErrCleanup) {
			state.ai.loadErr = err
		}
		mcpCoordinator{state: state}.syncResources()
		if state.ai.form != nil {
			state.aiCtrl().initAIMCPForm()
		}
	}
	if reverted != nil || incomplete {
		failure = errors.Join(failure, errRestoreNotReverted, reverted)
	}
	return failure
}

// restoreFailureText is the message for a failed restore: the translated
// prefix and the error, with what the rollback left undone said first.
func (c syncCoordinator) restoreFailureText(prefix string, err error) string {
	state := c.state
	msg := prefix
	if errors.Is(err, errRestoreNotReverted) {
		msg = state.local("部分内容无法回滚到恢复前的状态，请检查后重试。", "Some parts could not be put back as they were before the restore; check them and try again. ") + msg
	}
	if errors.Is(err, secrets.ErrCleanup) {
		msg = state.local("回滚时旧凭据清理失败，下次保存设置时会重试。", "Rolling back could not remove restored credentials; saving the settings retries. ") + msg
	}
	return msg + err.Error()
}

func (c syncCoordinator) exportEncryptedBackup() {
	state := c.state
	if !c.saveConfig() {
		return
	}
	cfg, sec := state.sync.cfg, state.sync.secrets
	if sec.Passphrase == "" {
		state.sync.setSyncFeedback(state.local("请先设定备份加密口令", "Set an encryption passphrase first"), feedbackWarning)
		return
	}
	files, err := c.collectBackupFiles(cfg)
	if err != nil {
		state.sync.setSyncFeedback(state.local("收集备份文件失败：", "Could not gather files: ")+err.Error(), feedbackError)
		return
	}
	blob, err := syncbackup.BuildEncryptedArchive(sec.Passphrase, files)
	if err != nil {
		state.sync.setSyncFeedback(state.local("加密归档失败：", "Encryption failed: ")+syncbackup.RedactError(err, sec).Error(), feedbackError)
		return
	}
	if state.sync.exportDialog != nil {
		err = state.sync.exportDialog(blob)
	} else {
		path, pickErr := app.SaveFile(app.SaveFileOptions{
			Title:            state.local("导出加密备份", "Export Encrypted Backup"),
			SuggestedName:    "markstack-backup",
			DefaultExtension: "msbackup",
		})
		if pickErr != nil {
			if !errors.Is(pickErr, app.ErrCanceled) {
				err = pickErr
			} else {
				return
			}
		} else {
			err = os.WriteFile(path, blob, 0600)
		}
	}
	if err != nil {
		state.sync.setSyncFeedback(state.local("导出失败：", "Export failed: ")+err.Error(), feedbackError)
		return
	}
	msg := state.local("已导出加密备份文件", "Encrypted backup exported")
	state.sync.setSyncFeedback(msg, feedbackSuccess)
	state.showToast(msg, msg)
}

func (c syncCoordinator) restoreEncryptedBackup() {
	state := c.state
	if !c.saveConfig() {
		return
	}
	sec := state.sync.secrets
	if sec.Passphrase == "" {
		state.sync.setSyncFeedback(state.local("请先输入加密口令以解密备份", "Enter your backup passphrase first"), feedbackWarning)
		return
	}
	var blob []byte
	var err error
	if state.sync.importDialog != nil {
		blob, err = state.sync.importDialog()
	} else {
		paths, pickErr := app.OpenFiles(app.OpenFileOptions{
			Title:   state.local("选择加密备份文件", "Select Encrypted Backup"),
			Filters: []app.FileFilter{{Name: "MarkStack Backup", Pattern: "*.msbackup"}},
		})
		if pickErr != nil {
			if !errors.Is(pickErr, app.ErrCanceled) {
				err = pickErr
			} else {
				return
			}
		} else if len(paths) == 0 {
			return
		} else {
			blob, err = os.ReadFile(paths[0])
		}
	}
	if err != nil {
		state.sync.setSyncFeedback(state.local("读取备份失败：", "Could not read backup: ")+err.Error(), feedbackError)
		return
	}
	files, err := syncbackup.ExtractEncryptedArchive(sec.Passphrase, blob)
	if err != nil {
		state.sync.setSyncFeedback(state.local("解密或解包失败：", "Decryption failed: ")+err.Error(), feedbackError)
		return
	}
	if err := c.applyRestoredFiles(files); err != nil {
		state.sync.setSyncFeedback(c.restoreFailureText(state.local("恢复应用失败：", "Restore failed: "), err), feedbackError)
		return
	}
	msg := state.local("已从加密备份恢复设置与文档", "Restored settings and documents from backup")
	state.sync.setSyncFeedback(msg, feedbackSuccess)
	state.showToast(msg, msg)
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

func (c syncCoordinator) startSyncRestore() {
	state := c.state
	state.runtime.desktop.ensureCredentialsReady(state)
	if !c.saveConfig() {
		return
	}
	if state.sync.busy() {
		return
	}
	cfg, sec := scopedSyncConfig(state), state.sync.secrets
	if cfg.Provider == syncbackup.ProviderNone {
		state.sync.setSyncFeedback(state.local("请先选择一种云同步服务（WebDAV / S3 / Git）", "Select a sync provider first"), feedbackWarning)
		return
	}
	if sec.Passphrase == "" {
		state.sync.setSyncFeedback(state.local("请先输入加密口令以解密远端备份", "Enter encryption passphrase first"), feedbackWarning)
		return
	}
	startBaseline := make(map[string]string)
	for name, hash := range syncBaseline(state) {
		startBaseline[name] = hash
	}
	cacheDir := syncGitCacheDir(state)
	key := syncOperationKey(state)
	local, err := c.collectRestoreInputs(cfg)
	if err != nil {
		state.sync.setSyncFeedback(err.Error(), feedbackError)
		return
	}
	state.sync.setSyncFeedback(state.local("正在从远端拉取并解密…", "Fetching and decrypting remote backup…"), feedbackInfo)
	state.sync.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (syncOpResult, error) {
		files, meta, err := syncbackup.PullRemoteTree(ctx, cfg, sec, cacheDir)
		if err != nil {
			return syncOpResult{}, syncbackup.RedactError(err, sec)
		}
		for name := range files {
			if !cfg.IncludesPath(name) {
				delete(files, name)
			}
		}
		return syncOpResult{key: key, local: local, baseline: startBaseline, status: "restored " + time.Now().Format("15:04:05"), restored: files, meta: meta}, nil
	})
}

func (c syncCoordinator) drainSync() {
	state := c.state
	if result, ready := state.sync.scan.receive(); ready {
		if result.data.key != "" && result.data.key != syncOperationKey(state) {
			state.sync.setSyncFeedback(state.local("同步目标已变化，已忽略旧任务结果", "Sync target changed; previous result was ignored"), feedbackWarning)
			return
		}
		if result.err != nil {
			msg := state.local("同步失败：", "Sync failed: ") + result.err.Error()
			state.sync.setSyncFeedback(msg, feedbackError)
			state.sync.cfg.LastSyncStatus = msg
		} else {
			if result.data.merged != nil {
				m := result.data.merged
				// Projected authorized images may compare equal remotely while
				// existing only in memory here. Materialize them before the
				// adopted document or baseline can refer to missing files.
				for name, data := range m.MergedRemote {
					if strings.HasPrefix(name, "workspace/assets/imported/") {
						if _, onDisk := result.data.local[name]; !onDisk {
							m.ToWriteLocal[name] = data
						}
					}
				}
				skipPreferences := c.preferencesChangedSince(result.data.local)
				if skipPreferences {
					delete(m.ToWriteLocal, syncPreferencesPath)
				}
				if result.data.key != "" {
					if err := verifySyncInputs(state.session.Root, result.data.local, m.ToWriteLocal, m.ToDeleteRel); err != nil {
						state.sync.setSyncFeedback(err.Error(), feedbackError)
						return
					}
				}
				if err := c.applyRemoteChanges(m.ToWriteLocal, m.ToDeleteRel); err != nil {
					state.sync.setSyncFeedback(c.restoreFailureText(state.local("应用远端增量失败：", "Apply remote delta failed: "), err), feedbackError)
					return
				}
				if len(m.Conflicts) > 0 {
					state.sync.appendSyncConflicts(m.Conflicts)
				}
				if skipPreferences {
					keepPreferenceBaseline(m.NextBaseline, result.data.baseline)
				}
				nextState := state.sync.syncStateData
				nextState.Baseline = m.NextBaseline
				nextState.Devices = m.Devices
				if state.sync.store != nil {
					if err := state.sync.store.SaveSyncState(nextState); err != nil {
						state.sync.setSyncFeedback(err.Error(), feedbackError)
						return
					}
				}
				state.sync.syncStateData = nextState
				if len(m.Conflicts) > 0 {
					msg := state.local("同步完成 · 检测到双端冲突（已安全保留两份）", "Synced · Conflicts preserved safely")
					state.sync.setSyncFeedback(msg, feedbackWarning)
					state.showToast(msg, msg)
				} else if skipPreferences {
					c.reportSkippedPreferences(result.data.silent)
				} else {
					msg := state.local("云端加密同步已完成", "Encrypted sync completed")
					state.sync.setSyncFeedback(msg+" · "+result.data.status, feedbackSuccess)
					if !result.data.silent {
						state.showToast(msg, msg)
					}
				}
			} else if len(result.data.restored) > 0 {
				skipPreferences := c.preferencesChangedSince(result.data.local)
				if skipPreferences {
					delete(result.data.restored, syncPreferencesPath)
				}
				if result.data.key != "" {
					if err := verifySyncInputs(state.session.Root, result.data.local, result.data.restored, nil); err != nil {
						state.sync.setSyncFeedback(err.Error(), feedbackError)
						return
					}
				}
				if err := c.applyRestoredFiles(result.data.restored); err != nil {
					state.sync.setSyncFeedback(c.restoreFailureText(state.local("应用恢复数据失败：", "Apply restore failed: "), err), feedbackError)
					return
				}
				newBase := make(map[string]string, len(result.data.restored))
				for k, v := range result.data.restored {
					newBase[k] = sha256HexLocal(v)
				}
				for name, hash := range state.sync.syncStateData.Baseline {
					if !scopedSyncConfig(state).IncludesPath(name) {
						newBase[name] = hash
					}
				}
				if skipPreferences {
					keepPreferenceBaseline(newBase, result.data.baseline)
				}
				nextState := state.sync.syncStateData
				nextState.Target = syncTargetKey(state.session.Root, state.sync.cfg)
				nextState.Baseline = newBase
				if len(result.data.meta.Devices) > 0 {
					nextState.Devices = result.data.meta.Devices
				}
				if state.sync.store != nil {
					if err := state.sync.store.SaveSyncState(nextState); err != nil {
						state.sync.setSyncFeedback(err.Error(), feedbackError)
						return
					}
				}
				state.sync.syncStateData = nextState
				if skipPreferences {
					c.reportSkippedPreferences(false)
				} else {
					msg := state.local("已从远端解密恢复", "Restored encrypted backup from remote")
					state.sync.setSyncFeedback(msg, feedbackSuccess)
					state.showToast(msg, msg)
				}
			} else {
				msg := state.local("云端加密同步已完成", "Encrypted sync completed")
				state.sync.setSyncFeedback(msg+" · "+result.data.status, feedbackSuccess)
				if !result.data.silent {
					state.showToast(msg, msg)
				}
			}
			state.sync.cfg.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
			state.sync.cfg.LastSyncStatus = state.sync.feedback
			if state.sync.store != nil {
				_ = state.sync.store.Save(state.sync.cfg, state.sync.secrets)
			}
		}
		state.invalidator.Invalidate()
	}

	if state.sync.autoDirty && !state.sync.busy() && state.sync.canAutoSync() && !state.sync.autoDue.After(state.sync.syncNow()) {
		state.sync.autoDirty = false
		if state.sync.autoTimer != nil {
			state.sync.autoTimer.Stop()
			state.sync.autoTimer = nil
		}
		c.runSyncPush(true)
	}
}

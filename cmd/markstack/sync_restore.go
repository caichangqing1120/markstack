package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/aiclient"
	"markstack/internal/imagehost"
	"markstack/internal/secrets"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
)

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
		path, pickErr := vivaapp.SaveFile(vivaapp.SaveFileOptions{
			Title:            state.local("导出加密备份", "Export Encrypted Backup"),
			SuggestedName:    "markstack-backup",
			DefaultExtension: "msbackup",
		})
		if pickErr != nil {
			if !errors.Is(pickErr, vivaapp.ErrCanceled) {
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
		paths, pickErr := vivaapp.OpenFiles(vivaapp.OpenFileOptions{
			Title:   state.local("选择加密备份文件", "Select Encrypted Backup"),
			Filters: []vivaapp.FileFilter{{Name: "MarkStack Backup", Pattern: "*.msbackup"}},
		})
		if pickErr != nil {
			if !errors.Is(pickErr, vivaapp.ErrCanceled) {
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
					if err := syncbackup.VerifyInputs(state.session.Root, result.data.local, m.ToWriteLocal, m.ToDeleteRel); err != nil {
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
					if err := syncbackup.VerifyInputs(state.session.Root, result.data.local, result.data.restored, nil); err != nil {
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
					newBase[k] = syncbackup.ContentHash(v)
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

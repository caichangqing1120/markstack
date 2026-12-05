package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"markstack/internal/aiclient"
	"markstack/internal/imagehost"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

const defaultAutoSyncDelay = 15 * time.Second

type syncState struct {
	cfg            syncbackup.Config
	secrets        syncbackup.Secrets
	store          *syncbackup.Store
	loadErr        error
	form           *syncForm
	scan           panelScan[syncOpResult]
	feedback       string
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
	status   string
	restored map[string][]byte
	silent   bool
}

func (s *syncState) busy() bool {
	return s.scan.ready != nil
}

// closeForm clears form state without aborting any active background sync.
func (s *syncState) closeForm() {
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

func (state *model) loadSyncBackup() {
	if os.Getenv("VIVA_HEADLESS") == "1" && os.Getenv(syncbackup.EnvConfigPath) == "" {
		state.sync.cfg = syncbackup.DefaultConfig()
		return
	}
	store, err := syncbackup.DefaultStore()
	if err == nil {
		err = state.enableSyncBackup(store)
	}
	state.sync.loadErr = err
}

func (state *model) enableSyncBackup(store syncbackup.Store) error {
	state.sync.store = &store
	cfg, sec, err := store.Load()
	state.sync.cfg, state.sync.secrets, state.sync.loadErr = cfg, sec, err
	return err
}

func (state *model) syncNow() time.Time {
	if state.sync.autoClock != nil {
		return state.sync.autoClock()
	}
	return time.Now()
}

func (state *model) syncAutoDelay() time.Duration {
	if state.sync.autoDelay > 0 {
		return state.sync.autoDelay
	}
	return defaultAutoSyncDelay
}

func (state *model) canAutoSync() bool {
	if !state.sync.cfg.AutoSync || state.sync.cfg.Provider == syncbackup.ProviderNone || state.sync.secrets.Passphrase == "" {
		return false
	}
	return state.sync.autoInHeadless || os.Getenv("VIVA_HEADLESS") != "1"
}

func (state *model) scheduleAutoSync() {
	if !state.canAutoSync() {
		return
	}
	now := state.syncNow()
	delay := state.syncAutoDelay()
	state.sync.autoDirty = true
	state.sync.autoDue = now.Add(delay)
	if state.sync.autoTimer != nil {
		state.sync.autoTimer.Stop()
	}
	state.sync.autoTimer = time.AfterFunc(delay, func() {
		state.invalidator.Invalidate()
	})
}

func (state *model) setSyncFeedback(msg string) {
	state.sync.feedback = msg
	if state.sync.form != nil {
		state.sync.form.feedback = msg
	}
}

func (state *model) syncCacheDir() string {
	if state.sync.store != nil {
		if dir, err := state.sync.store.Directory(); err == nil {
			return filepath.Join(dir, "git-sync-cache")
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "markstack-git-sync-cache")
	}
	return filepath.Join(dir, "markstack", "git-sync-cache")
}

func (state *model) collectBackupFiles(cfg syncbackup.Config) (map[string][]byte, error) {
	files := make(map[string][]byte)
	if cfg.SyncPreferences {
		if raw, err := json.MarshalIndent(state.preferences, "", "  "); err == nil {
			files["preferences/settings.json"] = append(raw, '\n')
		}
	}
	if cfg.SyncAIConfig {
		if state.aiStore != nil {
			if raw, err := os.ReadFile(state.aiStore.Path); err == nil {
				files["config/ai.json"] = raw
			}
		}
		if state.imageHost.store != nil {
			if raw, err := os.ReadFile(state.imageHost.store.Path); err == nil {
				files["config/imagehost.json"] = raw
			}
		}
	}
	if cfg.SyncWorkspace && state.session.Root != "" {
		_, err := workspace.ScanReferenceFiles(context.Background(), state.session.Root, false, func(file workspace.ReferenceFile) error {
			if len(file.Source) > 0 {
				files["workspace/"+file.Relative] = file.Source
			}
			return nil
		})
		if err != nil {
			return nil, err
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
	return files, nil
}

func (state *model) applyRestoredFiles(files map[string][]byte) error {
	if raw, ok := files["preferences/settings.json"]; ok {
		var prefs session.Preferences
		if err := json.Unmarshal(raw, &prefs); err == nil && prefs.Valid() {
			if err := state.applyPreferences(prefs); err != nil {
				return err
			}
		}
	}
	if raw, ok := files["config/ai.json"]; ok {
		var aiCfg aiclient.Config
		if err := json.Unmarshal(raw, &aiCfg); err == nil {
			store := state.aiStore
			if store == nil {
				if path, err := aiclient.DefaultPath(); err == nil && path != "" {
					store = &aiclient.Store{Path: path}
				}
			}
			if store != nil {
				if err := store.Save(aiCfg); err != nil {
					return err
				}
				state.aiStore = store
			}
			state.aiConfig = aiCfg.Normalize()
			state.aiLoadErr = nil
			state.syncMCPResources()
			if state.aiForm != nil {
				state.initAIMCPForm()
			}
		}
	}
	if raw, ok := files["config/imagehost.json"]; ok {
		var hostCfg imagehost.Config
		if err := json.Unmarshal(raw, &hostCfg); err == nil {
			store := state.imageHost.store
			if store == nil {
				if def, err := imagehost.DefaultStore(); err == nil {
					store = &def
				}
			}
			if store != nil {
				if err := store.Save(hostCfg); err != nil {
					return err
				}
				_ = state.enableImageHost(*store)
			} else {
				state.imageHost.cfg = hostCfg
			}
		}
	}
	workspaceRestored := false
	if state.session.Root != "" {
		root, err := os.OpenRoot(state.session.Root)
		if err == nil {
			defer root.Close()
			for name, data := range files {
				rel, ok := strings.CutPrefix(name, "workspace/")
				if !ok || rel == "" {
					continue
				}
				clean := filepath.Clean(filepath.FromSlash(rel))
				if !filepath.IsLocal(clean) {
					continue
				}
				if dir := filepath.Dir(clean); dir != "." {
					_ = os.MkdirAll(filepath.Join(state.session.Root, dir), 0750)
				}
				if f, createErr := root.OpenFile(clean, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0640); createErr == nil {
					_, _ = f.Write(data)
					_ = f.Close()
					workspaceRestored = true
				}
			}
		}
	}
	if workspaceRestored {
		state.refresh()
	}
	return nil
}

func (state *model) exportEncryptedBackup() {
	if !state.saveSyncConfig() {
		return
	}
	cfg, sec := state.sync.cfg, state.sync.secrets
	if sec.Passphrase == "" {
		state.setSyncFeedback(state.local("请先设定备份加密口令", "Set an encryption passphrase first"))
		return
	}
	files, err := state.collectBackupFiles(cfg)
	if err != nil {
		state.setSyncFeedback(state.local("收集备份文件失败：", "Could not gather files: ") + err.Error())
		return
	}
	blob, err := syncbackup.BuildEncryptedArchive(sec.Passphrase, files)
	if err != nil {
		state.setSyncFeedback(state.local("加密归档失败：", "Encryption failed: ") + syncbackup.RedactError(err, sec).Error())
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
		state.setSyncFeedback(state.local("导出失败：", "Export failed: ") + err.Error())
		return
	}
	msg := state.local("已导出加密备份文件", "Encrypted backup exported")
	state.setSyncFeedback(msg)
	state.showToast(msg, msg)
}

func (state *model) restoreEncryptedBackup() {
	if !state.saveSyncConfig() {
		return
	}
	sec := state.sync.secrets
	if sec.Passphrase == "" {
		state.setSyncFeedback(state.local("请先输入加密口令以解密备份", "Enter your backup passphrase first"))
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
		state.setSyncFeedback(state.local("读取备份失败：", "Could not read backup: ") + err.Error())
		return
	}
	files, err := syncbackup.ExtractEncryptedArchive(sec.Passphrase, blob)
	if err != nil {
		state.setSyncFeedback(state.local("解密或解包失败：", "Decryption failed: ") + err.Error())
		return
	}
	if err := state.applyRestoredFiles(files); err != nil {
		state.setSyncFeedback(state.local("恢复应用失败：", "Restore failed: ") + err.Error())
		return
	}
	msg := state.local("已从加密备份恢复设置与文档", "Restored settings and documents from backup")
	state.setSyncFeedback(msg)
	state.showToast(msg, msg)
}

func (state *model) startSyncNow() {
	if !state.saveSyncConfig() {
		return
	}
	state.runSyncPush(false)
}

func (state *model) runSyncPush(silent bool) {
	if state.sync.busy() {
		return
	}
	cfg, sec := state.sync.cfg, state.sync.secrets
	if cfg.Provider == syncbackup.ProviderNone {
		if !silent {
			state.setSyncFeedback(state.local("请先选择一种云同步服务（WebDAV / S3 / Git）", "Select a sync provider (WebDAV, S3, or Git) first"))
		}
		return
	}
	if sec.Passphrase == "" {
		if !silent {
			state.setSyncFeedback(state.local("请先设定端到端加密口令", "Set an end-to-end encryption passphrase first"))
		}
		return
	}
	files, err := state.collectBackupFiles(cfg)
	if err != nil {
		state.setSyncFeedback(state.local("打包同步内容失败：", "Could not package sync data: ") + err.Error())
		return
	}
	cacheDir := state.syncCacheDir()
	state.setSyncFeedback(state.local("正在加密并上传至远端…", "Encrypting and syncing to remote…"))
	state.sync.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (syncOpResult, error) {
		blob, err := syncbackup.BuildEncryptedArchive(sec.Passphrase, files)
		if err != nil {
			return syncOpResult{}, syncbackup.RedactError(err, sec)
		}
		switch cfg.Provider {
		case syncbackup.ProviderWebDAV:
			err = syncbackup.PushWebDAV(ctx, cfg, sec, blob)
		case syncbackup.ProviderS3:
			err = syncbackup.PushS3(ctx, cfg, sec, blob)
		case syncbackup.ProviderGit:
			err = syncbackup.PushGit(ctx, cfg, sec, cacheDir, blob)
		default:
			err = errors.New("unsupported sync provider")
		}
		if err != nil {
			return syncOpResult{}, syncbackup.RedactError(err, sec)
		}
		return syncOpResult{status: "synced " + time.Now().Format("15:04:05"), silent: silent}, nil
	})
}

func (state *model) startSyncRestore() {
	if !state.saveSyncConfig() {
		return
	}
	if state.sync.busy() {
		return
	}
	cfg, sec := state.sync.cfg, state.sync.secrets
	if cfg.Provider == syncbackup.ProviderNone {
		state.setSyncFeedback(state.local("请先选择一种云同步服务（WebDAV / S3 / Git）", "Select a sync provider first"))
		return
	}
	if sec.Passphrase == "" {
		state.setSyncFeedback(state.local("请先输入加密口令以解密远端备份", "Enter encryption passphrase first"))
		return
	}
	cacheDir := state.syncCacheDir()
	state.setSyncFeedback(state.local("正在从远端拉取并解密…", "Fetching and decrypting remote backup…"))
	state.sync.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (syncOpResult, error) {
		var blob []byte
		var err error
		switch cfg.Provider {
		case syncbackup.ProviderWebDAV:
			blob, err = syncbackup.PullWebDAV(ctx, cfg, sec)
		case syncbackup.ProviderS3:
			blob, err = syncbackup.PullS3(ctx, cfg, sec)
		case syncbackup.ProviderGit:
			blob, err = syncbackup.PullGit(ctx, cfg, sec, cacheDir)
		default:
			err = errors.New("unsupported sync provider")
		}
		if err != nil {
			return syncOpResult{}, syncbackup.RedactError(err, sec)
		}
		files, err := syncbackup.ExtractEncryptedArchive(sec.Passphrase, blob)
		if err != nil {
			return syncOpResult{}, err
		}
		return syncOpResult{status: "restored " + time.Now().Format("15:04:05"), restored: files}, nil
	})
}

func (state *model) drainSync() {
	if result, ready := state.sync.scan.receive(); ready {
		if result.err != nil {
			msg := state.local("同步失败：", "Sync failed: ") + result.err.Error()
			state.setSyncFeedback(msg)
			state.sync.cfg.LastSyncStatus = msg
		} else {
			if len(result.data.restored) > 0 {
				if err := state.applyRestoredFiles(result.data.restored); err != nil {
					state.setSyncFeedback(state.local("应用恢复数据失败：", "Apply restore failed: ") + err.Error())
					return
				}
				msg := state.local("已从远端解密恢复", "Restored encrypted backup from remote")
				state.setSyncFeedback(msg)
				state.showToast(msg, msg)
			} else {
				msg := state.local("云端加密同步已完成", "Encrypted sync completed")
				state.setSyncFeedback(msg + " · " + result.data.status)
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

	if state.sync.autoDirty && !state.sync.busy() && state.canAutoSync() && !state.sync.autoDue.After(state.syncNow()) {
		state.sync.autoDirty = false
		if state.sync.autoTimer != nil {
			state.sync.autoTimer.Stop()
			state.sync.autoTimer = nil
		}
		state.runSyncPush(true)
	}
}

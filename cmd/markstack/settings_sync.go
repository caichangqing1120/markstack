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
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

var (
	settingsSyncID         = controlTree.ID(page, "settings-sync")
	syncPassphraseID       = controlTree.ID(page, "sync-passphrase")
	syncExportLocalID      = controlTree.ID(page, "sync-export-local")
	syncRestoreLocalID     = controlTree.ID(page, "sync-restore-local")
	syncProviderSelectID   = controlTree.ID(page, "sync-provider-select")
	syncProviderBackdropID = controlTree.ID(page, "sync-provider-backdrop")
	syncProviderNoneID     = controlTree.ID(page, "sync-provider-none")
	syncProviderWebDAVID   = controlTree.ID(page, "sync-provider-webdav")
	syncProviderS3ID       = controlTree.ID(page, "sync-provider-s3")
	syncProviderGitID      = controlTree.ID(page, "sync-provider-git")
	syncAutoToggleID       = controlTree.ID(page, "sync-auto-toggle")
	syncSaveID             = controlTree.ID(page, "sync-save")
	syncNowID              = controlTree.ID(page, "sync-now")
	syncPullID             = controlTree.ID(page, "sync-pull")
	syncScopePrefsID       = controlTree.ID(page, "sync-scope-prefs")
	syncScopeAIID          = controlTree.ID(page, "sync-scope-ai")
	syncScopeWorkspaceID   = controlTree.ID(page, "sync-scope-workspace")

	syncDAVEndpointID = controlTree.ID(page, "sync-dav-endpoint")
	syncDAVUserID     = controlTree.ID(page, "sync-dav-user")
	syncDAVPassID     = controlTree.ID(page, "sync-dav-pass")
	syncDAVPathID     = controlTree.ID(page, "sync-dav-path")

	syncS3EndpointID  = controlTree.ID(page, "sync-s3-endpoint")
	syncS3RegionID    = controlTree.ID(page, "sync-s3-region")
	syncS3BucketID    = controlTree.ID(page, "sync-s3-bucket")
	syncS3PrefixID    = controlTree.ID(page, "sync-s3-prefix")
	syncS3AccessKeyID = controlTree.ID(page, "sync-s3-access-key")
	syncS3SecretKeyID = controlTree.ID(page, "sync-s3-secret-key")

	syncGitRepoID   = controlTree.ID(page, "sync-git-repo")
	syncGitBranchID = controlTree.ID(page, "sync-git-branch")
	syncGitTokenID  = controlTree.ID(page, "sync-git-token")
)

type syncState struct {
	cfg            syncbackup.Config
	secrets        syncbackup.Secrets
	store          *syncbackup.Store
	loadErr        error
	form           *syncForm
	exportDialog   func([]byte) error
	importDialog   func() ([]byte, error)
	pendingRestore map[string][]byte
}

type syncForm struct {
	provider        string
	providerOpen    bool
	providerAnchor  ui.Rect
	autoSync        bool
	syncPreferences bool
	syncAIConfig    bool
	syncWorkspace   bool
	fields          map[gfx.ID]*app.TextInput
	feedback        string
	scan            panelScan[syncOpResult]
}

type syncOpResult struct {
	status   string
	restored map[string][]byte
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

func (state *model) initSyncForm() {
	cfg := state.sync.cfg
	if cfg.Version == 0 {
		cfg = syncbackup.DefaultConfig()
	}
	sec := state.sync.secrets
	form := &syncForm{
		provider:        cfg.Provider,
		autoSync:        cfg.AutoSync,
		syncPreferences: cfg.SyncPreferences,
		syncAIConfig:    cfg.SyncAIConfig,
		syncWorkspace:   cfg.SyncWorkspace,
		fields:          make(map[gfx.ID]*app.TextInput),
	}
	for id, value := range map[gfx.ID]string{
		syncPassphraseID:  sec.Passphrase,
		syncDAVEndpointID: cfg.WebDAVEndpoint,
		syncDAVUserID:     cfg.WebDAVUsername,
		syncDAVPassID:     sec.WebDAVPassword,
		syncDAVPathID:     cfg.WebDAVPath,
		syncS3EndpointID:  cfg.S3Endpoint,
		syncS3RegionID:    cfg.S3Region,
		syncS3BucketID:    cfg.S3Bucket,
		syncS3PrefixID:    cfg.S3Prefix,
		syncS3AccessKeyID: cfg.S3AccessKey,
		syncS3SecretKeyID: sec.S3SecretKey,
		syncGitRepoID:     cfg.GitRepoURL,
		syncGitBranchID:   cfg.GitBranch,
		syncGitTokenID:    sec.GitToken,
	} {
		form.fields[id] = &app.TextInput{Editor: text.NewEditor(value)}
	}
	if state.sync.loadErr != nil {
		form.feedback = state.sync.loadErr.Error()
	}
	state.sync.form = form
}

func (s *syncState) closeForm() {
	if s.form != nil {
		s.form.scan.stop()
		s.form = nil
	}
}

func (form *syncForm) value(id gfx.ID) string {
	if input := form.fields[id]; input != nil && input.Editor != nil {
		return strings.TrimSpace(input.Editor.CommittedString())
	}
	return ""
}

func (form *syncForm) composing() bool {
	for _, input := range form.fields {
		if input != nil && input.Editor != nil {
			if _, active := input.Editor.Composition(); active {
				return true
			}
		}
	}
	return false
}

func (form *syncForm) build(prev syncbackup.Config) (syncbackup.Config, syncbackup.Secrets) {
	if prev.Version == 0 {
		prev = syncbackup.DefaultConfig()
	}
	cfg := prev
	cfg.Provider = form.provider
	cfg.AutoSync = form.autoSync
	cfg.SyncPreferences = form.syncPreferences
	cfg.SyncAIConfig = form.syncAIConfig
	cfg.SyncWorkspace = form.syncWorkspace
	cfg.WebDAVEndpoint = form.value(syncDAVEndpointID)
	cfg.WebDAVUsername = form.value(syncDAVUserID)
	cfg.WebDAVPath = form.value(syncDAVPathID)
	cfg.S3Endpoint = form.value(syncS3EndpointID)
	cfg.S3Region = form.value(syncS3RegionID)
	cfg.S3Bucket = form.value(syncS3BucketID)
	cfg.S3Prefix = form.value(syncS3PrefixID)
	cfg.S3AccessKey = form.value(syncS3AccessKeyID)
	cfg.GitRepoURL = form.value(syncGitRepoID)
	cfg.GitBranch = form.value(syncGitBranchID)
	sec := syncbackup.Secrets{
		Passphrase:     form.value(syncPassphraseID),
		WebDAVPassword: form.value(syncDAVPassID),
		S3SecretKey:    form.value(syncS3SecretKeyID),
		GitToken:       form.value(syncGitTokenID),
	}
	return cfg, sec
}

func (state *model) saveSyncConfig() bool {
	form := state.sync.form
	if form == nil {
		return false
	}
	if form.composing() {
		form.feedback = state.local("请先完成文字输入", "Finish composing text first")
		return false
	}
	cfg, sec := form.build(state.sync.cfg)
	if state.sync.store != nil {
		if err := state.sync.store.Save(cfg, sec); err != nil {
			form.feedback = state.local("保存同步配置失败：", "Couldn't save sync config: ") + syncbackup.RedactError(err, sec).Error()
			return false
		}
	}
	state.sync.cfg, state.sync.secrets, state.sync.loadErr = cfg, sec, nil
	form.feedback = state.local("同步与加密配置已保存（密钥以 0600 仅存本地）", "Sync configuration saved (credentials stored locally with 0600 permissions)")
	return true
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
				}
			}
		}
	}
	return nil
}

func (state *model) exportEncryptedBackup() {
	if !state.saveSyncConfig() {
		return
	}
	form := state.sync.form
	cfg, sec := state.sync.cfg, state.sync.secrets
	if sec.Passphrase == "" {
		form.feedback = state.local("请先设定备份加密口令", "Set an encryption passphrase first")
		return
	}
	files, err := state.collectBackupFiles(cfg)
	if err != nil {
		form.feedback = state.local("收集备份文件失败：", "Could not gather files: ") + err.Error()
		return
	}
	blob, err := syncbackup.BuildEncryptedArchive(sec.Passphrase, files)
	if err != nil {
		form.feedback = state.local("加密归档失败：", "Encryption failed: ") + syncbackup.RedactError(err, sec).Error()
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
		form.feedback = state.local("导出失败：", "Export failed: ") + err.Error()
		return
	}
	msg := state.local("已导出加密备份文件", "Encrypted backup exported")
	form.feedback = msg
	state.showToast(msg, msg)
}

func (state *model) restoreEncryptedBackup() {
	if !state.saveSyncConfig() {
		return
	}
	form := state.sync.form
	sec := state.sync.secrets
	if sec.Passphrase == "" {
		form.feedback = state.local("请先输入加密口令以解密备份", "Enter your backup passphrase first")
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
		form.feedback = state.local("读取备份失败：", "Could not read backup: ") + err.Error()
		return
	}
	files, err := syncbackup.ExtractEncryptedArchive(sec.Passphrase, blob)
	if err != nil {
		form.feedback = state.local("解密或解包失败：", "Decryption failed: ") + err.Error()
		return
	}
	if err := state.applyRestoredFiles(files); err != nil {
		form.feedback = state.local("恢复应用失败：", "Restore failed: ") + err.Error()
		return
	}
	msg := state.local("已从加密备份恢复设置与文档", "Restored settings and documents from backup")
	form.feedback = msg
	state.showToast(msg, msg)
}

func (state *model) startSyncNow() {
	if !state.saveSyncConfig() {
		return
	}
	form := state.sync.form
	cfg, sec := state.sync.cfg, state.sync.secrets
	if cfg.Provider == syncbackup.ProviderNone {
		form.feedback = state.local("请先选择一种云同步服务（WebDAV / S3 / Git）", "Select a sync provider (WebDAV, S3, or Git) first")
		return
	}
	if sec.Passphrase == "" {
		form.feedback = state.local("请先设定端到端加密口令", "Set an end-to-end encryption passphrase first")
		return
	}
	files, err := state.collectBackupFiles(cfg)
	if err != nil {
		form.feedback = state.local("打包同步内容失败：", "Could not package sync data: ") + err.Error()
		return
	}
	cacheDir := state.syncCacheDir()
	form.feedback = state.local("正在加密并上传至远端…", "Encrypting and syncing to remote…")
	form.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (syncOpResult, error) {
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
		return syncOpResult{status: "synced " + time.Now().Format("15:04:05")}, nil
	})
}

func (state *model) startSyncRestore() {
	if !state.saveSyncConfig() {
		return
	}
	form := state.sync.form
	cfg, sec := state.sync.cfg, state.sync.secrets
	if cfg.Provider == syncbackup.ProviderNone {
		form.feedback = state.local("请先选择一种云同步服务（WebDAV / S3 / Git）", "Select a sync provider first")
		return
	}
	if sec.Passphrase == "" {
		form.feedback = state.local("请先输入加密口令以解密远端备份", "Enter encryption passphrase first")
		return
	}
	cacheDir := state.syncCacheDir()
	form.feedback = state.local("正在从远端拉取并解密…", "Fetching and decrypting remote backup…")
	form.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (syncOpResult, error) {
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
	form := state.sync.form
	if form == nil {
		return
	}
	if result, ready := form.scan.receive(); ready {
		if result.err != nil {
			form.feedback = state.local("同步失败：", "Sync failed: ") + result.err.Error()
			state.sync.cfg.LastSyncStatus = form.feedback
		} else {
			if len(result.data.restored) > 0 {
				if err := state.applyRestoredFiles(result.data.restored); err != nil {
					form.feedback = state.local("应用恢复数据失败：", "Apply restore failed: ") + err.Error()
					return
				}
				msg := state.local("已从远端解密恢复", "Restored encrypted backup from remote")
				form.feedback = msg
				state.showToast(msg, msg)
			} else {
				msg := state.local("云端加密同步已完成", "Encrypted sync completed")
				form.feedback = msg + " · " + result.data.status
				state.showToast(msg, msg)
			}
			state.sync.cfg.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
			state.sync.cfg.LastSyncStatus = form.feedback
			if state.sync.store != nil {
				_ = state.sync.store.Save(state.sync.cfg, state.sync.secrets)
			}
		}
		state.invalidator.Invalidate()
	}
}

func (view settingsView) syncProviderRows() int {
	form := view.state.sync.form
	if form == nil {
		return 0
	}
	switch form.provider {
	case syncbackup.ProviderWebDAV:
		return 4
	case syncbackup.ProviderS3:
		return 6
	case syncbackup.ProviderGit:
		return 3
	default:
		return 0
	}
}

func (view settingsView) syncSectionContentHeight() float32 {
	// Card 1: Local Backup (passphrase row + actions row)
	card1 := view.groupHeight(1, 1)
	// Card 2: Cloud Sync (provider dropdown + provider rows + auto toggle + sync actions)
	card2 := view.groupHeight(2+view.syncProviderRows(), 1)
	// Card 3: Sync Scope (3 toggle rows)
	card3 := view.groupHeight(3, 0)
	return card1 + view.groupGap() + card2 + view.groupGap() + card3
}

func (state *model) syncProviderLabel(provider string) string {
	switch provider {
	case syncbackup.ProviderWebDAV:
		return "WebDAV"
	case syncbackup.ProviderS3:
		return "S3"
	case syncbackup.ProviderGit:
		return "Git"
	default:
		return state.local("关闭（仅本地备份）", "Off (Local backup only)")
	}
}

func (view settingsView) paintSyncSection(bounds ui.Rect) {
	state := view.state
	local := state.local
	form := state.sync.form
	if form == nil {
		state.initSyncForm()
		form = state.sync.form
	}
	busy := form.scan.ready != nil

	paintSyncField := func(card ui.Rect, y float32, divider bool, id gfx.ID, label, placeholder string, secure bool) {
		ctrlW := min(float32(310), card.Width*0.58)
		area := view.rowAt(card, y, view.rowH(), divider, label, "", ctrlW)
		input := form.fields[id]
		if input == nil || input.Editor == nil {
			return
		}
		focused := view.canvas.Focused() == id
		val := input.Editor.String()
		if secure {
			val = input.Editor.CommittedString()
		}
		inputTheme := view.theme
		inputTheme.Metrics.FontSizeM = state.uiSize(12)
		inputTheme.Input = view.palette.borderControl
		components.PaintInput(view.canvas, inputTheme, area, components.InputSnapshot{
			ID: id, Label: label, Placeholder: placeholder, Value: val, Secure: secure,
			Focused: focused, PlatformEditing: focused && val != "", ShowCaret: focused && val == "",
		})
	}

	// Card 1: Local Encrypted Backup
	rowH, subRowH := view.rowH(), view.subRowH()
	card := view.groupSized(bounds, local("本地加密备份", "Encrypted Backup"), rowH+subRowH)
	y := card.Y
	paintSyncField(card, y, false, syncPassphraseID, local("加密口令", "Passphrase"), local("端到端加密口令（AES-256-GCM）", "Passphrase for AES-256-GCM"), true)
	y += rowH
	actionArea := view.rowAt(card, y, subRowH, true, local("备份全部选定数据", "Backup Selected Data"), local("打包为单个端到端加密的 .msbackup 文件", "Archive selected preferences and workspace files locally"), 184)
	btnW := float32(88)
	view.button(syncExportLocalID, local("导出", "Export"), ui.Rect{X: actionArea.X, Y: actionArea.Y, Width: btnW, Height: actionArea.Height}, false, !busy, state.exportEncryptedBackup)
	view.button(syncRestoreLocalID, local("恢复", "Restore"), ui.Rect{X: actionArea.X + btnW + 8, Y: actionArea.Y, Width: btnW, Height: actionArea.Height}, false, !busy, state.restoreEncryptedBackup)

	bounds.Y += view.groupHeight(1, 1) + view.groupGap()

	// Card 2: Cloud Sync (dropdown provider picker + provider fields)
	providerRows := view.syncProviderRows()
	card2 := view.groupSized(bounds, local("云端加密同步", "Cloud Sync"), float32(2+providerRows)*rowH+subRowH)
	y = card2.Y
	dropArea := view.rowAt(card2, y, rowH, false, local("同步服务商", "Sync Provider"), "", min(float32(240), card2.Width*0.52))
	open := form.providerOpen
	hovered := view.canvas.Hovered() == syncProviderSelectID
	dropFill, dropBorder := view.palette.elevated, view.palette.borderControl
	if open {
		dropBorder = view.palette.accent
	} else if hovered && !busy {
		dropFill = view.palette.elevated.Mix(view.palette.ink, 0.04)
	}
	view.canvas.RoundedBorder(dropArea, radiusMD, 1, dropBorder, dropFill)
	caption := state.syncProviderLabel(form.provider)
	captionColor := view.palette.ink
	if busy {
		captionColor = view.palette.inkDisabled
	}
	view.label(caption, ui.Rect{X: dropArea.X + 10, Y: dropArea.Y, Width: max(0, dropArea.Width-30), Height: dropArea.Height}, 12, gfx.WeightMedium, captionColor)
	view.canvas.DrawIcon(icons.ChevronDown, ui.Rect{
		X: dropArea.X + dropArea.Width - 20, Y: dropArea.Y + (dropArea.Height-13)/2,
		Width: 13, Height: 13,
	}, view.palette.muted)
	if view.canvas.FocusVisible() == syncProviderSelectID {
		view.canvas.RoundedBorder(dropArea, radiusMD, 1.5, view.palette.accent, ui.Color{})
	}
	view.canvas.HitWithOptions(syncProviderSelectID, dropArea, caption, gfx.HitOptions{Role: gfx.RoleButton, Hint: caption, Disabled: busy, Selected: open})
	if !busy && view.canvas.Clicked(syncProviderSelectID) {
		form.providerOpen = !form.providerOpen
		open = form.providerOpen
	}
	if open {
		form.providerAnchor = dropArea
	}
	y += rowH
	switch form.provider {
	case syncbackup.ProviderWebDAV:
		paintSyncField(card2, y, true, syncDAVEndpointID, local("服务器地址", "Endpoint URL"), "https://dav.example.com/dav", false)
		y += rowH
		paintSyncField(card2, y, true, syncDAVUserID, local("用户名", "Username"), "username", false)
		y += rowH
		paintSyncField(card2, y, true, syncDAVPassID, local("密码", "Password"), "••••••••", true)
		y += rowH
		paintSyncField(card2, y, true, syncDAVPathID, local("远端文件名", "Remote path"), "markstack-backup.msbackup", false)
		y += rowH
	case syncbackup.ProviderS3:
		paintSyncField(card2, y, true, syncS3EndpointID, local("S3 端点", "S3 endpoint"), "https://s3.example.com", false)
		y += rowH
		paintSyncField(card2, y, true, syncS3RegionID, local("区域 Region", "Region"), "auto", false)
		y += rowH
		paintSyncField(card2, y, true, syncS3BucketID, local("存储桶 Bucket", "Bucket"), "my-markstack-sync", false)
		y += rowH
		paintSyncField(card2, y, true, syncS3PrefixID, local("路径前缀", "Prefix"), "markstack", false)
		y += rowH
		paintSyncField(card2, y, true, syncS3AccessKeyID, "Access Key", "AKIA...", false)
		y += rowH
		paintSyncField(card2, y, true, syncS3SecretKeyID, "Secret Key", "••••••••", true)
		y += rowH
	case syncbackup.ProviderGit:
		paintSyncField(card2, y, true, syncGitRepoID, local("仓库地址", "Repository URL"), "https://github.com/user/notes-backup.git", false)
		y += rowH
		paintSyncField(card2, y, true, syncGitBranchID, local("分支", "Branch"), "main", false)
		y += rowH
		paintSyncField(card2, y, true, syncGitTokenID, local("访问令牌 (可选)", "Access token (optional)"), "ghp_... / token", true)
		y += rowH
	}
	autoLabel := local("后台自动同步", "Automatic sync")
	if view.switchControl(syncAutoToggleID, view.rowAt(card2, y, rowH, true, autoLabel, "", 48), autoLabel, form.autoSync, !busy) {
		form.autoSync = !form.autoSync
	}
	y += rowH
	syncSub := local("尚未同步，远端仅存储 AES-256-GCM 密文包", "Never synced; only AES-256-GCM encrypted bundles leave this device")
	if state.sync.cfg.LastSyncStatus != "" {
		syncSub = state.sync.cfg.LastSyncStatus
	}
	syncBtns := view.rowAt(card2, y, subRowH, true, local("同步操作", "Sync Actions"), syncSub, 278)
	view.button(syncSaveID, local("保存", "Save"), ui.Rect{X: syncBtns.X, Y: syncBtns.Y, Width: 72, Height: syncBtns.Height}, false, !busy, func() {
		state.saveSyncConfig()
	})
	view.button(syncNowID, local("立即同步", "Sync Now"), ui.Rect{X: syncBtns.X + 80, Y: syncBtns.Y, Width: 92, Height: syncBtns.Height}, true, !busy && form.provider != syncbackup.ProviderNone, state.startSyncNow)
	view.button(syncPullID, local("远端恢复", "Pull"), ui.Rect{X: syncBtns.X + 180, Y: syncBtns.Y, Width: 98, Height: syncBtns.Height}, false, !busy && form.provider != syncbackup.ProviderNone, state.startSyncRestore)

	bounds.Y += view.groupHeight(2+providerRows, 1) + view.groupGap()

	// Card 3: Sync Content Scope
	card3 := view.group(bounds, local("同步内容", "Sync Scope"), 3)
	pLabel := local("偏好设置（外观、排版、快捷键）", "Preferences (appearance, typography, shortcuts)")
	if view.switchControl(syncScopePrefsID, view.row(card3, 0, pLabel, 48), pLabel, form.syncPreferences, !busy) {
		form.syncPreferences = !form.syncPreferences
	}
	aLabel := local("AI 服务商与图床配置", "AI providers & image host config")
	if view.switchControl(syncScopeAIID, view.row(card3, 1, aLabel, 48), aLabel, form.syncAIConfig, !busy) {
		form.syncAIConfig = !form.syncAIConfig
	}
	wLabel := local("当前工作区 Markdown 笔记", "Active workspace Markdown notes")
	if view.switchControl(syncScopeWorkspaceID, view.row(card3, 2, wLabel, 48), wLabel, form.syncWorkspace, !busy) {
		form.syncWorkspace = !form.syncWorkspace
	}
}

func (view settingsView) paintSyncPopover(viewport ui.Rect) {
	form := view.state.sync.form
	if form == nil || !form.providerOpen || form.providerAnchor.Width <= 0 {
		return
	}
	canvas := view.canvas
	local := view.state.local
	busy := form.scan.ready != nil

	canvas.PushLayer(12)
	defer canvas.PopLayer()

	canvas.HitWithOptions(syncProviderBackdropID, viewport, local("关闭菜单", "Close menu"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})
	if canvas.Clicked(syncProviderBackdropID) {
		form.providerOpen = false
		return
	}

	options := [...]struct {
		id         gfx.ID
		value      string
		title, sub string
	}{
		{syncProviderNoneID, syncbackup.ProviderNone, local("关闭（仅本地备份）", "Off (Local backup only)"), local("所有 .msbackup 仅保存在本地磁盘", "Save encrypted .msbackup bundles locally only")},
		{syncProviderWebDAVID, syncbackup.ProviderWebDAV, "WebDAV", local("坚果云 / Nextcloud / 私有 DAV 服务", "Nextcloud / Jianguoyun / private DAV")},
		{syncProviderS3ID, syncbackup.ProviderS3, "S3", local("Cloudflare R2 / 阿里云 OSS / MinIO", "R2 / OSS / MinIO object storage")},
		{syncProviderGitID, syncbackup.ProviderGit, "Git", local("私有 Git 仓库自动提交同步", "Encrypted bundle in private Git repository")},
	}

	itemH := view.palette.scaled(42)
	const pad = float32(5)
	menuW := max(form.providerAnchor.Width, float32(280))
	menuH := float32(len(options))*itemH + 2*pad

	x := form.providerAnchor.X
	if x+menuW > viewport.X+viewport.Width-8 {
		x = viewport.X + viewport.Width - 8 - menuW
	}
	x = max(viewport.X+8, x)

	y := form.providerAnchor.Y + form.providerAnchor.Height + 4
	if y+menuH > viewport.Y+viewport.Height-8 {
		above := form.providerAnchor.Y - 4 - menuH
		if above >= viewport.Y+8 {
			y = above
		} else {
			y = max(viewport.Y+8, viewport.Y+viewport.Height-8-menuH)
		}
	}
	menuRect := ui.Rect{X: x, Y: y, Width: menuW, Height: menuH}
	paintPopoverSurface(canvas, view.palette, menuRect)

	curY := menuRect.Y + pad
	innerW := menuRect.Width - 2*pad
	for _, opt := range options {
		itemRect := ui.Rect{X: menuRect.X + pad, Y: curY, Width: innerW, Height: itemH}
		selected := opt.value == form.provider
		titleCol := view.palette.ink
		titleWgt := float32(gfx.WeightMedium)
		if selected {
			canvas.Rounded(itemRect, radiusSM, view.palette.selected)
			titleCol = view.palette.accent
			titleWgt = gfx.WeightSemibold
		} else if !busy && canvas.Hovered() == opt.id {
			canvas.Rounded(itemRect, radiusSM, view.palette.hover)
		}
		if selected {
			canvas.DrawIcon(icons.Check, ui.Rect{
				X: itemRect.X + itemRect.Width - 22, Y: itemRect.Y + (itemRect.Height-13)/2,
				Width: 13, Height: 13,
			}, view.palette.accent)
		}
		textW := max(20, itemRect.Width-38)
		textTop := itemRect.Y + (itemRect.Height-view.palette.scaled(31))/2
		view.label(opt.title, ui.Rect{X: itemRect.X + 10, Y: textTop, Width: textW, Height: view.palette.scaled(16)}, 12.5, titleWgt, titleCol)
		view.label(opt.sub, ui.Rect{X: itemRect.X + 10, Y: textTop + view.palette.scaled(16), Width: textW, Height: view.palette.scaled(14)}, 10.5, gfx.WeightRegular, view.palette.muted)
		canvas.HitWithOptions(opt.id, itemRect, opt.title, gfx.HitOptions{Role: gfx.RoleButton, Disabled: busy, Selected: selected})
		if !busy && canvas.Clicked(opt.id) {
			form.provider = opt.value
			form.providerOpen = false
		}
		curY += itemH
	}
}

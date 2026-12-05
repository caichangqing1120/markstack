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
	settingsSyncID       = controlTree.ID(page, "settings-sync")
	syncPassphraseID     = controlTree.ID(page, "sync-passphrase")
	syncExportLocalID    = controlTree.ID(page, "sync-export-local")
	syncRestoreLocalID   = controlTree.ID(page, "sync-restore-local")
	syncProviderNoneID   = controlTree.ID(page, "sync-provider-none")
	syncProviderWebDAVID = controlTree.ID(page, "sync-provider-webdav")
	syncProviderS3ID     = controlTree.ID(page, "sync-provider-s3")
	syncProviderGitID    = controlTree.ID(page, "sync-provider-git")
	syncAutoToggleID     = controlTree.ID(page, "sync-auto-toggle")
	syncSaveID           = controlTree.ID(page, "sync-save")
	syncNowID            = controlTree.ID(page, "sync-now")
	syncPullID           = controlTree.ID(page, "sync-pull")
	syncScopePrefsID     = controlTree.ID(page, "sync-scope-prefs")
	syncScopeAIID        = controlTree.ID(page, "sync-scope-ai")
	syncScopeWorkspaceID = controlTree.ID(page, "sync-scope-workspace")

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

func (view settingsView) syncHeroH() float32          { return view.palette.scaled(68) }
func (view settingsView) syncProviderTilesH() float32 { return view.palette.scaled(66) }

func (view settingsView) syncSectionContentHeight() float32 {
	// Hero: Encrypted Vault banner
	hero := view.syncHeroH() + view.groupGap()
	// Card 1: Local Backup (passphrase row + actions row)
	card1 := view.groupHeight(1, 1)
	// Card 2: Remote Sync (4-tile provider picker + provider rows + auto toggle + sync actions)
	card2 := view.headingH() + view.syncProviderTilesH() + float32(1+view.syncProviderRows())*view.rowH() + view.subRowH()
	// Card 3: Sync Scope (3 toggle rows)
	card3 := view.groupHeight(3, 0)
	return hero + card1 + view.groupGap() + card2 + view.groupGap() + card3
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

	// Vault Hero Card
	hero := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: view.syncHeroH()}
	view.canvas.Elevate(hero, radiusCard, gfx.ShadowXS)
	view.canvas.RoundedBorder(hero, radiusCard, 1, view.palette.border, view.palette.elevated)
	emblem := ui.Rect{X: hero.X + settingsInset, Y: hero.Y + (hero.Height-38)/2, Width: 38, Height: 38}
	view.canvas.Rounded(emblem, radiusMD, view.palette.selected)
	view.canvas.DrawIcon(icons.SaveAll, emblem.Inset(gfx.All(9)), view.palette.accent)

	statusTag := local("仅本地加密备份", "Local Vault Only")
	statusFg, statusBg, statusBorder := view.palette.inkSecondary, view.palette.bar, view.palette.border
	if form.provider != syncbackup.ProviderNone {
		name := strings.ToUpper(form.provider)
		if form.provider == syncbackup.ProviderWebDAV {
			name = "WebDAV"
		} else if form.provider == syncbackup.ProviderGit {
			name = "Git"
		}
		statusTag = name + " · " + local("端到端加密", "E2EE Ready")
		statusFg, statusBg, statusBorder = view.palette.success, view.palette.successBg, view.palette.success.WithAlpha(0.28)
	}
	pillStyle := gfx.TextStyle{Size: state.uiSize(11), Weight: gfx.WeightSemibold, Color: statusFg}
	pillW := min(hero.Width*0.36, view.canvas.TextWidthStyle(statusTag, pillStyle)+18)
	pillRect := ui.Rect{X: hero.X + hero.Width - settingsInset - pillW, Y: hero.Y + (hero.Height-22)/2, Width: pillW, Height: 22}
	view.canvas.RoundedBorder(pillRect, radiusPill, 1, statusBorder, statusBg)
	view.canvas.LabelCenter(ellipsizeStyle(view.canvas, statusTag, pillW-10, pillStyle), pillRect, pillStyle)

	heroTextX := emblem.X + emblem.Width + 14
	heroTextW := max(60, pillRect.X-heroTextX-12)
	heroTop := hero.Y + (hero.Height-view.palette.scaled(36))/2
	view.label(local("端到端加密保险库", "Encrypted Studio Vault"), ui.Rect{X: heroTextX, Y: heroTop, Width: heroTextW, Height: 19}, 13.5, gfx.WeightSemibold, view.palette.ink)
	view.label(local("所有 .msbackup 均在本地以 AES-256-GCM 加密，明文与密钥绝不外泄", "Every .msbackup bundle is sealed locally with AES-256-GCM before leaving this device"), ui.Rect{X: heroTextX, Y: heroTop + 19, Width: heroTextW, Height: 17}, 11, gfx.WeightRegular, view.palette.muted)
	bounds.Y += view.syncHeroH() + view.groupGap()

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

	// Card 2: Cloud Sync (4-column visual provider cards + fields)
	providerRows := view.syncProviderRows()
	tilesH := view.syncProviderTilesH()
	card2 := view.groupSized(bounds, local("云端加密同步", "Cloud Sync"), tilesH+float32(1+providerRows)*rowH+subRowH)
	y = card2.Y
	tilesRow := ui.Rect{X: card2.X + settingsInset, Y: y + 10, Width: card2.Width - 2*settingsInset, Height: tilesH - 20}
	const tileGap = float32(8)
	tileW := max(50, (tilesRow.Width-3*tileGap)/4)
	providers := [...]struct {
		id         gfx.ID
		value      string
		icon       gfx.Icon
		title, sub string
	}{
		{syncProviderNoneID, syncbackup.ProviderNone, icons.SaveAll, local("关闭", "Off"), local("仅本机", "Local only")},
		{syncProviderWebDAVID, syncbackup.ProviderWebDAV, icons.CloudUpload, "WebDAV", local("私有云/坚果云", "Nextcloud/DAV")},
		{syncProviderS3ID, syncbackup.ProviderS3, icons.CloudUpload, "S3", local("R2 / OSS / MinIO", "Object store")},
		{syncProviderGitID, syncbackup.ProviderGit, icons.CodeXml, "Git", local("私有仓库备份", "Git remote")},
	}
	for idx, p := range providers {
		tile := ui.Rect{X: tilesRow.X + float32(idx)*(tileW+tileGap), Y: tilesRow.Y, Width: tileW, Height: tilesRow.Height}
		active := form.provider == p.value
		fill, border, stroke := view.palette.bar, view.palette.border, float32(1)
		titleCol := view.palette.ink
		if active {
			view.canvas.Elevate(tile, radiusMD, gfx.ShadowSM)
			fill = view.palette.elevated.Mix(view.palette.accent, 0.07)
			if view.state.dark {
				fill = view.palette.elevated.Mix(view.palette.accent, 0.16)
			}
			border, stroke = view.palette.accent, 1.5
		} else if !busy && view.canvas.Hovered() == p.id {
			fill = view.palette.hover
			border = view.palette.borderControl
		}
		if busy {
			titleCol = view.palette.inkDisabled
		}
		view.canvas.RoundedBorder(tile, radiusMD, stroke, border, fill)
		dotCol := view.palette.muted
		rightReserve := float32(10)
		if active {
			dotCol = view.palette.accent
			chk := ui.Rect{X: tile.X + tile.Width - 22, Y: tile.Y + 7, Width: 14, Height: 14}
			view.canvas.Rounded(chk, radiusPill, view.palette.accentFill)
			view.canvas.DrawIcon(icons.Check, chk.Inset(gfx.All(2.5)), view.palette.accentInk)
			rightReserve = 26
		}
		view.canvas.DrawIcon(p.icon, ui.Rect{X: tile.X + 10, Y: tile.Y + 8, Width: 13, Height: 13}, dotCol)
		view.label(p.title, ui.Rect{X: tile.X + 27, Y: tile.Y + 5, Width: max(20, tile.Width-27-rightReserve), Height: 18}, 12, gfx.WeightSemibold, titleCol)
		view.label(p.sub, ui.Rect{X: tile.X + 10, Y: tile.Y + 25, Width: tile.Width - 18, Height: 14}, 10.5, gfx.WeightRegular, view.palette.muted)
		val := p.value
		view.control(p.id, p.title, tile, radiusMD, active, !busy, func() {
			form.provider = val
		})
	}
	y += tilesH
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

	bounds.Y += view.headingH() + tilesH + float32(1+providerRows)*rowH + subRowH + view.groupGap()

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

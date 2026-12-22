package main

import (
	"crypto/rand"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/icons"
	"markstack/internal/syncbackup"
)

var (
	settingsSyncID         = controlTree.ID(page, "settings-sync")
	syncPassphraseID       = controlTree.ID(page, "sync-passphrase")
	syncGeneratePassID     = controlTree.ID(page, "sync-passphrase-generate")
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
	syncScopeMediaID       = controlTree.ID(page, "sync-scope-media")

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

type syncForm struct {
	provider            string
	providerOpen        bool
	providerAnchor      ui.Rect
	autoSync            bool
	syncPreferences     bool
	syncAIConfig        bool
	syncWorkspace       bool
	syncMediaAndRich    bool
	fields              map[gfx.ID]*vivaapp.TextInput
	feedback            string
	generatedPassphrase string
	generatedFeedback   toastState
}

func (state *syncState) initSyncForm() {
	cfg := state.cfg
	if cfg.Version == 0 {
		cfg = syncbackup.DefaultConfig()
	}
	sec := state.secrets
	form := &syncForm{
		provider:         cfg.Provider,
		autoSync:         cfg.AutoSync,
		syncPreferences:  cfg.SyncPreferences,
		syncAIConfig:     cfg.SyncAIConfig,
		syncWorkspace:    cfg.SyncWorkspace,
		syncMediaAndRich: cfg.SyncMediaAndRich,
		fields:           make(map[gfx.ID]*vivaapp.TextInput),
		feedback:         state.feedback,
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
		form.fields[id] = &vivaapp.TextInput{Editor: text.NewEditor(value)}
	}
	if state.loadErr != nil {
		form.feedback = state.loadErr.Error()
		state.feedbackTone = feedbackError
	}
	state.form = form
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
	cfg.SyncMediaAndRich = form.syncMediaAndRich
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

func (c syncCoordinator) saveConfig() bool {
	state := c.state
	form := state.sync.form
	if form == nil {
		return false
	}
	if form.composing() {
		state.sync.setSyncFeedback(state.local("请先完成文字输入", "Finish composing text first"), feedbackWarning)
		return false
	}
	cfg, sec := form.build(state.sync.cfg)
	if state.sync.store != nil {
		if err := state.sync.store.Save(cfg, sec); err != nil {
			state.sync.setSyncFeedback(state.local("保存同步配置失败：", "Couldn't save sync config: ")+syncbackup.RedactError(err, sec).Error(), feedbackError)
			return false
		}
	}
	state.sync.cfg, state.sync.secrets, state.sync.loadErr = cfg, sec, nil
	state.sync.setSyncFeedback(state.local("同步与加密配置已保存（密钥以 0600 仅存本地）", "Sync configuration saved (credentials stored locally with 0600 permissions)"), feedbackSuccess)
	return true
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
	// Card 2: Cloud Sync (provider dropdown + provider rows + auto toggle + sync actions + optional conflict row)
	conflictSubRows := 0
	if len(view.state.sync.conflicts) > 0 {
		conflictSubRows = 1
	}
	card2 := view.groupHeight(1+view.syncProviderRows(), 2+conflictSubRows)
	// Card 3: Sync Scope (4 subtitle toggle rows)
	card3 := view.groupHeight(0, 4)
	return card1 + view.groupGap() + card2 + view.groupGap() + card3
}

func (c syncCoordinator) providerLabel(provider string) string {
	state := c.state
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
	coord := syncCoordinator{state: state}
	local := state.local
	form := state.sync.form
	if form == nil {
		state.sync.initSyncForm()
		form = state.sync.form
	}
	busy := state.sync.busy()

	paintSyncField := func(card ui.Rect, y float32, divider bool, id gfx.ID, label, placeholder string, secure bool) {
		ctrlW := min(float32(310), card.Width*0.58)
		area := view.rowAt(card, y, view.rowH(), divider, label, "", ctrlW)
		input := form.fields[id]
		if input == nil || input.Editor == nil {
			return
		}
		if id == syncPassphraseID {
			generateWidth := float32(88)
			generateArea := ui.Rect{X: area.X + area.Width - generateWidth, Y: area.Y, Width: generateWidth, Height: area.Height}
			area.Width -= generateWidth + 8
			view.button(syncGeneratePassID, local("生成口令", "Generate"), generateArea, false, !busy, func() {
				if form.composing() {
					state.sync.setSyncFeedback(local("请先完成文字输入", "Finish composing text first"), feedbackWarning)
					return
				}
				form.generatedPassphrase = rand.Text()
				form.generatedFeedback = toastState{}
				state.sync.setSyncFeedback("", feedbackInfo)
			})
		}
		focused := view.canvas.Focused() == id
		val := input.Editor.String()
		if secure {
			val = input.Editor.CommittedString()
		}
		inputTheme := view.theme
		inputTheme.Metrics.FontSizeM = state.preferences.UISize(12)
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
	view.button(syncExportLocalID, local("导出", "Export"), ui.Rect{X: actionArea.X, Y: actionArea.Y, Width: btnW, Height: actionArea.Height}, false, !busy, coord.exportEncryptedBackup)
	view.button(syncRestoreLocalID, local("恢复", "Restore"), ui.Rect{X: actionArea.X + btnW + 8, Y: actionArea.Y, Width: btnW, Height: actionArea.Height}, false, !busy, coord.restoreEncryptedBackup)

	bounds.Y += view.groupHeight(1, 1) + view.groupGap()

	// Card 2: Cloud Sync (dropdown provider picker + provider fields)
	providerRows := view.syncProviderRows()
	conflictRows := 0
	if len(state.sync.conflicts) > 0 {
		conflictRows = 1
	}
	card2 := view.groupSized(bounds, local("云端加密同步", "Cloud Sync"), float32(1+providerRows)*rowH+float32(2+conflictRows)*subRowH)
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
	caption := coord.providerLabel(form.provider)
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
	autoSub := local("保存文档或修改偏好 15 秒后自动加密同步", "Auto-sync encrypted bundle 15s after changes")
	if view.switchControl(syncAutoToggleID, view.rowAt(card2, y, subRowH, true, autoLabel, autoSub, 48), autoLabel, form.autoSync, !busy) {
		form.autoSync = !form.autoSync
	}
	y += subRowH
	syncSub := local("尚未同步，远端仅存储 AES-256-GCM 密文包", "Never synced; only AES-256-GCM encrypted bundles leave this device")
	if form.provider == syncbackup.ProviderNone {
		syncSub = local("尚未配置同步", "Sync is not configured")
	} else if state.sync.cfg.LastSyncStatus != "" {
		syncSub = state.sync.cfg.LastSyncStatus
	}
	if devCount := len(state.sync.syncStateData.Devices); devCount > 0 && state.sync.cfg.DeviceName != "" {
		syncSub += local(" · 本机 ", " · ") + state.sync.cfg.DeviceName
	}
	syncBtns := view.rowAt(card2, y, subRowH, true, local("同步操作", "Sync Actions"), syncSub, 278)
	view.button(syncSaveID, local("保存", "Save"), ui.Rect{X: syncBtns.X, Y: syncBtns.Y, Width: 72, Height: syncBtns.Height}, false, !busy, func() {
		coord.saveConfig()
	})
	view.button(syncNowID, local("立即同步", "Sync Now"), ui.Rect{X: syncBtns.X + 80, Y: syncBtns.Y, Width: 92, Height: syncBtns.Height}, true, !busy && form.provider != syncbackup.ProviderNone, coord.startSyncNow)
	view.button(syncPullID, local("远端恢复", "Pull"), ui.Rect{X: syncBtns.X + 180, Y: syncBtns.Y, Width: 98, Height: syncBtns.Height}, false, !busy && form.provider != syncbackup.ProviderNone, coord.startSyncRestore)
	if conflictRows > 0 {
		y += subRowH
		cfArea := view.rowAt(card2, y, subRowH, true, local("检测到双端编辑冲突", "Sync Conflicts Detected"), local("本机与远端版本均已安全保留，点击逐行对比合并", "Both versions are preserved safely; compare and merge"), 124)
		view.button(syncConflictOpenID, local("对比并解决", "Resolve"), cfArea, true, !busy, coord.openConflicts)
	}

	bounds.Y += view.groupHeight(1+providerRows, 2+conflictRows) + view.groupGap()

	// Card 3: Sync Content Scope
	card3 := view.groupSized(bounds, local("同步内容", "Sync Scope"), 4*subRowH)
	cy := card3.Y
	pLabel := local("偏好设置", "Preferences")
	pSub := local("外观主题、语言、字号、排版与导出偏好及快捷键", "Appearance, language, writing/export preferences & shortcuts")
	if view.switchControl(syncScopePrefsID, view.rowAt(card3, cy, subRowH, false, pLabel, pSub, 48), pLabel, form.syncPreferences, !busy) {
		form.syncPreferences = !form.syncPreferences
	}
	cy += subRowH
	aLabel := local("AI 助手、MCP 与图片上传配置", "AI Assistant, MCP & Image Upload")
	aSub := local("包含 AI 服务商与模型、MCP 服务/资源及图片上传配置（随密文包加密）", "Includes AI providers, models, MCP & image upload config (encrypted)")
	if view.switchControl(syncScopeAIID, view.rowAt(card3, cy, subRowH, true, aLabel, aSub, 48), aLabel, form.syncAIConfig, !busy) {
		form.syncAIConfig = !form.syncAIConfig
	}
	cy += subRowH
	wLabel := local("当前工作区 Markdown 笔记", "Active workspace Markdown notes")
	wSub := local("备份当前工作区内的 .md 文档（不含隐藏目录）", "Backs up .md notes in the open workspace (excludes dotfiles)")
	if view.switchControl(syncScopeWorkspaceID, view.rowAt(card3, cy, subRowH, true, wLabel, wSub, 48), wLabel, form.syncWorkspace, !busy) {
		form.syncWorkspace = !form.syncWorkspace
	}
	cy += subRowH
	mLabel := local("本地图片附件与 .mh 富文本", "Local image assets & .mh rich notes")
	mSub := local("包含 .mh 富文本与单张 ≤ 5 MB 的本地图片（总计 ≤ 32 MB，免云图床多端不裂图）", "Includes .mh notes and local images ≤ 5 MB each (32 MB total cap)")
	if view.switchControl(syncScopeMediaID, view.rowAt(card3, cy, subRowH, true, mLabel, mSub, 48), mLabel, form.syncMediaAndRich, !busy) {
		form.syncMediaAndRich = !form.syncMediaAndRich
	}
}

func (view settingsView) paintSyncPopover(viewport ui.Rect) {
	form := view.state.sync.form
	if form == nil || !form.providerOpen || form.providerAnchor.Width <= 0 {
		return
	}
	canvas := view.canvas
	local := view.state.local
	busy := view.state.sync.busy()

	canvas.PushLayer(layerSettingsPopover)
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

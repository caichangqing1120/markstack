package main

import (
	"errors"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/secrets"
)

var (
	aiCredentialIDs = [3]gfx.ID{
		controlTree.ID(page, "ai-credential-vault"), controlTree.ID(page, "ai-credential-session"), controlTree.ID(page, "ai-credential-private"),
	}
	imageCredentialIDs = [3]gfx.ID{
		controlTree.ID(page, "image-credential-vault"), controlTree.ID(page, "image-credential-session"), controlTree.ID(page, "image-credential-private"),
	}
)

func credentialFailureText(local func(string, string) string, err error) string {
	switch {
	case errors.Is(err, secrets.ErrCleanup):
		return local("配置已保存，但旧凭据清理失败", "Configuration saved; obsolete credential cleanup failed")
	case errors.Is(err, secrets.ErrUnavailable), errors.Is(err, secrets.ErrDenied):
		return local("系统凭据库不可用或未授权，可在“凭据保存”中选择仅本次会话", "Vault unavailable or access denied; choose Session under Credential storage")
	case errors.Is(err, secrets.ErrMissing):
		return local("本机缺少保存的凭据，请重新授权或恢复加密备份", "Saved credentials are missing on this device; reauthorize or restore an encrypted backup")
	case errors.Is(err, secrets.ErrCorrupt), errors.Is(err, secrets.ErrTooLarge):
		return local("凭据无效或超过大小限制，请重新填写", "Credentials are invalid or too large; enter them again")
	}
	return ""
}

func (view settingsView) credentialStorageHeight() float32 {
	return view.headingH() + 3*view.rowH()
}

func (view settingsView) paintCredentialStorage(bounds ui.Rect, ids [3]gfx.ID, mode string, saved bool, loadErr error, enabled, cliManaged bool, apply func(string)) {
	local := view.state.local
	if mode == "" {
		mode = secrets.ModeVault
	}
	title := local("凭据保存", "Credential storage")
	if cliManaged {
		title = local("API/MCP 凭据保存", "API/MCP credential storage")
	}
	card := view.group(bounds, title, 3)
	view.segments(view.row(card, 0, "", card.Width-2*settingsInset), mode, []settingOption{
		{ids[0], secrets.ModeVault, local("系统凭据库", "System vault"), local("密钥保存在当前系统用户的凭据库", "Save keys in the current user's system credential vault")},
		{ids[1], secrets.ModeSession, local("仅本次会话", "Session only"), local("退出后需要重新输入，不保存密钥", "Keys stay in memory; enter them again after quitting")},
		{ids[2], secrets.ModePrivate, local("私有明文文件", "Private plain file"), local("明确选择后，将密钥明文存入仅当前用户可读的配置文件", "Explicitly store plain-text keys in a configuration file readable only by the current user")},
	}, enabled, apply)
	status := local("尚未保存密钥", "No keys saved")
	explanation := local("跨机器迁移请使用加密备份或重新授权。", "Transfer keys via encrypted backup or reauthorize.")
	switch mode {
	case secrets.ModeVault:
		if saved {
			status = local("已保存在本机系统凭据库", "Saved in this device's vault")
		} else if cliManaged {
			status = local("本地 CLI 无需应用密钥", "Local CLI needs no app API key")
		}
	case secrets.ModeSession:
		status = local("仅在内存中，退出后清除", "Memory only; cleared on quit")
		explanation = local("备份不包含会话密钥；下次打开请重新输入。", "Session keys are excluded from backups; enter them next time.")
	case secrets.ModePrivate:
		status = local("私有配置文件 · 明文", "Private configuration file · plain text")
		explanation = local("密钥以明文保存，文件权限仅限当前用户。", "Keys are plain text; file access is restricted to this user.")
	}
	if cliManaged {
		explanation = local("CLI 登录由 CLI 自行管理；这里仅设置 API/MCP 密钥的保存方式。", "CLI login is managed by the CLI; these options only store API/MCP keys.")
	}
	if loadErr != nil {
		status = credentialFailureText(local, loadErr)
		if status == "" {
			status = local("凭据未就绪，请检查上方提示", "Credentials unavailable; check the notice above")
		}
	}
	view.value(view.row(card, 1, local("凭据状态", "Credential status"), card.Width*0.68), status)
	view.label(explanation, view.cardRow(card, 2), 11, gfx.WeightRegular, view.palette.muted)
}

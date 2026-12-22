package secrets

import "errors"

func FailureText(local func(string, string) string, err error) string {
	switch {
	case errors.Is(err, ErrCleanup):
		return local("配置已保存，但旧凭据清理失败", "Configuration saved; obsolete credential cleanup failed")
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrDenied):
		return local("系统凭据库不可用或未授权，可在“凭据保存”中选择仅本次会话", "Vault unavailable or access denied; choose Session under Credential storage")
	case errors.Is(err, ErrMissing):
		return local("本机缺少保存的凭据，请重新授权或恢复加密备份", "Saved credentials are missing on this device; reauthorize or restore an encrypted backup")
	case errors.Is(err, ErrCorrupt), errors.Is(err, ErrTooLarge):
		return local("凭据无效或超过大小限制，请重新填写", "Credentials are invalid or too large; enter them again")
	}
	return ""
}

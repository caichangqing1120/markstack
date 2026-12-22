package session

import (
	"errors"

	"markstack/internal/i18n"
)

func SnapshotReasonLabel(locale i18n.Locale, reason string) string {
	switch reason {
	case SnapshotReasonAutoSave:
		return i18n.Legacy(locale, "自动保存", "Auto-save")
	case SnapshotReasonBeforeRestore:
		return i18n.Legacy(locale, "恢复前备份", "Pre-restore")
	default:
		return i18n.Legacy(locale, "手动保存", "Saved")
	}
}

func PreferencesErrorText(locale i18n.Locale, err error) string {
	switch {
	case errors.Is(err, ErrUnsafePreferencesPath):
		return i18n.Legacy(locale, "设置文件路径或权限不安全，未更改", "Settings path or permissions are unsafe; no changes made")
	case errors.Is(err, ErrCorruptPreferences):
		return i18n.Legacy(locale, "设置文件已损坏，未覆盖原文件", "Settings file is corrupt; the original was not overwritten")
	default:
		return i18n.Legacy(locale, "设置保存失败：", "Couldn't save settings: ") + err.Error()
	}
}

package updatecoord

import (
	"errors"
	"fmt"
	"strings"

	"github.com/vivaui/viva/update"

	"markstack/internal/buildinfo"
	"markstack/internal/i18n"
	"markstack/internal/updater"
)

func (panel State) StatusText(locale i18n.Locale, channel, source string, configured, installing bool) string {
	local := func(zh, en string) string { return i18n.Legacy(locale, zh, en) }
	switch {
	case installing:
		return local("正在准备安装并重启…", "Preparing to install and restart…")
	case errors.Is(panel.Err, update.ErrManagedExternally):
		return local("此版本由系统管理；请通过包管理器升级。", "Installed by your system. Update it with your package manager.")
	case errors.Is(panel.Err, update.ErrNotWritable):
		return local("应用目录不可写；请手动安装新版。", "The app location is not writable. Install the new version manually.")
	case errors.Is(panel.Err, update.ErrSignature):
		return local("更新签名无法验证，已拒绝。", "Couldn't verify the update signature. Update rejected.")
	case errors.Is(panel.Err, update.ErrChecksum):
		return local("更新包校验和不一致，已拒绝。", "Update checksum verification failed. Update rejected.")
	case errors.Is(panel.Err, updater.ErrNoRelease):
		return local("所选通道尚未发布版本。", "No releases in this update channel yet.")
	case errors.Is(panel.Err, updater.ErrAllSourcesFailed):
		return local("CNB 与 GitHub 双源均连接失败，请检查网络后重试", "Both CNB and GitHub update sources failed")
	case !configured && (panel.Err == nil || errors.Is(panel.Err, updater.ErrNotConfigured)):
		return local("此构建未配置自动升级。", "Updates are not configured for this build.")
	case panel.Err != nil:
		return local("更新失败：", "Update failed: ") + panel.Err.Error()
	}
	switch panel.Phase {
	case Checking:
		return local("正在检查更新…", "Checking for updates…")
	case Current:
		if SelectedUpdateChannel(channel, buildinfo.Channel) != buildinfo.Channel {
			return local("所选通道暂无不低于当前版本的发布。", "No release in this channel at or above your version.")
		}
		return local("已是最新版本", "You're up to date")
	case Available:
		if panel.Offer == nil {
			return local("尚未检查更新", "Not checked yet")
		}
		verTag := "v" + strings.TrimPrefix(panel.Offer.Version, "v")
		_, shortSrc := UpdateSourceLabels(EffectiveUpdateSource(source, !locale.Chinese()), local)
		return local("发现新版本 ", "Update available: ") + verTag + " · " + shortSrc
	case Downloading:
		if panel.Progress.Applying {
			return local("正在应用增量补丁…", "Applying delta patch…")
		}
		verTag := ""
		if panel.Offer != nil && panel.Offer.Version != "" {
			verTag = "v" + strings.TrimPrefix(panel.Offer.Version, "v")
		}
		activeSrc := panel.Progress.Source
		if activeSrc == "" {
			activeSrc = EffectiveUpdateSource(source, !locale.Chinese())
		}
		fullSrc, _ := UpdateSourceLabels(activeSrc, local)
		if panel.Progress.Fallback {
			if verTag != "" {
				return fmt.Sprintf(local("主源不可用，已自动切换至 %[1]s下载 %[2]s…", "Primary unreachable; downloading %[2]s via fallback (%[1]s)…"), fullSrc, verTag)
			}
			return fmt.Sprintf(local("主源不可用，已自动切换至 %s下载…", "Primary unreachable; downloading via fallback (%s)…"), fullSrc)
		}
		if verTag != "" {
			if panel.Progress.Delta {
				return fmt.Sprintf(local("正在从 %[1]s下载 %[2]s 增量补丁…", "Downloading %[2]s delta via %[1]s…"), fullSrc, verTag)
			}
			return fmt.Sprintf(local("正在从 %[1]s下载 %[2]s…", "Downloading %[2]s via %[1]s…"), fullSrc, verTag)
		}
		if panel.Progress.Delta {
			return fmt.Sprintf(local("正在从 %s下载增量补丁…", "Downloading delta patch via %s…"), fullSrc)
		}
		return fmt.Sprintf(local("正在从 %s下载更新包…", "Downloading update via %s…"), fullSrc)
	case Ready:
		if panel.Prepared != nil && panel.Prepared.SourceUsed != "" {
			_, shortSrc := UpdateSourceLabels(panel.Prepared.SourceUsed, local)
			if panel.Prepared.FallbackUsed {
				return fmt.Sprintf(local("已通过备用源（%s）下载并校验完成，可以安装", "Verified via fallback (%s), ready to install"), shortSrc)
			}
			return fmt.Sprintf(local("已从 %s 下载并校验完成，可以安装", "Verified via %s and ready to install"), shortSrc)
		}
		return local("下载并校验完成，可以安装", "Verified and ready to install")
	case Canceled:
		return local("已取消更新", "Update canceled")
	default:
		return local("尚未检查更新", "Not checked yet")
	}
}

func (panel State) ErrorSummary(locale i18n.Locale) (title, detail string) {
	local := func(zh, en string) string { return i18n.Legacy(locale, zh, en) }
	switch {
	case errors.Is(panel.Err, update.ErrManagedExternally):
		return local("此版本由系统包管理器维护", "Managed by system package manager"), local("请使用系统包管理器更新", "Update with your package manager")
	case errors.Is(panel.Err, update.ErrNotWritable):
		return local("应用安装目录不可写", "App location is not writable"), local("请下载新版手动替换安装", "Please install the new version manually")
	case errors.Is(panel.Err, update.ErrSignature):
		return local("更新签名校验未通过，已拒绝安装", "Update signature verification failed"), local("可能存在网络劫持或签名不匹配", "Rejected for security")
	case errors.Is(panel.Err, update.ErrChecksum):
		return local("更新包完整性校验未通过，已拒绝安装", "Update checksum verification failed"), local("下载内容与官方签名清单不一致", "Rejected for security")
	case errors.Is(panel.Err, updater.ErrNoRelease):
		return local("当前更新通道暂无发布版本", "No releases in this channel yet"), ""
	case errors.Is(panel.Err, updater.ErrAllSourcesFailed):
		lower := strings.ToLower(panel.Err.Error())
		switch {
		case strings.Contains(lower, "proxyconnect") || strings.Contains(lower, "socks"):
			return local("代理连接更新源失败，请检查系统代理状态", "Update failed through proxy"), local("CNB 与 GitHub 双源均未通过代理连通，请检查代理软件是否正常运行", "Both CNB and GitHub failed via the configured proxy")
		case strings.Contains(lower, "lookup ") || strings.Contains(lower, "no such host"):
			return local("更新源域名解析失败，请检查网络或代理", "Couldn't resolve update hosts"), local("CNB 与 GitHub 双源均无法解析域名，请检查 DNS 或系统代理设置", "DNS lookup failed for both CNB and GitHub; check network or system proxy")
		case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
			return local("连接 CNB 与 GitHub 更新源均超时", "Both CNB and GitHub update sources timed out"), local("请检查网络连接或系统代理配置后重试", "Check your internet connection or system proxy and retry")
		default:
			return local("CNB 与 GitHub 双源均连接失败，请检查网络后重试", "Both CNB and GitHub update sources failed"), local("请检查网络连接或系统代理配置后重试", "Check your internet connection or system proxy and retry")
		}
	case panel.Err != nil:
		raw := panel.Err.Error()
		lower := strings.ToLower(raw)
		switch {
		case strings.Contains(lower, "timeout"), strings.Contains(lower, "deadline exceeded"):
			return local("连接更新服务器超时", "Update server timed out"), local("请检查网络或代理设置后重试", "Check your network or proxy and try again")
		case strings.Contains(lower, "no such host"), strings.Contains(lower, "connection refused"), strings.Contains(lower, "eof"), strings.Contains(lower, "get \"http"), strings.Contains(lower, "dial "):
			return local("无法连接更新服务器", "Couldn't reach update server"), local("请检查网络连接或代理配置后重试", "Check your internet connection or proxy and retry")
		default:
			return local("检查或下载更新失败", "Update failed"), raw
		}
	}
	return "", ""
}

func (panel State) Highlights(locale i18n.Locale, maxItems int) []string {
	if panel.Offer == nil || panel.Offer.Notes == "" {
		return nil
	}
	preferEn := !locale.Chinese()
	return updater.ExtractReleaseHighlights(panel.Offer.Notes, preferEn, maxItems)
}

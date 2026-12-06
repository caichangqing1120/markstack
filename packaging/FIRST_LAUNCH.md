# First Launch Guide / 首次打开指南（未购买商业签名版）

MarkStack is open-source (Apache-2.0). At this stage we do **not** pay for Apple Developer ID or Windows EV code-signing certificates; macOS builds are **ad-hoc signed** and every release ships a verifiable `SHA256SUMS` file.

MarkStack 为开源项目（Apache-2.0），当前阶段暂未购买商业签名证书；macOS 版本采用 **ad-hoc 本地自签**，每个 Release 均附带可核验的 `SHA256SUMS`。

---

## macOS (including macOS 15 Sequoia & newer)

> On macOS 15+, **Control-click -> Open** no longer bypasses Gatekeeper for unsigned apps. Use either option below:

1. **System Settings (Recommended / 推荐)**
   - Drag `MarkStack.app` into `/Applications` and double-click it once (dismiss the warning dialog with **Done / 完成**).
   - Open **System Settings -> Privacy & Security** (**系统设置 -> 隐私与安全性**), scroll down to **Security**, and click **Open Anyway / 仍要打开** next to MarkStack.
2. **Terminal fallback / 终端命令**
   ```bash
   xattr -dr com.apple.quarantine /Applications/MarkStack.app
   open -a /Applications/MarkStack.app
   ```
3. **Auditable installer script / 可审计安装脚本**（自动校验 `SHA256SUMS`）：
   ```bash
   curl -fsSLO https://raw.githubusercontent.com/caichangqing1120/markstack/main/scripts/install-macos.sh
   less install-macos.sh          # inspect every line before running
   bash install-macos.sh
   ```

## Windows

If **Windows Defender SmartScreen** displays "Windows protected your PC" / "Windows 已保护你的电脑":
1. Verify the downloaded file matches `SHA256SUMS`:
   ```powershell
   Get-FileHash .\markstack-*-windows-amd64-setup.exe -Algorithm SHA256
   ```
2. Click **More info / 更多信息** -> **Run anyway / 仍要运行**.

## Linux

- **Debian / Ubuntu (`.deb`)**: `sudo apt install ./markstack_*.deb`
- **AppImage**: `chmod +x MarkStack-*.AppImage && ./MarkStack-*.AppImage`
- **Tarball (`.tar.gz`)**: extract and run `./markstack`

<div align="center">

<img src="assets/markstack-icon.png" width="96" height="96" alt="墨栈 MarkStack Logo" />

# 墨栈 / MarkStack

**中文优先、中英双语的原生 Markdown 编辑器（Go + Viva）—— 打开即写、不丢字、排版即出版。**

[English](README.md) | 简体中文

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey)](#安装与首次打开)
[![Zero WebView](https://img.shields.io/badge/Runtime-原生%20GPU%20渲染%20%28无%20WebView%29-brightgreen)](#核心亮点)

</div>

---

**墨栈（MarkStack）** 是一款面向 **macOS、Windows 和 Linux** 的本地优先原生 Markdown 编辑器，基于 **Go 1.26** 与 **[Viva](https://github.com/vivaui/viva)** 构建。不依赖 Electron 或 WebView、无需云端账号、零遥测上报，磁盘上的每一个 `.md` 文件始终保持原文逐字节无损。

可直接打开仓库自带的双语长文示例体验：[examples/中文长文示例.md](examples/中文长文示例.md) ｜ [examples/long-form-sample.md](examples/long-form-sample.md)。

## MarkStack for Lithe

[Lithe 社区插件](plugin/lithe/README.md) 提供原生 Markdown 排版标签页。打开本地项目中的 Markdown 文件，从右侧 MarkStack 工具窗口点「打开排版页」。Lithe 加载原生视图 `lib/markstack.dylib`、`lib/markstack.so` 或 `lib/markstack.dll`，并启动包内的本地后端 `bin/backend`（Windows 为 `bin/backend.exe`）。文档读写和保存由 Lithe 管理，无需联网或安装 MarkStack 独立版。

## v1.2.25 更新

- **并排阅读**　用 `⌘⌥P`（Windows 和 Linux 用 `Ctrl+Alt+P`）同时看一篇文章的两处内容，或把另一份文件放在旁边。
- 在参考栏复制一段话，按 `Esc` 回到原来的光标，接着写。想改资料时，点目标位置，再选「在此编辑」。
- 两栏可独立滚动、交换位置，支持左右或上下排列。收起再展开，两边都能从原处继续。
- 修复了阅读长文时工具栏按钮被正文挡住、窄窗口拖动上下分隔线时误选文字的问题。
- **列表连续写作更完整。** Return 续同级，Tab / Shift+Tab 调整层级，Shift+Return 在同一项内换行。中文输入法、任务项、跨层拖选、撤销重做和原文保存保持一致。
- **列表删除更稳更快。** 删除文字、编号、符号或空行后，光标会回到正确的相邻段落，不会误入标题、链接和代码块。长文删除减少了重复全文解析。
- **列表样式面板更顺手。** 样式卡片自动避开当前编辑块。空行编辑时隐藏无关的 gutter 插入按钮，任务 checkbox 会同步更新源文本、画布和辅助功能状态。
- **参考栏更容易跟读。** 并排阅读会高亮参考文档中对应的当前段落，仍支持独立滚动、上下排列和交换位置。

完整内容见[双语更新记录](CHANGELOG.md#v1225)。

## 界面预览

<p align="center">
  <img src="assets/media/preview-editor.png" width="92%" alt="墨栈 MarkStack 中文浅色画布" />
</p>

<details open>
<summary><b>深色模式、英文双语画布、设置工作台与命令面板</b></summary>
<p align="center">
  <img src="assets/media/preview-editor-dark.png" width="48%" alt="墨栈深色画布" />
  <img src="assets/media/preview-editor-en.png" width="48%" alt="MarkStack 英文画布" />
</p>
<p align="center">
  <img src="assets/media/preview-settings.png" width="48%" alt="墨栈设置工作台" />
  <img src="assets/media/preview-palette.png" width="48%" alt="墨栈命令面板" />
</p>
</details>

<p align="center">
  <img src="assets/media/preview-sync.png" width="48%" alt="尚未配置同步的备份与同步设置" />
  <img src="assets/media/preview-passphrase.png" width="48%" alt="生成备份口令弹窗，支持复制、使用与取消" />
</p>

截图中的口令仅为一次性演示值。请妥善保管自己的口令，旧备份仍需对应的原口令。

## 核心亮点

| 维度 | 核心能力 |
| :--- | :--- |
| **1. 打开即写** | 基于 Go + Viva 原生 GPU 渲染（零 WebView / Electron），采用 **纸张优先（Paper-First）** 无边框顶栏（单文档居中展示无 `.md` 后缀标题、打字自动静默淡化、宽屏页内浮动目录、大纲跨层级拖拽重排与子树升降级，以及 `26px` 静默底栏 + `DocInfoCard` 净字数统计卡），配合选中文字即刻弹出的 **`38px` 选区格式胶囊**（覆盖表格单元格行内格式、`*`/`` ` ``/`~`/`=` 智能包裹与 URL 粘贴成链）与分组 `/` 斜杠菜单；首次启动无弹窗向导，自动创建本地 `~/Documents/墨栈`（英文环境 `~/Documents/MarkStack`）示例工作区；内置无锁快照后台索引 `VaultDaemon` 与三端原生文件监听（macOS `kqueue` 脏目录局部扫描 / Linux `inotify` / Windows `ReadDirectoryChangesW`），打字过程不阻塞磁盘扫描。 |
| **2. 不丢字** | 画布编辑均通过经过校验的源区间补丁（`EditRange` / `ApplyPatches`）写回，保留未触及字节、`UTF-8 BOM` 与 `CRLF`/`LF` 换行符；输入法（IME）未提交的组合态文本绝不落盘（已通过 100 组 IME 矩阵用例、300 篇中英双语语料往返测试与 4 个 Go Fuzz 目标验证）；异常崩溃时仅在本地写入脱敏报告（不含正文），下次启动可一键恢复草稿。 |
| **3. 中文优先的中英双语排版** | 零字节污染的 `0.12em` 中英混排视觉微字距、PDF/HTML 导出端 **CLREQ** 标点挤压（全部 / 仅行首尾 / 关闭）与行首行尾禁则（画布保持原生字宽以确保点击编辑零跳动）、可选且兼容 IME 的智能标点、统一本地校对流（默认关闭的盘古空格选项、引号风格校验、工作区 `.markstack/writing-terms.md` 术语库及保留 `……` / `——` 的重复标点检查）、有界常驻 Worker 的零 CGO 原生离线英文拼写检查（macOS `NSSpellChecker`、Windows `ISpellChecker` COM、Linux `libhunspell` 并支持优雅降级），以及基于 `purego` 的 macOS 剪贴板零 CGO 富文本读取（`cmd/markstack/clipboard_html_read_darwin.go` 零 `import "C"`；仓库在 macOS 仍保留 2 处既有平台 CGO 桥接：`cmd/markstack/locale_darwin.go` 系统语言探测与 `internal/workspace/trash_darwin.go` 废纸篓，均配备非 CGO 兜底实现，且 Viva macOS GUI 运行时本身需要 CGO，故不宣称全仓零 CGO）。 |
| **4. 一键发布与多格式导出** | 顶栏独立可视化导出卡片提供 **`[PDF]` / `[DOCX]` / `[HTML]` 格式磁贴**，支持一键 **复制到公众号**（纯内联 `style`，零 `<style>`/`class`，保留内联 `<svg>` 公式与图表，汇总待上传本地图片并预留图床上传回调）、**复制到知乎**（严格标签白名单 + `data-formula` 公式）与 **复制富文本（通用）**（含快捷风格芯片）；纯 Go **PDF** 导出内置 Noto Sans SC 与 **JetBrains Mono** 等宽代码字体（中英混排自动回退）、系统黑体**真粗体**标题（缺字自动回退）、**文内双向锚点内链**（`#heading` 与脚注往返跳转）、自适应表格列宽、自动图表编号（学术预设默认开启，其余可选）、`U+FFFF` 以上补充平面矢量轮廓回退（含 `/ActualText`），覆盖 **5 套模板**（标准 / 紧凑 / 技术 / 学术 / **公文版心预设** 156×225 mm，支持系统宋体按需提取、OS/2 `fsType` 授权校验及可选 Emoji 替换）；**DOCX** 导出支持**原生页底脚注**（`word/footnotes.xml`）与 **`PAGE` / `NUMPAGES` 页脚页码域**；同时支持离线自包含 **HTML** 与多章**合订成书**（章节净字数、原子持久化 `SUMMARY.md`、出版预览集成、异步导出及 `GB/T 7714` / `APA` BibTeX 尾注）。 |

## 实测性能基线

以下在 **Apple M4（macOS，Go 1.26）** 上通过两组可复现的无头性能门禁，分别测得**源码模式**与**排版画布中文 IME**实测数据：

### 源码模式（`TestPerfGateMatrix`）

复现命令：`go test -tags 'vivahead perfgate' ./cmd/markstack -count=1 -run '^TestPerfGateMatrix$'`

| 指标 | 实测值（M4 无头，源码模式） | 门禁预算 |
| :--- | :---: | :---: |
| 模型初始化至可交互首帧（无头） | `43.8 ms` | `< 400 ms` |
| `100 KB` 文档输入延迟（p99） | `0.038 ms` | `< 8 ms` |
| `1 MiB` 文档输入延迟（p99） | `0.265 ms` | `< 16 ms` |
| 打开 `5 MiB` Markdown 文档 | `91.6 ms` | `< 1 s` |
| 5,000 篇工作区 `[[` 双链补全（p99） | `0.625 ms`（UI 线程 `0` 次 FS 调用） | `< 16 ms` |
| 打开 10 个标签页空载堆内存 | `47.7 MiB` | `< 200 MiB` |

### 排版画布中文 IME 组合（`TestRenderedIMEPerfGate`）

复现命令：`go test -tags 'vivahead perfgate' ./cmd/markstack -run '^TestRenderedIMEPerfGate$' -v -count=1 -p=1`（`renderedMode` 中段普通段落 200 步组合态实测，同时校验每步 `0` 次全文重解析、`0` 次图片重扫、`1` 次活动块局部排版）：

| 指标 | 实测值（M4 无头，`renderedMode`） | 门禁预算 |
| :--- | :---: | :---: |
| `100 KiB` 文档中文 IME 组合（p99） | `0.267 ms`（`266.7 µs`，`243 allocs/op`，`11.2 KiB/op`） | `< 8 ms` |
| `1 MiB` 文档中文 IME 组合（p99） | `0.244 ms`（`244.4 µs`，`243 allocs/op`，`11.3 KiB/op`） | `< 16 ms` |
| `1 MiB` 图文混排文档中文 IME 组合（p99） | `0.262 ms`（`261.5 µs`，`277 allocs/op`，`12.8 KiB/op`） | `< 16 ms` |
| `5 MiB` 文档中文 IME 组合（p95） | `0.190 ms`（`190.0 µs`，p99 `0.288 ms`，`243 allocs/op`，`11.4 KiB/op`） | `< 33 ms` |

> 上述结果为 Apple M4 无头 `vivahead` 自动化测试数据；真实 GUI 启动与帧率会随操作系统、缩放比例与系统字体略有差异。可附加 `--measure-startup` 参数在本机测量实际 GUI 启动耗时。

## 进阶能力与实验室（Labs）

为了在保留全部既有代码的同时让主写作界面保持专注克制，功能按以下两层组织：

### 内置进阶能力

- **单画布 HTML 与方言融合**：标准 `.md` 直接渲染 `<mark>`、`<kbd>`、`<span style>`、`<details><summary>`、HTML `<table>`、`<picture>`、`<center>`/`<div align>`、`<img width align>`、Setext 标题、`:emoji:` 短码、`{#id}` 标题锚点及 VitePress / Docusaurus / MkDocs 容器（`:::`、`!!!`、`???`、可交互 `::: code-group` 与 `=== "Tab"` 代码标签卡），并支持只读卡片一键原位源码微编辑（历史 `.mh` 文档继续兼容打开与编辑）。
- **离线公式与矢量 Mermaid**：纯 Go 渲染 LaTeX 数学公式（支持 `$`/`$$`、`\(...\)`、`\[...\]`、`\begin{...}` 及 `\substack`、模运算等学术宏）与 **13 类 Mermaid 图表**（`flowchart`、`sequenceDiagram`、`stateDiagram-v2`、`classDiagram`、`erDiagram`、`pie`、`mindmap`、`gantt`、`timeline`、`journey`、`quadrantChart`、`gitGraph`、`xychart-beta`）。
- **47+ 代码高亮与 8 套全工作台主题**：基于 `chroma/v2`，提供 **浅色 / 深色 / 跟随系统** 三态模式、**8 套日夜成对全工作台主题**（素纸、宣暖、云雾、松烟、石墨、樱染、琥珀、北境，带 2×4 微缩工作台预览卡）、`.markstack/themes/*.json` 自定义主题包与无衬线/衬线/等宽三档正文字体实时排版预览。
- **并排阅读**　从「显示 → 并排阅读」查看同一份 Markdown 的两处内容，或在文件树中将鼠标移到另一份文件上，点击「在旁边打开」。两栏独立滚动。在参考栏里复制文字，按 `Esc` 回到刚才的光标处继续写。想改另一边，先点正文中的位置，再点「在此编辑」。同一份文稿共享草稿和撤销记录。收起再展开可回到原处。源码与排版联动请选「源码与预览」。
- **本地知识库与多窗口**：`[[` 双链补全（支持中文拼音首字母）、`![[笔记#章节]]` 嵌入预览、反向链接、支持**未保存脏文件内存匹配**与命中高亮跳转的工作区搜索、跨文件正则 `$1` 多文件 Diff **预览替换**、大纲跨层级拖拽重排与子树升降级、本地历史词级 Diff 与划词复制、可自定义今日日记模板（全局与 `.markstack/templates/daily.md`）、全局灵感速记（`Alt + Shift + Space`）、原生多窗口拆出及本地/HTTP/S3 图片上传。
- **AI 共写与端到端加密同步**：支持云端 API 与本地 CLI 服务商，改写拆分为逐句段 Diff（`✓ 采纳` / `✕ 驳回`），附带文档对话支持一键 **对比替换** 全文，并内置 `Mermaid` 流程图 / 时序图 / 思维导图模板；内置 AES-256-GCM `.msbackup` 加密备份及 WebDAV / S3 / Git 增量三向冲突合并同步。
- **CLI MCP Stdio**：`--mcp-stdio` 命令行模式始终可用（例如 `codex mcp add markstack -- "/墨栈绝对路径" --mcp-stdio`）。

### 实验室功能（默认关闭，按需开启）

以下 6 项功能可在 **设置 → 实验室（Labs）** 中独立开启（`settings.json` v5 自动无损迁移历史配置、`aiGhostText` 开关及 v4→v5 `Primary + F` 默认快捷键）：

- **知识图谱（Graph）** — 局部与全库交互式图谱，支持异步加载，关闭时零后台图谱重建。
- **AI 行内幽灵续写（Ghost Text）** — 静默行内续写建议（行尾停顿触发；段中可按 `Alt + \` 或 `Alt + Space` 手动唤醒；`Primary + Right` 逐词 / `Tab` 整句采纳）。
- **书稿一致性审计（Manuscript Consistency Audit）** — 在合订成书中本地检查跨章断链、重复标题锚点、术语违规与大小写漂移；关闭时零入口、零后台扫描。
- **本地 MCP HTTP 服务** — 回环 `POST /mcp`（`127.0.0.1:27182`），关闭时不监听任何端口。
- **CSV / TSV 表格视图** — 原位双向网格编辑；关闭时以纯文本方式打开。
- **专注计时器（Focus Timer）** — 统计浮层内的 `25:00` 倒计时。

## 常用快捷键

> `Primary` 在 macOS 为 `⌘`（Command），在 Windows / Linux 为 `Ctrl`；所有快捷键均可在 **设置 → 快捷键** 中自定义。

| 功能 | 默认快捷键 |
| :--- | :--- |
| `540px` 全局命令面板（输入 `#` 跳转章节） | `Primary + Shift + P` |
| 快速打开文件 / 切换标签 | `Primary + P` |
| 显示 / 隐藏顶部常驻格式工具栏 | `Primary + Shift + M` |
| 展开或收起并排阅读 | `Primary + Alt + P`（macOS 用 `⌘ + ⌥ + P`） |
| 在旁边打开大纲标题、快速打开的文件或查找命中 | `Alt + Enter`（macOS 用 `⌥ + Return`） |
| 切换源码 / 源码与预览 / 锁定阅读模式 | `Primary + Alt + 1` / `2` / `3` |
| 保存 / 另存为 | `Primary + S` / `Primary + Shift + S` |
| 全局灵感速记窗（追加至今日日记） | `Alt + Shift + Space` |
| 打开今日日记 | `Primary + Alt + Y` |
| AI 快捷写作栏 | `Primary + J` |
| 文内查找与替换 / 全库搜索与预览替换 / 筛选文件名 | `Primary + F` / `Primary + Shift + F` / `Primary + Alt + F` |
| 打开设置 | `Primary + ,` |
| 切换第 1–9 个标签页 | `Alt + 1..9` |

## 隐私与本地诊断

- **零遥测、零自动联网上报。** 除非你主动检查更新或配置了第三方服务（AI、云同步、图床），否则 MarkStack 不发起任何网络请求。
- 基础本地计数（启动次数、模式切换、导出次数、崩溃次数）仅以 `0600` 权限保存在本机 JSON 文件中。
- 崩溃报告会自动对本机路径与用户名做哈希脱敏，**仅记录** panic 类型、调用栈与最近 20 条操作 ID，绝不采集文档正文。
- 如需反馈问题，可通过 **设置 → 关于与更新**、全局命令面板（`Primary + Shift + P`）或 macOS **帮助** 菜单中的 **导出诊断报告** / **问题反馈** 自行审阅后提交。

## 安装与首次打开

- **下载地址（双源同步，共享同一 Ed25519 签名与 `SHA256SUMS`）**：[**CNB 国内高速镜像**](https://cnb.cool/caichangqing1120/markstack/-/releases) ｜ [**GitHub Releases 官方源**](https://github.com/caichangqing1120/markstack/releases/latest)（应用内 **设置 → 关于与更新** 支持切换 **CNB 国内源 / GitHub 官方源**，检查更新与增量/全量下载均支持单源失败自动无感回退至另一源）。

当前预编译安装包暂未购买 Apple Developer ID 或 Windows 商业代码签名证书（macOS 采用 **ad-hoc 本地自签**）。每个 Release 均附带可核验的 `SHA256SUMS`，完整说明见 [packaging/FIRST_LAUNCH.md](packaging/FIRST_LAUNCH.md)。

- **macOS（含 macOS 15 Sequoia 及以上）**：
  > macOS 15+ 已取消「右键 → 打开」直接绕过 Gatekeeper 的入口，请按以下任一方式打开：
  1. 将 `MarkStack.app` 拖入 `/Applications` 并双击一次（警告弹窗点击 **完成**）。
  2. 打开 **系统设置 → 隐私与安全性**，滚动到 **安全性** 一栏，点击 MarkStack 旁的 **仍要打开**。
  3. 或在核对 `SHA256SUMS` 后于终端移除隔离属性：
     ```sh
     xattr -dr com.apple.quarantine /Applications/MarkStack.app
     open -a /Applications/MarkStack.app
     ```
  4. 或审阅后运行可审计安装脚本（自动校验 SHA-256，支持 `CNB / GitHub` 双向失败自动回退）：
     ```sh
     # 国内推荐 CNB 镜像（也可使用 https://raw.githubusercontent.com/caichangqing1120/markstack/main/scripts/install-macos.sh）
     curl -fsSLO https://cnb.cool/caichangqing1120/markstack/-/git/raw/main/scripts/install-macos.sh
     less install-macos.sh
     bash install-macos.sh --source cnb
     ```
- **Windows**：先用 `Get-FileHash` 核验 `SHA256SUMS`，如 SmartScreen 提示保护，点击 **更多信息 → 仍要运行**（亦提供绿色便携 `.zip`）。
- **Linux**：GitHub Releases 与 CNB 镜像均提供 `.deb`（`sudo apt install ./markstack_*.deb`）与 `.tar.gz` 安装包；如需 AppImage，可通过 `scripts/package-appimage.sh` 在本地打包后运行（`chmod +x MarkStack-*.AppImage && ./MarkStack-*.AppImage`）。
- **包管理器模板**：自建源模板位于 [packaging/homebrew/markstack.rb](packaging/homebrew/markstack.rb)、[packaging/scoop/markstack.json](packaging/scoop/markstack.json) 与 [packaging/winget/caichangqing1120.MarkStack.yaml](packaging/winget/caichangqing1120.MarkStack.yaml)。未产出真实发布 `SHA256SUMS` 前，仓库内模板有意保留占位符（绝不写入假哈希）；发布时可通过 `node scripts/sync-packaging-manifests.mjs --version <semver> --checksums <SHA256SUMS> [--check]` 同步并校验。

## 源码构建与验证

需要 **Go 1.26+** 及 Viva 所需的平台基础环境。

```sh
# 从源码运行
go run ./cmd/markstack
go run ./cmd/markstack ./examples

# 运行单元测试与 vivahead 无头验收
go test -race ./internal/... -count=1
go test -tags vivahead ./cmd/markstack -count=1

# 验证三端编译与 internal 纯 Go 零 CGO 构建（注：Viva macOS GUI 运行时及 locale_darwin.go / trash_darwin.go 在 darwin 使用 CGO）
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build ./internal/...
GOOS=windows GOARCH=amd64 go build ./...
GOOS=linux GOARCH=amd64 go build ./...

# 运行无头性能门禁（源码模式与排版画布中文 IME）
go test -tags 'vivahead perfgate' ./cmd/markstack -count=1 -p=1 -run '^TestPerfGateMatrix$'
go test -tags 'vivahead perfgate' ./cmd/markstack -count=1 -p=1 -v -run '^TestRenderedIMEPerfGate$'

# 验证中英文 README 结构一致与打包清单同步脚本
node scripts/check-readme-parity.cjs
node --test scripts/sync-packaging-manifests.test.mjs

# 本地无签名打包
bash scripts/package.sh --no-sign
bash scripts/package-linux.sh --no-sign amd64
bash scripts/package-appimage.sh amd64 1.2.7 build
bash scripts/package-windows.sh --no-sign amd64
```

## 开源协议

墨栈（MarkStack）采用 **[Apache License 2.0](LICENSE)** 开源协议。

内置资源与第三方开源依赖均遵循各自许可协议：
- **Noto Sans SC Regular**（PDF 导出内置中文字体）：[SIL Open Font License 1.1](internal/bundledfont/font/OFL.txt)
- 桌面端内置的 [JetBrains Mono](assets/fonts/OFL.txt) 和 [Open Sans](assets/fonts/OpenSans-OFL.txt) 遵循 SIL Open Font License 1.1。
- **Lucide Icons**：[ISC License](assets/lucide/LICENSE)
- **MarkVerse 功能图标**（改编）与**多语言词条参考**：分别保留[图标](assets/markverse-icons/LICENSE)和[多语言词条](internal/i18n/LICENSE.markverse)的 MIT 声明，详见[第三方声明](THIRD-PARTY-NOTICES.txt)。
- **Viva**、**Chroma**、**Goldmark**、**go-pdf/fpdf**、**purego** 及 [go.mod](go.mod) 中声明的其他 Go 开源依赖。

## 社区交流

[![LINUX DO 社区](assets/badge-linuxdo.svg)](https://linux.do/)

墨栈认可 LINUX DO 社区，感谢社区提供开源项目交流与分享的平台。

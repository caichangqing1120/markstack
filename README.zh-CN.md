<div align="center">

<img src="assets/markstack-icon.png" width="96" height="96" alt="墨栈 MarkStack Logo" />

# 墨栈 / MarkStack

**基于 Go 与 Viva 打造的极速、本地优先、跨平台原生 Markdown 文档工作区。**

[English](README.md) | 简体中文

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey)](#构建与打包)
[![Zero WebView](https://img.shields.io/badge/Runtime-原生%20GPU%20渲染%20%28无%20WebView%29-brightgreen)](#核心亮点)

</div>

---

**墨栈（MarkStack）** 是一款使用 **Go 1.26** 与 **[Viva](https://github.com/vivaui/viva)** 原生构建的本地优先 Markdown 写作工作区。不依赖 Electron 或 WebView、无需账号与云端锁定，在 **macOS、Windows 和 Linux** 上提供原生 GPU 排版、离线公式与图表渲染、端到端加密多云同步、专业 PDF/DOCX/HTML/PNG 导出以及本地知识库管理体验。

## 界面预览

<p align="center">
  <img src="assets/media/preview-editor.png" width="92%" alt="墨栈 MarkStack 主界面" />
</p>

<details open>
<summary><b>现代设置页（6 套主题色样）& 全局命令面板</b></summary>
<p align="center">
  <img src="assets/media/preview-settings.png" width="48%" alt="墨栈设置页" />
  <img src="assets/media/preview-palette.png" width="48%" alt="墨栈命令面板" />
</p>
</details>

## 核心亮点

| 模块 | 能力介绍 |
| :--- | :--- |
| **四态无缝写作与日记模板** | 支持 **排版（所见即所得）/ 源码 / 分栏 / 沉浸阅读** 一键切换，单文档启动自动进入无打扰纯纸模式；内置 **今日日记**（`Primary + Alt + Y`）与 `.markstack/templates/*.md` 自定义变量模板（`{{date}}`/`{{time}}`/`{{weekday}}`/`{{title}}`）、`/` 斜杠菜单、YAML Front Matter 标签胶囊展示、选区浮动格式条与打字机/专注模式。 |
| **出版级离线公式与主题图表** | 纯 Go 原生离线渲染 **LaTeX 数学公式**（数学变量斜体、标准算符间距、支持 `aligned`、`cases`、`mathbb`、`mathcal`、`mathbf`、`text`、`binom`、高次根式与重音符）与 **主题化圆角 Mermaid 矢量图表**（`flowchart`、`sequenceDiagram`、`stateDiagram`、`classDiagram`、`erDiagram`、`pie`），零 WebView、100% 离线可用。 |
| **47+ 主流代码语法高亮** | 基于 `chroma/v2` 为 Markdown 围栏代码块、独立源码文件、**AI 对话代码卡片** 与 **PDF / HTML 导出** 提供语法高亮，全面覆盖 `Go`、`Rust`、`Python`、`TypeScript`、`Java`、`C/C++`、`C#`、`SQL`（`mysql`、`postgresql`、`plsql`、`sqlite`）、`YAML`、`TOML`、`Dockerfile`、`Nginx`、`GraphQL`、`Protobuf`、`Diff`、`PowerShell` 等。 |
| **专业 PDF / DOCX / HTML / PNG 导出** | 纯 Go 导出 **PDF**（内置 Noto Sans SC 中文字体、页眉页脚页码、`标准/紧凑/正式` 三种版式、可点击 `[TOC]` 与 `/Outlines` 书签、带高亮及自动折行分页的代码块）；**DOCX**（保留 Word 原生六级标题大纲与内嵌图片）；CSP 安全自包含 **HTML**（根据首个标题生成 `<title>`、代码高亮与暗色模式自适应）；三端统一支持 **长图 PNG 导出** 与 **4 套富文本复制主题**（经典 / 科技蓝 / 社论红 / 暗夜）。 |
| **6 套阅读主题与三档正文字体** | 浅色/深色双外观搭配 6 套阅读主题（`标准`、`柔和`、`GitHub`、`羊皮纸`、`典雅`、`Nord`），支持 **系统无衬线 / 出版衬线（宋·明·Georgia） / 等宽打字机** 三档正文字体（贯穿编辑与 HTML 导出）、实时排版预览卡、中英双语界面与 **写作字数目标**。 |
| **双链知识库、结构化检索与目录监听** | 支持 `[[` 双链补全、**反向链接** 与未链接提及一键转化；工作区目录实时监听外部 Git / AI CLI 文件增删自动刷新；工作区搜索支持 `tag:`、`path:`、`title:` 过滤算子；内置 **本地历史版本** 双栏 Diff 与 **图片资源管理** 实时预览清理。 |
| **命令面板 v2 与快捷方式定制** | `Primary + P` 快速打开工作区文件（支持 `.md`、`.mh` 与源码文件），输入 `>` 切换命令面板、`#` 查看带层级缩进徽标与行号的当前文档标题；支持全文搜索（`Primary + Shift + F`）及全自定义快捷键录制、冲突检测与保留键明确提示。 |
| **本地图片管理与云端上传** | 默认粘贴图片保存在本地 `assets/` 目录；也可在 **设置 → 图片上传** 配置自定义 HTTP 上传接口或 S3 兼容对象存储（阿里云 OSS、Cloudflare R2、AWS S3、MinIO），断网可一键存回本地，`0600` 权限本地保存凭证。 |

排版模式中通过 **段落 → 标题居中**（或标题右键菜单）直接居中，无需输入空格。文件仍保留 `#` 标题，并在同一行使用不可见的 `<!-- markstack:heading-center -->` 标记保存对齐；其他 Markdown 编辑器仍能识别标题，但不一定显示居中。

## 加密备份与多端云同步

在 **设置 → 备份与同步** 中可随时导出/恢复本地 **AES-256-GCM** 加密 `.msbackup` 保险库，或配置 **WebDAV / S3 / Git** 多端云同步：
- **增量内容寻址加密与三向冲突合并**：S3 / Git / WebDAV 目录模式采用内容寻址加密分块去重（仅传输新增或变更文件块，支持删除墓碑同步与多设备身份记录）；双端并发修改同一篇笔记时**绝不静默覆盖**，自动保留冲突副本并提供内置 **逐行 Diff 冲突合并器**（一键保留本机 / 采用远端 / 同时保留两份）。
- **后台自动同步**：开启「后台自动同步」后，保存文档、自动保存或修改偏好设置将在 15 秒防抖后自动加密同步；关闭设置面板不中断同步，退出应用时优雅等待收口。
- **精细控制同步内容**：独立开关控制 **偏好设置**（外观主题、语言、字号、排版与导出偏好及快捷键）、**AI 助手、MCP 与图片上传配置**（含模型与上传配置）、**当前工作区 Markdown 笔记**（`.md` 文档），以及可选的 **本地图片附件与 `.mh` 富文本**（单张 ≤ 5 MB、总计 ≤ 32 MB，不配云图床也能多端同步不裂图）。

## AI 助手与本地 MCP 服务

在 **设置 → AI 助手** 中可添加并切换云端 API（OpenAI Chat、OpenAI Responses、Anthropic Messages、Ollama Chat）或本地 CLI 服务商（Claude Code、Codex、OpenCode、Pi、Qoder），自动探测可用模型并在右侧面板或画布内联写作栏中调用：
- **结构化 AI 对话与知识库自动溯源**：回复代码块支持语法高亮、复制与插入；在工作区内提问时自动基于 **BM25 检索相关笔记** 并渲染可点击跳转的 `[[笔记名]]` 引用胶囊；所有文档改写均经过按段 Diff 审阅卡片确认后生效。
- **全工作区本地 MCP 服务**：在 **设置 → MCP** 启用本地服务后，Claude Desktop、Cursor、Claude Code、Codex、OpenCode、VS Code、Windsurf、Antigravity 可通过 `--mcp-stdio` 或回环 HTTP（`POST /mcp`，默认端口 `27182`）调用 `read_workspace_file` 读取任意工作区文档，或通过 `propose_workspace_edit` 跨文件提交人工审阅修改提案；对话中亦可通过 `@ 引用` 接入外部只读 MCP 资源。
  - **Codex** — 使用复制配置中的程序路径执行 `codex mcp add markstack -- "/墨栈程序的绝对路径" --mcp-stdio`。

## 常用快捷键

> `Primary` 在 macOS 为 `⌘`（Command），在 Windows / Linux 为 `Ctrl`；所有键位均可在 **设置 → 快捷键** 中自定义。

| 功能 | 默认快捷键 |
| :--- | :--- |
| 全局命令面板 | `Primary + Shift + P` |
| 快速打开文件 / 切换标签 | `Primary + P` |
| 打开今日日记 | `Primary + Alt + Y` |
| 打开设置 | `Primary + ,` |
| 保存 / 另存为 | `Primary + S` / `Primary + Shift + S` |
| 快速切换第 1–9 个标签页 | `Alt + 1..9` |
| 源码 / 分栏 / 阅读模式 | `Primary + Alt + 1` / `2` / `3` |
| 筛选文件名 / 工作区全文搜 / 文内查找 | `Primary + F` / `Primary + Shift + F` / `Primary + Alt + F` |

## 安装与首次打开（未签名版本）

当前预编译安装包暂未购买 Apple 公证或 Windows 代码签名证书，应用内增量更新通过签名发布源独立校验完整包与差分补丁；首次打开如遇系统拦截可按以下方式放行：

- **macOS**：将 `MarkStack.app` 拖入「应用程序（`/Applications`）」后，如提示“已损坏，无法打开”或“无法验证开发者”，在终端执行以下快捷命令移除隔离属性即可正常打开：
  ```sh
  xattr -dr com.apple.quarantine /Applications/MarkStack.app
  open /Applications/MarkStack.app
  ```
- **Windows**：若 SmartScreen 弹出保护提示，点击 **更多信息** → **仍要运行**（也可直接解压使用便携版 `.zip`）。
- **Linux**：使用以下命令安装 `.deb` 包：
  ```sh
  sudo apt install ./markstack_*.deb
  ```

## 构建与打包

需要 **Go 1.26+** 及 Viva 所需的平台基础环境。

```sh
# 从源码运行
go run ./cmd/markstack
go run ./cmd/markstack ./examples

# 运行全量测试（原生 & vivahead 无头模式）
go test ./...
go test -tags vivahead ./...

# 打包 macOS 本地应用（未签名）
bash scripts/package.sh --no-sign

# 打包 Linux .deb / Windows .exe 与便携 .zip
bash scripts/package-linux.sh --no-sign amd64
bash scripts/package-windows.sh --no-sign amd64
```

## 开源协议

墨栈（MarkStack）采用 **[Apache License 2.0](LICENSE)** 开源协议。

内置资源与第三方开源依赖均遵循各自许可协议：
- **Noto Sans SC Regular**（PDF 导出内置中文字体）：[SIL Open Font License 1.1](internal/exportpdf/font/OFL.txt)
- **Lucide Icons**：[ISC License](assets/lucide/LICENSE)
- **Viva**、**Chroma**、**Goldmark**、**go-pdf/fpdf** 及 `go.mod` 中声明的其他 Go 开源依赖

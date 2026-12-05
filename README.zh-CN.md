<div align="center">

<img src="assets/markstack-icon.png" width="96" height="96" alt="墨栈 MarkStack Logo" />

# 墨栈 / MarkStack

**基于 Go 与 Viva 打造的极速、本地优先、跨平台原生 Markdown 与知识写作工作室。**

[English](README.md) | 简体中文

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey)](#构建与打包)
[![Zero WebView](https://img.shields.io/badge/Runtime-原生%20GPU%20渲染%20%28无%20WebView%29-brightgreen)](#核心亮点)

<p>
  <a href="https://linux.do"><img src="assets/badge-linuxdo.svg" alt="LINUX DO Community" /></a>
</p>

</div>

---

**墨栈（MarkStack）** 是一款使用 **Go 1.26** 与 **[Viva](https://github.com/vivaui/viva)** 原生构建的本地优先 Markdown 与知识写作工作室。不依赖 Electron 或 WebView、无需账号与云端锁定，在 **macOS、Windows 和 Linux** 上提供 120Hz 原生 GPU 排版、单画布 HTML 深度融合、5 万篇规模零断崖知识库索引、离线公式与全家族 Mermaid 图表、逐句精准 AI 共写、端到端加密多云同步及多章成书出版体验。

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
| **统一单画布与原生 HTML 融合** | 顶栏精简收敛为 **画布 / 源码 / 锁定** 三态切换（分栏模式收纳至「显示」菜单）；标准 `.md` 直接原生渲染 `<mark>` 荧光标记、3D 立体 `<kbd>` 键帽、深浅色自适应 `<span style>` / `<font color>`、可点击折叠 `<details><summary>`、内嵌 HTML `<table>`、`<center>` / `<div align>` 与 `<img width align>`；画布态实时展开 `![[笔记#章节]]` **嵌入卡片**（磁盘零字节污染）；YAML Front Matter 升级为结构化 **Properties 属性行**（布尔值一键点击切换、`#标签` 胶囊）；内置 **原位局部源码抽屉**（不切离画布直接改块源码）、左边距 `⋮⋮` **块级操作与拖拽重排手柄**，以及零污染 `0.12em` **中英混排视觉微字距**。 |
| **5 万篇零断崖守护、物理图谱与双向 CSV** | 常驻内存增量索引 **`VaultDaemon`** 消除文件数截断悬崖（支撑 **50,000+** 篇笔记），全模式支持 `< 2ms` `[[` 双链补全（含 `[[jgsj` 中文拼音首字母匹配）；右侧局部图谱与全库 **知识图谱** 支持 **`1-hop` 邻域聚光灯高亮** 与节点拖拽弹簧牵引；支持 `Primary + 悬停` 双链/脚注即时预览卡；打开 `.csv` / `.tsv` 可一键进入 **原位双向表格网格**（支持智能数值/日期列排序、`SUM`/`AVG` 汇总行，按 `Primary + S` 保留 UTF-8 BOM 与 CRLF 无损写回原 CSV）。 |
| **出版级离线公式与 8 类全家族 Mermaid** | 纯 Go 原生离线渲染 **LaTeX 数学公式**（数学变量斜体、标准算符间距、支持 `aligned`、`cases`、`mathbb`、`mathcal`、`mathbf`、`text`、`binom`、高次根式与重音符）与 **主题化高对比矢量 Mermaid**（完整覆盖 `flowchart`、`sequenceDiagram`、`stateDiagram-v2`、`classDiagram`、`erDiagram`、`pie`、**`mindmap` 思维导图** 与 **`gantt` 甘特图**），零 WebView、100% 离线可用。 |
| **多章合订成书与专业多格式导出** | 内置 **多章成书合订器（Manuscript Binder）**，自动解析 `SUMMARY.md` 章节编排、重写相对图片路径并合并工作区 `.bib` BibTeX `[@key]` 文献尾注，一键编译单本带总目录的 **PDF** 或 **DOCX**；同时支持单篇纯 Go **PDF**（内置 Noto Sans SC 字体、页眉页脚页码、`[TOC]` 与书签）、**DOCX**、离线自包含 **HTML**、**长图 / 分享卡片 PNG** 及 **4 套富文本复制主题**。 |
| **47+ 代码语法高亮与定制主题生态** | 基于 `chroma/v2` 覆盖围栏代码块、独立源码文件、AI 代码卡片与导出；浅色/深色搭配 6 套内置阅读主题与 `.markstack/themes/*.json` 自定义主题包，支持 **系统无衬线 / 出版衬线 / 等宽打字机** 三档正文字体、写作字数目标进度条与 `25:00` 静默专注倒计时。 |
| **全局灵感速记、原生多窗与便携模式** | 系统全局快捷键 **`Alt + Shift + Space` 唤醒灵感速记窗**，回车即刻将 `- HH:MM` 闪念追加至今日日记 `daily/YYYY-MM-DD.md` 且不打断当前文档；基于 `OpenContentWindow` + `SingleInstance` 实现 **单进程原生多窗口拆出** 与系统双击 `.md/.markdown/.mdx/.csv/.tsv` 复用；支持正则 `$1` 捕获组替换、全库 `#tag` 审阅式重命名及 `portable-data/` 绿色便携模式。 |
| **本地图片管理与云端上传** | 默认粘贴图片保存在本地 `assets/` 并提供 **图片资源管理** 孤儿清理；也可在 **设置 → 图片上传** 配置自定义 HTTP 接口或 S3 兼容对象存储（阿里云 OSS、Cloudflare R2、AWS S3、MinIO），断网一键回退本地，`0600` 权限保存凭证。 |

画布模式中通过 **段落 → 标题居中**（或标题右键菜单）可直接居中标题而无需手敲空格，文件保留标准 `#` 标题并在同行写入不可见的 `<!-- markstack:heading-center -->` 标记。

## 加密备份与多端云同步

在 **设置 → 备份与同步** 中可随时导出/恢复本地 **AES-256-GCM** 加密 `.msbackup` 保险库，或配置 **WebDAV / S3 / Git** 多端云同步：
- **增量内容寻址加密与三向冲突合并**：S3 / Git / WebDAV 目录模式采用内容寻址加密分块去重（仅传输新增或变更文件块，支持删除墓碑同步与多设备身份记录）；双端并发修改同一篇笔记时**绝不静默覆盖**，自动保留冲突副本并提供内置 **逐行 Diff 冲突合并器**（一键保留本机 / 采用远端 / 同时保留两份）。
- **后台自动同步**：开启「后台自动同步」后，保存文档、自动保存或修改偏好设置将在 15 秒防抖后自动加密同步；关闭设置面板不中断同步，退出应用时优雅等待收口。
- **精细控制同步内容**：独立开关控制 **偏好设置**、**AI 助手、MCP 与图片上传配置**、**当前工作区 Markdown 笔记**（`.md`），以及可选的 **本地图片附件**（单张 ≤ 5 MB、总计 ≤ 32 MB，不配云图床也能多端同步不裂图）。

## 精准 AI 共写与本地 MCP 服务

在 **设置 → AI 助手** 中可添加并切换云端 API（OpenAI Chat、OpenAI Responses、Anthropic Messages、Gemini、Ollama）或本地 CLI 服务商（Claude Code、Codex、OpenCode、Pi、Qoder），支持画布快捷指令栏（`Primary + J`）、`.markstack/prompts/*.md` 自定义技能与右侧对话面板：
- **句段级独立 Diff 即时采纳 / 驳回**：多行或单段多句改写自动拆分为独立句段（Clause / Hunk），每段均提供独立的 **`[✓ 采纳]`** 与 **`[✕ 驳回]`** 按钮，支持逐句即时落盘并与 `Cmd/Ctrl + Z` 撤销栈无缝衔接。
- **`@` 知识库上下文胶囊与真实向量融合检索**：在 AI 指令栏或对话输入框键入 `@笔记` 或 `@笔记#章节`（支持 `@jgsj` 拼音首字母）即可挂载精确章节上下文胶囊；工作区问答将章节级 **BM25F** 与 **Ollama / OpenAI / Gemini 真实稠密向量检索**（持久化于 `.markstack/cache/embeddings-v2.json`）通过 RRF 融合排序，并生成可点击跳转的 `[[笔记名]]` 溯源胶囊。
- **可控的静默行内幽灵续写**：默认关闭零打扰，按需在 **显示 → AI 行内幽灵续写** 开启后，支持 `Primary + Right` 逐词采纳或 `Tab` 整句采纳。
- **全工作区本地 MCP 服务**：在 **设置 → MCP** 启用后，Claude Desktop、Cursor、Claude Code、Codex、OpenCode、VS Code、Windsurf、Antigravity 可通过 `--mcp-stdio` 或回环 HTTP（`POST /mcp`，默认端口 `27182`）调用 `read_workspace_file` 与受人工审阅保护的 `propose_workspace_edit`；亦可通过 `@ 引用资源` 挂载外部 MCP 资源。
  - **Codex** — 使用复制配置中的程序路径执行 `codex mcp add markstack -- "/墨栈程序的绝对路径" --mcp-stdio`。

## 常用快捷键

> `Primary` 在 macOS 为 `⌘`（Command），在 Windows / Linux 为 `Ctrl`；所有键位均可在 **设置 → 快捷键** 中自定义。

| 功能 | 默认快捷键 |
| :--- | :--- |
| 全局灵感速记窗（归档至今日日记） | `Alt + Shift + Space` |
| 全局命令面板 | `Primary + Shift + P` |
| 快速打开文件 / 切换标签 | `Primary + P` |
| 打开今日日记 | `Primary + Alt + Y` |
| AI 快捷写作栏（支持 `@笔记#章节` 胶囊） | `Primary + J` |
| 打开设置 | `Primary + ,` |
| 保存 / 另存为 | `Primary + S` / `Primary + Shift + S` |
| 快速切换第 1–9 个标签页 | `Alt + 1..9` |
| 源码 / 分栏 / 阅读模式 | `Primary + Alt + 1` / `2` / `3` |
| 筛选文件名 / 工作区全文搜 / 文内查找与正则 `$1` 替换 | `Primary + F` / `Primary + Shift + F` / `Primary + Alt + F` |

## 安装与首次打开（未签名版本）

当前预编译安装包暂未配置 Apple 公证或 Windows 商业代码签名证书，应用内增量更新通过签名发布源独立校验完整包与差分补丁；首次打开如遇系统拦截可按以下方式放行：

- **macOS**：将 `MarkStack.app` 拖入「应用程序（`/Applications`）」后，如提示“已损坏，无法打开”或“无法验证开发者”，在终端执行以下快捷命令移除隔离属性即可正常打开：
  ```sh
  xattr -dr com.apple.quarantine /Applications/MarkStack.app
  open /Applications/MarkStack.app
  ```
- **Windows**：若 SmartScreen 弹出保护提示，点击 **更多信息** → **仍要运行**（也可直接解压使用便携版 `.zip`；可通过 **文件 → 关联 .md / .csv 打开方式** 免管理员权限注册当前用户默认打开关联）。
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

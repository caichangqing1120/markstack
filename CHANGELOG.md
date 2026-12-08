# Changelog

## v1.2.4

### 核心升级亮点（中文）
- **大目录卡死与内存暴涨修复（文件树虚拟滚动 + 扫描上限 + 自动折叠）**：侧边栏文件树改为视口虚拟滚动（`visibleTreeRowRange`，含 1 行 overscan），避免视口外矢量图标每帧重复三角化导致内存飙升与界面无响应；`workspace.Scan` 新增 `MaxScanNodes = 25000` 上限（`ScanWithLimit` 始终保留顶层目录项），自动跳过 `node_modules`、`vendor`、`dist`、`build`、`target`、`coverage`、`out`、`__pycache__` 及嵌套无权限目录；打开或恢复节点数超过 `200` 的大工作区时默认折叠全部文件夹并给出友好状态提示；同步修正文件树滚轮行高为 `palette.scaled(29)`。
- **测试与无头模式快照目录隔离**：未显式设置 `MARKSTACK_SNAPSHOTS_DIR` 时，`session.DefaultSnapshotDir()` 在 `testing.Testing()` 与 `VIVA_HEADLESS=1` 下返回空路径，防止自动化测试向用户真实配置目录写入大量残留快照桶。
- **文件名右键菜单与跨入口重命名**：为侧边栏文件/文件夹行（含展开箭头）、顶部标签栏与单文档标题栏（不拦截左键拖拽窗口）新增右键菜单；新增 `Session.RenameDocument`，支持工作区文件（自动重写工作区 Markdown 链接并同步折叠状态与最近记录）、独立已保存文件（无覆盖原子 `workspace.Rename`，拒绝符号链接与跨格式改后缀）及未保存文档标题重命名，弹窗默认预选扩展名前主干名并支持 IME 组合态与省略后缀自动补全；同步提供新建文件/文件夹、复制路径、在访达/资源管理器/文件管理器中显示、移到回收站、保存为、关闭标签与关闭其他未修改标签（保留脏标签）。

### Highlights (English)
- **Prevent Hang & Memory Spike on Large Directories (Tree Virtualization, Scan Bounds & Auto-Collapse)**: Virtualizes the sidebar file tree (`visibleTreeRowRange` with 1-row overscan) so off-screen vector icons are no longer tessellated every frame; caps `workspace.Scan` at `MaxScanNodes = 25000` (`ScanWithLimit` always retains top-level entries) while skipping `node_modules`, `vendor`, `dist`, `build`, `target`, `coverage`, `out`, `__pycache__`, and nested unreadable directories; auto-collapses folders via `resetTreeForWorkspace` when opening or restoring roots with `> 200` nodes with a localized status hint; aligns tree wheel scroll step to `palette.scaled(29)`.
- **Test & Headless Snapshot Directory Isolation**: `session.DefaultSnapshotDir()` now returns `""` during `testing.Testing()` or when `VIVA_HEADLESS=1` (unless `MARKSTACK_SNAPSHOTS_DIR` is explicitly set), preventing test runs from accumulating stale snapshot buckets in the user's real application data directory.
- **Filename Right-Click Context Menus & Rename**: Adds right-click context menus to sidebar file/folder rows (including collapse chevrons), top tab bar items, and the single-document topbar title (preserving left-drag window movement). Adds `Session.RenameDocument` for workspace files (rewriting workspace Markdown links and rebasing collapsed nodes and recents), standalone saved files (atomic no-replace `workspace.Rename`, rejecting symlinks and format changes), and unsaved untitled tabs, with stem pre-selection, automatic extension preservation, and IME-safe editing; also offers New File/Folder, Copy Path, Reveal in Finder/Explorer/File Manager, Move to Trash, Save As, Close Tab, and Close Other Clean Tabs (leaving dirty tabs intact).

---

## v1.2.3

### 核心升级亮点（中文）
- **Windows / Linux 顶栏 6 菜单与 macOS 原生菜单全量对齐**：在非 macOS 窗口内顶栏补齐第 6 个 **「帮助」** 菜单（欢迎指南、反馈问题、导出本地诊断报告、检查更新），同步补齐 **「文件」**（今日日记、知识库健康体检、实验室及此前被 `darwin` 分支屏蔽的 Windows **关联 `.md / .csv` 打开方式**）、**「段落」**（Mermaid 流程图/时序图、快速插入菜单）、**「格式」**（粘贴为 Markdown）、**「显示」**（灵感速记窗、沉浸写作、演示放映、对照栏固定、独立新窗口、章节拆分、中英排版检查、命令面板/搜索/导航，以及按 `Labs` 严格门控的知识图谱与行内幽灵续写）和 **「主题」**（工作区自定义主题）。
- **重做「文件」下拉菜单与侧弹子菜单**：新增 `measureFileMenu` 动态宽高计算，彻底消除底部约 `200px` 空白与 `740×500` 矮窗裁切；下拉框改为与「文件」按钮严格左对齐（不再向左越过侧边栏分隔线）；移除重复且错位的复选框，统一图标列与快捷键右对齐；新增 **「更多模板与日记 ▸」**（含自定义今日日记模板与工作区 `.markstack/templates/` 模板）与 **「更多导出与发布 ▸」**（含多章合订导出、按 `Labs.CSVGrid` 门控的 CSV/TSV 导入、长图/分享卡、公众号/知乎/通用富文本复制、4 套复制风格与 PDF 自动目录），支持悬停（`HoverCrossed` 防 `Esc` 后误重弹）、点击与 `→` / `←` / `Esc` 键盘导航；同步补齐顶栏右侧导出下拉菜单。
- **Windows / Linux 左上角品牌区**：当 `TitlebarInsets` 左侧留白为 `0`（无 macOS 红绿灯）时，在侧边栏顶栏左上角展示可拖拽的 `墨栈 MarkStack` 图标与标题，填补原空白区域；macOS 自动隐藏不遮挡红绿灯。

### Highlights (English)
- **Full Windows / Linux 6-Menu Parity with macOS Native Menu Bar**: Adds the 6th **Help** menu (Welcome Guide, Send Feedback, Export Diagnostic Report, Check for Updates) to the in-window top bar and brings **File** (Daily Note, Vault Health Check, Labs, and Windows-only **Register `.md / .csv` Associations**, previously unreachable behind the `darwin` gate), **Paragraph** (Mermaid Flowchart/Sequence, Quick Insert Menu), **Format** (Paste as Markdown), **View** (Quick Capture, Distraction-Free, Slide Presentation, Reference Split pin, Open in New Window, Extract Section, CJK/Latin Typography Lint, Command Palette/Search/History, plus Labs-gated Knowledge Graph and Inline AI Ghost Completion), and **Themes** (workspace custom themes) to full parity.
- **Redesigned File Dropdown & Interactive Flyout Submenus**: Replaces hardcoded `646px` menu height with dynamic `measureFileMenu` sizing to eliminate the ~200px blank bottom area while keeping core actions accessible at `740×500`; aligns the dropdown flush-left with the **File** trigger instead of overlapping the sidebar divider; removes duplicate misaligned checkboxes for uniform icon and shortcut columns; adds **More Templates & Daily ▸** (custom daily note template, workspace `.markstack/templates/`, Welcome Guide) and **More Export & Publish ▸** (Manuscript Binder, Labs-gated CSV/TSV import, PNG/Share Card, WeChat/Zhihu/Generic rich copy, 4 rich-copy styles, PDF auto-TOC) with `HoverCrossed` guards and `ArrowRight` / `ArrowLeft` / `Escape` keyboard support; brings the top-right Export popover to parity.
- **Windows / Linux Top-Left Titlebar Brand Mark**: Displays a draggable `MarkStack` mark and label in the empty sidebar titlebar corner whenever the leading titlebar inset is `0` (automatically omitted on macOS so traffic lights stay clear).

---

## v1.2.2

### 核心升级亮点（中文）
- **最近工作区与文件单条移除（绝不删本地文件）**：在左侧空态「最近工作区」列表（悬停/聚焦显示 `×`）与「最近打开」弹窗（工作区 / 文件两个页签常驻 `×`）支持逐条移除历史记录，采用精确路径匹配（不误删嵌套子路径），清空当前类别时自动回退/清空 `LastKind` 并原子持久化到 `recent.json`；若历史文件损坏或路径不安全则保持内存与磁盘原状。
- **失效记录自动清理与一键清理**：点击已不存在的最近工作区或文件（`os.ErrNotExist` 且 `os.Lstat` 确认缺失）时自动从最近列表移除并显示友好中英文状态提示，替代原始 `lstat ... no such file or directory` 报错；「最近打开」弹窗底部新增 **「清理失效项」** 按钮（仅点击时按需检测，绘制阶段零磁盘 I/O）；悬空符号链接与安全策略拒绝项不会被误删。
- **侧边栏同名工作区父目录消歧**：当空态「最近工作区」出现多个同名文件夹（如多个 `workspace`）时，自动向上逐级补齐父目录区分（如 `alpha/workspace`、`beta/workspace`，兼容深层重名、根目录与 Windows 盘符）。

### Highlights (English)
- **Single-Entry Recent History Removal (Non-Destructive)**: Adds per-row `×` remove buttons to both the empty sidebar **Recent Workspaces** list (revealed on hover/focus) and the **Open Recent** modal (always visible on both Workspaces and Files tabs). Removes only exact matching paths from `recent.json` (never touching files or folders on disk, never deleting nested child entries), updates `LastKind` when a category empties, and preserves corrupt/unsafe history files on save failure.
- **Auto-Removal & One-Click Pruning of Missing Recents**: Clicking a missing recent workspace or file (`os.ErrNotExist` verified via `os.Lstat`) automatically removes the stale entry and shows a clear localized status notice instead of raw `lstat ... no such file or directory` errors. Adds an on-demand **Prune Missing** button to the **Open Recent** footer (zero disk I/O during paint) while preserving dangling symlinks and security-refused entries.
- **Sidebar Duplicate Workspace Disambiguation**: Automatically prepends minimal distinguishing parent directory segments (e.g. `alpha/workspace`, `beta/workspace`, including deeper collisions and Windows drive letters) when multiple recent workspaces share the same folder name.

---

## v1.2.1

### 核心升级亮点（中文）
- **自定义今日日记模板（全局 + 工作区）**：支持在 **设置 → 写作与排版 → 今日日记模板**（以及「文件 → 从模板新建」、命令面板与设置搜索）一键编辑或恢复默认模板；优先级为 `工作区 .markstack/templates/daily.md` ＞ `全局配置目录 daily-template.md` ＞ 内置默认模板，支持 `{{date}}`、`{{weekday}}`、`{{time}}`、`{{datetime}}`、`{{year}}`、`{{month}}`、`{{day}}`、`{{title}}` 变量展开，首次打开自动填充占位示例且基于 `os.OpenRoot` 防符号链接逃逸，同时覆盖全局灵感速记新建日记。
- **AI 对话「对比替换」全文（防重复拼接）**：当对话勾选「附带当前文档」且停留在同一文档、无局部选区时，助手回复底部提供高亮主按钮 **「对比替换」**，自动解包单一外层 ```` ```markdown ```` / ```` ```md ```` 围栏（兼容嵌套 `mermaid` 代码块）并保留原文档尾随换行，直通句段级 Diff 审阅卡片（支持逐段采纳/驳回、超 32KB 原文截断提醒与 `Cmd/Ctrl+Z` 一步撤销）；切换标签页自动隐藏防误覆盖，并将原「插入全文」更名为更明确的 **「追加 / 插入回复」**。
- **知识图谱使用引导与 AI 思维导图 / 双链提取**：AI 快捷写作栏（`Cmd/Ctrl+J`）与 AI 对话空态新增 **Mermaid 思维导图（`mindmap`）** 模板；在 **设置 → 实验室** 与空图谱画布明确标注入口与 `[[双链]]` / `#标签` 连线方式；开启「知识图谱」实验开关后，AI 对话空态与命令面板提供 **「提取 `[[双链]]` 与 `#标签`（知识图谱）」**（结合工作区已有笔记名清单，关闭时严格隐藏）。
- **空待办 / 列表退出空行修正**：保持非空项按 `Enter` 续行、空项按 `Enter` 退出列表的约定，修正 `ExitEmptyList` 在已有后续空行且紧跟标题 / 围栏代码块 / 引用、EOF 或连续空行时多插多余空行的问题（保留 CRLF 与普通段落前的分隔空行）。

### Highlights (English)
- **Customizable Daily Note Templates (Global + Workspace)**: Adds one-click Edit & Reset controls in **Settings → Writing → Daily Note Template** (plus **File → New from Template**, Command Palette, and Settings Search). Resolves templates in order: workspace `.markstack/templates/daily.md` > global `daily-template.md` > built-in default, supporting `{{date}}`, `{{weekday}}`, `{{time}}`, `{{datetime}}`, `{{year}}`, `{{month}}`, `{{day}}`, and `{{title}}` across both Daily Note and Quick Capture with symlink-safe `os.OpenRoot` handling.
- **AI Chat Full-Document "Diff Replace"**: When **Attach current document** is enabled and the reply matches the active document (with no local selection), displays a primary **Diff Replace** button that unwraps a single outer ```` ```markdown ```` / ```` ```md ```` fence (preserving nested `mermaid` fences and trailing newlines) and routes full-document updates through per-clause Diff review with 32KB truncation warnings and single-step undo. Hides **Diff Replace** when switching tabs and renames ambiguous "Insert All" to **Append / Insert Reply**.
- **Knowledge Graph Guidance & AI Mindmap / Link Extraction**: Adds a **Mindmap** (`mermaid mindmap`) template to the AI quick bar (`Cmd/Ctrl+J`) and AI chat starters; clarifies Knowledge Graph discovery in Labs and empty-graph states; when `Labs.Graph` is enabled, exposes **Suggest `[[wikilinks]]` & `#tags` (Knowledge Graph)** in AI chat starters and Command Palette using existing workspace note names (strictly hidden when off).
- **Cleaner Empty List / Task Exit**: Keeps standard Enter behavior (continue non-empty items, exit empty items) while removing an extra redundant blank line in `ExitEmptyList` when followed by an existing blank line before a heading/fence/quote, EOF, or multiple blank lines (preserving CRLF and plain-paragraph separation).

---

## v1.2.0

### 核心升级亮点（中文）
- **产品聚焦与实验室（Labs）分层（零删代码）**：将「知识图谱、AI 行内幽灵续写、本地 MCP HTTP 服务、CSV 表格视图、专注计时器」收敛为 **设置 → 实验室** 中默认关闭的可选项（`settings.json` 升级至 v2，自动迁移旧版 `aiGhostText`；关闭时不监听端口、不重建图谱；`--mcp-stdio` 命令行不受影响）。
- **无锁后台索引、三端原生监听与可维护性护栏**：`VaultDaemon` 切换为 `atomic.Pointer[VaultSnapshot]` 无锁只读快照与后台分批扫描（彻底消除 UI 线程阻塞 `Sync()`）；新增零 CGO 跨平台 `internal/fswatch`（macOS `kqueue`、Linux `inotify`、Windows `ReadDirectoryChangesW`），移除 `4,096` 文件监听上限；抽取纯函数包 `internal/editorcore` 并接入 `scripts/ratchet.sh`（字段/方法数防回退）。
- **离线英文拼写检查、脱敏崩溃恢复与零遥测诊断**：新增零 CGO `internal/spell`（macOS `NSSpellChecker`、Windows `ISpellChecker` COM、Linux `libhunspell` 优雅降级），支持波浪线与单步撤销替换；新增 `internal/crashlog`（`debug.SetCrashOutput` + 路径脱敏 + 最近 20 条命令 ID，绝不采集正文）与纯本地 `0600` `internal/diagnostics`。
- **CLREQ 中文排版引擎、一键发布与 5 套 PDF 模板**：新增 `internal/cjktype`（标点挤压与行首行尾禁则）、可选 IME 安全的智能标点与重复标点检查（保留 `……`/`——`）；新增「复制到公众号（纯内联样式 + 内联 `<svg>`）」「复制到知乎（`data-formula`）」「复制富文本（通用）」发布预设；PDF 导出扩展至 5 套模板（含学术双语首行缩进与公文 156×225 mm 版心预设），BibTeX 尾注支持 `GB/T 7714` 与 `APA`。
- **双语质量门禁与无签名分发体验**：新增 300 篇中英双语语料库、4 个 Go Fuzz 目标、100 组 IME 预编辑矩阵、`-tags 'vivahead perfgate'` 性能门禁、Windows CI 验证矩阵与 README 双语结构一致性检查；补齐 macOS `ad-hoc` 签名加固与更新后自签/去隔离、可审计 `scripts/install-macos.sh`、Linux `AppImage` 打包脚本、Homebrew/Scoop/winget 模板及首次启动无向导默认工作区（`~/Documents/墨栈` / `~/Documents/MarkStack`）。
- **真实世界 Markdown 方言、交互式代码组与原位卡片微编辑**：原生支持 VitePress / Docusaurus / MkDocs 扩展方言（`:::` / `!!!` / `???` 容器与提示块、`{#id}` 标题锚点、已知 `:emoji:` 短码）、GitHub Hero HTML（`<picture>` 与对齐容器）、Setext 标题（含单字符 `=` / `-` 下划线）、LaTeX 分隔符（`\(...\)`、`\[...\]`、`\begin{...}`）及学术宏（`\substack`、模运算算子等）；`::: code-group` 与 `=== "Tab"` 升级为可交互横向标签卡（内容哈希稳定 Key，上方编辑不重置且自动清理失效状态）；只读卡片支持一键「编辑 / Edit」呼出原位局部源码抽屉（完整保留 `UTF-8 BOM`、`CRLF` 与零偏移边界）。
- **零体积膨胀系统宋体 PDF 导出与授权校验**：学术与公文 PDF 预设按需探测并从系统 TrueType 合集（`.ttc`）提取可嵌入宋体（macOS `Songti.ttc`、Windows `simsun.ttc` / `simfang.ttf`、Linux `uming.ttc`，支持 `MARKSTACK_PDF_SERIF_FONT` 覆盖），新增 **设置 → PDF 导出 → 论文/公文使用系统宋体** 开关、导出状态栏正文字体说明与可选 PDF Emoji 兼容替换；对主字体（含 `MARKSTACK_PDF_FONT`）与衬线字体统一执行 OS/2 `fsType` 嵌入/子集化授权校验，并去重 `SetFont` / `Tf` 内容流指令。
- **架构瘦身、导出管线统一与跨平台稳定性**：拆分单体文件并解耦 `model` / `renderedEditor` 领域子系统（110 个方法迁出 `*model`，`ratchet` 收紧至 93 字段 / 906 方法）；统一 HTML / PDF / DOCX / PNG / 分享卡的 `runDocumentExport` 安全契约，对齐 MCP 与多章合订导出（支持 `![[...]]` 嵌入展开、按预设切换 BibTeX 风格、系统宋体开关与 HTML 字体/排版选项）；去重 AST 技术语法扫描、Chroma 词法器、HTML 代码高亮与嵌套卡片布局；加固文件监听占空比、异步拼写检查线程安全、双语卡片标签与三端 CI 确定性。

### Highlights (English)
- **Opt-In Labs Gating & v2 Preferences Migration (Zero Code Deleted)**: Moves Knowledge Graph, Inline Ghost Text, local MCP HTTP server, CSV Grid View, and Focus Timer behind **Settings → Labs** (default OFF; no port bound or graph rebuilt while disabled; legacy `aiGhostText` auto-migrates; `--mcp-stdio` unaffected).
- **Lock-Free Background Vault Index & Cross-Platform File Watcher**: `VaultDaemon` serves immutable snapshots via `atomic.Pointer[VaultSnapshot]` with batched background scanning (no blocking `Sync()` on the UI thread); adds zero-CGO `internal/fswatch` (`kqueue`, `inotify`, `ReadDirectoryChangesW`) removing the 4,096-entry cliff; extracts `internal/editorcore` and adds `scripts/ratchet.sh` complexity guard.
- **Offline Latin Spell Check, Redacted Crash Recovery & Local Diagnostics**: Adds zero-CGO `internal/spell` (`NSSpellChecker` / `ISpellChecker` COM / `libhunspell` fallback) with atomic single-undo replacements, `internal/crashlog` (redacted local paths, zero user text), and strictly local-only `0600` `internal/diagnostics`.
- **CLREQ Typography, Publish Presets & 5 Bilingual PDF Templates**: Adds `internal/cjktype` (punctuation compression & kinsoku rules), opt-in IME-safe smart punctuation, repeated-punctuation lint (`……`/`——` preserved), one-click **Copy for WeChat** / **Copy for Zhihu** / **Copy Rich Text (Generic)**, 5 PDF presets (including `Academic` and `Official` 156×225 mm margin preset), and `GB/T 7714` + `APA` BibTeX citation styles.
- **Bilingual Quality Gates & Unsigned Distribution**: Adds a 300-doc bilingual corpus, 4 Go fuzz targets, a 100-case IME matrix, `perfgate` budgets, Windows CI job, README heading-parity guard, macOS ad-hoc bundle signing & post-update re-sign, auditable `scripts/install-macos.sh`, Linux `AppImage` packager, Homebrew/Scoop/winget templates, and zero-wizard first-launch starter workspaces.
- **Real-World Markdown Dialects, Interactive Code Groups & Card Source Drawer**: Adds native rendering for VitePress / Docusaurus / MkDocs syntax (`:::` / `!!!` / `???` containers & admonitions, `{#id}` heading anchors, known `:emoji:` shortcodes), GitHub hero HTML (`<picture>` and aligned blocks), Setext headings (including single-char `=` / `-` underlines), LaTeX delimiters (`\(...\)`, `\[...\]`, `\begin{...}`), and academic math macros (`\substack`, modular operators); upgrades `::: code-group` and `=== "Tab"` to interactive horizontal tabs with content-hashed keys (surviving edits above with automatic stale-key pruning); adds one-click **Edit / 编辑** buttons on read-only cards opening the in-place Block Source Drawer (preserving `UTF-8 BOM`, `CRLF`, and zero-offset bounds).
- **Zero-Bloat System Serif PDF Export & Font License Checks**: Academic and Official PDF presets probe and extract embeddable system CJK serif faces from TrueType collections (macOS `Songti.ttc`, Windows `simsun.ttc` / `simfang.ttf`, Linux `uming.ttc`; override via `MARKSTACK_PDF_SERIF_FONT`) with a toggle in **Settings → PDF Export**, body-font status notice, and optional PDF Emoji fallback; enforces OS/2 `fsType` embedding/subsetting checks for both primary (`MARKSTACK_PDF_FONT`) and serif fonts, and deduplicates `SetFont` / `Tf` content-stream operators.
- **Architecture Decomposition, Unified Export Pipeline & Reliability**: Splits monolith files and decomposes `model` / `renderedEditor` into domain subsystems (110 methods migrated off `*model`; ratchet tightened to 93 fields / 906 methods); unifies HTML / PDF / DOCX / PNG / share-card export safety via `runDocumentExport` and aligns MCP and Manuscript Binder exports (`![[...]]` transclusions, preset-aware BibTeX styling, system serif toggle, and HTML typography options); deduplicates AST technical spans, Chroma lexer, HTML code highlighting, and nested card layout; hardens watcher duty cycle, async spell-check thread safety, bilingual card labels, and deterministic cross-OS CI tests.

---

## v1.1.0

### 核心升级亮点（中文）
- **统一单画布与一等公民 HTML 融合**：顶栏收敛为「画布 / 源码 / 锁定」三态胶囊（分栏收纳至显示菜单，隐藏新建 `.mh` 入口并保留已有 `.mh` 兼容打开）；标准 `.md` 直接支持 `<mark>`、立体 `<kbd>`、深浅自适应 `<span style>` / `<font color>`、可交互折叠 `<details><summary>`、内嵌 HTML `<table>`、`<center>` / `<div align>` 与 `<img width align>`；画布态实时渲染 `![[笔记#章节]]` 嵌入卡片、可点击切换布尔值的 `Properties` 文档属性行、原位局部源码编辑抽屉、全模式 `[[` 补全、行中 ` /` 斜杠菜单与正则 `$1` 捕获组替换。
- **零断崖 5 万篇守护索引、真实神经向量与原生多窗 CSV**：落地常驻内存增量索引 `VaultDaemon`（彻底移除 `400` 篇截断悬崖，支持 `[[jgsj` 中文拼音首字母匹配与章节级 BM25F）；移除硬编码伪近义词表，接入 Ollama / OpenAI / Gemini 真实 HTTP 向量检索与 `embeddings-v2.json` 持久化 RRF 融合；基于 `OpenContentWindow` + `SingleInstance` 实现单进程原生多窗口与系统文件双击唤醒；`.csv` / `.tsv` 升级为原位双向网格视图，支持排序并保留 UTF-8 BOM 与 CRLF 直接保存回原文件。
- **120fps 弹簧微动效、图谱物理聚光灯与大师级排印**：新增零空闲 CPU 消耗的 120Hz `uiMotionEngine` 阻尼插值；知识图谱支持 `1-hop` 邻域聚光灯高亮、非邻接节点压暗与节点拖拽弹簧牵引；新增零字节污染的 `0.12em` 中英混排视觉微字距（`CJKVisualSpacing`）与左边距 `⋮⋮` 块级转换/拖拽重排手柄。
- **句段级精准 AI 共写、`@` 上下文胶囊与可控幽灵续写**：单段多句或跨行提案自动拆分为句段级 Hunk，每段提供独立的 `[✓ 采纳]` 与 `[✕ 驳回]` 即时暂存与撤销联动；AI 指令栏与对话面板支持 `@笔记#章节`（含拼音）上下文胶囊挂载；新增默认关闭的可选「AI 行内幽灵续写」（`Primary+Right` 逐词 / `Tab` 整句采纳）。
- **全局灵感速记窗与三端文件关联**：注册系统全局快捷键 `Alt+Shift+Space` 呼出「⚡ 灵感速记窗」，回车即刻追加 `- HH:MM` 时间戳闪念至 `daily/YYYY-MM-DD.md`；补齐 macOS `Info.plist`、Linux `.desktop` MIME 与 Windows 当前用户免管理员 `HKCU` `.md/.markdown/.mdx/.csv/.tsv` 文件关联。

### Highlights (English)
- **Unified Single Canvas & First-Class HTML-in-Markdown**: Streamlines top bar to `Canvas / Source / Read` (moving Split Mode to View menu and hiding `.mh` creation while keeping `.mh` open compatibility); renders inline `<mark>`, 3D `<kbd>`, dark-mode-safe `<span style>`, interactive `<details><summary>`, HTML `<table>`, `<center>`/`<div align>`, `<img width align>`, live `![[note#Section]]` Transclusion Cards, interactive Front Matter `Properties`, and an In-Place Block Source Drawer directly on the Markdown canvas, plus universal `[[` autocomplete and regex `$1` capture-group replace.
- **Zero-Cliff 50k `VaultDaemon`, Real Neural Embeddings & Bidirectional CSV**: Replaces 400-note caps and hardcoded concept synonyms with an incremental in-memory `VaultDaemon` (Chinese Pinyin `[[jgsj` matching + section BM25F) and real Ollama / OpenAI / Gemini HTTP embeddings cached in `embeddings-v2.json`; upgrades multi-window tear-off to single-process `OpenContentWindow` + `SingleInstance`; upgrades `.csv`/`.tsv` Table View to save RFC-4180 CSV/TSV directly back to disk preserving BOM & CRLF.
- **120fps Spring Motion, Graph Spotlight Physics & Master Typography**: Adds a zero-idle-CPU 120Hz `uiMotionEngine`, 1-hop neighborhood spotlight & coupled spring node dragging in the Knowledge Graph, lossless `0.12em` CJK/Latin visual micro-spacing, and a left-margin `⋮⋮` Gutter Block Handle for one-click conversion and drag-and-drop block reordering.
- **Surgical Per-Clause AI Staging, `@` Capsules & Opt-In Ghost Text**: Splits multi-sentence prose diffs into independent clauses with immediate `[✓ Accept]` / `[✕ Reject]` staging; adds `@note#Section` context capsules in AI prompts and chat; adds opt-in inline AI ghost completion (`Primary+Right` word / `Tab` full accept).
- **Global Quick Capture & OS File Associations**: Adds system-wide `Alt+Shift+Space` Quick Capture appending timestamped thoughts to `daily/YYYY-MM-DD.md`, plus macOS `Info.plist`, Linux `.desktop` MIME, and Windows per-user `HKCU` `.md/.markdown/.mdx/.csv/.tsv` file associations.

---

## v1.0.0

### 核心升级亮点（中文）
- **精致增量更新体验**：在「更新已准备好」弹窗与「设置 → 关于与更新」内直接展示可滚动的本次更新内容摘要，支持一键查看完整说明；精简体积标签，命中增量时仅展示 `增量补丁 x.x MiB`，不再冗余显示全量包大小。
- **原生交互式知识图谱与悬停预览**：右侧反链栏新增局部关系图谱，支持一键展开全库知识图谱（滚轮缩放、拖拽平移、`#标签` 节点、聚光灯过滤、`Alt+点击` 左侧对照打开）；按住 `Cmd`/`Ctrl` 悬停双链或脚注即可弹出原位预览卡；阅读、对照、放映与导出模式支持 `![[笔记#章节]]` 跨文档内联展开。
- **全家族 Mermaid 图表与表格生产力**：新增原生矢量 `mindmap`（思维导图）与 `gantt`（甘特图），完整覆盖七大研发架构图表并针对深色模式增强对比度；表格支持按列智能升/降序排序（识别数字/货币/百分比/日期）、一键插入 `SUM` / `AVG` 统计行，以及 `.csv` / `.tsv` 一键转表格视图编辑。
- **多章成书合订、BibTeX 文献与静默专注计时**：支持自动读取 `SUMMARY.md` 编排与工作区 `.bib` 文献 `[@key]` 尾注，将多篇章节合并导出为带总目录的单本 PDF 或 DOCX；状态栏统计浮层新增写作目标进度条与 `25:00` 静默专注倒计时。
- **全库重构、混合语义检索与桌面旗舰收口**：支持将当前章节无损拆分为独立笔记、全库 `#tag` 批量重命名（双栏 Diff 审阅确认）、BM25 + 128 维语义向量 RRF 混合检索（通过万篇规模基准门禁）、`.markstack/prompts/*.md` 自定义 AI 技能库、`.markstack/themes/*.json` 自定义主题包、独立多窗口拆出、离线中英排版精修检查以及 `portable-data/` 绿色便携模式。

---

### Highlights (English)
- **Refined Delta Update UX**: Displays scrollable release highlights directly inside the "Update Ready" dialog and "Settings → About & Updates", while showing only the compact `Delta x.x MiB` badge without redundant full-archive sizes.
- **Native Knowledge Graph, Hover Preview & Transclusions**: Adds an interactive Local Graph in the Links pane and a Global Vault Graph modal (zoom, pan, `#tag` hubs, spotlight filter, `Alt+Click` to Reference Split), `Cmd`/`Ctrl` hover page/footnote preview cards, and lossless `![[note#Section]]` transclusion across Read, Split, Presentation, and Export modes.
- **Full Mermaid Suite & Table Power Tools**: Adds native vector `mindmap` and `gantt` diagrams with high-contrast dark-mode palettes alongside flowcharts, sequence, state, class, ER, and pie charts; adds smart numeric/date column sorting, `SUM`/`AVG` summary rows, and one-click `.csv`/`.tsv` table conversion.
- **Manuscript Binder, BibTeX & Quiet Focus Timer**: Compiles ordered `SUMMARY.md` chapters with rebased images and workspace `.bib` `[@key]` citations into a unified PDF or DOCX book, plus a `25:00` quiet focus timer in Document Statistics.
- **Vault Refactoring, Hybrid Search & Flagship Desktop Polish**: Adds Extract Section to Note, reviewed workspace-wide `#tag` rename, hybrid BM25 + 128-d semantic vector RRF search (verified at 10,000-note scale), `.markstack/prompts/*.md` custom AI skills, `.markstack/themes/*.json` custom theme packs, multi-window tab tear-off, offline CJK/Latin typography lint, and `portable-data/` portable mode.

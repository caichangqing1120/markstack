# Changelog

## Unreleased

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

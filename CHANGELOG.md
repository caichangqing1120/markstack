# Changelog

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

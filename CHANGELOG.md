# Changelog

## v1.2.27

### 核心升级亮点（中文）

- **用拼音找文稿和命令。** 在快速打开中输入 `xqwd` 或 `xuqiuwendang` 即可找到「需求文档」。文件树、大纲、标签、最近记录、设置和快捷键也支持拼音匹配。正文查找与替换仍按原文匹配。
- **混排和数字更易读。** 字体选择器标注中日韩、等宽和符号字体。简体中文界面下，自选界面或正文字体缺字时优先用中文字体补齐。支持等宽数字的字体可让表格、CSV 和状态栏中的数字对齐。
- **长文定位更准确。** 折叠按钮与换行标题的首行对齐。整页滚动按当前阅读区域的高度计算。滚轮缩放图片时，鼠标所指位置尽量保持不动。
- **文件选择更方便。** 打开文稿或插入图片时可多选，选择器优先进入当前文稿所在目录。macOS 支持从 Finder 成批打开文稿。
- **保留原文和输入样式。** 未识别的 HTML 和注释仍可定位到源码。跨粗体、斜体和删除线输入中文时，预编辑保留相邻文字的样式。编辑器与 Lithe 插件已同步升级至 Viva v0.7.4。

---

### Highlights (English)

- **Find documents and commands by pinyin.** Quick Open accepts initials and full spellings. Pinyin also works in the file tree, outline, tags, recent items, settings and keyboard shortcuts. Find and Replace keeps its existing text matching rules.
- **Read mixed scripts and numbers more easily.** The font picker identifies CJK, monospace and symbol fonts. With the Simplified Chinese interface, custom UI and body fonts fall back to Chinese fonts for missing glyphs. Supported fonts align digits in tables, CSV grids and the status bar.
- **Keep your place.** Fold controls align with the first line of a wrapped heading. Page scrolling follows the visible pane height, and wheel zoom keeps the image under the pointer where possible.
- **Open several files at once.** Document and image pickers start in the current document’s folder when available and support multiple selections. On macOS, files opened together in Finder arrive as a batch.
- **Preserve source and formatting.** Unknown HTML and comments remain accessible in source. Chinese input across bold, italic and strikethrough text preserves neighboring styles during composition. The editor and Lithe plugin now use Viva v0.7.4.

## v1.2.26

### 核心升级亮点（中文）

- **列表连续写作更完整。** Return 续同级，Tab / Shift+Tab 调整层级，Shift+Return 在同一项内换行。中文输入法、空项退出、任务列表和跨层拖选保留源字节、撤销与重做。
- **列表删除更稳更快。** 删除文字、编号、符号或空行后，光标回到正确的相邻段落，不会误入标题、链接和代码块。长文删除减少重复全文解析和内存分配。
- **列表样式面板更顺手。** 样式卡片会避开当前编辑块。空行编辑时隐藏无关的 gutter 插入按钮，任务 checkbox 会同步更新源文本、画布和辅助功能状态。
- **参考栏更容易跟读。** 并排阅读会高亮参考文档中对应的当前段落，保留独立滚动、上下排列和交换位置。
- **验证范围。** 覆盖 10,277 项全量测试、竞态和原生专项、1,224 组续写组合、472 组跨层选区、32 条连续写作流程、12 组长文连删，以及 Mac 可见窗口保存重开复核。

---

### Highlights (English)

- **Complete list writing flow.** Return continues at the same level, Tab / Shift+Tab changes nesting, and Shift+Return creates a soft break inside the current item. IME composition, empty-item exit, task lists, cross-level selection, undo and redo preserve the source.
- **Safer, faster list deletion.** Removing text, markers or empty rows returns to the correct neighboring paragraph without crossing headings, links or code blocks. Large documents avoid repeated full parses and allocations.
- **Clearer list-style interaction.** The style gallery avoids the active editor. Virtual empty rows hide unrelated gutter insertion controls, and task checkbox state stays synchronized across source, canvas and accessibility.
- **Better reference follow-along.** Side-by-side Reading highlights the corresponding paragraph in the reference pane while preserving independent scrolling, stacking and swapping.
- **Verification scope.** Covered the full Go suite, race and native checks, 1,224 continuation combinations, 472 cross-level ranges, 32 continuous-writing workflows, 12 long-document deletion bursts and Mac visible-window save/reopen checks.


## v1.2.25

### 核心升级亮点（中文）

- **并排阅读。** 同时看一篇文章的两处内容，或把另一份文件放在旁边。按 `⌘⌥P`（Windows 和 Linux 用 `Ctrl+Alt+P`）展开或收起。
- **摘录后接着写。** 在参考栏复制原文，按 `Esc` 回到刚才的光标，再粘贴或继续写。
- **在旁边打开。** 从文件树、标签页、大纲或本地链接打开资料。在快速打开或查找结果中按 `⌥Return`（Windows 和 Linux 用 `Alt+Enter`）。
- **两栏各记各的位置。** 独立滚动，左右或上下排列，随时交换位置。拖动分隔线调整大小，双击恢复均分。收起再展开，两边都能接着读。
- **在此编辑。** 先点参考栏里想改的位置，再点「在此编辑」。一次只编辑一栏。同一篇文章共用草稿和撤销记录，不同文件分别保存、分别撤销。
- **视图更好辨认。** 「显示」菜单中的「并排阅读」和「源码与预览」有了各自的图标。需要源码与排版同步滚动时，选「源码与预览」。
- **减少误操作。** 输入法组字时避免意外换栏，拖到参考栏的图片不会插入正文。修复了长文遮挡工具栏按钮、窄窗口拖动分隔线时误选文字的问题。
- **列表连续写作更完整。** Return 续同级，Tab / Shift+Tab 调整层级，Shift+Return 在同一项内换行。中文输入法、空项退出、任务列表和跨层拖选都保留源字节、撤销与重做。
- **列表删除更稳更快。** 删除文字、编号或符号后，继续退格会回到正确的上一段或下一段。空行不会误入相邻标题、链接或代码块。长文连续删除减少了重复全文解析和内存分配。
- **列表样式面板更顺手。** 样式卡片会避开当前编辑块。空行编辑时隐藏无关的 gutter 插入按钮，任务 checkbox 在源文本、画布和辅助功能状态之间即时同步。
- **参考栏更容易跟读。** 并排阅读会高亮参考文档中对应的当前段落，保留独立滚动、上下排列和交换位置。

---

### Highlights (English)

- **Side-by-side Reading.** View two passages of one document or keep another file beside your draft. Toggle with `⌘⌥P` on macOS or `Ctrl+Alt+P` on Windows and Linux.
- **Pick up where you left off.** Copy a passage from the reference pane. Press `Esc` to return to your original caret, then paste or keep writing.
- **Open to the Side.** Open a file, tab, outline heading or local link beside your draft. In Quick Open or Find results, press `⌥Return` on macOS or `Alt+Enter` on Windows and Linux.
- **Each pane remembers its place.** Scroll independently, stack the panes or swap them. Drag the divider to resize or double-click it for an even split. Reopen to resume both positions.
- **Edit here.** Click a spot in the reference pane and choose **Edit here**. Only one pane is editable at a time. Two views of one document share a draft and undo history. Separate files save and undo independently.
- **Distinct view icons.** In the View menu, choose **Side-by-side Reading** for independent scrolling or **Source and Preview** to scroll Markdown and its rendered output together.
- **Fewer accidental edits.** Text composition stays in the active pane. Dropping images on the reference leaves your draft alone. Long paragraphs no longer block toolbar clicks or catch divider drags in narrow windows.

## v1.2.24

### 核心升级亮点（中文）

- **文件树首次打开默认收起，并记住每个工作区的展开选择。** 关闭重开、切换工作区和重启应用后恢复。搜索只临时展开匹配路径，目录改名、删除和延迟扫描会同步维护状态。
- **大目录截断恢复更稳。** 已加载但不完整的目录在再次展开时会继续补扫，不会停留在旧的部分文件列表。
- **代码块换行改为按块切换。** 工具栏切换只影响当前代码块，其他代码块和全局偏好保持不变，切换不会改写 Markdown 原文。
- **跨平台回归继续收口。** 保留 TIFF 图片导入与安全限制，补齐 MarkVerse 风格 PDF 长代码和长引用跨页回归，并通过 macOS、Windows、Linux CI。

---

### Highlights (English)

- **The file tree opens collapsed and remembers expansion per workspace.** Choices survive reopen, workspace switches and application restarts. Search expands matching paths temporarily, while rename, deletion and deferred scans keep the saved state consistent.
- **Truncated large directories recover more reliably.** An expanded directory with an incomplete snapshot continues scanning when reopened instead of staying stuck on a partial file list.
- **Code wrapping is scoped per block.** The toolbar changes only the current code block, leaves other blocks and the global preference untouched, and never rewrites the Markdown source.
- **Cross-platform coverage is tighter.** TIFF import and safety limits remain covered, MarkVerse-style long-code and long-blockquote PDF pagination regressions are included, and macOS, Windows and Linux CI passed.

## v1.2.23

### 核心升级亮点（中文）

- **列表排版样式可选。** 工具栏新增无序与有序列表样式选择器，支持圆点、方块、三角、星号、字母和中文序号等样式。样式偏好会持久化，选择样式不会改写原 Markdown。
- **表格支持连续行列多选和安全拖拽。** 按住 Shift 可扩展连续行或列选择，拖动后整段移动，保留表头、对齐方式、BOM、换行符和未触及单元格内容，文档状态变化时会自动取消不安全操作。
- **文件与目录可以合并到左侧栏。** 新增设置项，可在左侧通过“文件 / 目录”标签切换，反链、标签和 AI 面板仍保持独立的右侧布局。
- **出版分页回归更完整。** 增加长代码块和长引用跨页回归，确认代码、引用和尾部正文在 MarkVerse 风格分页场景下都能保留。
- **媒体与跨平台验证继续收口。** 延续 TIFF 图片导入支持，并通过全仓 Go 测试、仓库策略、AST ratchet 以及 Windows/Linux 交叉构建。

---

### Highlights (English)

- **Choose list marker styles.** The toolbar now offers unordered and ordered list style pickers with bullet, square, triangle, star, alphabetic and Chinese numbering styles. Choices are persisted without rewriting the source Markdown.
- **Select and safely reorder contiguous table rows and columns.** Hold Shift to extend a row or column selection, then drag the range as one transaction. Headers, alignment markers, BOM, line endings and untouched cell content are preserved, and unsafe context changes cancel the drag.
- **Merge files and outline into the left sidebar.** A new setting adds Files and Outline tabs to the left sidebar while backlinks, tags and the AI panel remain available in the independent right pane.
- **Broader publication pagination coverage.** Added long-code and long-blockquote cross-page regressions to keep code, quotes and trailing body text intact in the MarkVerse-style pagination scenario.
- **Continued media and cross-platform coverage.** TIFF image import remains included, with the full Go test suite, repository policy, AST ratchet and Windows/Linux cross-builds passing.

## v1.2.22

### 核心升级亮点（中文）

- **工作台图标与视觉层级更统一。** 重整文件、编辑、表格、导出和设置相关图标，统一线宽、光学居中、选中态与悬停态，减少文字符号和难辨图标混用。
- **设置页更适合键盘和读屏操作。** 设置导航现在暴露正确的 Tab 语义、选中状态和可读名称，保留原有键盘焦点顺序。
- **知识图谱打开后自动适配视野。** 全局和局部图谱会根据节点范围自动缩放并居中，小窗口或偏移布局下更容易看清关系。手动缩放和拖拽后仍保留用户视野。
- **补充回归验证。** 新增图谱相机适配与设置页无障碍测试。本版本通过全仓 9,803 项 Go 测试、棘轮检查、仓库策略检查以及 Windows/Linux 交叉构建。

---

### Highlights (English)

- **A more consistent workbench icon system.** File, editing, table, export and settings icons now share a clearer stroke, optical centering, selected state and hover treatment, with fewer ambiguous text-symbol controls.
- **Settings work better with keyboards and screen readers.** Settings navigation exposes proper tab semantics, selected state and accessible names while preserving the existing keyboard focus order.
- **Knowledge Graph opens with an adaptive camera.** Global and local graphs now fit and recenter themselves from the node bounds, making compact windows and offset layouts easier to read. Manual zoom and panning remain under the user’s control.
- **More regression coverage.** Added graph camera and settings accessibility tests. This version passed 9,803 Go tests across the repository, the AST ratchet, repository policy checks and Windows/Linux cross-builds.

## v1.2.21

### 核心升级亮点（中文）

- **默认查找快捷键有调整。** 在 macOS 上，`⌘F` 查找当前文档，`⌘⌥F` 筛选文件名。在 Windows 和 Linux 上，分别用 `Ctrl+F` 和 `Ctrl+Alt+F`。已有的自定义快捷键会保留。
- **搜索能找到刚写下的内容。** 工作区搜索会匹配尚未保存的修改，点击结果即可跳转并高亮。跨文件正则替换支持用 `$1` 等分组引用，并可在应用前逐个文件预览差异。
- **在大纲里调整整章结构。** 拖动标题即可跨章节移动正文和子标题，也可以将整组标题升一级或降一级。一次撤销即可还原整次移动。
- **长文编辑更流畅。** 编辑器优先加载屏幕内的图片，修改普通段落时会尽量只重新解析改动的部分。修复了在长文中移除行内格式标记时可能误删相邻文字的问题。
- **减少误保存。** 打开保存对话框后，如果继续编辑或切换标签页，旧对话框的结果会失效。取消“另存为”不会写入原文件，输入法尚未确认的文字也不会写入文档。
- **多章合订可以边写边导出。** 在 `SUMMARY.md` 中保存章节顺序，查看各章字数，合并预览后在后台导出。使用学术预设时，中文稿件按 GB/T 7714、英文稿件按 APA 格式生成 BibTeX 参考文献。
- **PDF 和 Word 文档更方便阅读。** PDF 导出内置等宽代码字体，表格列宽随内容调整，支持跳转到标题以及在脚注与正文间往返。DOCX 导出支持 Word 原生页底脚注，页脚可显示当前页码和总页数。

---

### Highlights (English)

- **The default Find shortcuts have changed.** On macOS, use `⌘F` to search the current document and `⌘⌥F` to filter file names. On Windows and Linux, use `Ctrl+F` and `Ctrl+Alt+F`, respectively. Your custom shortcuts are preserved.
- **Search includes unsaved edits.** Click a workspace search result to jump to the highlighted text. When replacing text across files with a regular expression, you can reuse captured groups such as `$1` and preview the changes in each file before applying them.
- **Reorganize whole sections in the outline.** Drag a heading to move its text and subheadings across sections, or promote or demote the whole group by one level. A single undo restores the previous order.
- **Smoother editing in long documents.** MarkStack reparses just the edited paragraph when possible and loads visible images first. We fixed a bug that could delete nearby text when you removed inline formatting in a long document.
- **Safer saves.** Editing the draft or switching tabs invalidates an open save dialog. Canceling Save As leaves the original file untouched, and unconfirmed input method text stays out of the saved document.
- **Keep writing while your book exports.** Save chapter order in `SUMMARY.md`, check chapter word counts, preview the combined manuscript and export it in the background. The academic preset formats BibTeX references in GB/T 7714 style for Chinese manuscripts and APA style for English ones.
- **Easier navigation in PDF and Word.** PDF exports include a monospaced code font, column widths that adapt to table content, links to headings and two-way footnote links. DOCX exports support native Word footnotes and footer fields for the current page and total page count.

---

## v1.2.20

### 核心升级亮点（中文）

- **复杂出版文档检查更完整。** 长序列图会按消息边界分页，保留参与者、编号、片段和激活状态，减少跨页后难以阅读的问题。
- **图表修复可以先对比再应用。** 出版预览支持前后页面查看、缩放和按图表选择方向，只应用复检确认有效的排版修复。
- **宽表格和长代码更容易交付。** 预检会测量表格宽度，保留嵌套表格提示，重复合适的横向表头，并合并过长代码列表中的重复提醒。
- **特殊字符处理更可控。** 对不支持的补充平面 Unicode 图表标签提供明确的兼容预览，应用后仍可撤销，原文保持不变。
- **AI 进度反馈更清楚。** 支持命令行进度通知和可选的完成消息，长文修复过程中更容易判断当前状态。

---

### Highlights (English)

- **More complete checks for complex publications.** Long sequence diagrams paginate at message boundaries while retaining participants, numbering, fragments and activation states.
- **Compare diagram repairs before applying them.** Publication preview supports before-and-after pages, zooming and per-diagram orientation choices. Only repairs that pass rechecking are applied.
- **Wider tables and long code are easier to deliver.** Preflight measures table width, keeps nested-table warnings, repeats eligible landscape headers and groups repeated warnings from long code listings.
- **Special characters are handled explicitly.** Unsupported supplementary-plane diagram labels can use an explicit compatibility preview with undo, while the original source remains unchanged.
- **Clearer AI progress feedback.** Command-line progress events and optional completion messages make long-document repair easier to follow.

---

## v1.2.19

### 核心升级亮点（中文）

- **Windows 本地图片路径更稳。** 授权图片目录现在可以识别长文件名与 8.3 短文件名混用的路径，减少图片预览、发布检查和导出中的误报。
- **发布验证更完整。** 本版本通过 Windows、macOS、Linux 三端测试、race 检查和跨平台编译验证。

---

### Highlights (English)

- **More reliable local image paths on Windows.** Authorized image roots now recognize paths that mix long names with 8.3 short names, reducing false missing-image reports during preview, preflight and export.
- **Broader release verification.** This version passed Windows, macOS and Linux tests, race checks and cross-platform builds.

---

## v1.2.18

### 核心升级亮点（中文）

- **找回缺失图片。** 在「文内图片」点击「自动修复图片」，或在出版检查的缺图提示旁点击「修复」。墨栈会在文档所在目录和已授权目录中查找同名图片。对照缩略图和前后路径，跳过不想改的项目，确认后将图片复制到文档旁的 `assets/` 目录。重名冲突留给你选择，整批引用可一次撤销。每批最多修复 256 个路径，图片去重后合计最多 128 MiB。扫描超过 2 万项或目录无法查完时，可用「批量重连」指定图片文件夹。
- **图表里的小字会提前提醒。** PDF 预览按纸张和页边距检查 Mermaid 图表的实际字号。低于 8 磅时，支持的流程图可以试用纵向紧凑排版。对比前后字号和页面，达标后再应用。原稿中的图表代码完整保留。
- **拖动表格行列。** 在画布中点选可编辑的 Markdown 表格单元格，拖动行或列的点阵手柄，沿指示线松开。移动列会带上表头和对齐方式。按 Esc 取消，移动后可一次撤销。
- **标题与图表尽量同页。** 出版预览、打印预览和 PDF 导出会为标题后面的图片、图表和短图注预留空间，减少页末只剩标题的情况。
- **排版修复会自动复检。** 本地或 AI 一键修复后，可查看已解决和需手动调整的项目。只应用复检有效的排版改动，新发现的问题由你勾选。长文会标明预览范围，导出仍包含全部页面。
- **本地图片兼容性提升。** 文档所在目录和已授权目录内的 `file://` 图片链接可以在预览和导出中显示，也可转换为便于迁移的相对路径。

---

### Highlights (English)

- **Find missing images.** Choose **Auto-repair images** in **Article images**, or **Repair** next to a missing image in preflight. MarkStack searches the document folder and authorized folders. Check thumbnails and paths, skip individual matches and confirm to copy images into the adjacent `assets/` folder. Duplicate filenames require a manual choice. Undo the link changes in one step. Each batch supports up to 256 paths and 128 MiB of unique images. If the search exceeds 20,000 entries or cannot finish, use **Reconnect folder** to choose a smaller folder.
- **Catch small diagram text before printing.** PDF preview checks Mermaid labels at their final size. Below 8 pt, eligible flowcharts can try a compact vertical layout. Compare the page and type size before applying a verified improvement. The original diagram code stays intact.
- **Drag table rows and columns.** Select an editable Markdown cell in Canvas and drag the dotted row or column handle to the insertion line. Column headings and alignment move with the column. Press Esc to cancel or undo the move in one step.
- **Keep headings with figures.** Publication preview, print preview and PDF export reserve room for images, diagrams and short captions that follow a heading.
- **Review verified layout fixes.** Local and AI-assisted fixes are rechecked automatically. Apply effective changes, see what needs manual attention and select new findings for another pass. Long documents show the preview range and export all pages.
- **Open local image links.** Preview and export can display `file://` images within the document folder and authorized folders. Convert them to relative paths when moving a document.

---

## v1.2.17

### 核心升级亮点（中文）

- **AI 一键修复，先看效果再应用。** 打开「导出 → 出版预览与检查」，并排对比修复前后的 PDF。小窗口可切换前后视图，点选建议就能看到对应页面的变化。
- **长文打字和退格更流畅。** 画布和分栏会复用已解析的段落，滚动时按需排版，减少大文档的内存占用。
- **模板名称可以输入数字了。** 在「设置 → 导出模板」里输入 `周报模板1`，点击「保存并使用」，下次打开就能继续用。
- **修复了模板选择窗口反复弹出的问题。** 选好 Word、HTML 或 CSS 文件后，路径旁会显示文件名。取消重选会保留上次选择。
- **PDF 排版只影响本次导出。** 可让长代码自动折行、调整跨页孤行、让页末标题跟随正文。字体缺少 `⌃` 等按键符号时，可用 `Ctrl` 等键名显示。
- **修改原文前可逐项确认。** 重复标点会显示修改前后的文字。勾选后点击「应用所选」才会修改原稿，整批改动可一次撤销。复查时仍会列出待处理的问题。
- **也可以完全在本机修复。** 点击「AI 一键修复」时，墨栈只向已配置的服务发送问题类型、页码、行数等排版信息。未配置 AI 或服务不可用时，可直接使用本地方案。
- 修复长文编辑过程中，连字符和组合字符附近的字数统计与重新打开文档后不一致的问题。

---

### Highlights (English)

- **Review AI fixes before applying them.** Open **Export → Publication Preview and Checks** and choose **Fix with AI**. Select a suggestion to compare the affected PDF pages side by side, or switch between Before and After in a narrow window.
- **Smoother typing and backspacing in long documents.** Canvas and split views reuse parsed paragraphs and lay out content as you scroll, reducing memory use.
- **Export template names now accept digits.** Enter a name such as `Weekly Report 1` in **Settings → Export Templates** and choose **Save & use** to keep it for next time.
- **The template file picker opens once per click.** Check the Word, HTML or CSS filename even when the full path is long. Canceling a new selection keeps your previous file.
- **PDF layout fixes apply to this export only.** Wrap long lines of code, balance lines across page breaks and keep headings with their text. If a font lacks a key symbol like `⌃`, you can display its name, such as `Ctrl`.
- **Source edits are clearly marked.** Compare the text around repeated punctuation, check the changes you want and choose **Apply selected**. Undo the whole batch in one step. Unresolved findings stay visible after rechecking.
- **Fix locally** works offline. Choosing **Fix with AI** sends only issue types and layout details such as page numbers and line counts to your configured provider. Local fixes are available even when AI is unavailable or unconfigured.
- Fixed inconsistent word counts around hyphens and combining marks when editing and reopening long documents.

---

## v1.2.16

### 核心升级亮点（中文）

- 在「设置 → 快捷键」或命令面板中切换 **MarkStack 默认、Typora、VS Code** 三种快捷键风格，保留自定义按键。
- **中文输入更稳。** 选字时点击编辑区，拼音会留在输入法中。按 Esc 可取消，选字上屏后可一次撤销。修复了在换行的粗体文字中单击时误选相邻字符的问题。
- 从导出菜单打开「**出版预览与检查**」，预览 PDF、Word、HTML、公众号和知乎。PDF 支持单页、双页和连续浏览。Word 提供近似预览，最终分页以 Word 为准。
- **交稿前检查**缺图、断链、重复标点、未完成的任务和页末孤立标题。点击提示可回到原文，修改后可返回预览。公众号图片上传部分失败时，重试只处理剩余图片。
- **长文接着写。** 重开文档可恢复编辑位置、视图和折叠的章节。在大纲中按住标题可临时查看内容，松开回到原位，也可从「最近修改」跳回上次落笔处。
- **图片随稿打包。** 支持 `./.imgs` 等图片目录。可重选缺图、批量重连或复制归集，保留原图。便携 ZIP 将文章和本地图片一起打包。
- 新增句子专注、术语词典和标点校对。粘贴时可保留安全格式、匹配当前排版或只保留文字。
- 在侧栏编辑文档属性，关闭前会提示处理未应用的修改。最近文件可预览正文和修改时间，命令面板会高亮匹配文字。
- 修复了自动保存导致图片管理和出版预览误报冲突的问题。改进 Windows 长路径文件移入回收站的处理，以及恢复备份失败时对原文件和凭证的保护。
- **多台设备共用设置时**，请将使用新快捷键风格或自定义插入表格快捷键的设备都升级到 v1.2.16。v1.2.15 及更早版本读取这些设置时会使用默认值。

---

### Highlights (English)

- Switch between **MarkStack Default, Typora and VS Code** under **Settings → Shortcuts** or in the command palette. Your custom shortcuts carry over.
- **Chinese input.** Clicking in the editor while choosing a character keeps the Pinyin composition active. Press Esc to cancel or undo a confirmed entry in one step. Clicking wrapped bold text now places the caret without selecting nearby characters.
- Open **Publication Preview and Checks** from the export menu to preview PDF, Word, HTML, WeChat and Zhihu. PDF offers single-page, two-page and continuous views. The Word preview is approximate. Check final pagination in Word.
- **Check before publishing.** Find missing images, broken links, repeated punctuation, open tasks and headings stranded at the bottom of a page. Jump to the source and return to the preview after editing. Retry only the remaining WeChat image uploads after a partial failure.
- **Pick up where you left off.** Reopen a document to restore your editing position, view and folded sections. Hold an outline heading to peek at a section and release to return. Recent Edits takes you back to where you last wrote.
- **Keep images with your document.** Use image folders such as `./.imgs`, replace a missing image, reconnect a folder or collect copies while keeping the originals. Save a portable ZIP containing the article and its local images.
- Focus on a single sentence, maintain a terminology dictionary and check punctuation. When pasting, keep safe formatting, match the current style or use plain text.
- Edit document properties in the sidebar and review pending changes before closing it. Recent files show text previews and modification times. The command palette highlights matching text.
- Fixed false conflicts in image management and publication previews after auto-save. Improved Recycle Bin handling for long Windows paths and protection for files and credentials when a backup restore fails.
- **Sharing settings across devices?** Update each device to v1.2.16 before using a new shortcut style or a custom Insert Table shortcut. Versions up to v1.2.15 fall back to defaults when reading these settings.

---

## v1.2.15

### 核心升级亮点（中文）

- 在「设置 → 导出模板」中为 DOCX、PDF 和 HTML 各保存多套模板，随时切换或恢复内置默认。DOCX 可复用本地 Word 文档的正文、标题、表格样式和页边距。PDF 支持页眉页脚、作者、页码、按章分页、常用排版 CSS 和附加 HTML。HTML 支持自定义页面、离线样式表和正文前后片段。
- 在「设置 → 外观与通用 → 数据与系统集成」中，Windows 可打开系统设置选择 Markdown 默认应用，Linux 可将墨栈设为默认编辑器。三端共用一款独立的 Markdown 文档图标。
- 升级后，如果 Windows 仍给 CSV 或 TSV 显示 Markdown 图标，请在系统默认应用中为相应扩展名重新选择墨栈。
- 从图片编辑切换到设置时，局部源码抽屉会收起。返回编辑器后可继续修改未应用的草稿。
- 粘贴链接后可直接继续输入，也可编辑或移除链接、复制纯文本。新增界面缩放、可选的成对输入，以及从文件管理器打开文件夹的操作。
- Mermaid 支持连接子图边框、定位错误行并预览修复。导出的 HTML 大纲会跟随当前章节，窄窗口中可收起。

### Highlights (English)

- Under **Settings → Export Templates**, save and switch between multiple templates per format. DOCX can reuse paragraph, heading and table styles and margins from a Word document. PDF supports headers, footers, author and page fields, chapter breaks, selected CSS properties and extra HTML. HTML supports custom layouts, offline stylesheets and content before or after the document.
- Open **Settings → General → Data & System Integration** to choose MarkStack for Markdown in Windows Settings or set it as the default editor on Linux. Markdown documents have a dedicated icon across all three platforms.
- If Windows still shows a Markdown icon for CSV or TSV after upgrading, select MarkStack again for that extension in Default apps.
- Opening settings hides the inline image source drawer. Return to the editor to resume a pending draft.
- Keep typing after pasting a link, edit or unlink it, and copy plain text. Adjust interface zoom, enable automatic pairing and open folders from desktop file managers.
- Connect Mermaid edges to subgraph borders, locate errors and preview repairs. Exported HTML tracks the current heading in the outline and lets you collapse it on narrow screens.

---

## v1.2.14

### 核心升级亮点（中文）

- macOS、Windows 和 Linux 统一使用 **JetBrains Mono** 作为代码块、行内代码、源码模式和代码文件的默认字体。自己选过的代码字体优先。
- **中英文混排**时，代码中的中文由本机字体补齐，保持等宽对齐。macOS 优先使用苹方，Windows 可用微软雅黑等字体，Linux 可用 Noto 或思源黑体等字体。
- 在「设置 → 写作与导出」中可为界面或正文选择内置的 **Open Sans**，包含常规、粗体、斜体与粗斜体。已安装 Sarasa Mono SC 的电脑也会在代码字体中看到这款推荐字体。

### Highlights (English)

- **Consistent code typography.** macOS, Windows and Linux now bundle JetBrains Mono for code blocks, inline code, source mode and code files. Your selected code font still takes priority.
- **Mixed Chinese and Latin text.** Code uses available system fonts for Chinese glyphs while preserving the code font’s column grid. These include PingFang SC on macOS, Microsoft YaHei on Windows and Noto or Source Han Sans on Linux.
- **Open Sans.** Select Open Sans for the interface or body text under Settings → Typography & Export. Regular, bold, italic and bold italic are bundled. The code font picker also recommends Sarasa Mono SC when installed on your computer.

---

## v1.2.13

### 核心升级亮点（中文）

- Windows 和 Linux 内置 **JetBrains Mono** 常规与粗体，修复代码字符间距过宽的问题。阅读和编辑共用同一套字符宽度，中文按等宽网格对齐。
- **有序列表**按层级连续计数，切换 `.` 和 `)` 标记时重新起算。选中条目内的文字后按 Tab 也能正确缩进，保留选区和子项层级，支持撤销。
- 阅读模式和所见即所得模式支持鼠标滚轮**平滑滚动**。滚回原段落可继续输入，打字、移动光标和切换模式会及时停止滚动。缩放窗口时光标保持可见，长文在高刷新率屏幕上能正常停止重绘。
- **Windows 便携版**的 `markstack.exe` 内嵌版本信息和 14 种尺寸的应用图标，在资源管理器中更容易辨认。

### Highlights (English)

- **Code typography.** Windows and Linux now include JetBrains Mono Regular and Bold to fix excessive character spacing. Reading and editing use the same grid for code with Latin and CJK characters.
- **Ordered lists.** Each nesting level counts from its first marker. Switching between `.` and `)` starts a new sequence. Pressing Tab with text selected in an item keeps the selection and moves its children with it. Undo restores the original Markdown.
- **Smooth scrolling.** Mouse wheels scroll smoothly in reading and rendered editing modes. Return to a paragraph and keep typing. Editing, moving the caret or switching modes stops the glide. Resizing keeps the caret in view, and long documents stop repainting once the glide settles on high-refresh displays.
- **Windows portable edition.** The executable now includes version information and 14 icon sizes so you can identify MarkStack in File Explorer.

---

## v1.2.12

### 核心升级亮点（中文）
- **备份与同步提示修复**：配置目录已存在但尚无 `sync.json` 或密钥文件时，按未配置状态处理；保留损坏文件及不安全路径的真实错误，使用明确的错误／警告图标与颜色。设置保存、安装终端命令等成功提示约 2.4 秒后消失。
- **快捷生成加密口令**：使用系统安全随机源生成口令，在弹窗中完整展示并提供复制、使用和取消。复制使用敏感剪贴板；确认使用只填入密码框，点击保存才持久化。提示口令丢失无法解密、旧备份仍需原口令，取消或 Esc 不覆盖原输入。
- **本地 CLI 凭据说明**：明确 Codex 等本地 CLI 自行管理登录，无需应用 API Key；修正 API/MCP 凭据保存说明，补齐五语种文案并更新 README 与界面截图。

### Highlights (English)
- **Backup and Sync Feedback**: Treats missing `sync.json` or secret files in an existing configuration directory as unconfigured. Preserves genuine corrupt-file and unsafe-path errors with explicit error/warning colors and icons. Settings success banners, including Save and terminal-command installation, disappear after about 2.4 seconds.
- **Generated Encryption Passphrases**: Uses cryptographically secure randomness and displays the complete passphrase in a dialog with Copy, Use, and Cancel. Copy uses the sensitive clipboard; Use fills the masked field and Save persists it. Explains that lost passphrases cannot decrypt backups and older backups retain their original passphrase. Cancel and Escape preserve the previous input.
- **Local CLI Credential Guidance**: Clarifies that Codex and other local CLIs manage their own login and need no application API key. Corrects API/MCP storage guidance, supplies all five interface languages, and refreshes the READMEs and screenshots.

---

## v1.2.11

### 核心升级亮点（中文）
- **原生写作工作台升级**：新增繁体中文、日语、韩语，完善五语种布局与翻译；支持独立设置正文、界面和代码字体，改进块拖拽、表格、页内导航、查找替换与 AI 对话上下文。语言悬停预览延长至 1 秒，Esc 可撤销预览；只读锁定可直接切回之前的编辑模式。
- **图片管理与引用操作**：引用文档支持双击打开，已引用和未引用图片均可在当前 Markdown 光标处快速插入，复用原图片并支持撤销；完善图片工具栏、导入、WebP/SVG、远程缓存，以及中文、空格、百分号编码和父目录路径在预览与各格式导出中的处理。
- **排版与发布输出**：新增打印预览，完善 PDF、DOCX、HTML、PNG 长图、分享卡和公众号／知乎复制的主题、公式、图表、图片及布局一致性，修复 PNG 图表缩放时的页面位置。
- **编码、换行与撤销保护**：保留 GBK、GB18030、UTF-16 等编码的原始字节及 BOM 约定；修复历史淘汰、超大批量修改、换行转换、选区恢复及无 BOM UTF-16 文首字符边界，确保失败操作保留草稿。优化大量不连续修改的源字节映射性能。
- **恢复、同步与安全边界**：跨设备多轮同步会落盘保存授权外部图片的可移植副本，避免引用断链与级联删除；完善跨窗口草稿、编码冲突与恢复保护。旧凭据清理可重试，修复便携模式初始化和目录权限，限制 MCP／变更集文件读写，拦截异常 SVG 几何与绘制崩溃。
- **桌面与分发完善**：完善原生文件身份、多窗口和命令行路径处理，修复窄窗口、多语言、表格选区与颜色弹窗边界；补齐三端第三方许可证、更新包声明和 macOS DMG 校验流程。移除临时 Viva fork 替换，接入已合入上游的历史与桌面接口并适配最新 Delivery 派发；同步更新中英文 README 与界面截图。

### Highlights (English)
- **Native Writing Workspace**: Adds Traditional Chinese, Japanese, and Korean with five-language layout and translation improvements. Provides separate body, interface, and code font settings, and improves block movement, tables, navigation, find/replace, and AI context. Language hover previews wait one second and can be canceled with Escape; read-only locking returns to the previous editing mode.
- **Actionable Image References**: Double-click a referencing document to open it, or insert a referenced or unused image at the Markdown caret without duplicating the file, with Undo support. Improves image tools, imports, WebP/SVG, remote caching, and Chinese, spaced, escaped, and parent-relative paths across previews and exports.
- **Publishing Fidelity**: Adds print preview and improves themes, math, diagrams, images, and layout in PDF, DOCX, HTML, long PNGs, share cards, and WeChat/Zhihu copies. Fixes page positioning when PNG diagrams are scaled to fit.
- **Encoding, Line Endings, and Undo**: Preserves original GBK, GB18030, and UTF-16 bytes and BOM policy. Fixes history eviction, large batch edits, line-ending conversion, selection restoration, and leading characters in BOM-less UTF-16 while retaining drafts on failure. Makes source-byte mapping for many disjoint edits scale close to linearly.
- **Recovery, Sync, and Security**: Persists portable copies of authorized external images through multi-device sync, preventing broken references and cascading deletion. Strengthens cross-window drafts, encoding conflicts, recovery, retryable credential cleanup, portable startup and permissions, MCP/changeset file access, and SVG geometry and drawing safeguards.
- **Desktop and Distribution**: Improves native file identity, multi-window behavior, and CLI paths; fixes narrow and translated layouts, table selections, and color dialogs. Completes bundled licenses, update-package notices, and macOS DMG verification. Removes the temporary Viva fork replacement, adopts the upstream history and desktop fixes, and migrates UI callbacks to Delivery. Refreshes both READMEs and UI screenshots.

---

## v1.2.10

### 核心升级亮点（中文）
- **表格编辑卡死修复**：修复行内代码与普通文字交界处的标点替换错误，避免将关闭反引号误选入修改范围；保留原有行内格式、撤销记录、UTF-8 BOM、CRLF 及未触及原文字节。
- **失败草稿与退出保护**：相同的失败单元格输入不再反复校验、抢焦点和重绘，修改后可重新提交；退出时提供“保存／不保存／取消”确认，无法提交的草稿不会被误报保存成功，独立窗口中的草稿也会阻止主窗口直接退出。
- **准确保存状态**：仍有未提交的编辑草稿时，状态栏不再显示“已保存”。

### Highlights (English)
- **Table Editing Hang Fix**: Corrects punctuation replacements at inline-code and plain-text boundaries so edits do not consume closing backticks. Preserves inline formatting, undo history, UTF-8 BOM, CRLF, and untouched source bytes.
- **Rejected Draft and Quit Protection**: Stops repeated validation, focus requests, and repaints for unchanged rejected cell input, retrying after edits. Quit offers Save / Discard / Cancel; uncommitted drafts cannot be falsely reported as saved, and drafts in detached windows prevent the main window from quitting directly.
- **Accurate Save Status**: The status bar no longer reports Saved while an editing draft remains uncommitted.

---

## v1.2.9

### 核心升级亮点（中文）
- **云同步数据与凭据隔离**：按工作区和远端隔离同步基线，按远端隔离 Git 缓存并校验凭据使用目标，拒绝切换工作区后的过期结果；关闭工作区、图片或偏好设置同步时，不再将未参与同步的文件误判为删除。恢复文件采用原子替换并检查错误，成功后同步刷新已打开文档，同时保留本地草稿和输入法组合内容。
- **空 Git 仓库与失败推送重试**：修复新仓库先执行恢复、或首次推送失败后无法再次同步的问题；普通备份与增量同步均会重试尚未推送成功的提交，认证和网络失败仍正常报错。
- **独立窗口草稿恢复**：独立窗口及其嵌套窗口中的已命名、未命名草稿均纳入崩溃恢复，关闭某个窗口只清理该窗口自己的恢复记录。
- **CSV/TSV 网格数据保护（Labs）**：网格编辑以原始源文档为准，补齐切换视图、撤销、保存、自动保存、崩溃恢复及外部修改检查；无法安全投影的输入保留源码模式，避免丢失字段内容和未保存修改。CSV/TSV 网格仍默认关闭。
- **拼写定位与发布复制修复**：纠正重复单词的拼写替换位置；代码块、表格单元格与公式选区按各自上下文复制，公式保留完整公式块，补齐反向选区和文档归属检查；完善引用式图片、带空格路径及 HTML 图片的发布处理与待上传提示。
- **公众号图片后台上传**：配置图床后，发布复制的渲染和图片上传在后台完成，上传期间可继续编辑；任务固定使用发起时的文章、图片路径和配置，再次执行发布复制、富文本复制或关闭窗口会取消旧任务，完成后统一更新剪贴板与提示。

### Highlights (English)
- **Sync Data and Credential Isolation**: Scopes sync baselines to the workspace and remote, isolates Git caches by remote, and validates credential targets, rejecting stale results after workspace changes. Disabled workspace, media, or preference scopes no longer turn excluded files into deletions. Restores use checked atomic replacement and refresh open documents while preserving local drafts and IME composition.
- **Empty Git Remote and Failed Push Recovery**: Fixes retries after restoring from a new empty repository or failing the first push. Both bundle backups and incremental sync retry unpublished commits while retaining authentication and network errors.
- **Detached-Window Draft Recovery**: Persists named and untitled drafts from detached and nested windows for crash recovery; closing one window clears only its own recovery records.
- **CSV/TSV Grid Data Protection (Labs)**: Keeps the raw source authoritative across view changes, undo, save, autosave, crash recovery, and external-change checks. Inputs that cannot be safely projected remain in source mode to preserve field contents and unsaved edits. The grid remains disabled by default.
- **Spelling Targets and Publish Selections**: Replaces the intended occurrence of repeated misspelled words. Code, table-cell, and math selections retain their respective context, with complete formula blocks for math, normalized reversed selections, and document ownership checks. Improves publishing of reference images, paths containing spaces, and HTML images with pending-upload feedback.
- **Background WeChat Image Uploads**: With an image host configured, publish rendering and uploads run in the background so editing stays responsive. Each request captures its article, image paths, and configuration; a new publish copy, rich-text copy, or window shutdown cancels the old request. Completion updates the clipboard and feedback together.

---

## v1.2.8

### 核心升级亮点（中文）
- **三端操作系统代理自动识别（零 CGO）与清晰更新错误提示**：新增跨平台 `internal/sysproxy`，在未设置 `HTTPS_PROXY` / `HTTP_PROXY` / `ALL_PROXY` 环境变量时（如直接从桌面/启动台打开应用）自动读取 **macOS (`scutil --proxy`)**、**Windows 注册表 (`Internet Settings`)** 与 **Linux (`gsettings`)** 系统代理及绕过规则（带 5 秒缓存、未开启或探测失败时静默直连零副作用），接入 CNB / GitHub 双源更新检查、增量补丁/整包下载与更新说明全链路，并将双源失败按代理不通、域名解析失败与连接超时细分为清晰的中英文提示。
- **CNB 发布镜像极速同步**：将发布脚本对象存储上传切换为 `node:https` + IPv4 + 整块 Buffer 直传与 120s 空闲无流量超时，消除跨洋链路下 Undici `300s` `headersTimeout` 中断，实现 40+ 发布资产秒级同步至 CNB。

### Highlights (English)
- **Cross-Platform OS System Proxy Auto-Detection (Zero-CGO) & Actionable Update Diagnostics**: Adds `internal/sysproxy` so desktop-launched MarkStack automatically inherits **macOS (`scutil --proxy`)**, **Windows registry (`Internet Settings`)**, and **Linux (`gsettings`)** system proxy and bypass rules whenever standard proxy environment variables are unset (with 5s caching and silent direct fallback when unconfigured); wires it across dual-source CNB/GitHub update checks, delta/full downloads, and release notes, and classifies dual-source failures into clear proxy, DNS, and timeout diagnostics.
- **High-Speed CNB Release Mirroring**: Switches CNB object uploads in `scripts/sync-cnb-release.mjs` to `node:https` over IPv4 with buffered payloads and a 120s idle-socket timeout, eliminating Undici's 300s `headersTimeout` failures and mirroring 40+ release assets in seconds.

---

## v1.2.7

### 核心升级亮点（中文）
- **「墨栈 · 砚叠纸页（Inkstone Stack）」品牌视觉重塑与 `1.65px` 定制矢量图标体系**：全新设计 1024px 品牌主图标（圆润砚石底座、层叠暖白宣纸页叠、朱砂丝带书签与几何墨色 `M` 字标），统一生成 macOS `.icns`、Windows 多分辨率 `.ico`、Linux 应用图标与侧边栏单色 `MarkstackMark` 徽标；重绘全工作台 **`1.65px` 等线圆角矢量图标套件**（含清晰的 `Aa` 外观排版图标），并新增立体双层 **`UiKbd` 实体键帽徽章**，覆盖菜单、命令面板、悬浮提示与快捷键设置。
- **纸张优先（Paper-First）无边框顶栏、打字自动静默（Auto-Quiet）、页内目录与 `26px` 静默底栏**：顶栏精简为无分割线纸面融合布局（滚动越过首屏才浮现 `1px` 细线），单文档居中展示无 `.md` 后缀的纯粹标题（保留左键拖拽移动窗口，右键点击标题弹出重命名/显示位置/复制路径菜单，也可在设置中恢复显示后缀）；连续打字自动淡化顶栏与底栏控件，移动指针、切换焦点或按键即刻唤醒；宽屏画布左侧空白区自动呈现可点击跳转与一键收起的 **页内浮动目录（In-Paper TOC）**，窄屏可通过 `26px` 静默底栏左侧 `[目录]` 呼出目录浮层；底栏右侧字数胶囊点击展开 **`DocInfoCard` 文档统计卡片**（含总字数、中文字数、字符数、段落/行、阅读时长、`CRLF/LF · UTF-8 BOM` 编码徽章与写作字数目标）。
- **8 套日夜成对全工作台主题、微缩预览卡与三态外观模式**：偏好设置升级至 `v3`（无损兼容迁移历史主题与配置），内置 **素纸（Paper）、宣暖（Warm）、云雾（Mist）、松烟（Pine）、石墨（Graphite）、樱染（Sakura）、琥珀（Amber）、北境（Nord）** 8 套日夜成对全工作台配色（纸面、侧边栏、顶底栏、代码块、引用条与表格条纹整体协调联动），顶栏 `Aa` 外观浮层与两栏式「设置 → 外观与通用」均提供 **浅色 / 深色 / 跟随系统** 三态实时同步及 **2×4 微缩工作台主题预览卡**（工作区 `.markstack/themes/*.json` 自定义主题升级为 `os.OpenRoot` 安全沙箱读取与帧间零 I/O 缓存），并在「设置 → 写作与导出」新增正文字体实时双语排版样张预览。
- **精简 `≡` 文件菜单、可视化导出卡片与 `540px` 全局命令面板**：重构窗口左上角 `≡` 文件菜单为紧凑单层浮层（内置笔记/方案快捷模板胶囊）；顶栏右侧独立导出卡片顶部提供 **`[PDF]` / `[DOCX]` / `[HTML]` 可视化格式磁贴** 与公众号/知乎/通用富文本复制及 2×2 四套富文本风格切换芯片；命令面板拓宽至 **`540px`**，补齐沉浸写作、灵感速记、前后导航、粘贴为 Markdown 与三态外观切换等跨平台快捷命令，配备类别胶囊徽章、当前主题状态标记、等宽右对齐 `UiKbd` 快捷键与底部按键引导栏。
- **`38px` 选区悬浮胶囊、智能包裹/粘贴成链、分组 `/` 斜杠菜单与精致块级排版**：顶部常驻格式栏默认收起（可通过 `Cmd/Ctrl + Shift + M`、外观浮层、底栏快捷入口或设置随时常驻开启），选中文字即刻就近弹出 **`38px` 选区格式胶囊**（`H1` / `H2` / `H3` / `B` / `I` / `U` / `S` / 行内代码 / 高亮 / 链接 + 清除格式 + AI 润色）；支持选中文字输入 `*`、`` ` ``、`~`、`=` 一键成对包裹为斜体、代码、删除线、高亮，以及复制 `http(s)://` 链接（含括号与方括号标签转义）后选中文字直接粘贴生成 `[选中文字](URL)`（单步 `Cmd/Ctrl+Z` 撤销，绝不污染剪贴板）；`/` 斜杠菜单升级为支持鼠标滚轮浏览、带双语分类组头与图标徽章的精致列表；左侧块操作手柄（`+` / `⋮⋮`）拖拽与上下移严格仅修补受影响块区间，100% 保留未触及紧凑列表、多段引用、YAML 属性头、`UTF-8 BOM` 与 `CRLF`；表格升级为 **`8px` 圆角外框** 与语义化表头/斑马纹填充，同步打磨 `10px` 圆角代码块聚焦光晕、圆润任务复选框与 5 类定制语义提示块微图标。

### Highlights (English)
- **"Inkstone Stack" Brand Identity & `1.65px` Custom Vector Icon Suite**: Introduces a newly crafted 1024px master brand icon (rounded inkstone base, layered warm-white paper sheets, vermilion silk bookmark ribbon, and geometric ink `M` monogram) across macOS `.icns`, multi-size Windows `.ico`, Linux desktop icons, and the monochrome `MarkstackMark` glyph; standardizes the entire UI on a **`1.65px` rounded-stroke vector icon suite** (including a crisp `Aa` typography/appearance glyph) paired with tactile **`UiKbd` keycap badges** across menus, Command Palette, tooltips, and Shortcut settings.
- **Paper-First Borderless Topbar, Auto-Quiet Typing Chrome, In-Paper TOC & Quiet `26px` Footer**: Removes topbar clutter and hairline dividers at scroll top for a seamless paper surface, centering a clean extension-free document title in single-tab mode (preserving left-drag window movement while right-clicking opens Rename / Reveal / Copy Path, with a Settings toggle to show `.md`); dims top and bottom chrome automatically during active typing and wakes immediately on pointer, focus, or navigation input; renders a clickable **In-Paper Floating TOC** in wide canvas left margins (falling back to a floating TOC popover from the `[TOC]` pill on narrow windows); slims the footer to **`26px`** with an expandable **`DocInfoCard`** popover for total words, CJK characters, character counts, paragraphs/lines, reading time, `CRLF/LF · UTF-8 BOM` badge, and writing goals.
- **8 Paired Whole-Workbench Themes, Miniature Preview Cards & Live 3-Way Appearance Mode**: Upgrades preferences to `v3` (transparently migrating legacy keys) with 8 Light/Dark paired whole-workbench themes — **Paper, Warm, Mist, Pine, Graphite, Sakura, Amber, and Nord** — harmonizing canvas paper, sidebars, chrome bars, code cards, blockquotes, and table stripes; adds live OS-tracking **Light / Dark / System** mode segments and a **2×4 miniature workbench theme preview grid** in both the `Aa` Appearance popover and redesigned two-column **Settings → General** (backed by symlink-safe `os.OpenRoot` loading and zero-per-frame-I/O caching for `.markstack/themes/*.json` custom themes), plus a live bilingual typography specimen in **Settings → Typography & Export**.
- **Slimmed `≡` File Menu, Visual Export Card & `540px` Command Palette**: Streamlines the `≡` File popover into a clean single-level menu with quick Note/Proposal template pills; upgrades the topbar Export popover with tactile **`[PDF]` / `[DOCX]` / `[HTML]` format tiles**, one-click WeChat / Zhihu / Generic rich-copy actions, and a 2×2 4-style chip grid; widens the Command Palette to **`540px`** with full cross-platform action parity (Distraction-Free Mode, Quick Capture, Navigate Back/Forward, Paste as Markdown, Light/Dark/System Appearance), category pills, active-state indicators, right-aligned `UiKbd` chords, and a keyboard navigation footer.
- **`38px` Selection Bubble, Smart Auto-Wrap & Paste-to-Link, Grouped `/` Slash Menu & Lossless Block Reorder**: Defaults the pinned top formatting toolbar to hidden (restorable anytime via `Cmd/Ctrl + Shift + M`, Appearance popover, footer pill, or Settings) in favor of an instant **`38px` floating Selection Bubble Menu** (`H1`, `H2`, `H3`, `B`, `I`, `U`, `S`, Code, Highlight, Link, Clear Formatting, and AI); supports wrapping non-empty selections by typing `*`, `` ` ``, `~`, or `=` and pasting `http(s)://` URLs (including parenthesized URLs and bracketed labels) onto selected text to form `[text](url)` in a single undo step; upgrades the `/` Slash Menu with mouse-wheel scrolling, bilingual section headers, and icon badges; restricts gutter (`+` / `⋮⋮`) block reordering strictly to the moved range to preserve untouched tight lists, multi-paragraph blockquotes, YAML frontmatter, `UTF-8 BOM`, and `CRLF`; refines tables with **`8px` rounded outer borders** and theme-calibrated header/stripe fills alongside `10px` rounded code cards, custom task checkboxes, and bespoke semantic callout micro-icons.

---

## v1.2.6

### 核心升级亮点（中文）
- **CNB 国内高速下载源与双源自动互备同步**：GitHub 代码/标签与 Release 全量安装包、多基线 `.patch` 增量补丁及签名 `latest.json` 自动同步至 `https://cnb.cool/caichangqing1120/markstack`；应用内「设置 → 关于与更新」及 `scripts/install-macos.sh` 支持切换 **CNB 国内源 / GitHub 官方源**，检查更新与下载（含增量补丁与完整包）均支持单源失败自动无感回退至另一源（仅双源均失败时报错），全程复用同一 Ed25519 公钥与 SHA-256 校验。
- **大目录广度优先分层扫描、按需增量展开与一键文件夹下钻**：`workspace.ScanWithLimit` 升级为按深度层级广度优先分配配额并保持前序树序输出（解决返回 `~` 等超大父目录时前序深层目录耗尽配额导致 `Documents`/`Desktop` 展开为空的问题），支持深层截断目录点击按需补扫与文件夹行悬浮一键「设为工作区根目录」下钻按钮。
- **文件子菜单焦点域修复、空白公式卡片引导与全菜单图标去重**：修复「文件」下拉子菜单 `TrapFocus` 导致父菜单选项无法点击及外部点击/`Esc` 无法取消的问题；空白 `$$` LaTeX 公式与空白 Mermaid 代码块改为展示友好输入引导占位（不再误报“不支持的公式”）；新增 16 枚 24×24 矢量图标，彻底消除全菜单重复图标。

### Highlights (English)
- **CNB High-Speed Mainland China Mirror & Automatic Bidirectional Update Fallback**: Automatically mirrors Git branches/tags and full GitHub Releases (installers, multi-base `.patch` delta files, and signed `latest.json` feeds, including the rolling `beta` feed) byte-for-byte to `https://cnb.cool/caichangqing1120/markstack`; adds **CNB / GitHub** download source selection in **Settings → About & Updates** and `scripts/install-macos.sh` (`--source auto|cnb|github`), with transparent bidirectional fallback across update checks, release notes, delta patches, and full package downloads (failing only if both sources fail) while verifying every payload against the same embedded Ed25519 public key and SHA-256 digests.
- **Breadth-First Stratified Directory Scanning, On-Demand Expansion & One-Click Folder Drill-Down**: Upgrades `workspace.ScanWithLimit` to allocate node quotas breadth-first by depth level while preserving pre-order tree output (preventing early deep subdirectories from exhausting the scan budget and leaving sibling folders such as `Documents` or `Desktop` empty when navigating up to `~`), with on-demand incremental rescanning for truncated deep folders and a hover one-click **Open Folder as Workspace Root** drill-down action on folder rows.
- **File Submenu Focus-Trap Fix, Empty Math/Mermaid Placeholders & Menu-Wide Icon Deduplication**: Fixes `TrapFocus` on **File** flyout submenus blocking clicks on parent menu items and preventing outside-click / `Esc` dismissal; replaces false "unsupported formula" errors on empty `$$` LaTeX math blocks and empty Mermaid fences with friendly input guidance placeholders; adds 16 new 24×24 vector icons to eliminate duplicate icons across all menus.

---

## v1.2.5

### 核心升级亮点（中文）
- **工作区导航与根目录切换**：侧边栏标题升级为 `<文件夹> ▾` 下拉菜单，支持一键返回上级目录、切换工作区文件夹与 **关闭工作区**（保留脏标签页草稿并停止关联后台检索），文件树文件夹右键新增 **设为工作区根目录** 钻取；同步补齐 macOS 原生菜单、窗口内「文件」菜单与命令面板入口。
- **后台索引与三端文件监听性能升级**：`VaultDaemon` 实现无锁磁盘 I/O、增量 `docFreq` 统计与 Copy-on-Write 快照（消除双倍克隆），接入多窗口引用计数（`AcquireVaultDaemon` / `ReleaseVaultDaemonAsync` 异步关闭不阻塞 UI 线程）与多订阅通知（`SubscribeNotify`）；统一 13 类忽略目录 `ShouldSkipDir`；新增 `O(1)` `WikiLinkIndex` 与 `disk_watch` 异步防抖；加固三端 `internal/fswatch`——macOS 采用 `O_EVTONLY` 描述符与轮询背压控制、Linux 增设 `inotify` 4096 目录监听上限并正确处理 `IN_IGNORED` / 复用 `wd`、Windows 使用 `CancelIoEx` + `GetOverlappedResult` 并通过 `runtime.Pinner` 固定异步 `ReadDirectoryChangesW` 缓冲区。
- **数据安全与崩溃加固**：修复 macOS 拼写检查非 ASCII / Emoji 词项的 UTF-16 `NSRange` 崩溃并隔离 Windows 独立 `LockOSThread` COM 拼写线程；修复未保存含点号标题的 `recovery.json` 校验与回退；加固 `wikilink` 跨目录原子重写与 Markdown / `WikiLink` 路径逐段 ASCII 分隔符转义（保留原始中文字符可读）；在 `Changeset` 审阅与 `Sync` 同步冲突 `accept-remote` 中完整保留 `CRLF` 与 `UTF-8 BOM`（精准匹配对应打开标签页，绝不误写无关当前脏标签页），并通过 `SameDocumentLocation` 补齐 macOS/Windows 大小写折叠（case-folded）脏标签保护；支持 macOS/Windows 仅大小写重命名（case-only rename），容忍无关缺失标签页，并在重命名落盘后遭遇 `ErrConflict` 时完整执行链接/折叠态/选中项/最近记录/快照桶 rebase 并调用 `observeDisk` 弹出冲突横幅；源码编辑严格保留原文件 `CRLF`/`LF`；多窗口 `Cmd/Ctrl+Q` 退出守卫忽略已关闭的分离窗口；保留 CLI 启动场景下的 `session.json`；本地历史改为原子临时文件写入并在标签/文件树（含文件夹）重命名时自动迁移快照桶（`MigrateBucket`）；新增 `.mdown` 识别；会话标签页、恢复草稿与偏好设置上限分别提升至 `64` / `128` / `16 KiB`；AI SSE 流接入空闲超时（不误遮蔽正常 `io.EOF`）与按场景区分的 `ChatRequest.MaxTokens`（幽灵续写 `64`、全文审校与批注 `16384`）。
- **核心编辑、中文排版发布与 AI 体验**：`/` 斜杠菜单与行内触发不再破坏既有行内格式；扩展 `SmartPunct` 在 frontmatter、代码块/行内代码段、GFM 管道表格分隔行（`| --- |`）及 Markdown 链接目标/标题内的拦截守卫，并优化悬浮格式工具条；PDF 导出全量接入 `inlineFlow` 路由，支持嵌套列表与多段引用、修正 `PunctOpen` 左移与跨页引用/提示块竖线坐标、表头样式与高表跨页拆分、标题防孤行及 `UTF-16BE` `/Title` 元数据，并在 PDF 与 PNG 长图导出中完整映射 `▶`/`▼` 折叠箭头与任务复选框字形；HTML 导出修正 W3C CSS Text L4 `text-spacing-trim` 反转映射（`all`→`normal`、`off`→`space-all`）并安全投影 `<kbd>`、`<details>`/`<summary>` 与严格校验的 `<span style>`；知乎发布升级为基于 DOM 文本节点的公式安全展开（跳过代码段、HTML 属性与 `$5-$10` 等货币写法）并移除代码块行号；公众号发布统一输出内联 `<svg>` 矢量并支持图床上传；支持选区富文本复制、DOCX A4 页面与 CJK 排版属性、PNG 长图/分享卡超出 `8192 px` 最大逻辑高度时的本地化截断提示，以及无损原始 PNG / JPG / 动图 GIF 粘贴与跨画布、HTML、富文本复制、DOCX、PDF、PNG 长图的 `8192 px`（`24 MP`）高分辨率图片渲染与导出；优化 AI Mermaid 重试流心跳、frontmatter 处理、幽灵续写失败退避与对话消息视口裁剪。
- **桌面端交互与细节打磨**：新增多窗口激活切换（`OnActivate`）时动态路由 macOS 原生菜单栏至当前活动窗口；新增独立 `layerConfirmModal` 顶层确认弹窗叠层与模态快捷键隔离（完整保留弹窗输入框内的标准编辑组合键），并在输入框聚焦空态时保持 placeholder 占位提示可见；修复崩溃恢复警告横幅在 `layerStatusBar`（Layer 2）上的叠层遮挡；同名标签页自动补齐父目录消歧并显示完整路径提示；修复侧边栏 tooltip `SideOf` 方向、搜索框双光标并新增 `×` / `Esc` 快捷清空；修复右键菜单残影与点击死区，新增文件树空白区右键菜单、`F2` 快捷键重命名与更清晰的行内重命名报错；记忆非 Markdown 文档的视图模式；优化标签栏溢出平移、滚轮横向滚动与中键关闭；修复状态栏文本裁切并展示 `UTF-8 BOM` 状态标识。
- **架构解耦、上游 Viva 对齐与 CI 提速**：切换 Viva 依赖直连上游 `github.com/vivaui/viva` `main`（移除临时 fork `replace` 快照）；从 `*model` 抽离 `aiController`、`mcpCoordinator`、`syncCoordinator` 与覆盖 153 条命令的声明式 `commandRegistry`；新增具名图层常量 `layers.go`（`cmd/markstack` 生产代码清零全部数字 `PushLayer`/`Layer` 字面量）与 `overlayDispatcher`（`onKey` 由 572 行精简至 18 行）；内联删除 125 个 `*model` 转发垫片，`*model` 方法数由 `906` 降至 **`698`**（`func(*model)` 自由函数 `78`，总 `*model` 例程由 `982` 降至 `776`），并将 `scripts/ratchet.json` 方法上限收紧至 **`700`**（字段保持 `93/95`）；CI 消除 `macos-15` 并发争抢、修复 Windows `GOCACHE` 路径与分片缓存 key、稳定 `5MiB` 输入延迟预算测试，并在 `scripts/ratchet.sh` 输出子系统与自由函数可见性统计。

### Highlights (English)
- **Workspace Navigation & Root Switching**: Turns the sidebar header into a `<Folder> ▾` dropdown with **Open Parent Folder**, **Switch Folder…**, and **Close Workspace** (preserving dirty tabs and canceling active workspace searches), adds **Open Folder as Workspace Root** in folder context menus, and wires matching entries across macOS native menus, in-window File menus, and the Command Palette.
- **Indexing & Cross-Platform File Watcher Performance**: Moves `VaultDaemon` to lock-free disk I/O, incremental `docFreq`, and copy-on-write snapshots (eliminating double clones), backed by multi-window reference counting (`AcquireVaultDaemon` / `ReleaseVaultDaemonAsync` so UI shutdown never blocks) and multi-subscriber `SubscribeNotify`; unifies the 13-directory `ShouldSkipDir` filter; adds `O(1)` `WikiLinkIndex` and asynchronous debounced `disk_watch`; hardens `internal/fswatch` across all three OSes (macOS `O_EVTONLY` + poll backpressure, Linux `inotify` 4096-dir cap + `IN_IGNORED` / reused `wd` handling, Windows `CancelIoEx` + `GetOverlappedResult` + `runtime.Pinner`-pinned async `ReadDirectoryChangesW` buffers).
- **Data Safety & Crash Hardening**: Fixes macOS UTF-16 `NSRange` crashes on non-ASCII / emoji words in spellcheck and isolates Windows COM spellcheck onto a dedicated `LockOSThread` worker; guards/falls back untitled dot-title drafts in `recovery.json`; hardens `wikilink` cross-dir atomic rewrites with segment-wise ASCII delimiter escaping across Markdown/WikiLink paths (keeping literal CJK characters readable); preserves `CRLF` and `UTF-8 BOM` across `Changeset` review and `Sync` conflict `accept-remote` (accurately matching open tabs without touching unrelated active dirty tabs), backed by macOS/Windows case-folded `SameDocumentLocation` dirty-tab protection; supports case-only renames on macOS/Windows, tolerates unrelated missing tabs, and rebases links, collapsed state, selection, recents, and snapshot buckets (plus `observeDisk` conflict banner) on post-rename `ErrConflict`; preserves `CRLF`/`LF` newlines in source editing; fixes multi-window `Cmd/Ctrl+Q` quit guards to ignore closed detached windows; preserves `session.json` across CLI launches; adds atomic snapshot writes and automatic snapshot bucket migration (`MigrateBucket`) on tab and tree/folder renames; adds `.mdown` detection; raises manifest/recovery/preferences limits to `64` / `128` / `16 KiB`; adds SSE stream idle timeouts (without masking clean `io.EOF`) and per-action `ChatRequest.MaxTokens` (`64` for Ghost Text, `16384` for full-doc proofread and editorial review).
- **Core Editing, CJK Publishing & AI Polish**: Preserves inline formatting across `/` slash and inline triggers; expands `SmartPunct` guards across frontmatter, fenced/inline code spans, GFM pipe-table separators (`| --- |`), and Markdown link destinations/titles, and polishes the floating format toolbar; routes PDF lists, blockquotes, headings, and tables through `inlineFlow` with nested list/quote recursion, accurate `PunctOpen` shifting, cross-page quote/callout bars, styled headers, tall-row splitting, heading orphan protection, and `UTF-16BE` `/Title` metadata, while mapping `▶`/`▼` disclosure and task-checkbox glyphs in PDF and Long PNG exports; fixes inverted W3C CSS Text L4 `text-spacing-trim` mappings in HTML export (`all`→`normal`, `off`→`space-all`) and safely supports `<kbd>`, `<details>`/`<summary>`, and strictly validated `<span style>`; upgrades Zhihu math expansion to DOM text-node-safe traversal (skipping code spans, HTML attributes, and currency like `$5-$10`) and omits pre line numbers; unifies WeChat publishing on inline `<svg>` vectors with image-host upload support; adds selection rich copy, DOCX A4 page size & CJK style flags, localized PNG height-truncation notices (`8192 px`), and lossless raw PNG / JPG / animated GIF paste plus `8192 px` (`24 MP`) high-resolution image rendering and export across Canvas, HTML, Rich Copy, DOCX, PDF, and Long PNG; fixes AI Mermaid retry stream lifecycle, frontmatter handling, Ghost Text backoff, and chat viewport culling.
- **Desktop UX Refinements**: Adds active-window macOS native menu routing (`OnActivate`) across multi-window tear-off sessions; introduces dedicated `layerConfirmModal` z-order layering and modal shortcut isolation (preserving modal input editing chords) and keeps focused empty-input placeholders visible; fixes crash recovery warning layering at `layerStatusBar` (Layer 2); adds parent-folder disambiguation and path tooltips for duplicate tabs; fixes sidebar tooltip `SideOf` placement, eliminates double carets, and adds `×` / `Esc` search clearing; fixes context-menu ghosts and dead zones while adding empty-tree context menu, `F2` rename, and clearer inline rename error messages; remembers view mode for non-Markdown files; improves tab bar overflow panning, wheel scroll, and middle-click close; prevents status bar clipping and shows `UTF-8 BOM` indicators.
- **Architecture Refactor, Upstream Viva Alignment & CI Reliability**: Switches the Viva dependency directly to upstream `github.com/vivaui/viva` `main` (removing the temporary fork `replace` snapshot); extracts `aiController`, `mcpCoordinator`, `syncCoordinator`, and a 153-command declarative `commandRegistry` from `*model`; adds named z-order constants in `layers.go` (zero numeric `PushLayer`/`Layer` literals left in `cmd/markstack` production files) and `overlayDispatcher` (shrinking `onKey` from 572 to 18 lines); inlines 125 `*model` delegating shims, reducing `*model` methods from `906` to **`698`** (`func(*model)` free functions at `78`, total `*model` routines `982 → 776`) and tightening `scripts/ratchet.json` ceiling to **`700`** (fields unchanged at `93/95`); eliminates `macos-15` CI concurrency contention, fixes Windows `GOCACHE` and shard cache keys, stabilizes the `5MiB` typing latency budget test, and adds `ratchet (info)` visibility output.

---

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

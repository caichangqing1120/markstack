# MarkStack for Lithe

在 Lithe 的原文件标签页直接编辑本地 Markdown，沿用项目树、保存设置和撤销历史。插件专注写作和阅读，省略了导出、发布、云同步和 AI 功能。

## 0.4.0 更新说明

- 从「打开方式」选择 MarkStack，当前文件就能在原标签排版编辑。选择「始终用“MarkStack”打开 *.md」后，下次从项目树直接进入。安装插件不会改动已有偏好。
- 无序列表、有序列表和任务列表都能回车续写。回车后立即输入多行普通文字，每行会成为一项。已有列表标记的多行内容可保留标记。
- 在不超过 128 块的文档中，普通段落和简单列表可原位编辑。切换段落时保留尚在等待写回的点击，文末输入框会滚入可见区域。
- 分段读取最多 256 KiB 的文档。原标签监听宿主的撤销、重做和外部编辑。未确认草稿遇到冲突时暂停写回。

**刚打完字就要保存，请点 MarkStack 工具栏的「保存」，等到显示「已保存」再关闭文件。** 在 Lithe 0.9.2 原文件标签中，按键早于最后一次写回时，⌘S 可能只保存上一次的内容。若仍显示「已修改 · 未保存」，请再点「保存」。详见 [Lithe #3672](https://github.com/1lck/Lithe-IDEA/issues/3672)。

## What’s new in 0.4.0

Choose **Open with → MarkStack** to edit in the original file tab. You can make it the default for the matching extension. Enter continues bullet, numbered and task lists. Multiple lines of plain text become individual list items, and existing markers are preserved. The editor follows host document changes and reads files up to 256 KiB in chunks.

**Use the MarkStack Save button immediately after typing.** In the original tab, Lithe 0.9.2 can handle the save shortcut before the final edit reaches the document. Wait for **Saved** before closing. The plugin requests `views.refresh` to notify its own views of document changes.

## 安装与开始写作

1. 本版以 Lithe Desktop 0.9.2 为验证基准，依赖自定义编辑器和分段快照。旧宿主可继续使用 0.3.0。使用与 Lithe 进程的操作系统和架构一致的 ZIP。Apple 芯片 Mac 通常选 `darwin-arm64`，Intel Mac 选 `darwin-x64`。保留 ZIP 原样。
2. 在 Lithe 中进入「设置 → 插件」，点齿轮，选择「从磁盘安装插件…」，选中 ZIP 并检查权限。原生界面在 IDE 进程内执行，只加载自己信任的构建。试用时可选择「本次会话信任」。
3. 在受信任的本地项目中打开 UTF-8 的 `.md` 或 `.markdown` 文件，点标签栏「打开方式 → MarkStack」。再次打开此菜单可设为当前扩展名的默认编辑器，也可切回「文本编辑器」。右侧工具窗口的「打开排版页」仍可另开标签。
4. 点击正文即可开始输入，点击另一段切换编辑位置。「完成」退出当前输入框。「阅读」显示连续正文，点击网页链接会交给 Lithe 打开。编辑标题、含样式的段落、图片、表格或超过 128 块的文档时，原排版保留在画布中，在下方的原生输入框修改内容。
5. 选中文字后可切换粗体、斜体、删除线、高亮、代码或设置链接。取消选区后可切换正文、标题、引用、列表和任务。复杂嵌套无法安全转换时会保留原文。
6. 「段落」提供前插、后插、上下移动和删除操作，删除需再次确认。「＋ 新段落」仍可在文末追加。选择「跨段」在同一输入框中编辑相邻段落的 Markdown，用「再选一段」扩大范围，完成后点「应用」或「保存」。请留意复制内容中的标记和换行。
7. 点击表格，在「上一格」「下一格」之间切换，按行列位置修改可编辑单元格。含图片的普通段落使用 Markdown 输入，保留图片标记即可只修改旁边的文字。

## 运行程序与权限

社区安装包包含一个原生视图（`lib/markstack.dylib`、`lib/markstack.so` 或 `lib/markstack.dll`）和一个本地标准输入输出后端（`bin/backend`，Windows 为 `bin/backend.exe`）。原生视图在 Lithe 进程内运行。后端通过 Lithe 读取项目元数据和当前文档、打开标签、应用编辑并请求保存。插件通过 `browser.open` 请求宿主打开用户点击的 HTTP(S) 链接，通过 `workspace.files.read` 读取文档引用的本地图片。新增的 `views.refresh` 允许后端把文档版本和保存状态通知当前工作区内的插件视图，通知不含正文。安装时请核对权限。插件不主动下载远程图片。

安装后，Lithe 保留原有的 Markdown 打开方式。右侧工具窗口和命令面板提供 MarkStack 入口。单独构建的预装候选位于 `build/lithe/pre-sign/`，需要由发行方签名，不能作为社区包上传。

## 快捷键

- 原文件标签的 `⌘S` 或 `Ctrl+S` 由宿主处理。请等本次输入同步完成后再按快捷键，或直接点插件的「保存」。另开的排版页仅在段落输入框有焦点时接收保存快捷键。
- 在排版编辑页点击「查找」，或使用 Lithe 的查找命令（通常为 `⌘F` 或 `Ctrl+F`）。点「下一处」跨块查找可见文字，多段文档会单独显示命中块。关闭查找返回全文。追加或跨段输入期间只查找当前草稿。
- 原文件标签的撤销和重做使用 Lithe 的文档历史。另开的排版页在段落内使用输入框的本地历史，可切回源码撤销跨段修改。清空围栏代码块时，请点「清空代码」确认。
- 插件清单不添加全局键位。自定义键位请以 Lithe 实际设置为准。

## 编辑段落

- 在普通段落中按一次回车换行，连续按两次并继续输入可拆成两段。列表中按回车会延续列表标记。
- 可以直接输入或粘贴 Markdown，例如 `**加粗**`、`[链接](a.md)`、`# 标题` 和 `- 列表项`。写回后会重新识别段落格式。
- 全选普通段落的内容并删除可移除该段。如果输入框无法区分清空和撤销初始内容，会先保留原文，点「删除段落」确认。
- 点「完成」会等待当前编辑同步。若编辑可能破坏相邻内容，面板会说明原因并保留草稿。可以调整草稿，或先复制再切回文本编辑器继续编辑。

## 保存与撤销

- 开页会读取当前源码缓冲区，包括尚未保存的改动。已上屏的段落修改自动同步到 Lithe。拼音等尚未提交的组字内容不会提交为编辑。
- 点排版页上的「保存」请求 Lithe 写入磁盘。启用 Lithe 自动保存时，宿主也可能在停顿、切换标签等时机保存。插件不修改这些设置。
- 一次被宿主接受的补丁对应一步撤销，连续输入可能产生多步。原标签自动跟随宿主修改。通过工具窗口另开的排版页需要点「刷新」重新读取。
- 源码已变化时会停止写回。请保留或复制当前草稿，切回文本编辑器核对。确认后可选「放弃草稿并重载」。磁盘有其他修改时，由 Lithe 处理冲突。
- 临时草稿仅在同一进程、同一工作区和同一打开文档内尝试恢复，最多保留 16 份。退出 IDE、关闭源码页、重启或更换工作区前，请先确认保存。恢复的草稿不会自动覆盖源码。

## 当前范围

- 在 Apple 芯片 Mac 上使用 Lithe Desktop 0.9.2 的无界面工作台验证。当前源码的编辑页已取消手动分页，超过 128 块时由宿主按可见范围加载。支持普通段落、标题、引用、列表、任务勾选、部分行内样式和可安全改写的围栏代码块。
- 文档包含单独的 CR 换行时请使用源码页。支持 LF、CRLF 和这两者的混排。文档按每次最多 128 KiB 分段读取，全文最多 256 KiB，原生输入框一次最多返回 64 KiB 的 UTF-8 文本。超长段落、复杂嵌套或不能保留原始标记的修改请用源码页处理。超限粘贴不会以截断内容替换原稿。
- 每次打开、刷新或切换模式时，最多尝试读取 4 个不同的项目内 PNG、JPEG 或 GIF 文件，每个文件不超过 128 KiB、4096 × 4096 边界和 4 百万像素。缺少权限、超限或远程图片可能只显示替代文字。复杂 HTML、公式和 Mermaid 的编辑仍有限。
- ZIP 使用社区清单。macOS 二进制使用本地临时签名，未经 Apple 公证。原生插件接口可能随宿主变化，升级 Lithe 后请先用副本验证。

## 从源码构建

在仓库根目录执行。需要 Python 3、Go 1.26 和支持本机 cgo 的 C 编译器。后端的独立 Go 模块指定 Go 1.27.5。首次构建需要取得 Go 依赖和两份锁定 SHA-256 的上游头文件。macOS 构建会执行本机临时签名。

```sh
python3 -B scripts/package-lithe-plugin.py
python3 -B scripts/package-lithe-plugin.py --verify build/lithe/markstack-lithe-0.4.0-darwin-arm64.zip
```

第二条命令使用 Apple 芯片 Mac 的产物举例。打包脚本在 `build/lithe/` 生成 ZIP 与同名 `.sha256`。交叉编译时用 `--os darwin|linux|windows` 和 `--arch arm64|amd64` 选择目标，并通过 `CC` 指定相应的 C 工具链。生成包名里的 `x64` 对应 `amd64`。

- [打包脚本](../../scripts/package-lithe-plugin.py) 将插件清单、图标、授权说明、后端和单个原生库放在同一个插件目录下。
- [原生视图](nativeview) 通过 Viva C 接口绘制，使用 Lithe v2 绑定请求本插件的后端。
- [Go 后端](../../cmd/markstack-lithe) 使用 Lithe SDK 的标准输入输出协议。它检查工作区、文档、版本和内容，调用 [MarkStack 编辑逻辑](../../internal/editorhost/buffer.go) 生成源区间补丁，交给宿主写回。
- [ABI 探针](abi) 只用于诊断。打包脚本使用实际的原生视图。

## 复验

```sh
go test -count=1 ./internal/editorhost ./plugin/lithe/...
go -C cmd/markstack-lithe test -count=1 ./...
python3 -B scripts/package-lithe-plugin_test.py
```

工作台复验使用 Lithe Desktop `desktop-v0.9.2`、Viva `1738604c467c` 和 Rust Core `c345ff1a949e`。预先按 Lithe 的说明构建 Core，将其头文件目录和静态库链接参数配置到 `CGO_CFLAGS` 与 `CGO_LDFLAGS`，再在仓库根目录执行以下命令。

```sh
python3 -B scripts/test-lithe-workbench.py "$LITHE_DESKTOP"
```

`LITHE_DESKTOP` 指向 Lithe 源码中的 `desktop/` 目录。脚本先从当前源码重新打包，构建或校验失败时停止。随后用 Go overlay 编译[工作台测试](hosttest/workbench_test.go)，从本机 ZIP 安装到临时插件目录，通过真实宿主和 Core 验证操作。测试会在隔离环境中批准加载当前包，请只对可信源码运行。可将 `MARKSTACK_LITHE_PICTURES` 设为现有目录的绝对路径保留界面截图。

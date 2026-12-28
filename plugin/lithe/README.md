# MarkStack for Lithe

在 Lithe 的中央标签页阅读和分段编辑本地 Markdown。插件沿用 Lithe 的项目树、源码标签页、保存设置和撤销历史。需要手动安装并打开排版页。当前版本没有导出、发布、同步和 AI 功能。

## 0.2.0 更新说明

**编辑长文时，翻页次数更少了。** 排版编辑页从每页 12 个内容块增加到 64 个。标题、段落、列表项等都算内容块。一篇有 40 个内容块的文章，之前分成 4 页，现在可以在一页里从头滚到尾。第 65 个内容块从下一页开始。

**段落输入框更轻了。** 编辑时采用透明背景，去掉常规边框和圆角。仍然点段落左侧的铅笔开始编辑，点「完成」查看排版。输入法、撤销和保存仍由 Lithe 提供。

本次更新没有新增权限或全局快捷键。文档快照上限仍为 128 KiB，单段输入上限为 64 KiB。请在源码页处理拆段、清空整段等结构性修改。

## What’s new in 0.2.0

**Fewer page turns while editing.** Each editing page now holds up to 64 content blocks, up from 12. Headings, paragraphs and list items count as blocks. A 40-block article now fits on one scrollable page instead of four. Block 65 starts the next page.

**A lighter paragraph editor.** The active field now has a transparent background with no regular border or rounded corners. Click the pencil beside a paragraph to edit it, then choose **Done** to see the formatting. Lithe still handles text input, undo and saving.

No new permissions or global shortcuts are required. The limits remain 128 KiB per document snapshot and 64 KiB per paragraph input. Use the source tab for structural edits such as splitting or deleting an entire paragraph.

## 安装与开始写作

1. 使用与 Lithe 进程的操作系统和架构一致的 ZIP。Apple 芯片 Mac 通常选 `darwin-arm64`，Intel Mac 选 `darwin-x64`。保留 ZIP 原样。
2. 在 Lithe 中进入「设置 → 插件」，点齿轮，选择「从磁盘安装插件…」，选中 ZIP 并检查权限。原生界面在 IDE 进程内执行，只加载自己信任的构建。试用时可选择「本次会话信任」。
3. 在本地项目里打开一个 UTF-8 的 `.md` 文件，保留源码标签。点右侧的 MarkStack 图标，再点「打开排版页」。中央会出现以 MarkStack 开头的标签。可以收起右侧面板。
4. 点段落左侧的铅笔开始写。选中正文中的文字再点「粗体」「斜体」等按钮。点「完成」查看排版。「阅读」显示连续正文，「排版编辑」返回之前的分页。
5. 「＋ 新段落」在文末增加一段。输入后点「追加段落」写入源码缓冲区，或点「保存」追加并保存文件。

## 运行程序与权限

社区安装包包含一个原生视图（`lib/markstack.dylib`、`lib/markstack.so` 或 `lib/markstack.dll`）和一个本地标准输入输出后端（`bin/backend`，Windows 为 `bin/backend.exe`）。原生视图在 Lithe 进程内运行。后端通过 Lithe 读取项目元数据和当前文档、打开标签、应用编辑并请求保存。插件不需要网络权限或另装 MarkStack 桌面应用。

安装后，Lithe 保留原有的 Markdown 打开方式。右侧工具窗口和命令面板提供 MarkStack 入口。单独构建的预装候选位于 `build/lithe/pre-sign/`，需要由发行方签名，不能作为社区包上传。

## 快捷键

- 聚焦排版页的段落输入框时，使用 macOS 的 `⌘S` 或其他系统的 `Ctrl+S` 保存。工具栏也提供「保存」。
- 编辑段落时，Lithe 的查找命令（通常为 `⌘F` 或 `Ctrl+F`）打开段内查找。点「下一处」选中文字。全文查找请回到源码标签。
- 段落输入框使用系统的撤销和重做按键。切换段落后，使用源码页的撤销历史找回之前的更改。清空围栏代码块时，请点「清空代码」确认。
- 插件清单不添加全局键位。自定义键位请以 Lithe 实际设置为准。

## 保存与撤销

- 开页会读取当前源码缓冲区，包括尚未保存的改动。已上屏的段落修改自动同步到 Lithe。拼音等尚未提交的组字内容不会提交为编辑。
- 点排版页上的「保存」请求 Lithe 写入磁盘。启用 Lithe 自动保存时，宿主也可能在停顿、切换标签等时机保存。插件不修改这些设置。
- 点「源码」回到同一文档，使用 Lithe 的撤销或重做。一次被宿主接受的补丁对应一步。连续输入可能产生多步。改过源码或在宿主撤销后，回排版页点「刷新」重新读取。
- 源码已变化时会停止写回。请保留或复制当前草稿，点「源码」核对。确认后可选「放弃草稿并重载」。磁盘有其他修改时，由 Lithe 处理冲突。
- 临时草稿仅在同一进程、同一工作区和同一打开文档内尝试恢复，最多保留 16 份。退出 IDE、关闭源码页、重启或更换工作区前，请先确认保存。恢复的草稿不会自动覆盖源码。

## 当前范围

- 在 Apple 芯片 Mac 上验证了 Lithe Desktop 0.8.39 和 0.9.0。编辑页每页最多显示 64 个内容块。支持普通段落、标题、引用、列表、任务勾选、部分行内样式和可安全改写的围栏代码块。
- 文档包含单独的 CR 换行时请使用源码页。支持 LF、CRLF 和这两者的混排。文档快照最多 128 KiB，原生输入框一次最多返回 64 KiB 的 UTF-8 文本。超长段落、复杂嵌套或不能保留原始标记的修改请用源码页处理。超限粘贴不会以截断内容替换原稿。
- 复杂 HTML、图片、表格、公式和 Mermaid 的展示与编辑有限。图片可能只显示替代文字。原始文件仍从源码标签访问。
- ZIP 使用社区清单。macOS 二进制使用本地临时签名，未经 Apple 公证。原生插件接口可能随宿主变化，升级 Lithe 后请先用副本验证。

## 从源码构建

在仓库根目录执行。需要 Python 3、Go 1.26 和支持本机 cgo 的 C 编译器。后端的独立 Go 模块指定 Go 1.27.5。首次构建需要取得 Go 依赖和两份锁定 SHA-256 的上游头文件。macOS 构建会执行本机临时签名。

```sh
python3 -B scripts/package-lithe-plugin.py
python3 -B scripts/package-lithe-plugin.py --verify build/lithe/markstack-lithe-0.2.0-darwin-arm64.zip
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

还可使用 Lithe Desktop 0.9.0（`cc789955c734`）及其配套 Core（`bef186fad4d6`）复验。0.8.39 的集成测试使用 Lithe Desktop `e3cab11a13f6`、Viva `44f3d49d5dcd` 和 Rust Core `0d85dd7facb1`。预先按 Lithe 的说明构建 Core，将其头文件目录和静态库链接参数配置到 `CGO_CFLAGS` 与 `CGO_LDFLAGS`，再在仓库根目录执行以下命令。

```sh
python3 -B scripts/test-lithe-workbench.py "$LITHE_DESKTOP"
```

`LITHE_DESKTOP` 指向 Lithe 源码中的 `desktop/` 目录。脚本先从当前源码重新打包，构建或校验失败时停止。随后用 Go overlay 编译[工作台测试](hosttest/workbench_test.go)，从本机 ZIP 安装到临时插件目录，通过真实宿主和 Core 验证操作。测试会在隔离环境中批准加载当前包，请只对可信源码运行。可将 `MARKSTACK_LITHE_PICTURES` 设为现有目录的绝对路径保留界面截图。

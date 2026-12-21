# MarkStack Development Instructions (Cross-Platform Pragmatic Mode)

## 1. 核心定位与唯一事实源

- **唯一北极星目标**：打造**中文优先、中英双语**的原生 Markdown 编辑器，为长文写作者提供“**打开即写、不丢字、排版即出版**”的体验；在 **Windows、Linux、macOS** 三端同样流畅，本地优先、Go + Viva 原生实现（无 WebView、无云账号、原文无损保存）。产品定义以 `docs/specs/001-markstack/spec.md` 为准，新品类功能一律先进 Labs（默认关闭）。
- **权威计划入口**：始终以本地 `docs/specs/001-markstack/plan.md` 为唯一当前执行计划；`docs/specs/001-markstack/v0.2-design.md` 提供底层原文无损契约参考。旧版拆散的 `plan-v0.2-*.md` 与 `archive/` 仅作历史查阅，**不再执行其中的 T0–T8 逐像素差分与繁琐台账门禁**。
- **本地材料红线**：严禁将 `docs/`、`specs/`、`plans/`、`screenshots/`、`plan*.md`、验收日志或测试截图加入 Git 或上传至 Issue/PR。提交前运行 `node .github/scripts/repository-policy.cjs`。

## 2. 跨平台工程准则（Windows + Linux + macOS 一等公民）

- **一次编写，三端原生一致**：
  - 所有新增排版渲染、悬浮工具条、大纲、公式与流程图均基于纯 Go + Viva 跨平台 `gfx` / `ui` / `app` 接口实现，确保在 Windows、Linux、macOS 上行为一致；
  - 文件路径统一使用 `filepath`，文档读写严格保留原文件的换行符（Windows `CRLF` / Unix `LF`）与 `UTF-8 BOM`；快捷键自适应平台修饰键（macOS `Cmd` ↔ Windows/Linux `Ctrl`）；涉及回收站、重命名、导出字体、系统外观等平台差异处，必须保证三端实现完整（如已有 `rename_darwin.go` / `rename_linux.go` / Windows 路径兼容），不得破坏任一平台编译与运行。
- **高效的三端验证分工（拒绝本机堆积 rootfs 镜像）**：
  - **本地开发时**：跑当前平台聚焦单测 + 秒级三端静态/编译检查（`GOOS=windows GOARCH=amd64 go build ./...`、`GOOS=linux GOARCH=amd64 go build ./...`）；
  - **里程碑收口时**：通过 GitHub Actions 原生三端矩阵（Windows / Linux / macOS）执行自动化测试与三端打包（macOS `.app`、Linux `.deb`、Windows `.exe`）；
  - **严禁**在本机 `/private/tmp` 创建数十 GB 的 Debian/Ubuntu 临时 rootfs 树或独立 Go/Swift 编译缓存副本。

## 3. 极速批次执行规范（废除微粒度拆单空转）

- **按里程碑批次（Milestone Batch）连续开发**：
  - 围绕 `docs/specs/001-markstack/plan.md` 中的单个里程碑（`M1`–`M4`），在**同一个分支/工作树**中连续完成全部子项，**严禁每改几行代码就新建 worktree 或拆成碎片 Issue/PR**。
  - 若需向 GitHub 提交 PR，**每个里程碑只建 1 个总括 Issue（Umbrella Issue）**，认领 `/claim` 一次覆盖整批任务，里程碑完成时合并提交 **1 个 PR**。
- **分层验证**：
  - 日常子任务仅跑受影响包的聚焦单测（`< 5 秒`），使用隔离环境变量 `MARKSTACK_RECOVERY_PATH` / `MARKSTACK_SESSION_PATH`，绝不触碰用户真实配置；
  - 里程碑收口时统一跑一次全量 `go test ./... -count=1`、三端构建检查、`node .github/scripts/repository-policy.cjs` 及桌面包打包。
- **磁盘纪律**：直接复用系统共享 `GOCACHE` / `GOMODCACHE`，临时测试二进制用完即删。

## 4. 工程守则与明确冻结项（Hard Stop List）

1. **坚守原文权威契约**：Markdown 编辑继续通过 `Document.EditRange` 与经过验证的源区间补丁回写，保留未触及字节、BOM 与 CRLF/LF，未提交的 IME 预编辑文本不落盘。
2. **单画布 HTML 融合与 `.mh` 兼容**：标准 `.md` 作为唯一面向用户新建的主文档格式，在单画布中原生投影安全行内/块级 HTML 标签（`<mark>`、`<kbd>`、`<span style>`、`<details>`、HTML `<table>` 等）；隐藏新建 `.mh` 菜单入口，同时完整保留历史 `.mh` 文档打开与编辑兼容，未知 HTML 节点无损保留。
3. **废除逐像素死锁门禁**：取消“必须与 Typora 固定视口逐像素差分一致才允许开发新功能”的限制；以三端排版清晰美观、阅读与编辑切换不跳行、交互顺滑为验收标准。
4. **锁死 Viva 依赖**：保持当前 `go.mod` 中已验证的 Viva 版本稳定，仅在里程碑边界或确有跨平台阻塞缺陷时按批升级，严禁逐 SHA 追更。未经用户明确授权，不执行 push、merge 或发布操作。

## 5. 模块化分层与反巨型文件架构规范（CI 硬门禁）

1. **`cmd/markstack` 薄壳与 `internal/*` 纯领域分层**：`cmd/markstack` 仅负责窗口宿主、事件分发、画布绘制与薄面板协调；状态机、解析/排版/导出/检索/同步/MCP/缓存服务一律建于 `internal/<domain>`。除 `internal/icons` 外，所有 `internal/*` 包严禁导入 `cmd/markstack` 与 `vivaui/viva/{gfx,ui,app,text}`；严禁新建非 `model_subsystems.go` 结构体藏匿状态，或用 `*model` 闭包包装器刷指标。
2. **生产文件行数预算**：新建手写生产 `.go` 文件严格 `≤ 500` 行（推荐 `150–450` 行）；全仓手写生产 `.go` 文件硬顶 `maxFileLines = 800` 行（仅豁免 2 个纯静态数据表），触及 `700` 行预警线必须先按职责拆分或下沉 `internal/*`。
3. **测试文件拆分规范**：新建 `*_test.go` 文件严格 `≤ 600` 行，全仓单测试文件硬顶 `maxTestFileLines = 1500` 行；按特性独立建测试文件，禁止往历史大测试文件堆砌新特性回归。
4. **八维 AST Ratchet 联合门禁**：`bash scripts/ratchet.sh` 同时拦截字段、方法、总例程、展平字段、生产单文件行数、测试单文件行数、壳层文件数与壳层总行数，并基于 `newFileBaseCommit` 对新建生产/测试文件执行 `<= 500` / `<= 600` 行硬门禁；基线提交不可达时 fail-closed 失败退出。

# 参与开发

墨栈（MarkStack）是一个原生支持 **Windows、Linux、macOS** 的本地优先 Markdown 工作区，采用**里程碑批次驱动（Milestone-Batch）**的敏捷开发模式。

## 开发与提交流程

1. **按里程碑整批开发**：按照本地 `docs/specs/001-markstack/plan.md` 中的里程碑批次（`M1`–`M4`）组织开发，所有功能必须兼顾 Windows、Linux、macOS 三端兼容（路径、CRLF/LF、快捷键修饰键与构建），不在日常迭代中把小改动拆分为大量零碎 Issue。
2. **远端 PR 与三端 CI 验收**：
   - 每个里程碑建立 **1 个总括 Issue（Umbrella Issue）**，评论 `/claim` 获得机器人分配后，在单一里程碑分支（如 `codex/m1-table-list-editing`）内完成该阶段全部子任务。
   - 收口时提交 1 个汇总 PR，由 GitHub Actions 执行跨平台测试、质量门禁与打包构建。
3. **测试与缓存纪律**：所有测试必须使用临时目录与显式的 `MARKSTACK_*_PATH` 隔离路径，严禁读写用户真实文档或恢复日志；复用系统共享 Go 构建缓存，不在 `/tmp` 堆积独立缓存或系统镜像。

## 本地材料边界

- 私有文档与截图仅保留在本地，不提交 `docs/`、`specs/`、`plans/`、`screenshots/`、`plan*.md`、执行账本或任何截图。
- 产品位图白名单仅限 `assets/markstack-icon.png`。提交前运行 `node .github/scripts/repository-policy.cjs` 校验。

## 验证分级

### 日常子任务验证（秒级）

```sh
go test ./internal/markdownedit ./cmd/markstack -run '<FocusedTest>' -count=1
GOOS=windows GOARCH=amd64 go vet ./internal/... ./cmd/markstack
GOOS=linux GOARCH=amd64 go vet ./internal/... ./cmd/markstack
```

### 里程碑收口门禁（每个里程碑跑一次）

```sh
go test ./... -count=1
go test -tags vivahead ./... -count=1
go vet ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags vivahead ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags vivahead ./...
node .github/scripts/repository-policy.cjs
bash scripts/package.sh --no-sign
```

## 正式发布

- 使用 `go tool viva update-keygen` 离线生成密钥。公钥放入 GitHub 仓库变量 `MARKSTACK_UPDATE_PUBLIC_KEY`，私钥放入 `VIVA_UPDATE_KEY` Secret；不要提交密钥文件。升级客户端固定已发布构建内的公钥，不可直接替换为不兼容的新密钥。
- macOS 发布要求 Developer ID 签名和公证，配置 `APPLE_CERTIFICATE`（Base64 `.p12`）、`APPLE_CERTIFICATE_PASSWORD`、`APPLE_API_KEY_P8`（`.p8` 文件内容）、`APPLE_API_KEY_ID`、`APPLE_API_ISSUER`；有多个签名身份时设置 `APPLE_SIGNING_IDENTITY`。Windows 可设置 `WINDOWS_CERTIFICATE`（Base64 `.pfx`）、`WINDOWS_CERTIFICATE_PASSWORD` 和可选 `WINDOWS_TIMESTAMP_URL`。
- 发布工作流测试后构建 `amd64` / `arm64` 的 macOS ZIP、Windows NSIS/ZIP、Linux tar.gz/DEB。上一稳定版有对应包时生成补丁，超过全量包 60% 时跳过。`latest.json`、分离签名及 `SHA256SUMS` 随正式包发布；更新源签名有效期为一年，长期不发新版需另行刷新更新源。开发构建默认不带更新地址、公钥或任何私钥。

## 模块化分层与反巨型文件规范（CI 硬门禁）

1. **薄壳与纯领域分层**：`cmd/markstack` 只保留窗口宿主、事件分发、画布绘制与薄面板协调；状态机、解析、排版、导出、检索、同步、MCP 与缓存服务应建于 `internal/<domain>`。除 `internal/icons` 外，`internal/*` 包禁止导入 `cmd/markstack` 或 `vivaui/viva/{gfx,ui,app,text}`，也不要用隐藏状态的结构体或 `*model` 闭包包装器规避指标。
2. **生产文件行数预算**：新建手写生产 `.go` 文件 `≤ 500` 行（建议 `150–450` 行）；全仓手写生产文件上限 `800` 行（仅豁免 2 个纯静态数据表），到 `700` 行预警线即按职责拆分或下沉 `internal/*`。
3. **测试文件拆分规范**：新建 `*_test.go` 文件 `≤ 600` 行，全仓单测试文件上限 `1500` 行；新特性回归放进独立测试文件，不往历史大测试文件堆砌。
4. **八维 Ratchet 收口门禁**：

```sh
bash scripts/ratchet.sh
node .github/scripts/repository-policy.cjs
```

`bash scripts/ratchet.sh` 联合检查字段、方法、总例程、展平字段、生产/测试单文件行数、`cmd/markstack` 文件数与总行数，以及相对 `newFileBaseCommit` 新建生产文件 `<= 500` 行、新建测试文件 `<= 600` 行；基线提交不可达时会直接报错退出（CI 需 `fetch-depth: 0`）。

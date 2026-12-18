# AGENTS.md

本项目为 **AM Tagger**（Manzana Apple Music Tagger Enhanced 的 Go 原生桌面重写版，基于 MyGo 原生 GPU UI + Lobe MyGo 组件库 + `go.senan.xyz/taglib`），面向 macOS 与 Windows 双端运行；首版聚焦专辑匹配打标，不做命令行模式。

具体架构设计、UI 交互细节与分阶段实施计划见 [REWRITE_PLAN.md](REWRITE_PLAN.md)；本文件仅保留开发须遵守的约束与红线。按任务路由按需查阅参考资料，不要求每次改动前通读全部文档。

## 权限与交付边界

- **分级授权**：Agent 可自主阅读、编辑、静态检查，并自主运行 `go test`、`-race`、`go vet` 与 `go tool mygo vet .` 完成自查与修复。仅在以下场景须先获用户明确批准：
  1. 新增或变更 `go.mod` 直接依赖（须说明标准库为何不足）；
  2. 执行跨平台打包构建或发布流程；
  3. 需要变更需求范围、外部契约或解决无法自行消除的阻碍。
- **Git 权限**：用户完成本地验证后，须**分别批准**本次 Commit 与目标开发分支的 Push。提交前说明改动范围与建议消息，仅提交本次任务相关文件；标题采用 `type(scope): subject`（`scope` 为主要模块，`subject` 用祈使语气概括改动）。禁止直接 Push 到 `main`；PR 合并与正式发布由用户操作。
- **交付定义**：完成受影响调用方改动、相关测试与静态检查后一次性交付，不在半成品阶段停下确认。交付说明简洁列出重要改动、实际执行的校验命令与结果，以及未执行项或剩余风险。

## Go 工程与架构约束

- **全程零 CGO（`CGO_ENABLED=0`）**：业务代码、跨平台静态检查与正式构建均须保持 `CGO_ENABLED=0`，不得引入 C 依赖；跨平台静态检查须覆盖 `darwin/arm64`、`darwin/amd64`、`windows/amd64`（仅本地执行 `go test -race` 时由 Go 运行时按需使用 CGO）。
- **单向分层**：配置、Apple Music 客户端、媒体扫描与写入等核心业务包不得反向依赖 `internal/ui` 或 MyGo，保证核心业务可脱离窗口独立测试。
- **反过度工程化**：优先使用 Go 标准库与现有组件；服务显式装配，接口围绕实际调用方按需定义，不为单一实现提前抽接口；不引入 DI 框架、无业务价值的转发层，以及 `utils`、`helpers`、`common` 等泛化包。允许在当前包内抽取职责单一的私有辅助函数。
- **明确错误处理**：错误只有两种处理方式——可恢复的返回可执行结果，不可恢复的明确失败并保留错误链。错误仅处理或向上传播一次，禁止在中间层重复记录后继续返回，禁止静默吞错或无限重试。防御逻辑须对应真实可触发的故障路径，避免冗余校验。
- **数据目录与配置格式**：配置、缓存与日志按平台标准目录分离（macOS 为 `~/Library/Application Support/...`、`~/Library/Caches/...`、`~/Library/Logs/...`；Windows 为 `%AppData%\...`、`%LocalAppData%\...`），并支持通过环境变量或参数覆盖以便测试隔离。配置文件与凭据使用**不加密的格式化 YAML** 存储。

## MyGo 与 Lobe MyGo 规范

- **保留式信号模型**：MyGo 原生视图函数仅挂载一次，可变状态统一由 `ui.Signal`、`ui.Memo` 或 `ui.Store` 驱动；跨 goroutine 的状态更新一律经 `win.Update(fn)` 批处理提交。UI 单测须校验 `Untracked()`、`StaticEffects()`、`OwnedWrites()`、`StoreWrites()` 全部为空，且通过 `go tool mygo vet .`。
- **零高负载动效红线**：严禁在视图树中挂载常驻无限循环动画或高频轮询（如常驻加载旋转或帧驱动定时器）；所有过渡动效须为有限时长或可自动收敛的阻尼弹簧，确保窗口静置时 CPU 占用接近 `0.0%`。
- **组件复用与国际化**：界面优先复用 Lobe MyGo（`mygo.lobehub.com`）组件、Lucide 图标与设计 Tokens，原生支持明暗主题；展示文案统一接入 MyGo i18n（简体中文与英文），不在业务逻辑中硬编码界面文案。
- **版本号保护**：切勿覆写 `mygo.App.Version()`，仅在为空或 `"0.0.0"` 时使用开发回退版本号。

## 业务与安全不变量

- **鉴权健壮性与降级**：Apple Music 公开 JWT 提取须兼容通用 `eyJ...` 结构（不假设固定 `eyJh` 前缀）并支持探针失效刷新；订阅令牌缺失或校验失败时自动降级为无订阅模式，不中断基础元数据与封面打标。
- **预览只读与安全写入**：元数据拉取、排序调整与预览阶段严格只读，不修改任何本地媒体文件；执行写入前须实时复核源文件状态与路径合法性。未开启「写入前清空全部旧标签」时，严禁抹除用户未勾选的既有字段；「导出到新目录」模式下源文件须保持绝对只读。
- **无覆盖重命名与路径边界**：目标文件名须经操作系统非法字符清洗与冲突检查，**严禁覆盖已有目标文件**；所有文件写入与重命名须受目标根目录约束，逐分量拒绝符号链接与 Windows Junction 越界。
- **凭据与隐私底线**：尽管本地配置以明文 YAML 持久化，但严禁将真实 `mediaUserToken`、账号信息或私有响应写入运行日志、错误提示、测试夹具、公开截图或 Git 提交；测试一律使用虚构占位凭据。

## 测试原则与标准校验

- 按业务行为与回归风险编写确定性测试，使用 `testing`、`net/http/httptest`、`t.TempDir()` 与可控同步点，不依赖脆弱固定延时；仅在外部边界（网络、文件系统）使用替身，被测业务走真实入口。纯 UI 样式、图标或局部文案微调未改变状态或交互逻辑时，不新增测试。

```bash
CGO_ENABLED=0 go test ./...
go test -race ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
CGO_ENABLED=0 go tool mygo vet .
```

## 按任务阅读

| 任务场景 | 参考入口 |
| --- | --- |
| 查阅 Go 重写架构、UI 交互契约与分阶段测试门禁 | [REWRITE_PLAN.md](REWRITE_PLAN.md) |
| 了解原 Python 版业务流程与多区域合并参考 | [ARCHITECTURE.md](ARCHITECTURE.md) |
| 查阅 Lobe MyGo 组件、Tokens 与动效规范 | [Lobe MyGo Skills](https://mygo.lobehub.com/skills.md)、[Lobe MyGo 组件索引](https://mygo.lobehub.com/llms.txt) |
| 查阅 MyGo 原生 UI、信号、i18n、桌面 API 或打包配置 | [MyGo 文档总览](https://github.com/egoist/mygo/blob/main/docs/README.md) |
| 核对 MP4 封面、标准标签与 `----` 自定义原子读写行为 | `go doc go.senan.xyz/taglib` |
| 后续代码落地后维护 `docs/` 文档 | 主代理统一维护 `docs/`，实现子代理仅读取并汇报事实变更 |

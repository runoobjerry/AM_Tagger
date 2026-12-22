# AGENTS.md

**AM Tagger** 是基于 Go + MyGo 原生 GPU UI + `go.senan.xyz/taglib` 的 Apple Music 专辑打标桌面应用（macOS / Windows，无命令行模式）。

## 权限与交付边界

- **本地自主闭环**：本地测试仅使用虚构凭据、本地 HTTP 替身与临时目录，无生产副作用。Agent 可自主阅读、编辑代码，并运行下述测试与静态检查闭环修复至通过，无需逐步请示。
- **须先获用户批准**：1）新增或变更 `go.mod` 直接依赖（须说明标准库为何不足）；2）执行跨平台打包构建或发布流程；3）变更需求范围、外部契约或遇到无法自行消除的阻碍。
- **Git 审批**：仅在用户完成本地验证并**分别批准**后执行 Commit 与向开发分支 Push；标题使用 `type(scope): subject`（祈使语气），仅提交任务相关文件；禁止直接 Push 到 `main`（PR 合并与发布由用户操作）。
- **交付标准**：受影响调用方改动、对应测试与静态检查一次性完成；交付说明简洁列出重要改动、实际执行的校验命令与结果，以及未执行项或剩余风险。

## 全局硬约束

- **零 CGO 与单向分层**：业务代码、跨平台检查与正式构建均保持 `CGO_ENABLED=0`（仅本机 `go test -race` 按 Go 运行时要求使用 CGO），静态检查覆盖 `darwin/arm64`、`darwin/amd64`、`windows/amd64`。核心业务包（`config` / `applemusic` / `media`）不得反向依赖 `internal/ui` 或 MyGo。
- **反过度工程化**：优先使用 Go 标准库与现有组件；服务显式装配，接口围绕实际调用方按需定义，不为单一实现提前抽接口；不引入 DI 框架、无业务价值的转发层，以及 `utils`、`helpers`、`common` 等泛化包（允许在当前包内抽取职责单一的私有辅助函数）。
- **反过度防御与明确错误处理**：防御逻辑须对应真实可触发的故障路径，避免冗余校验；错误仅在可恢复时返回可执行结果，不可恢复时明确失败并保留错误链，每个错误仅处理或向上传播一次，禁止在中间层重复记录后继续返回、静默吞错或无限重试。
- **MyGo 原生 UI 红线**：
  - 保留式信号模型：视图函数仅挂载一次，可变状态由信号驱动，跨 goroutine 更新经 `win.Update` 批处理；UI 测试确保零信号诊断告警且通过 `go tool mygo vet .`。
  - 零高负载动效：严禁常驻无限循环动画或高频轮询（仅在「获取元数据」等短时请求期间条件挂载加载指示器并及时卸载），保证窗口静置时 CPU 占用接近 `0.0%`。
  - 源码即样式事实源：UI 基于 Lobe UI 改进并以 MyGo 原生组件实现，打磨时优先对齐 `internal/ui/` 既有风格，**直接读源码复用样式与控件预设，不在文档中记录具体样式参数**；展示文案走 MyGo i18n（`zh-CN` / `en-US`）；切勿覆写 `mygo.App.Version()`（仅空值或 `"0.0.0"` 用开发回退版本）。
- **安全与隐私底线**：元数据拉取、排序与预览严格只读；未开启「写入前清空全部旧标签」时严禁抹除未勾选字段；音频重命名严禁覆盖已有目标文件且所有写入受目标根目录安全路径边界约束。本地配置为明文 YAML，严禁将真实 `mediaUserToken`、账号信息或私有响应写入日志、错误提示、测试夹具、截图或 Git 提交。

## 标准校验

测试保持确定性（不使用脆弱固定延时）；纯样式、图标或局部文案微调未改变状态或交互逻辑时，不必新增测试。

```bash
CGO_ENABLED=0 go test ./...
go test -race ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
CGO_ENABLED=0 go tool mygo vet .
```

## 按需查阅

按当前任务只加载对应资料，无需预先通读全部文档；代码变更影响文档事实时由主代理统一维护 `docs/`，子代理仅汇报事实变更。

| 何时查阅 | 入口 |
| --- | --- |
| 改动模块边界、数据流、配置目录、写入管道、故障处理或定位回归测试 | [系统架构](docs/ARCHITECTURE.md) |
| 打磨 UI 细节、核对 UX 交互不变量或定位 `internal/ui/` 源码 | [UI 设计与交互指南](docs/UI_DESIGN.md) |
| 本地开发启动、Inspector 调试、版本管理、组包与发布 | [开发与发布](docs/DEVELOPMENT.md) |
| 发布包安装、隔离运行与启动日志排查 | [发布包启动与日志](docs/LAUNCHER.md) |
| 新增组件类型或需要突破性视觉/交互参考（再按 MyGo 原生适配） | [Lobe UI llms.txt](https://ui.lobehub.com/llms.txt) |
| 核对 MyGo API、信号、i18n、桌面能力或打包配置 | [MyGo 文档总览](https://github.com/egoist/mygo/blob/main/docs/README.md) |
| 核对 MP4 封面、标准标签与 `----` 自定义原子读写 | `go doc go.senan.xyz/taglib` |

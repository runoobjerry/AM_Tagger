# 开发与发布

章节：[环境与开发启动](#环境与开发启动) · [测试与检查](#测试与检查) · [版本管理](#版本管理) · [本地组包与检查](#本地组包与检查) · [发布流程](#发布流程) · [失败与重跑](#失败与重跑)

## 环境与开发启动

| 工具 | 要求 |
| --- | --- |
| [Go](https://go.dev/doc/install) | 使用 [go.mod](../go.mod) 指定的 Go 版本，当前为 1.27.4。CI 从同一文件读取工具链版本。 |
| [MyGo](https://github.com/egoist/mygo/blob/main/docs/cli.md) | 通过 `go tool mygo` 调用 [go.mod](../go.mod) 锁定的 CLI。原生界面只需 Go 工具链。 |
| [golangci-lint](https://golangci-lint.run/) | v2（当前 CI 使用 v2.15），按 [.golangci.yml](../.golangci.yml) 执行代码规范与静态检查。 |
| C 编译器 | 仅在本机执行 `go test -race` 时使用。Windows 需要 Go 竞态检测支持的 GCC，macOS 可使用 Xcode Command Line Tools。 |

### 预览原生界面

在仓库根目录运行 `go tool mygo dev`。MyGo 会编译并打开开发窗口，无需正式打包。保存 Go 源码后，MyGo 会自动重新编译，编译成功后重启应用。

开发启动会使用当前用户的默认数据目录（Windows 下 `go tool mygo dev` 注入 `MYGO_ENV=development` 后，数据默认保存在 `.mygo/dev/windows-amd64/.dev-data/` 以免被热重载清理，并在启动时自动清理残留的 `.old-*.exe` 旧构建）。需要隔离配置、缓存和日志时，先设置 `AM_TAGGER_HOME`。目录及示例见[发布包启动与日志](LAUNCHER.md#隔离运行)。

Windows（PowerShell）

```powershell
$env:CGO_ENABLED = '0'
go tool mygo dev
```

macOS（终端）

```bash
CGO_ENABLED=0 go tool mygo dev
```

桌面入口位于 [cmd/am-tagger](../cmd/am-tagger/main.go)。MyGo CLI 从 [mygo.json](../mygo.json) 读取名称、图标和组包设置。

### 使用 Inspector 检查界面

开发窗口打开后，按 `F12` 切换 Inspector。macOS 也可按 `Option + Command + I`。在元素树中选中控件可查看布局、尺寸和样式，也可临时强制显示悬停、按下、焦点或禁用状态。检查这些现有状态无需重新编译，关闭 Inspector 后会清除强制状态。[MyGo Inspector 文档](https://github.com/egoist/mygo/blob/main/docs/ui/inspector.md)

## 测试与检查

在仓库根目录执行。竞态检测使用本机工具链，其他检查保持 `CGO_ENABLED=0`。

Windows（PowerShell）

```powershell
$env:CGO_ENABLED = '1'
go test -race ./...
$env:CGO_ENABLED = '0'
go test ./...
try {
    foreach ($target in 'darwin/arm64', 'darwin/amd64', 'windows/amd64') {
        $env:GOOS, $env:GOARCH = $target.Split('/')
        go vet ./...
        if ($LASTEXITCODE -ne 0) { throw "go vet failed for $target" }
        golangci-lint run ./...
        if ($LASTEXITCODE -ne 0) { throw "golangci-lint failed for $target" }
    }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH
}
go tool mygo vet .
```

macOS（终端）

```bash
CGO_ENABLED=1 go test -race ./...
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 golangci-lint run ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 golangci-lint run ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 golangci-lint run ./...
CGO_ENABLED=0 go tool mygo vet .
```

提交前可运行 `CGO_ENABLED=0 golangci-lint fmt ./...` 统一格式化源码。

### 可选：FFmpeg M4A 完整性交叉校验

当改动涉及 M4A 容器重写（[mp4.go](../internal/media/mp4.go)）时，可在安装 `ffmpeg` 与 `ffprobe` 的本机环境运行带 `ffmpeg` Build Tag 的可选测试（使用 `testdata/silence.m4a` 对默认、裸容器、faststart / non-faststart、增量写入与清空模式执行严格解封装解码、音频 PCM MD5 一致性与 `ffprobe` 标签/封面流校验；默认 `go test ./...` 不包含此用例）：

Windows（PowerShell）

```powershell
$env:CGO_ENABLED = '0'
go test -tags=ffmpeg -v -count=1 -run TestM4AFFmpeg ./internal/media
```

macOS（终端）

```bash
CGO_ENABLED=0 go test -tags=ffmpeg -v -count=1 -run TestM4AFFmpeg ./internal/media
```

测试使用本地 HTTP 服务、虚构凭据和静音媒体样本。[Lint 工作流](../.github/workflows/lint.yml) 在推送到 `main` 和 Pull Request 时对三个目标平台运行 `golangci-lint`、`go vet` 与 `mygo vet`；[Release 工作流](../.github/workflows/release.yml) 在 Windows x64 和 macOS ARM64 上运行本机 Go 测试并打包。`darwin/amd64` 仅用于静态检查。目标系统上的图形窗口与真实 Apple Music 请求需单独验收。

## 版本管理

[mygo.json](../mygo.json) 的 `version` 是组包版本，采用 `X.Y.Z`。发布标签采用 `vX.Y.Z`，去掉 `v` 后须与标签提交中的 `version` 一致。MyGo 在组包时写入应用版本，界面通过 `mygo.App.Version()` 读取。仅在读取到空值或 `0.0.0` 时显示开发回退版本。

## 本地组包与检查

组包前按[权限与交付边界](../AGENTS.md#权限与交付边界)获取批准。在对应架构的目标系统上，从仓库根目录执行组包命令。

| 目标系统 | 本地命令 | 输出 |
| --- | --- | --- |
| Windows x64（PowerShell） | `$env:CGO_ENABLED = '0'` 后执行 `go tool mygo build -platform windows/amd64 -skip-installer` | `build/windows-amd64/AM Tagger.exe` 及同目录资源，CI 将整个目录归档为便携 ZIP。 |
| macOS 13 或更新版本，Apple 芯片 | `CGO_ENABLED=0 go tool mygo build -platform darwin/arm64 -sign - -skip-notarize` | `build/darwin-arm64/AM Tagger.app` 和 `am-tagger-X.Y.Z-arm64.dmg`，CI 将 DMG 命名为 `am-tagger-X.Y.Z-darwin-arm64.dmg`。 |

Windows 发布包没有代码签名。macOS 应用采用临时签名（ad hoc），未提交 Apple 公证。系统可能提示无法验证开发者，下载包的启动验收见[安装与启动](LAUNCHER.md#安装与启动)。

## 发布流程

1. 更新 `mygo.json` 的 `version`。完成本地检查并经审查合入待发布提交。
2. 可选试跑。在 GitHub 仓库的「Actions → Release → Run workflow」选择要构建的分支。工作流读取所选提交中的版本，并上传两个平台的发布包及合并附件 `am-tagger-vX.Y.Z`。
3. 由维护者为待发布提交创建并推送 `vX.Y.Z` 标签。普通分支推送不会触发工作流。
4. [Release 工作流](../.github/workflows/release.yml) 校验标签和版本，完成两端测试与组包后生成 `checksums.txt`，将 ZIP、DMG 和校验文件附到同标签的 GitHub Release 草稿。手动试跑的产物可在运行详情的「Artifacts」下载，保留 14 天。
5. 下载草稿附件并在目标系统校验 SHA-256。确认可以启动、「更多设置」弹窗版本正确，并用测试媒体完成一次元数据预览及写入。验收通过后，由维护者发布草稿。

校验时，将两个发布包和 `checksums.txt` 放在同一目录。macOS 运行 `shasum -a 256 -c checksums.txt`。Windows 运行 `Get-FileHash -Algorithm SHA256 -LiteralPath .\am-tagger-X.Y.Z-windows-amd64.zip`，将结果与校验文件中同名条目比较。

## 失败与重跑

| 现象 | 处理 |
| --- | --- |
| 标签与版本不一致 | 核对标签指向的提交及该提交中的 `mygo.json`。修正后为正确的提交创建发布标签。 |
| 测试、静态检查或组包失败 | 查看失败步骤日志。临时网络故障可重跑失败任务，代码故障修复后应重新试跑。两端任务均通过后才会准备草稿。 |
| 上传草稿附件失败 | 在同一标签下重跑失败任务。工作流会覆盖同名草稿附件，已发布的 Release 会拒绝更新。 |

已公开版本需要修复时，使用新版本号和新标签发布。

# 发布包启动与日志

章节：[安装与启动](#安装与启动) · [隔离运行](#隔离运行) · [运行与退出](#运行与退出) · [数据目录与日志](#数据目录与日志) · [启动故障排查](#启动故障排查)

## 安装与启动

从 GitHub Releases 下载与当前系统匹配的发布包。校验方法见[发布流程](DEVELOPMENT.md#发布流程)。

| 系统 | 发布包 | 启动方式 |
| --- | --- | --- |
| Windows x64 | `am-tagger-X.Y.Z-windows-amd64.zip` | 将 ZIP 解压到普通目录，双击 `AM Tagger.exe`。 |
| macOS 13 或更新版本，Apple 芯片 | `am-tagger-X.Y.Z-darwin-arm64.dmg` | 打开 DMG，将 `AM Tagger.app` 拖入「应用程序」，再从「应用程序」启动。 |

应用启动后打开原生窗口。Windows 发布包没有代码签名。macOS 应用采用临时签名（ad hoc），未提交 Apple 公证。如果系统阻止启动，先确认下载来源与校验值，再查看系统提示。macOS 提示的含义见 [Apple 的 App 启动说明](https://support.apple.com/zh-cn/102445)。

## 隔离运行

设置环境变量 `AM_TAGGER_HOME` 后，从同一终端启动应用。应用会将配置与运行数据改存到指定目录下（`config.yaml`、`.runtime/token_cache.json` 与 `.runtime/logs/app.log`）。使用独立数据目录可以复现首次启动或分开测试配置。

Windows（在解压目录打开 PowerShell）

```powershell
$env:AM_TAGGER_HOME = Join-Path $env:TEMP ('am-tagger-test-' + [guid]::NewGuid())
Start-Process -FilePath '.\AM Tagger.exe' -Wait
Remove-Item Env:AM_TAGGER_HOME
```

macOS（应用已拖入「应用程序」）

```bash
AM_TAGGER_HOME="$(mktemp -d)" '/Applications/AM Tagger.app/Contents/MacOS/AM Tagger'
```

## 运行与退出

AM Tagger 以桌面窗口运行。关闭正在写入的窗口时，应用会请求取消并保留窗口。当前曲目处理完成后，待处理曲目计入跳过。查看写入结果后可再次关闭窗口。

## 数据目录与日志

默认基准目录在 macOS 下为 `~/Library/Application Support/AM Tagger/`，在 Windows 下为主程序同目录；设置 `AM_TAGGER_HOME` 时，以该环境变量指定的目录为基准目录：

| 用途 | macOS | Windows | 使用 `AM_TAGGER_HOME` 时的相对路径 |
| --- | --- | --- | --- |
| 设置与订阅令牌 | `~/Library/Application Support/AM Tagger/config.yaml` | `<程序目录>\config.yaml` | `config.yaml` |
| Apple Music 公开令牌缓存 | `~/Library/Application Support/AM Tagger/.runtime/token_cache.json` | `<程序目录>\.runtime\token_cache.json` | `.runtime/token_cache.json` |
| 应用日志 | `~/Library/Application Support/AM Tagger/.runtime/logs/app.log` | `<程序目录>\.runtime\logs\app.log` | `.runtime/logs/app.log` |

如果配置文件不存在，应用会创建默认配置。订阅令牌以明文保存在 `config.yaml`，反馈问题时不要附上配置文件、真实令牌或私有响应。

应用启动时以追加方式打开 `app.log`，用于记录读取配置和运行 MyGo 失败等致命错误。正常启动时日志可能为空。程序未配置日志轮转或自动清理。

## 启动故障排查

1. 核对发布包的操作系统、架构及 SHA-256。若系统弹出开发者验证提示，记录提示内容。
2. 根据实际启动环境定位 `app.log`。出现 `invalid configuration` 或配置读取错误时，使用新的 `AM_TAGGER_HOME` 重试，以确认默认配置能否启动。
3. 如果没有生成 `app.log`，检查日志目录是否可写。使用终端启动时，数据目录解析或日志文件打开失败会写入标准错误，是否可见取决于系统和启动方式。
4. 反馈时提供系统版本、应用版本、启动方式和已去除个人信息的错误文本。

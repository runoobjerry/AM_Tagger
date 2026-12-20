# AM Tagger 开发文档索引

AM Tagger 在 Windows 和 macOS 上按 Apple Music 专辑链接为本地 M4A、MP4 文件打标。

[开发行为规范](../AGENTS.md) · [GNU AGPL v3](../LICENSE)

| 文档入口 | 内容 |
| --- | --- |
| [开发与发布](DEVELOPMENT.md) | 开发环境、测试与静态检查、版本管理、本地组包和 GitHub Actions |
| [发布包启动与日志](LAUNCHER.md) | 安装和启动、隔离运行、本地数据目录和启动故障排查 |
| [系统架构](architecture.md) | 模块依赖、元数据预览、标签写入和界面状态 |
| [UI 设计规范](UI_Design.md) | 界面布局、交互、弹窗及 MyGo 原生组件约定 |

项目采用 `AGPL-3.0-only`。第三方字体与图标保留各自的许可证。见 [Inter](../internal/ui/fonts/LICENSE.txt)、[Lucide](../internal/ui/lucide/LICENSE) 和 [LobeHub](../internal/ui/lucide/LICENSE-LobeHub)。

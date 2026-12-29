<div align="center">
  <img src="assets/icon.png" alt="AM Tagger Logo" width="96" />
  <h1>AM Tagger</h1>
  <p>一款本地 Apple Music 专辑元数据和歌词刮削程序</p>

  <p>
    <a href="https://github.com/runoobjerry/AM_Tagger/releases"><img src="https://img.shields.io/badge/Version-v1.0.0-10B981?style=flat-square&logo=github&logoColor=white" alt="Version v1.0.0" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-AGPL--3.0-3B82F6?style=flat-square" alt="License AGPL-3.0" /></a>
    <img src="https://img.shields.io/badge/Platform-Windows%20x64%20%7C%20macOS%20ARM64-64748B?style=flat-square" alt="Platform Windows x64 | macOS ARM64" />
  </p>
  <p>
    <img src="https://img.shields.io/badge/Go-1.27.4-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27.4" />
    <img src="https://img.shields.io/badge/MyGo-1.0.0--beta.18-FA243C?style=flat-square" alt="MyGo 1.0.0-beta.18" />
    <img src="https://img.shields.io/badge/go--mp4-1.8.0-8B5CF6?style=flat-square" alt="go-mp4 1.8.0" />
    <img src="https://img.shields.io/badge/CGO-Disabled-475569?style=flat-square" alt="CGO Disabled" />
  </p>

  <p>
    <a href="./README.md"><img alt="简体中文文件" src="https://img.shields.io/badge/简体中文-d9d9d9"></a>
    <a href="./README_EN.md"><img alt="README in English" src="https://img.shields.io/badge/English-d9d9d9"></a>
  </p>
</div>

---

章节：[界面预览](#界面预览) · [特性](#特性) · [兼容性](#兼容性) · [快速开始](#快速开始) · [订阅与歌词说明](#订阅与歌词说明) · [写入字段与示例](#写入字段与示例) · [开发与源码文档](#开发与源码文档) · [许可与免责声明](#许可与免责声明)

## 界面预览

| 深色主题（Windows） | 浅色主题（macOS） |
| --- | --- |
| ![AM Tagger Windows Dark](screenshots/am-tagger-dark-4k.png) | ![AM Tagger macOS Light](screenshots/am-tagger-macos-light-4k.png) |

## 特性

- **元数据与制作人员**：粘贴 Apple Music 专辑链接或纯数字 ID 即可刮削，也支持点击「获取元数据」旁的星标按钮，按本地文件已有标签自动匹配专辑；支持指定国家/地区与元数据语言，
- **歌词获取与导出**：配置订阅令牌后支持内嵌纯文本歌词及导出 `.lrc` / `.ttml`（支持双格式同时保存）、逐字/逐行时间轴、翻译/音译附加行与字形替换。
- **可视化配对与重命名**：拖入 `.m4a` / `.flac` 文件或文件夹后支持排序、拖拽调序与槽位勾选；提供实时只读预览及基于模板占位符的批量重命名。
- **各平台原生体验**：基于 MyGo 跨平台原生开发。

## 兼容性

| 项目 | 最低要求或支持范围 |
| --- | --- |
| 平台 | Windows 10+（`windows/amd64`）、macOS 13.0+ （`darwin/arm64`）；`darwin/amd64` 仅执行静态检查，其他架构需自行编译验证 |
| 音频格式 | `.m4a`、`.flac` |

> 当前版本只能按整张专辑进行刮削。

## 快速开始

### 下载与安装

1. 从 [GitHub Releases](https://github.com/runoobjerry/AM_Tagger/releases) 下载对应平台的发布包（可用同目录 `checksums.txt` 校验 SHA-256）。
2. **Windows**（`am-tagger-X.Y.Z-windows-amd64.zip`）：将 ZIP 解压到普通可写目录，双击 `AM Tagger.exe` 启动。
3. **macOS**（`am-tagger-X.Y.Z-darwin-arm64.dmg`）：打开 DMG，将 `AM Tagger.app` 拖入「应用程序」，再从「应用程序」启动。

> 各平台发布包无签名。如系统提示无法验证开发者，请先确认下载来源与校验值后再按系统指引允许运行。

### 基本使用

1. **获取专辑信息**：在顶部输入框粘贴 Apple Music 专辑链接或 ID，选择**国家与地区**及**元数据语言**，点击**获取元数据**；也可先导入本地音频文件，再点击**获取元数据**旁的星标按钮（使用本地文件的元数据进行匹配），自动解析并回填专辑 ID。
2. **导入本地文件**：将 `.m4a` / `.flac` 文件或整个专辑文件夹拖入列表，或通过右上角按钮导入。
3. **核对配对顺序**：按列表顺序与专辑曲目逐槽位配对；可点击表头排序或拖动左侧手柄调整顺序，取消勾选仅跳过该行写入。
4. **按需配置选项**：
   - 点击写入按钮旁的图标打开**写入字段**弹窗，勾选要写入的标签或开关**内嵌歌词** / **写入前清空文件原有全部标签**。
   - 勾选**重命名**并点击设置图标调整**重命名格式**。
   - 勾选**下载歌词**并点击设置图标配置导出格式、时间轴模式、翻译语言、附加行与字形替换。
5. **预览与写入**：在右侧**写入预览**面板确认目标文件名、元数据与歌词无误后，点击**写入**并确认开始处理。

### 退出、数据目录与升级

- 正在写入时关闭窗口会触发取消并等待当前曲目完成，待处理曲目计入跳过。

| 用途 | macOS | Windows |
| --- | --- | --- |
| 配置与订阅令牌 | `~/Library/Application Support/AM Tagger/config.yaml` | `<程序目录>\config.yaml` |
| 公开令牌缓存 | `~/Library/Application Support/AM Tagger/.runtime/token_cache.json` | `<程序目录>\.runtime\token_cache.json` |
| 运行日志 | `~/Library/Application Support/AM Tagger/.runtime/logs/app.log` | `<程序目录>\.runtime\logs\app.log` |

升级时先退出正在运行的实例，再替换为新版本程序即可。详细安装、隔离运行与故障排查见[发布包启动与日志](docs/LAUNCHER.md)。

## 订阅与歌词说明

要获取**歌词**（含内嵌歌词、`.lrc` 与 `.ttml` 导出）及订阅归属区数据，需配置有效的 Apple Music 订阅令牌 `media-user-token`。

1. 在浏览器登录 [Apple Music 网页版](https://music.apple.com/)。
2. 打开浏览器开发者工具，在 Cookies 中找到 `.music.apple.com` 域下的 `media-user-token` 并复制其值：

| Domain | Name | Value |
| --- | --- | --- |
| `.music.apple.com` | `media-user-token` | `<复制你的令牌值>` |

3. 打开 AM Tagger 的**更多设置 → 令牌**，粘贴后点击**验证并保存**。界面会在原地显示验证结果与归属区域。

> **隐私提示**：`media-user-token` 会以明文保存在本地 `config.yaml` 中。提交 Issue 或反馈问题时，切勿附上配置文件、真实令牌或私有接口响应。

## 写入字段与示例

### 支持的标签与规则

| 类别 | 配置字段 | M4A | FLAC |
| --- | --- | --- | --- |
| 基础信息 | `title`、`artist`、`album`、`album_artist`、`composer`、`genre`、`date` | `©nam`、`©ART`、`©alb`、`aART`、`©wrt`、`©gen`、`©day` | `TITLE`、`ARTIST`、`ALBUM`、`ALBUMARTIST`、`COMPOSER`、`GENRE`、`DATE` |
| 曲目与碟号 | `track`、`disc` | `trkn`、`disk`（含总数） | `TRACKNUMBER`/`TRACKTOTAL`、`DISCNUMBER`/`DISCTOTAL` |
| 版权与发行 | `isrc`、`upc`、`label`、`copyright` | `ISRC`、`UPC`、`LABEL`（自定义原子）、`cprt` | `ISRC`、`BARCODE`、`LABEL`、`COPYRIGHT` |
| Apple Music 标识 | `itunes_ids` | `plID`（专辑）、`cnID`（曲目）、`atID`（歌手） | `ITUNESALBUMID`、`ITUNESCATALOGID`、`ITUNESARTISTID` |
| 内容分级 | `advisory` | `rtng`（`1` Explicit / `2` Clean，未评级省略） | `ITUNESADVISORY`（同左） |
| 封面 / 歌词 / 人员 | `cover`、`lyrics`、`credits` | `covr`、`©lyr`、角色自定义原子 | `PICTURE` 块、`LYRICS`、角色键名 |

- **多值与兼容**：`artist`、`album_artist`、`composer` 与制作人员默认拆分为多值写入（制作人员按 `,` 或 `&` 拆分）；开启 M4A 单值兼容时，前三项改为 `", "` 拼接。
- **制作人员映射**：`Lyrics` / `Lyricist` 合并写入 `LYRICIST`；与标准字段重名的角色自动加 `CREDIT ` 前缀。
- **外置文件**：每个输出目录生成一次 `Cover.jpg`；导出的 `.lrc` / `.ttml` 与最终音频文件同名。

### 重命名模板占位符

内置预设：`{track:02d} - {title}`、`{disc}-{track:02d} {title}`、`{artist} - {title}`、`{title}`。

可用占位符：`{title}`、`{artist}`、`{album}`、`{album_artist}`、`{track}`、`{track_total}`、`{disc}`、`{disc_total}`。数字占位符支持 `{track:02d}` 等补零格式；缺失文本字段时自动回退至原文件对应标签值。

### 标签写入示例

```text
TITLE               : 示例曲目
ARTIST              : 示例歌手
ALBUM               : 示例专辑
ALBUMARTIST         : 示例歌手
COMPOSER            : 示例作曲
GENRE               : 国语流行
DATE                : 2024-05-20
TRACKNUMBER         : 3/10
DISCNUMBER          : 1/1
ISRC                : XXABC2400003
UPC                 : 0123456789012
LABEL               : 示例唱片
COPYRIGHT           : ℗ 2024 Example Records
ITUNESADVISORY      : 1
ITUNESALBUMID       : 1234567890
ITUNESCATALOGID     : 1234567893
ITUNESARTISTID      : 987654321
LYRICIST            : 示例作词
LYRICS              : （纯文本歌词正文）
PRODUCER            : 示例制作人
MIXING ENGINEER     : 示例混音师
COVER               : Yes (embedded + Cover.jpg)
```

## 开发与源码文档

- 文档总览见[开发文档索引](docs/README.md)

## 许可与免责声明

本项目基于 [GNU AGPL v3](LICENSE) 开源许可发布。与 Apple 无官方关联，相关接口可用性与数据条款由 Apple 决定。请妥善保管本地 `config.yaml` 与 `media-user-token`，切勿泄露个人凭据。

# AM Tagger 架构

[开发文档索引](README.md) · [UI 设计与交互指南](UI_DESIGN.md) · [开发与发布](DEVELOPMENT.md)

AM Tagger 使用 Go 和 MyGo 原生 GPU 界面，在 macOS 和 Windows 上按 Apple Music 专辑链接为本地 M4A、MP4 文件打标。写入及重命名都在音频所在目录完成。单曲与音乐视频独立打标、动态封面、无头命令行和在线更新暂未提供。

## 模块与依赖

| 模块 | 职责 | 依赖的项目模块 |
| --- | --- | --- |
| [cmd/am-tagger](../cmd/am-tagger/main.go) | 打开日志，加载配置，创建客户端和原生窗口 | config、applemusic、ui |
| [ui](../internal/ui/state.go) | 管理队列、设置、预览、请求及写入进度 | config、applemusic、media |
| [media](../internal/media/writer.go) | 扫描、配对、生成目标名、写标签和外置文件 | config、applemusic |
| [applemusic](../internal/applemusic/client.go) | 鉴权、请求目录数据、合并制作人员和歌词 | config |
| [config](../internal/config/store.go) | 定位数据目录，读写格式化 YAML | 无 |

核心包不依赖窗口或 MyGo。TagLib 通过 Go 模块内的 WebAssembly 实现读写。业务代码和跨平台检查使用 `CGO_ENABLED=0`，仅本机竞态测试按 Go 运行时要求启用 CGO。

## 从导入到预览

1. 扫描器遍历文件和目录，仅接收 `.m4a` 与 `.mp4`，排除 `Cover.mp4`。它记录根目录、路径、文件身份、大小和修改时间，读取既有标签（含 `ITUNESALBUMID` 与 `UPC`）供排序、显示与本地元数据匹配。文本列按自然顺序排序，音轨号先比碟号，再比音轨号。见 [scanner.go](../internal/media/scanner.go)。
2. 客户端接受纯数字专辑 ID 以及 `music.apple.com` / `*.music.apple.com` 专辑链接（允许 `http://`、`https://` 或省略协议），从网页脚本提取以 `eyJ` 开头的公开 JWT。有效期内直接复用内存或磁盘缓存令牌，仅在接口返回 HTTP 401 时通过 `singleflight` 合并刷新并重试一次。订阅归属区通过 `/v1/me/storefront` 在内存按令牌缓存并与目录请求并发拉取；订阅令牌缺失或归属区域校验失败时，仍可获取基础元数据和封面。此外，`Client.Match` 支持根据当前选中行（无选中时取首行）的本地标签按严格互斥优先级解析专辑（不跨级回退）：（1）存在 `ITUNESALBUMID` 直接按纯数字 ID 拉取；（2）存在 `UPC` 清洗数字并构造 12/13/14 位补零候选，通过 `filter[upc]` 携带 `l` 与 `include[songs]=credits` 经 `fetchAlbumPages` 一次拉回目标区目录并直接注入共享拉取管线 `fetchResolved`，省去重复的 `/albums/{id}` 往返；（3）歌手（`ALBUMARTIST` 优先，缺失回退 `ARTIST`）与专辑名均非空时通过 iTunes Search API（`media=music&entity=album&country={region}`）做规范化精确及版本后缀匹配，按曲目数与 `explicit` 择优后再按 ID 拉取；（4）均不满足或未命中则返回 `ErrMatchNotFound`。界面匹配成功后自动将纯数字专辑 ID 回填至顶部链接输入框。见 [client.go](../internal/applemusic/client.go)、[match.go](../internal/applemusic/match.go) 和 [auth.go](../internal/applemusic/auth.go)。
3. 客户端用 `errgroup` 并发请求目标区目录、目标区支持的英文语言目录（通过 `/v1/storefronts/{region}` 解析并缓存，若所选语言已是该英文标签则复用），并在勾选「下载歌词」（`Request.Lyrics == true`）且订阅令牌非空时并发解析归属区与默认语言，再通过归属区专辑接口批量拉取歌词（逐字模式且存在支持逐字的曲目时携带 `include[songs]=syllable-lyrics,lyrics` 与 `extend[syllable-lyrics]`/`extend[lyrics]=ttmlLocalizations`、`l[script]=en-Latn` 及非空 `l[lyrics]`；逐行模式或全部目标曲目均为 `hasTimeSyncedLyrics=false` 时仅请求 `include[songs]=lyrics` 与 `extend[lyrics]=ttmlLocalizations`；按 ID 请求返回 404（含空 `data`/`tracks`）且存在 UPC 时，回退 `filter[upc]` 查询，优先取非视频曲目数一致或非空候选中 `contentRating` 为 `explicit` 的版本，并在回退时尽量按归属区英文语言拉取曲目标题；随后按「曲目 ID →（未命中时）唯一 ISRC → 同非视频曲目数下唯一 `(disc, track)`（`track > 0`）且标题（本地或英文）匹配」配对）。目标区确定曲目顺序、本地化名称与首个流派值，英文语言目录提供英文角色；若英文角色获取失败则降级省略制作人员并通过提示条提醒。合并时先按曲目 ID 定位，再按人员 ID 匹配姓名，过滤重复的 `Composer`（保留 `Lyrics` 等制作人员角色）。歌词按目标曲目 ID 合并；401/403 或其他非 404 错误时标记 `LyricsUnavailable` 且不写入歌词缓存，不影响基础元数据（UPC 回退仍 404 时视作空歌词并缓存 10 分钟）。
4. `media.Match` 过滤专辑中的音乐视频，按列表当前位置配对。取消勾选保留槽位，排序或拖动会改变配对。假设本地有三个文件，专辑有两首歌，取消勾选首行后，第二行仍对应第二首，第三行不参与写入。
5. 预览和写入共用 `media.Values`、`media.Filename` 和 `Lyrics.Render`。内嵌歌词仅应用字形替换并保持纯文本原文；外置歌词格式（LRC、TTML 或全部同时导出两种格式）、TTML 与 LRC 共用的时间轴模式（逐字/逐行，无逐字数据时自动回退逐行）、翻译语言、附加行（无/翻译/音译/翻译和音译）与字形替换开关均由「歌词设置」弹窗控制：LRC 按选项生成对应行并沿用 API 返回的时间戳精度；TTML 导出前执行 5 项时间轴与结构校验（不通过则跳过写出 `.ttml`，选「全部」时仍正常写出 `.lrc`），通过后在保留原始 XML 命名空间与结构的前提下，按开关原地替换 `<body>` 正文及根节点 `xml:lang`，并按附加行与目标语言筛选 `<iTunesMetadata>` 中的翻译与音译轨道。导入、获取、调整顺序和预览均不修改媒体文件。

进程将最近一次专辑元数据缓存（键：专辑 ID、目标区、元数据语言；英文制作人员降级时不写入）与歌词缓存（键：专辑 ID、订阅令牌、翻译语言、时间轴模式；歌词失败时不写入）分离维护，有效期均为 10 分钟；歌词获取失败不连累元数据缓存，同一专辑补充勾选「下载歌词」或切换翻译语言、时间轴模式后仅补拉歌词并生成新的不可变专辑对象。新专辑请求淘汰旧缓存，旧请求晚到时不能覆盖新结果。切换区域或元数据语言会清除原预览，编辑链接不清除当前预览而在下次获取元数据后直接覆盖；预览阶段按不大于 640px 边长拉取缩略封面并解码显示（同专辑切换歌词开关复用缩略图），确认写入且勾选封面时再按接口返回的原始宽高下载原图，同一批次复用下载内容。

## 写入与故障处理

[写入管道](../internal/media/writer.go) 在确认前检查目标冲突，执行时根据当前文件状态重新检查。选择「不再提醒」只跳过确认弹窗。一次写入使用固定的文件顺序、专辑和设置快照。

重命名模板支持 `{title}`、`{artist}`、`{album}`、`{album_artist}`、`{track}`、`{track_total}`、`{disc}` 和 `{disc_total}`。数字占位符支持 `{track:02d}` 等补零格式。缺失的文本字段回退到对应的原标签值。文件名清洗处理非法字符和 Windows 保留名，并保留源扩展名。见 [template.go](../internal/media/template.go)。

Artist、Album Artist 和 Composer 按英文逗号或 `&` 拆分为多值。制作人员共用 `credits` 开关，其中的 `Lyrics` 与 `Lyricist` 角色映射到 `LYRICIST`（多值拆分并去重），歌词正文写入 `LYRICS`；其余与标准标签属性同名的制作人员角色使用 `CREDIT ` 前缀，避免覆盖标准标签。见 [tagger.go](../internal/media/tagger.go)。

| 环节 | 行为 |
| --- | --- |
| 路径检查 | [逐分量检查](../internal/media/pathsafe.go) 根目录和源路径，拒绝符号链接及 Windows 重解析点。通过打开的文件句柄核对身份，同时比较大小和修改时间。 |
| 标签更新 | [标签映射](../internal/media/tagger.go) 只提交已选且有值的字段。清空开关默认关闭。开启后先清除旧封面并使用 TagLib 的清空选项写入标签。 |
| 文件准备 | 在音频所在目录创建独立临时子目录，通过 `os.Root` 创建副本。TagLib 处理副本前后都检查文件身份。仅导出歌词时保留原音频。 |
| 发布音频 | 同名写回使用原子替换。改名时通过硬链接排他创建目标，再次复核源文件后移除旧名。若目标已存在或文件系统不支持硬链接，改名失败，保留原文件。 |
| 外置文件 | 每个目录写入一次 `Cover.jpg`。外置歌词跟随最终音频名，同名歌词直接替换。音频和外置文件各自发布，后续失败不会自动撤销已发布的文件。 |
| 取消与重试 | 单个后台任务顺序处理曲目。取消时完成当前曲目，待处理项记为已取消，计入跳过数。单首失败后继续处理其余曲目。重试前应检查结果并重新导入变更过的文件。 |

写入结束后，界面重新读取已发布的音频，更新文件路径和标签，释放本批次封面、预览引用与专辑请求缓存。需要再次打标时重新获取元数据。

## 窗口状态

[主视图](../internal/ui/workspace.go) 挂载一次。信号保存交互状态，派生值根据文件队列和专辑生成槽位。后台任务通过 `Window.Update` 在窗口线程提交变更。加载动画只在获取元数据期间挂载。写入弹窗显示实际进度，写入期间点击遮罩不能关闭弹窗。

[更多设置弹窗](../internal/ui/settings.go) 切换系统、浅色或深色外观。MyGo i18n 读取内嵌的 [简体中文](../internal/ui/i18n/zh-CN.json) 和 [英文](../internal/ui/i18n/en-US.json) 文案。版本号取自 `mygo.App.Version()`，只有空值和 `0.0.0` 使用开发版本号。

## 本地数据与隐私

| 用途 | macOS | Windows |
| --- | --- | --- |
| 配置 | `~/Library/Application Support/AM Tagger/config.yaml` | `%AppData%\AM Tagger\config.yaml` |
| 公开令牌缓存 | `~/Library/Caches/AM Tagger/public.yaml` | `%LocalAppData%\AM Tagger\Cache\public.yaml` |
| 运行日志 | `~/Library/Logs/AM Tagger/app.log` | `%LocalAppData%\AM Tagger\Logs\app.log` |

`config.Directories(base)` 优先使用显式目录，其次读取 `AM_TAGGER_HOME`。指定目录后，配置、缓存和日志分别存入其下的 `config`、`cache` 和 `logs` 子目录。YAML 保存先写临时文件，再替换原文件。

**订阅令牌以明文保存在配置文件中。** 排查问题时不要共享配置文件、令牌或私有响应。自动化测试使用虚构凭据、本地 HTTP 服务和 [静音音频](../testdata/silence.m4a)。

## 验证边界

[测试与检查](DEVELOPMENT.md#测试与检查) 覆盖单元测试、竞态检查、三组目标平台的 Go 静态检查和 MyGo 信号检查。

| 变更范围 | 回归用例入口 |
| --- | --- |
| 令牌探针、订阅降级、多区域合并、歌词转换、本地元数据匹配 | [client_test.go](../internal/applemusic/client_test.go)、[match_test.go](../internal/applemusic/match_test.go) |
| 排序配对、标签读写、冲突与路径拦截、取消 | [媒体测试](../internal/media/media_test.go) |
| 工作区状态、交互与 MyGo 信号 | [状态测试](../internal/ui/state_test.go)、[工作区测试](../internal/ui/workspace_test.go) |
| 从获取元数据到写入磁盘 | [端到端测试](../internal/ui/integration_test.go) |

真实 Apple Music 响应、系统文件选择器、GPU 窗口与静置资源占用需在目标设备上验证。

# 系统架构

[开发文档索引](README.md) · [开发行为规范](../AGENTS.md) · [UI 设计与交互指南](UI_DESIGN.md) · [开发与发布](DEVELOPMENT.md) · [发布包启动与日志](LAUNCHER.md)

章节：[系统地图](#系统地图) · [模块与状态归属](#模块与状态归属) · [元数据获取与预览](#元数据获取与预览) · [写入管道与故障处理](#写入管道与故障处理) · [业务与安全不变量](#业务与安全不变量) · [能力边界](#能力边界)

## 系统地图

AM Tagger 是单进程原生桌面应用，基于 Go、MyGo 原生 GPU 界面、纯 Go 流式 MP4（`github.com/abema/go-mp4`）与 FLAC 元数据读写器，在 macOS 与 Windows 上将本地文件扫描、Apple Music 元数据拉取、只读预览与隔离写入解耦。

```mermaid
flowchart LR
  Entry["cmd/am-tagger 启动装配"] --> UI["internal/ui 原生工作台"]
  Entry --> AM["internal/applemusic 客户端"]
  Entry --> Cfg["internal/config 配置与目录"]
  UI --> Media["internal/media 扫描、配对与写入"]
  UI --> AM
  UI --> Cfg
  Media --> Format["format.go 格式注册表"]
  Format --> MP4["mp4.go MP4 引擎"]
  Format --> FLAC["flac.go FLAC 引擎"]
  FLAC --> Vorbis["vorbis.go Vorbis/图片辅助"]
  Media --> FS["本地音频目录 (os.Root)"]
  Media --> AM
  Media --> Cfg
  AM --> AppleAPI["Apple Music / iTunes API"]
  AM --> CDN["Apple 封面 CDN"]
  AM --> Cfg
  Cfg --> Storage["config.yaml / .runtime/token_cache.json"]
```

界面布局、组件规范与交互细节见 [UI 设计与交互指南](UI_DESIGN.md)；本地构建与校验流程见[开发与发布](DEVELOPMENT.md)；数据目录位置与日志排查见[发布包启动与日志](LAUNCHER.md)。

## 模块与状态归属

| 模块 | 入口 | 核心职责 |
| --- | --- | --- |
| 启动装配 | [`cmd/am-tagger/main.go`](../cmd/am-tagger/main.go) | 初始化日志、加载配置、显式装配 `applemusic.Client` 与 MyGo 窗口，并在写入期间拦截窗口关闭转为取消 |
| 原生工作台 | [`internal/ui/state.go`](../internal/ui/state.go)、[`workspace.go`](../internal/ui/workspace.go) | 管理响应式信号状态、文件队列交互、槽位派生预览与后台任务编排（内部源码地图见 [UI 设计与交互指南](UI_DESIGN.md)） |
| 媒体处理 | [`internal/media/format.go`](../internal/media/format.go)、[`scanner.go`](../internal/media/scanner.go)、[`tagger.go`](../internal/media/tagger.go)、[`writer.go`](../internal/media/writer.go)、[`mp4.go`](../internal/media/mp4.go)、[`flac.go`](../internal/media/flac.go)、[`vorbis.go`](../internal/media/vorbis.go) | 通过格式注册表与格式无关的 `TagUpdate` 统一调度音频扫描、槽位配对、路径安全校验、模板重命名、标签读写与隔离发布，并向 UI 提供支持格式列表 |
| Apple Music 客户端 | [`internal/applemusic/auth.go`](../internal/applemusic/auth.go)、[`client.go`](../internal/applemusic/client.go)、[`cover.go`](../internal/applemusic/cover.go)、[`match.go`](../internal/applemusic/match.go)、[`lyrics.go`](../internal/applemusic/lyrics.go) | 抓取与刷新公开 JWT、校验订阅归属区、解析专辑链接与本地反查、并发拉取多区域目录与制作人员、下载专辑封面并批量拉取与转换歌词 |
| 配置与目录 | [`internal/config/store.go`](../internal/config/store.go) | 定位数据基准目录（macOS 为 `~/Library/Application Support/AM Tagger`，Windows 为主程序同目录，支持 `AM_TAGGER_HOME` 隔离），原子读写 `config.yaml` 与 `.runtime` 下的 JSON 缓存 |

### 依赖约束

- **单向分层**：核心业务包（`config`、`applemusic`、`media`）不得反向依赖 `internal/ui` 或 MyGo；`internal/ui/kit` 保持零业务依赖。
- **显式装配**：由 `cmd/am-tagger` 在启动阶段组装客户端与窗口回调，不依赖全局业务单例。
- **零 CGO**：业务代码、跨平台静态检查与正式构建保持 `CGO_ENABLED=0`，M4A（基于 `github.com/abema/go-mp4`）与 FLAC 均采用纯 Go 流式读写（仅本机竞态测试按 Go 运行时要求启用 CGO）。

### 状态放在哪里

| 状态 | 所属位置 | 生命周期 |
| --- | --- | --- |
| 用户偏好与订阅令牌 | [`config`](../internal/config/store.go)（`config.yaml`） | 原子保存至本地配置目录，跨会话持久化；文件缺失时写入默认配置 |
| Apple Music 公开 JWT | [`applemusic.Client`](../internal/applemusic/auth.go)（内存与 `.runtime/token_cache.json`） | 有效期 24 小时；接口返回 HTTP 401 时经 `singleflight` 合并刷新并重试一次 |
| 订阅归属区、区域英文语言、最近专辑元数据与歌词缓存 | [`applemusic.Client`](../internal/applemusic/client.go) | 进程内受互斥锁与代次（`generation`）围栏保护；元数据与歌词分离缓存（有效期 10 分钟），写入结束后清空 |
| 文件队列、选中项、预览专辑、缩略封面、槽位派生值与弹窗状态 | [`ui.Model`](../internal/ui/state.go)（MyGo 信号与 `Memo`） | 单窗口内存态；后台结果经 `Window.Update` 提交，切换区域或语言以及写入结束后释放预览 |
| 写入批次快照、原图封面与执行进度 | [`media.Batch`](../internal/media/writer.go) 与写入协程 | 单次写入独占快照（仅含写入与歌词选项及目标歌词语言，不接触 UI 偏好与订阅凭据），不受写入期间界面改动影响；结束后释放并重扫已发布文件 |

## 元数据获取与预览

```mermaid
flowchart TB
  Entry{"触发方式"} -->|专辑链接或 ID| Parse["解析专辑 ID 与默认区域"]
  Entry -->|本地元数据匹配| Match["依次反查，未命中则回退<br/>ITUNESALBUMID → UPC → 专辑名（可加歌手）"]
  Parse --> Cache{"命中元数据或歌词缓存？"}
  Match --> Cache
  Cache -->|未命中或部分命中| Fetch["errgroup 并发拉取"]
  Fetch --> Catalog["目标区目录（曲目顺序、本地化名称与流派）"]
  Fetch --> Credits["目标区英文目录（制作人员英文角色）"]
  Fetch --> Account["订阅归属区（仅勾选歌词且有令牌时）"]
  Catalog --> MergeMeta["合并元数据并按代次缓存"]
  Credits --> MergeMeta
  MergeMeta --> Lyrics["按需按归属区批量拉取歌词（HTTP 404 时按 UPC 回退）并缓存"]
  Account --> Lyrics
  Lyrics --> Ready["组装不可变 Album 与缩略封面"]
  Cache -->|全部命中| Ready
  Ready --> Slots["media.Match 过滤音乐视频并按列表顺序或音轨/碟号逐槽位配对"]
  Slots --> Preview["只读预览目标文件名、标签字段与歌词渲染结果"]
```

- **鉴权与失败降级**：公开 JWT 从 Apple Music 网页脚本提取并缓存；订阅令牌（`mediaUserToken`）仅用于解析订阅归属区与拉取歌词。订阅令牌缺失、归属区校验失败或歌词请求异常时仅标记歌词不可用，英文目录拉取失败时仅省略制作人员，均不阻断基础元数据与封面预览。
- **获取失败提示**：手动获取专辑时，只有所选地区的专辑首个请求返回 404 或空的 `data` 数组，才提示该地区未找到专辑。程序不额外查询其他地区。曲目分页返回 404 或缺少曲目时，提示响应数据异常。界面按错误类别显示本地化文案，不展示原始请求或响应。
- **缓存分离与代次围栏**：元数据缓存与歌词缓存按独立键维护，同一专辑补拉歌词或切换歌词语言、时间轴模式时复用元数据缓存；降级结果不写入对应缓存。新请求推进单调递增的 `generation`，防止迟到响应覆盖新结果。
- **本地反查与槽位配对**：本地匹配依次尝试 `ITUNESALBUMID`、`UPC` 和 iTunes 搜索。iTunes 搜索要求有专辑名，有歌手时将歌手一并加入搜索条件，缺少专辑名时返回未找到匹配。字段缺失、格式不可用或查询未命中时继续尝试下一种方式，首次命中即返回，网络、鉴权与响应异常沿用原有错误处理。通过 UPC 命中的目录直接进入后续合并流程。`media.Match` 跳过音乐视频后支持两种配对模式：默认按文件列表顺序配对（排序或拖拽会改变配对关系），开启「按音轨/碟号匹配」时按本地 `TRACKNUMBER`/`DISCNUMBER` 与专辑曲目严格一对一配对（单碟专辑缺省碟号按第 1 碟处理，多碟专辑须同时具备有效碟号，未匹配曲目不使用元数据并跳过写入）；两种模式下取消勾选均仅保留原槽位而不顺延后续曲目。
- **预览与写入共用规则**：预览与写入共用 `media.Values`、`media.Filename` 与 `Lyrics.Render`。预览阶段仅加载缩略封面（同一专辑切换歌词选项时复用），确认写入且勾选封面时才下载原图并在批内复用；原图下载失败时中止本次写入，不改写本地文件。

## 写入管道与故障处理

```mermaid
flowchart TB
  Preflight["确认弹窗 Preflight 预检冲突、模板与路径安全"] --> Freeze["确认后冻结文件顺序、专辑与设置快照"]
  Freeze --> Cover["按需下载原图封面（批内复用）"]
  Cover --> Plan["执行前重新规划并核验冲突、源文件身份与路径安全"]
  Plan --> Loop["顺序处理已勾选且已配对曲目"]
  Loop --> Check{"当前曲目预检与实时校验通过？"}
  Check -->|否| Fail["记为失败，继续下一首"]
  Check -->|是| Stage["在音频所在目录创建隔离临时目录 (os.Root)"]
  Stage --> Tag["按需流式重写音频标签与封面（纯 Go MP4 / FLAC，仅导出歌词时跳过）"]
  Tag --> Publish{"是否重命名？"}
  Publish -->|同名写回| Replace["原子替换原音频"]
  Publish -->|改名发布| Link["硬链接排他创建目标，复核源文件后删除旧文件"]
  Replace --> Sidecar["发布外置 Cover.jpg（每目录一次）与歌词文件"]
  Link --> Sidecar
  Sidecar --> Next{"收到取消或仍有待处理项？"}
  Fail --> Next
  Next -->|继续| Loop
  Next -->|已取消| Cancelled["剩余项记为取消并计入跳过"]
  Next -->|全部结束| Finish["重扫已发布音频、释放预览与缓存并汇总报告"]
  Cancelled --> Finish
```

- **写前校验与原地/暂存混合写入**：确认前由 `Preflight` 检查冲突与路径安全，执行时按当前磁盘状态再次核对；勾选「不再提醒」仅跳过确认弹窗，不跳过校验。音频写入在同目录 `os.Root` 隔离句柄（核验文件身份、大小与修改时间）下优先采用**原地覆写头部**以避开大文件音频体拷贝：FLAC 复用既有头部空间与 `PADDING` 块原地写入，M4A 在尾置 `moov`、原 `moov` 内 `free` 空间或紧邻顶层 `free` 盒可容纳时原地写入（必要时截断尾部）；空间不足或余量不足以构造合法填充盒时，自动回退至同目录私有临时子目录（`.am-<rand>`）经 1 MiB 缓冲流式重写并预留 4 KiB 填充空间，随后原子替换或排他硬链接发布。仅重命名不改标签时直接排他硬链接并删除旧名，仅导出外置歌词时不改写原音频。
- **排他发布与外置文件**：同名写回通过原子替换完成；改名时通过硬链接排他创建目标，目标已存在或文件系统不支持硬链接时失败并保留原文件。外置 `Cover.jpg` 每个目录仅发布一次，外置歌词跟随最终音频名覆盖同名文件；音频与外置文件独立发布，后续失败不自动回滚已发布文件。
- **字段、制作人员与模板边界**：`tagger.go` 统一产出格式无关的 `TagUpdate`（仅含已勾选且有值的字段、标准化后的 `Credits`、封面与清空标志），再由各格式引擎经 `format.go` 注册表按自身方言编码；UI 文件选择器的格式过滤器亦由 `media.SupportedFormats()` 动态生成。开启清空开关时才先移除旧封面与旧标签；未开启清空时，M4A 与 FLAC 均完整保留未勾选字段、未知原子与副图（勾选封面时仅替换索引 0）。M4A 中 `ARTIST`/`ALBUMARTIST`/`COMPOSER` 经 `,`/`&` 拆分后默认以多 `data` 子块写入（开启「M4A 常规标签单值兼容」时以 `", "` 拼接为单值字符串写入）、分级与 iTunes 标识写入标准整数原子（`rtng`/`plID`/`cnID`/`atID`，无分级时跳过 `rtng`）、`Credits` 写入多值 `----:com.apple.iTunes` 原子；FLAC 写入时（复用 `vorbis.go` 的 Vorbis Comment 与图片编解码辅助）将音轨号与碟号拆分为 `TRACKNUMBER`/`TRACKTOTAL`、`DISCNUMBER`/`DISCTOTAL`，将条码写入 `BARCODE`（合并写入模式下勾选对应字段时同步清理 `TOTALTRACKS`/`TOTALDISCS`/`UPC` 同义旧键），并以 `ITUNESADVISORY`/`ITUNESALBUMID`/`ITUNESCATALOGID`/`ITUNESARTISTID` 写入分级与 iTunes 标识，所有多人字段均以多条 Vorbis Comment 写入；制作人员角色映射会避开与标准标签同名的键，FLAC 下直接跳过含 Vorbis 非法字符的键。重命名模板缺失文本字段时回退原标签值，并自动清洗非法字符与 Windows 保留名。
- **顺序执行与取消收尾**：单个后台协程顺序处理曲目。取消时等待当前曲目完成，未开始项记为取消并计入跳过；单首失败不中断整批任务。写入结束后重扫已发布文件以更新列表路径与标签，同时释放预览引用与请求缓存。

## 业务与安全不变量

- **预览严格只读**：导入扫描、排序、拖拽、拉取元数据与预览均不修改本地媒体文件。
- **安全写入边界**：未开启「写入前清空全部旧标签」时严禁抹除未勾选字段；音频重命名严禁覆盖已有目标文件；所有路径操作受根目录相对路径约束，逐级路径分量检查并拒绝符号链接与 Windows 重解析点，同时通过文件句柄核对身份、大小与修改时间。
- **槽位配对契约**：本地文件与专辑非视频曲目默认按列表顺序逐槽位配对，开启「按音轨/碟号匹配」时按本地音轨号与碟号一对一配对（未匹配曲目跳过）；取消勾选仅跳过当前行写入，不改变后续曲目的配对关系。
- **凭据与隐私隔离**：配置（`config.yaml`）与公开令牌缓存（`.runtime/token_cache.json`）以明文保存在本地数据目录；严禁将真实 `mediaUserToken`、账号信息或私有响应写入日志、错误提示、测试夹具或代码提交。
- **原生 UI 线程与功耗约束**：主视图仅挂载一次，状态由信号驱动，跨 goroutine 更新经 `Window.Update` 批处理；禁止常驻无限循环动画或高频轮询，避免窗口静置时产生额外负载。

## 能力边界

AM Tagger 面向 macOS 与 Windows 桌面环境，仅处理 `.m4a` 与标准 `.flac` 音频（不兼容带遗留 ID3v2 文件头的非标准 FLAC），所有标签写入、重命名以及外置封面与歌词导出均在音频所在目录就地完成。单曲与音乐视频独立打标、动态封面、无头命令行模式及在线自动更新暂未提供。

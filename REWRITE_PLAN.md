# AM Tagger（Go 重写方案）

本文档为 **AM Tagger**（基于 Manzana Apple Music Tagger Enhanced 的 Go 语言重写项目）的架构与实施重写方案，适用于**新建独立 Go 仓库**启动开发。内容涵盖目标架构设计、相对原 Python 版本的演进策略、UI 交互与领域契约，以及分为 4 个阶段的递进实施计划。每个阶段均定义了无需人工介入即可执行的 Agent 自动化测试门禁，配套的工程与安全约束见 [AGENTS.md](AGENTS.md)。

## 1. 重写目标与首版范围

新项目采用 **Go + MyGo 原生 GPU UI + Lobe MyGo 组件库 + `go.senan.xyz/taglib`** 构建 macOS 与 Windows 双端原生桌面应用，业务代码与正式构建全程零 CGO（`CGO_ENABLED=0`）。

### 首版纳入范围

- **产品形态**：纯桌面原生 GUI 应用，首版**仅支持按 Apple Music 专辑链接匹配写入**，不提供命令行无头模式。
- **音频格式**：首版聚焦 `.m4a` 与 `.mp4` 文件（自动过滤目录或拖拽中的非支持文件），导入时通过 `go.senan.xyz/taglib` 读取现有标签填充列表；内部保留标签读写抽象边界以便后续扩展 FLAC 或 MP3。
- **元数据与资源**：Apple Music 双令牌鉴权、三路多区域并发拉取与合并（目标区本地化元数据 + 美区英文标准化制作人员角色 + 订阅账号归属区歌词）、高清静态封面下载与嵌入、TTML 歌词解析（支持 LRC 2 位/3 位毫秒、原始 `.ttml`、纯文本 `.txt`，并独立控制外置导出与内嵌纯文本歌词）。
- **写入与输出**：支持按字段分组选择性写入（常规元数据、内嵌歌词、`relationships.credits` 集合）及可选「写入前清空全部旧标签」开关；支持同目录写入与导出到新目录；支持可开关且带占位符模板的规范重命名。
- **本地存储与国际化**：配置与凭据以不加密的格式化 YAML 存储于平台标准目录；界面通过 MyGo i18n 支持简体中文与英文切换。

### 首版明确不做

- 暂不实现动态封面（HLS / M3U8 下载与 `MP4Box` 重封装）。
- 暂不实现命令行无头模式、单曲或音乐视频独立打标模式。
- 暂不引入在线自动更新与签名发布流水线（仅保留不覆写 `mygo.App.Version()` 的基础约束）。

## 2. 相对 Python 版的 Go 架构演进

重写不照搬原 Python 版的单线程脚本结构与全局可变状态，而是围绕 Go 的并发原语、显式依赖装配与 MyGo 保留式 UI 模型重新设计：

| 维度 | 原 Python 版实现 | Go 重写版设计 |
| --- | --- | --- |
| 运行形态与匹配 | 纯 CLI，要求人工预先将音轨重命名为 `01/02/03` | 原生桌面 GUI，自动读取现有标签，支持自然/音轨号排序、拖拽调序与位置槽位配对（取消勾选不错位） |
| API 请求方式 | 单会话串行修改 `storefront` 与 `language` 后顺序请求 | 不可变请求参数 + `errgroup` 携带 `context.Context` 并发拉取最多三路数据，请求互不污染 |
| 令牌提取与缓存 | 固定 `eyJh` 正则提取、Pickle 二进制存储且目录缓存未复用 | 通用 JWT 结构匹配（兼容 `eyJ...` 任意 Header 顺序）+ 并发单飞刷新（`singleflight`）+ 格式化 YAML 与内存/磁盘 TTL 缓存 |
| 标签写入策略 | 强制清空全部旧标签后全量写入，无法选择字段 | 默认按勾选字段分组覆写（保留未勾选字段），提供可选「写入前清空全部旧标签」开关，支持同目录安全写入与导出到新目录 |
| 歌词与重命名 | 仅导出 2/3 位 `.lrc`、写死重命名规则 | 支持 LRC（2/3 位毫秒）、`.ttml`、`.txt` 导出与可选内嵌纯文本歌词；支持自定义重命名模板与常用预设 |
| 执行与取消控制 | 同步阻塞循环，难以中途安全停止 | 后台单 goroutine 逐项顺序写入 + `context.WithCancel` 中止后续任务 + 结构化进度事件驱动 Modal 进度条 |

## 3. Go 仓库结构与系统分层架构

新 Go 仓库遵循单向分层依赖，严禁引入 `utils`、`helpers`、`common` 等泛化包。核心业务包完全独立于 MyGo，确保全部业务逻辑可在纯 Go 单元测试中无窗口运行。

```mermaid
flowchart TB
    CMD["cmd/am-tagger（入口装配：配置、日志、服务初始化与窗口启动）"]
    UI["internal/ui（MyGo + Lobe MyGo 视图、ViewModel 状态容器、i18n 绑定）"]
    MEDIA["internal/media（文件扫描、taglib 读写、槽位配对、模板重命名、顺序写入管道）"]
    AM["internal/applemusic（双令牌管理、并发多区域拉取与合并、TTML 歌词解析、TTL 缓存）"]
    CFG["internal/config（平台标准目录、格式化 YAML 持久化、运行设置模型）"]

    EXT_AM["Apple Music 网页与目录 API"]
    EXT_FS["本地媒体目录与配置/缓存目录"]

    CMD --> UI
    CMD --> MEDIA
    CMD --> AM
    CMD --> CFG

    UI --> MEDIA
    UI --> AM
    UI --> CFG

    MEDIA --> AM
    MEDIA --> CFG
    AM --> CFG

    AM <--> EXT_AM
    MEDIA <--> EXT_FS
    CFG <--> EXT_FS
```

### 建议目录规划

```text
am-tagger/
├── go.mod
├── mygo.json                        # MyGo 应用元数据与双端打包配置
├── AGENTS.md                        # 精简约束提示词（从本仓库复制）
├── cmd/
│   └── am-tagger/
│       └── main.go                  # 显式依赖装配与 MyGo App 生命周期启动
├── internal/
│   ├── config/
│   │   ├── paths.go                 # 平台标准配置/缓存/日志目录解析与测试覆盖
│   │   ├── store.go                 # 不加密格式化 YAML 读写与原子保存
│   │   └── types.go                 # 应用配置、快速设置、列显隐与模板配置模型
│   ├── applemusic/
│   │   ├── url.go                   # 专辑链接校验与 ID 提取（拒绝非专辑链接）
│   │   ├── auth.go                  # 通用 JWT 提取、探针续期、singleflight 与订阅令牌校验
│   │   ├── client.go                # 并发三路拉取（目标区 / 美区 / 订阅区）与短时缓存
│   │   ├── merge.go                 # 按制作人员 ID 合并英文角色、重复角色过滤与歌词归并
│   │   ├── lyrics.go                # TTML 解析（LRC 2/3 位毫秒、原始 TTML、纯文本、词作者）
│   │   └── types.go                 # 领域模型（Album、Track、Lyrics、CreditMap）
│   ├── media/
│   │   ├── scanner.go               # 目录/拖拽文件扫描、扩展名过滤、taglib 读取现有标签与排序
│   │   ├── matcher.go               # 位置槽位配对模型（默认过滤专辑 MV、取消勾选不错位）
│   │   ├── template.go              # 重命名模板解析（{title}/{track:02d} 等）、合法化与冲突预检
│   │   ├── tagger.go                # go.senan.xyz/taglib 读写封装、字段分组覆写与封面嵌入
│   │   ├── pathsafe.go              # 路径根目录边界检查与符号链接/Windows Junction 拦截
│   │   └── writer.go                # 逐项顺序写入、导出新目录复制、进度事件与取消
│   └── ui/
│       ├── app.go                   # 主窗口、导航切换（主工作区 / 设置页）与主题适配
│       ├── state.go                 # ViewModel 与 MyGo Signal / Store 状态管理（纯逻辑可测）
│       ├── workspace.go             # 导入区、专辑 URL 栏、快速设置区、音轨列表与右侧预览面板
│       ├── track_list.go            # 开关列、自然/音轨号排序、勾选框与 SortableList 拖拽调序
│       ├── preview_panel.go         # 选中单曲的即将写入元数据预览（封面/标准字段/Credits/歌词）
│       ├── write_modal.go           # 写入进度 Modal（进度条、状态文字、取消按钮与结果明细）
│       ├── settings.go              # 设置页（显示语言、订阅令牌校验与保存、关于信息）
│       └── i18n/                    # MyGo i18n 文案目录（zh-CN / en-US）
└── testdata/                        # 最小合法 M4A 夹具、脱敏 API JSON 与 TTML 样本
```

> [!NOTE]
> 新增第三方直接依赖均须遵循 [AGENTS.md](AGENTS.md) 中的审批流程。核心预期直接依赖控制在最小集合：`github.com/egoist/mygo`、Lobe MyGo 组件库、`go.senan.xyz/taglib`、`gopkg.in/yaml.v3` 与 `golang.org/x/sync`。

## 4. 核心领域模型与 UI 交互设计

### 4.1 主流程与状态流转

```mermaid
flowchart TD
    IMPORT["打开文件夹或拖拽导入文件"] --> FILTER["自动过滤非 .m4a/.mp4 文件并读取现有标签"]
    FILTER --> LIST["在列表展示文件（支持列开关、自然/音轨号排序、拖拽调序、单曲勾选）"]
    LIST --> URL["填入 Apple Music 专辑链接并点击获取元数据"]
    URL --> FETCH["并发拉取目标区 + 美区 + 订阅区（若有效）数据"]
    FETCH --> TOAST["Toast 提示获取状态（成功显示：专辑 ID、专辑名、专辑歌手）"]
    TOAST --> MATCH["按位置槽位与本地列表配对（取消勾选不错位，多出标为未匹配）"]
    MATCH --> PREVIEW["点击任意文件行，右侧实时预览即将写入的字段、封面、Credits 与歌词"]
    PREVIEW --> CONFIG["按需调整主页面快速设置（区域/语言、歌词格式与内嵌、写入字段组、输出目录、重命名模板）"]
    CONFIG --> WRITE["点击写入：弹出 Modal 进度条 + 文字提示，后台逐项顺序执行，支持中途取消"]
    WRITE --> RESULT["展示完成摘要（成功 / 跳过 / 失败条数与失败原因明细）"]
```

### 4.2 关键业务规则与 UI 细节契约

1. **导入、列表列与排序**
   - 导入支持「打开文件夹」对话框与窗口拖拽（结合 Lobe MyGo `Upload` / 拖拽区域与 MyGo 桌面文件对话框）；扫描时自动忽略非 `.m4a` / `.mp4` 文件及 `Cover.jpg` / `Cover.mp4` 等非目标文件，并用 `go.senan.xyz/taglib` 读取现有标签。
   - 列表支持按列开关控制显隐，完整列集为：`文件名`、`标题`、`艺术家`、`专辑`、`专辑艺术家`、`流派`、`年份`、`音轨号`、`音轨总数`、`碟号`、`碟总数`（并保留勾选状态与配对状态指示）。
   - 排序提供两种一键排序方式：**按文件名自然排序**（正确处理 `2.m4a` 排在 `10.m4a` 之前）与**按音轨号排序**（先比较碟号再比较音轨号，缺失时回退自然文件名排序），并支持通过 Lobe MyGo `SortableList` 拖拽微调顺序。
   - 每行前置勾选框控制是否写入；取消勾选后该行仅标记为跳过，不改变后续文件与专辑曲目的位置配对关系。
2. **主页面快速设置区**
   - **区域与语言**：目标国家/地区（Storefront）与元数据语言（Language）选择器（提供常用区域与语言预设，支持自定义输入）。
   - **歌词选项**：总开关「下载歌词」；启用后可选择导出格式（LRC 2 位毫秒 `00:00.00`、LRC 3 位毫秒 `00:00.000`、原始 `.ttml`、纯文本 `.txt`），并独立控制「导出同名歌词文件」与「内嵌纯文本歌词到音频标签」。
   - **写入字段选择**：按分组多选控制——「常规元数据（含静态封面）」「内嵌歌词」「`relationships.credits` 集合」，并附带可选开关「写入前清空全部旧标签」（默认关闭，即仅覆写勾选的字段分组，保留未勾选字段）。
   - **输出与重命名设置**：单选「同目录写入」或「导出到新目录（选择目标目录）」；重命名提供开关（默认开启）、格式输入框、预设模板下拉（如 `{track:02d} - {title}`、`{disc}-{track:02d} {title}`、`{artist} - {title}`）以及一键插入占位符标签（`{title}`、`{artist}`、`{album}`、`{album_artist}`、`{track}`、`{track_total}`、`{disc}`、`{disc_total}`）。
3. **右侧预览面板（严格只读）**
   - 点击列表某一行后，右侧面板实时计算并展示该曲目**即将写入的最终结果**：高清静态封面缩略图、目标文件名预览（含冲突警告）、常规字段变更对照、合并后的英文 `credits` 键值列表，以及当前所选格式的歌词预览；若该行未匹配或未勾选，则明确展示跳过原因。
4. **写入 Modal 与取消/容错机制**
   - 点击写入前，先在后台执行**写前复核**（校验所有勾选源文件存在性、目标目录可写性、路径无 symlink/Junction 越界以及重命名目标无重名冲突）。
   - 写入阶段弹出 Lobe MyGo `Modal`（禁止点击遮罩意外关闭），展示总进度条、当前处理曲目文字提示与「取消」按钮。
   - 写入任务在独立后台 goroutine 中逐项顺序执行（避免 Wazero Wasm 多实例内存开销与同目录磁盘竞争，同时保持 UI 线程流畅）：同目录写入采用临时副本写入后再原子替换与安全重命名；导出到新目录先复制源文件再对副本打标与重命名，确保源文件零改动。
   - 点击取消后触发 `context.Cancel`，等待正在执行的单曲原子完成后停止剩余队列；单首写入失败记录错误并继续执行其余曲目，结束后在 Modal 内展示「成功 / 跳过 / 失败」统计与失败详情列表。
5. **设置页面与 Toast 反馈**
   - API 获取过程通过 Lobe MyGo `Toast` 反馈：拉取中给出轻量提示（严禁挂载常驻无限旋转动画），成功时明确展示「专辑 ID、专辑名、专辑歌手」（若无有效订阅令牌则附带提示已跳过歌词），失败时展示可读错误原因。
   - 设置页包含三块内容：界面显示语言切换（简体中文 / English，立即刷新 i18n 信号）、订阅令牌 `mediaUserToken` 编辑框（支持点击按钮向 `/v1/me/storefront` 验证有效性并显示归属区域）与程序关于信息（版本取自 `mygo.App.Version()` 及开发回退值）。

## 5. 四阶段重写实施计划与 Agent 自动化测试门禁

每个阶段均为可独立提交、可独立回归的完整里程碑。Agent 在新 Go 仓库中须**逐阶段实施并在本阶段门禁全绿后再进入下一阶段**。

---

### 阶段 1：工程骨架、YAML 配置与 Apple Music 并发元数据引擎

**目标**：在新仓库建立零 CGO 工程骨架，跑通不加密格式化 YAML 配置持久化，并实现完整、可离线测试的 Apple Music 专辑元数据拉取、三路合并与多格式歌词解析引擎。

**核心交付物**：
1. 初始化 `go.mod` 与基础目录结构（`internal/config`、`internal/applemusic`、`testdata/`）。
2. `internal/config`：实现 macOS / Windows 标准目录解析（支持环境变量与参数覆盖）及格式化 YAML 读写（原子写临时文件再重命名，避免写入中断损坏配置）。
3. `internal/applemusic`：
   - 专辑 URL 校验与 ID 提取（仅接受 `music.apple.com` 专辑链接，拒绝艺人页、播放列表等非专辑链接）。
   - 双令牌鉴权：通用 JWT 正则提取（兼容 `eyJ...` 任意 Header 顺序）、`singleflight` 并发防重、探针失效刷新；订阅令牌 `/v1/me/storefront` 校验、归属区域识别与失效自动降级（严禁在日志或错误文本中回显真实令牌）。
   - `errgroup` 并发三路拉取（目标区、美区英文、订阅区）与进程内/本地短时缓存。
   - 按制作人员唯一 ID 合并本地姓名与美区英文角色、过滤 `Composer` / `Lyrics` 重复角色、按曲目 ID 归并歌词。
   - TTML 解析器：输出词作者列表、纯文本歌词、原始 TTML，以及 2 位/3 位毫秒精度的 LRC 文本（兼容逐行与嵌套 `<span>` 时间节点）。

**Agent 自动化测试门禁（必须全部通过）**：
- 使用 `net/http/httptest` 构造本地模拟服务（禁止访问真实公网、禁止使用真实凭据），覆盖以下必测用例：
  1. YAML 配置在 `t.TempDir()` 中的读写往返、默认值补全与缺文件初始化。
  2. JWT 提取覆盖 `eyJh...` 与 `eyJ0eXAi...`（不同 Header 字段顺序）两种脚本样本，以及缓存令牌探针失效后自动刷新。
  3. `mediaUserToken` 缺失、有效（返回归属区域）与失效（自动降级为无订阅模式）三条分支，且断言错误与日志输出不含原始令牌字符串。
  4. 三路并发拉取与合并（以新加坡 `sg` + `zh-Hans-CN` 与美区 `us` + `en-US` 脱敏夹具验证：保留中文专辑/曲名/人名、角色键名为标准英文、过滤重复 `Composer`/`Lyrics`、按曲目 ID 合并订阅区歌词、支持 `context.Cancel` 中断在途请求）。
  5. TTML 解析覆盖逐行节点、嵌套 `<span>` 节点、2 位与 3 位毫秒精度、`MM:SS` 与纯秒数格式，以及空歌词/无词作者容错。
- 执行校验命令全绿：
  ```bash
  CGO_ENABLED=0 go test -v ./internal/config/... ./internal/applemusic/...
  go test -race ./internal/config/... ./internal/applemusic/...
  CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...
  CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go vet ./...
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
  ```

---

### 阶段 2：`go.senan.xyz/taglib` 读写引擎、重命名模板与顺序写入管道

**目标**：实现纯 Go 零 CGO 的本地音频扫描、标签读写、槽位配对、自定义重命名模板与逐项顺序安全写入管道，使整个后台打标业务具备完整端到端能力。

**核心交付物**：
1. `testdata/` 准备一个最小合法 `.m4a` 音频夹具（可通过静音短音频构建并纳入仓库），用于真实 `go.senan.xyz/taglib` 读写往返测试。
2. `internal/media/scanner.go` & `matcher.go`：
   - 文件夹与拖拽文件列表扫描，自动过滤非 `.m4a` / `.mp4` 文件及 `Cover.mp4`。
   - 调用 `go.senan.xyz/taglib` 读取现有标签（标题、艺术家、专辑、专辑艺术家、流派、年份、音轨号/总数、碟号/总数）。
   - 自然文件名排序算法、按碟号+音轨号排序算法、位置槽位配对（默认过滤专辑附带 MV，取消勾选不错位，多出文件标为「未匹配」）。
3. `internal/media/template.go` & `pathsafe.go`：
   - 重命名模板解析与渲染（支持 `{title}`、`{artist}`、`{album}`、`{album_artist}`、`{track}`、`{track_total}`、`{disc}`、`{disc_total}` 及 `:02d` 等零填充说明符），内置预设模板与非法字符清洗（兼容 macOS 与 Windows 保留字符/保留名）。
   - 根目录路径边界校验，逐分量拒绝符号链接与 Windows Junction 越界，以及批量目标文件名冲突预检。
4. `internal/media/tagger.go` & `writer.go`：
   - `go.senan.xyz/taglib` 标签写入封装：支持「按勾选字段分组覆写（常规元数据+封面、内嵌歌词、`relationships.credits`）」与「写入前清空全部旧标签」开关；多值人名拆分与 `----:com.apple.iTunes:*` 扩展标签写入；JPEG 封面嵌入与 `Cover.jpg` 输出；按所选格式导出同名歌词文件。
   - 封面下载器（带 `context.Context` 超时控制与内存复用，同一专辑只下载一次）。
   - 逐项顺序写入管道：在后台单 goroutine 中按顺序处理勾选曲目，支持「同目录安全写入」与「导出到新目录（先复制后写入，源文件只读）」，每首开始前检查 `context.Context` 取消状态，支持单首容错继续、实时推送当前曲目进度事件与最终「成功 / 跳过 / 失败」汇总。

**Agent 自动化测试门禁（必须全部通过）**：
- 基于 `t.TempDir()` 与最小 `.m4a` 夹具运行真实 `taglib` 读写测试，覆盖以下必测用例：
  1. 扫描过滤非音频文件、读取现有标签、自然排序（验证 `2.m4a < 10.m4a`）与音轨号排序。
  2. 位置槽位配对：取消勾选第 1 首不引起第 2 首错位；拖拽调整顺序后重新配对准确；本地文件多于专辑曲目时多出项标记为「未匹配」且不参与写入。
  3. `taglib` 真实读写往返：全量写入标准字段、`----:com.apple.iTunes:*` 扩展字段与 JPEG 封面后重新读出断言一致；仅勾选 `credits` 分组时保留原文件标题/封面不被抹除；开启「写入前清空全部旧标签」时旧标签被清理。
  4. 重命名模板渲染（含 `{track:02d} - {title}`、缺失字段回退、Windows/macOS 非法字符清洗）与冲突拦截（目标文件已存在时拒绝覆盖并返回明确错误）。
  5. 路径安全拦截：符号链接指向根目录外时明确拒绝写入；「导出到新目录」模式下校验源文件字节哈希完全未变且目标目录产出正确的音频、`Cover.jpg` 与对应格式歌词文件。
  6. 写入取消与容错：通过可控同步点在写入中途取消，验证已完成项无损坏且未开始项标记为取消；构造单首只读/缺失故障，验证其余曲目继续完成并生成准确汇总。
- 执行校验命令全绿：
  ```bash
  CGO_ENABLED=0 go test -v ./internal/...
  go test -race ./internal/...
  CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...
  CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go vet ./...
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
  ```

---

### 阶段 3：MyGo + Lobe MyGo 主工作区原生 UI 与完整交互流程

**目标**：基于 MyGo 原生 GPU UI 与 Lobe MyGo 组件库构建完整主工作区，实现 ViewModel 状态层与声明式视图解耦，完成从导入、拉取、预览到 Modal 进度写入的完整桌面交互体验。

**核心交付物**：
1. `internal/ui/state.go`：构建纯 Go 可测的 ViewModel（封装 `ui.Signal` / `ui.Memo` / `ui.Store`），管理文件队列、列显示开关、排序模式、拖拽顺序、选中行预览计算、快速设置状态、API 获取状态（触发 Toast 数据）与写入任务进度/结果状态。所有跨 goroutine 回调统一经 `win.Update(fn)` 提交。
2. `internal/ui/workspace.go` & `track_list.go`：
   - 顶部专辑 URL 输入框 + 获取按钮 + 文件夹导入按钮 + 拖拽热区（Lobe MyGo `Input`、`Button`、`Upload`）。
   - 快速设置面板：国家/语言选择（`Select`）、歌词开关与格式/内嵌选项（`Switch`、`Select`、`Checkbox`）、写入字段多选（`Checkbox`）、同目录/导出新目录切换（`Segmented` + 目录选择）、重命名开关与模板输入框/预设/占位符快捷插入（`Input`、`Select`、`Tag`）。
   - 音轨列表：支持列显隐配置弹出层（`Popover` + `Checkbox`）、自然排序/音轨号排序切换、单曲勾选框、行选中态，以及 `SortableList` 拖拽重排。
3. `internal/ui/preview_panel.go`：右侧即将写入元数据预览面板（封面 `Image`、目标文件名与冲突 `Alert`、常规字段列表、扩展 `credits` 分组展示、歌词文本预览区，全部只读）。
4. `internal/ui/write_modal.go` & Toast 集成：
   - API 拉取状态通过 Lobe MyGo `Toast` 提示，成功时清晰显示专辑 ID、专辑名与专辑歌手。
   - 点击写入弹出 `Modal`，内嵌 `Progress` 进度条、实时文字状态与取消按钮，完成后切换为 `Result` + 逐条状态明细列表。
   - 严守零高负载动效红线：不挂载常驻无限循环旋转控件或帧驱动轮询。

**Agent 自动化测试门禁（必须全部通过）**：
- ViewModel 与 MyGo 信号自动化测试（使用替身 `applemusic` 与 `media` 服务）：
  1. 导入文件 → 切换排序 → 拖拽调序 → 取消勾选 → 切换快速设置 → 选中行预览计算的全流程状态断言。
  2. API 拉取成功/无订阅降级/失败三种路径下的 Toast 状态载荷断言（含成功时的专辑 ID、专辑名、专辑歌手）。
  3. 写入任务启动 → 进度更新 → 中途取消 / 正常完成（含部分失败）的 Modal 状态机流转断言。
  4. MyGo 视图挂载与信号规范单测：断言 `Untracked()`、`StaticEffects()`、`OwnedWrites()`、`StoreWrites()` 全部为空。
- 执行校验命令全绿：
  ```bash
  CGO_ENABLED=0 go test -v ./...
  go test -race ./...
  CGO_ENABLED=0 go tool mygo vet .
  ```

---

### 阶段 4：设置页、国际化（i18n）、集成回归与双端跨平台验收

**目标**：补齐设置页与中英双语国际化，完成从模拟 Apple Music 接口到真实本地磁盘打标的端到端集成测试，并固化双端跨平台构建配置与最终静态验收。

**核心交付物**：
1. `internal/ui/i18n/`：接入 MyGo i18n 文案目录（`zh-CN` 与 `en-US`），消除界面中残留的硬编码业务展示文案，实现设置页切换显示语言后即时生效并持久化至 YAML 配置。
2. `internal/ui/settings.go`：实现设置页（界面显示语言、`mediaUserToken` 编辑与有效性检测按钮、程序关于信息展示——读取 `mygo.App.Version()` 并在开发态回退版本号）。
3. `cmd/am-tagger/main.go` & `mygo.json`：完成正式入口装配、窗口尺寸/最小尺寸与明暗主题初始化、平台图标占位与打包配置（打包操作须先获用户批准）。
4. 端到端集成回归测试（`internal/integration_test.go`）：连接本地 `httptest` 模拟 Apple Music 服务 + 真实 `internal/applemusic` + 真实 `internal/media`（含 `taglib` 写入临时目录 `.m4a`）+ `internal/ui` ViewModel，验证从元数据获取到磁盘写入与状态更新的全流程无断层。

**Agent 自动化测试门禁（最终交付标准，必须全部通过）**：
- 覆盖设置页语言切换持久化、订阅令牌校验成功/失败状态更新、以及至少一条完整专辑端到端打标集成测试（验证同目录写入与导出新目录两种模式下生成的音频标签、封面、`.lrc` 歌词与重命名文件完全符合预期）。
- 执行全套标准校验命令全绿：
  ```bash
  CGO_ENABLED=0 go test -v ./...
  go test -race ./...
  CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...
  CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go vet ./...
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
  CGO_ENABLED=0 go tool mygo vet .
  ```
- 跨平台打包（`mygo build`）前须按 [AGENTS.md](AGENTS.md) 权限要求先向用户说明并获取明确批准。

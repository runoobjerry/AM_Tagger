# AM Tagger UI 设计与交互指南

[开发文档索引](README.md) · [系统架构](ARCHITECTURE.md) · [开发与发布](DEVELOPMENT.md) · [开发行为规范](../AGENTS.md)

AM Tagger 主界面骨架已稳定，当前处于细节打磨阶段。本文档只沉淀**设计取舍、演进优先级、不可破坏的 UX 不变量与源码索引**；具体色值、字号、间距、圆角、控件尺寸与过渡时长均以源码为唯一事实源，**禁止抄录到文档中**。

## 1. 设计语言与演进优先级

- **设计来源与自身特色**：视觉语言、组件质感与微交互基于 [Lobe UI](https://ui.lobehub.com/llms.txt) 改进，底层全部由 MyGo 原生组件实现，同时保留 AM Tagger 作为原生桌面音乐打标工具的特色——Apple Music 品牌强调色、高信噪比单页工作区密度、原生明暗双主题自适应与低功耗收敛动效。
- **打磨优先级（源码与原生优先）**：
  1. **现有 `internal/ui/` 风格与 MyGo 原生体验优先**：调整已有界面或新增局部交互时，先阅读 [theme.go](../internal/ui/theme.go)、[controls.go](../internal/ui/controls.go)、[segmented.go](../internal/ui/segmented.go) 与对应视图源码，直接复用既有主题 Token、正交排版预设和基础控件，保持全应用一致性。
  2. **按需参考 Lobe UI 并本地化适配**：仅在引入现有代码尚未覆盖的新组件形态，或需要突破性视觉/交互参考时，查阅 [Lobe UI llms.txt](https://ui.lobehub.com/llms.txt)，再结合 MyGo 能力与桌面端习惯做原生改写，而非机械照搬 Web 样式。
- **禁止散落硬编码**：业务视图不得裸写零散字号、字重、临时色值或独立圆角/高度；若确需扩展视觉层级，应先在 [theme.go](../internal/ui/theme.go) 或 [controls.go](../internal/ui/controls.go) 中收敛为共享预设。

## 2. MyGo 原生实现约束

- **优先复用原生 `*Base` 能力**：自定义视觉外观的交互控件应建立在 MyGo 原生 `*Base`（如 `ButtonBase`、`CheckboxBase`、`SelectBase`、`SegmentedBase`）及原生浮层/弹窗能力之上，确保焦点管理、键盘导航、typeahead 与无障碍语义由 MyGo 统一承接。
- **保留式信号与零高负载动效**：视图函数仅挂载一次，跨 goroutine 更新经 `Window.Update` 提交；过渡动效仅限有限时长或可自动收敛的变换，严禁挂载常驻无限循环动画或高频轮询（加载指示器仅在短时请求期间条件挂载并立即卸载）。
- **国际化、图标与版本**：所有用户可见文案接入 [i18n](../internal/ui/i18n/) 双语资源（`zh-CN` / `en-US`）；图标统一复用内嵌 [lucide](../internal/ui/lucide/lucide.go) SVG 并遵循邻近文字语义色；版本号始终读取 `mygo.App.Version()`，仅空值或 `"0.0.0"` 使用开发回退值。

## 3. 核心 UX 与交互不变量

以下交互契约决定了用户心智与数据安全，细节打磨时不得破坏：

- **克制去噪与单页聚焦**：不引入侧边导航栏、底部引导条或重复开关；高频操作保留在主工作区（顶部操作与快速设置、左侧文件列表、右侧可收起预览），低频细粒度配置收敛至二级弹窗。
- **唯一控制入口**：「内嵌歌词」开关仅保留在「写入字段」弹窗中；LRC 时间戳毫秒精度仅保留在「更多设置」弹窗中（同时作用于右侧歌词预览与实际导出），避免多处开关冲突。
- **预览严格只读与所见即所得**：拉取元数据、调整排序与预览期间绝不修改任何本地媒体文件；右侧预览须实时反映重命名开关/模板、字段勾选状态（未勾选字段视觉弱化）与 LRC 精度变化。
- **槽位配对与列表交互**：本地文件按列表顺序与专辑曲目逐槽位配对；取消勾选某行仅跳过写入并弱化行视觉，**绝不改变后续曲目的配对关系**。除序号列外全部数据列支持点击表头排序，行序可通过拖拽手柄调整。
- **反馈通道分层与安全阻断**：
  - 写入执行期间禁止点击遮罩关闭进度弹窗，关闭窗口应触发取消并等待当前曲目完成；
  - 常规偏好变更静默保存不弹 Toast；订阅令牌校验结果在表单区原地反馈不弹 Toast；元数据获取结果、无错误写入完成与文件读写异常通过 Toast 提示，写入出现错误时通过错误结果弹窗展示明细；
  - 长文本单元格与路径须单行截断并配合 Tooltip 展示完整内容。

## 4. `internal/ui/` 源码地图

修改或打磨对应界面前，直接读取相关源文件了解实际布局与样式参数：

| 文件 / 目录 | 职责 |
| --- | --- |
| [theme.go](../internal/ui/theme.go) | 明暗主题 Token、表面/填充/边框层级、正交排版预设（字级 / 语义色 / 修饰）与区块标题 |
| [controls.go](../internal/ui/controls.go) | 控件尺寸/圆角/过渡常量，及按钮、输入框、复选框、下拉选择、浮层封装 |
| [toast.go](../internal/ui/toast.go) | 堆叠卡片式 Toast 宿主、悬停/聚焦展开与收敛动效封装 |
| [segmented.go](../internal/ui/segmented.go) | 基于 `ui.SegmentedBase` 的分段切换控件 |
| [workspace.go](../internal/ui/workspace.go) | 根视图、标题栏、顶部操作与快速设置卡片、i18n 与主题挂载 |
| [track_list.go](../internal/ui/track_list.go) | 左侧文件列表卡片、导入按钮组、显示列 Popover、表头排序与拖拽调序 |
| [preview_panel.go](../internal/ui/preview_panel.go) | 右侧可收起「写入预览」卡片（目标文件名、元数据/歌词切换与封面预览） |
| [modals.go](../internal/ui/modals.go) | 写入字段、重命名格式、写入二次确认、写入进度与结果弹窗 |
| [settings.go](../internal/ui/settings.go) | 「更多设置」弹窗（常规偏好、订阅令牌验证与保存、关于与版本号胶囊） |
| [state.go](../internal/ui/state.go) | 视图模型状态、响应式信号、槽位配对与异步任务编排 |
| [font_windows.go](../internal/ui/font_windows.go) | Windows 端字体内嵌与字体族设置 |
| [i18n/](../internal/ui/i18n/) · [lucide/](../internal/ui/lucide/) | 中英文文案资源与内嵌 Lucide SVG 图标 |

# 网页控制台：界面重构调研

状态：调研完成，决定见 §6，计划见 web-console.md（2026-12-18）。原型：[mockups/fleet-console-v3.html](mockups/fleet-console-v3.html)。接着 [web-console.md](web-console.md) 的计划。

范围：只改网页控制台，桌面端这次不动。方向是负责人看过简化版原型后选定的：

- **手机墙**是首页。
- **待你处理**做成收件箱式的面板，逐条或成批处理。
- **对话**是发任务的入口，背后是 Automan 助手。

## 1. 现有功能放在哪

| 功能 | 后端 | 新布局里的位置 | 网页能直接用吗 |
|---|---|---|---|
| 手机列表、状态、状态行 | `gateway.Devices()` → `DeviceView` | 手机墙、抽屉 | 能 |
| 实时画面、触控、返回和主屏幕键 | `internal/webmirror`（WebCodecs、一台手机一路流） | 抽屉里的大画面 | 能，挂在 `/ws` 下 |
| 墙上的画面 | 没有截图接口 | 每张卡片定时取一张图 | 新增 `Still`，复用 `Gateway.screenshot`（`pipeline.go:2901`，带遮挡） |
| 电量、温度 | `PhoneVitals(ctx, id)`，按需读取；iPhone 没有温度 | 抽屉 | 能，打开抽屉时再读 |
| 分组、标签 | `Groups/SaveGroup/AddMembers/SetTags`（`gateway/groups.go`） | 墙顶部的分组标签、多选工具条 | 能 |
| 待你处理：审批、请你操作、解锁、设置 | `Needs()` → `NeedView`；`Decide(id, d, note)` | 待你处理面板 | 能；合并规则和逐台规则在 `ui/needs.go:35-80`，要移出界面层 |
| 待你决定的行、待核对的行 | `operator` 的 `SubHeld`、`SubReview`；`AnswerHeld`、`AcceptRow` | 待你处理面板 | 能 |
| 接管、交还、完成、停止、全部停止、解锁 | `TakeOver/HandBack/Stop/StopAll/Unlock`；完成是对交接的 `Decide` | 抽屉、顶栏 | 能 |
| 任务（发任务、运行、行） | `operator.Runner`：`StartJob/ConfirmJob/PauseJob/StopJob/RetryRows/WriteBack…` | 任务页、发任务弹窗 | 运行器能直接用；发任务的组装在 `ui/sendtask.go:250`，要移出 |
| 助手对话、方案卡片 | `Runner.Start` 加助手的工具（`subagent`、`job_propose`、`rpa_propose`） | 对话页 | 运行器能用；对话的组装（`ui/thread.go`、`ui/allphonespanel.go`）要移出 |
| RPA 流程 | `rpa/store`；运行的组装在 `ui/rpa_run.go:531-619` | 侧栏 › 流程 | 列表能用；运行要先移出界面层 |
| 定时 | `schedule.Store`；执行在 `ui/schedules.go:112-330`（`schedHost`） | 侧栏 › 定时 | 桌面应用运行时就执行，窗口隐藏、只在菜单栏也执行；`automan daemon` 不执行。“立即运行”和检查逻辑要从 `ui` 移出 |
| 数据集 | `dataset.Store`，导出 CSV/XLSX，写回 | 侧栏 › 数据集 | 能；没有分页读取 |
| 活动 | `History(ctx, q)`、`ExportHistory` | 侧栏 › 活动 | 能 |

## 2. 界面要照着的真实模型

**手机状态**只有 8 种（`gateway/api.go:52-68`），墙和抽屉照这个画，不另造：

| 状态 | 现有文案 | 墙上 |
|---|---|---|
| `needs_you` | 等你处理 · {title} | 橙色边框，标签“需要批准”或“请你操作” |
| `locked` | 已锁定 · 解锁后继续“{task}” | 橙色边框，标签“已锁定” |
| `needs_setup` | 需要设置 · 新手机 等 | 橙色边框，标签“需要设置” |
| `in_control` | 由你操作 · {agent} 已暂停 | 紫色边框，标签“由你操作” |
| `working` | {agent} · {task} | 不加标注 |
| `idle` | 空闲、屏幕已关闭 | 变灰 |
| `offline`、`connecting` | 离线、正在连接… | 变灰，标签“离线” |

手机没有“出错”状态。出错是任务里某一行的状态（`failed`、`unattended`），放在任务页。

**待你处理**有四类事项（`NeedKind`）：`approval`、`handoff`、`unlock`、`setup`。审批又分工具调用、智能体首次连接、智能体主动请求、问题确认几种（`approval.Kind`）。另外还有任务里的两种行：待你决定（`held`，默认等 30 分钟）、待核对（`review`）。

- 审批 60 秒不答算拒绝。交接（请你操作）15 分钟。解锁、设置不过期。
- 审批的选项有：允许、在此任务中允许、一律允许、拒绝、接管。
- **合并**：只有任务、规则、工具、标题都相同的审批才合并，所以内容不同的评论不会合并。
- **逐台**：付款和 Automan 自己的询问（安装、清除数据、解除屏蔽、凭据、文件、日志），在当前权限模式没有放行时必须逐台回答。
- 网页上不能处理的：智能体首次连接、解除屏蔽、改规则、改默认权限模式（web-console.md §1），面板里显示“在电脑上处理”。

**任务**：任务状态有 `running/paused/interrupted/done/failed/stopped/proposed`；行状态有 `queued/waiting/running/held/review/unattended/done/failed/skipped/stopped/interrupted`。怎么分只有“每台都做”（each）和“按数据分”（rows）两种，`plan` 已删除。助手提出的方案存为 `proposed`，卡片上是启动、编辑、放弃。

**刷新**：`Gateway.Subscribe(ctx)` 只推送哪一类变了（devices/tasks/needs），直接转成 SSE。运行器只有一个无参的 `Notify`；定时、流程、数据集都没有变更通知。

## 3. web-console.md 要更正的地方

- 截图接口复用 `Gateway.screenshot`（已有读屏、截图、`coverHidden`、`coverCodes`），不是 `rawShot`。
- `pilotConfig()` 已经是 `Settings.PilotConfig(models.List)` 的薄包装，`app.go` 已在界面外用它，这一步基本已经完成。
- `rpa_run.go` 只组装运行规格，拆行由运行器做。同样的组装还在 `schedules.go:263` 和 `operator/rpa_task.go:42` 各有一份，而且 `rpa_propose` 不收集 AI 步骤的输出。三处应该合成 `operator` 里的一个函数。
- 草稿里的接口名和代码对不上：`Subscribe` 带 ctx；`Stop/StopAll` 返回 error；`History`、`PhoneVitals`、`AddMembers`、`SetTags` 带 ctx；`Groups` 返回 `[]GroupView`；`FlowRun`、`StartFlow`、`dataset.Page`、`PauseSchedule` 都不存在（`PauseSchedule` 对应 `Store.SetPaused`）。
- `tailnet.Status` 不提供 `Self.UserID`，peer 的用户和标签在解析时被丢掉了，D1 要先补上。
- `away-from-home.md` 在 `docs/`，不在 `docs/notes/`。
- 计划里没有助手对话。新方向把它作为发任务的入口，要补进接口和切片。

## 4. 新布局要新增的东西

1. 墙按“需要你 → 由你操作 → 工作中 → 空闲 → 离线”排序。现在墙按“在线优先，再按名字”排（`gateway.go:1218`）。在网页端排即可，`DeviceStatus` 常量本来就按界面排名的顺序声明。
2. 截图接口和墙的刷新频率（D3）。
3. 运行器的变更通知，至少分出任务和行，供 SSE 推送。
4. 助手对话的接口：开始、追问、停止、列出对话、方案卡片的启动、编辑、放弃。
5. 从界面层移出：待你处理的合并和逐台规则、发任务的规格组装、流程运行的组装、定时的执行。

## 5. 待确认

- 手机浏览器布局：原型里底部四个标签（手机、待你处理、任务、对话），够不够。

## 6. 已定

- **对话（2026-12-18）**：第一版只做“所有手机”的助手对话：发消息、流式回复、方案卡片的启动/编辑/放弃、停止。不做每台手机的对话、附件和引用。网页和桌面端共用运行器里同一批助手对话：默认打开最近一个，能新建、能看历史。组装消息的代码从 `apps/desktop/ui/thread*.go`、`allphonespanel.go` 移到共享包，对话流式输出走 SSE。
- **身份（D1，2026-12-18）**：选 A。Automan 在自己的 tailnet 地址上监听 HTTPS，证书用 `tailscale cert` 取，按连接的来源地址查设备和登录账号。只放行电脑主人账号下的设备；打了 tag 的设备、本机地址和 Funnel 都拒绝。先补 `tailnet` 解析里的 `Self.UserID` 和 peer 的用户、tag。W0 第一件事是验证 Mac App Store 版 Tailscale 下能否直接监听 tailnet 地址、能否调用 `tailscale cert`。
- **前端（D2，2026-12-18）**：选 A。Preact + htm 作为 ES 模块文件放进仓库，`go:embed` 打包，不引入构建步骤和 Node。
- **墙的画面（D3，2026-12-18）**：选 C，格子里放实时视频，复用 `webmirror` 的 WebCodecs 直通（`codec.go`），和桌面端共用一台手机一路流。只给浏览器里看得到的格子开流；iPhone 沿用 `tileStill`，空闲时不开流，格子停在浏览器最后解出的一帧。所有格子的流共用一条 WebSocket。要在 W1 实测：几十路流走 tailnet 的带宽、手机浏览器同时解多路的能力、不支持 HEVC 的浏览器上 iPhone 格子怎么显示。
- **旧页面（D4，2026-12-18）**：控制台取代投屏页和审批页，不留兼容。删掉查看/控制链接令牌、“允许浏览器操作手机”开关、审批页的通行密钥、配对和会话。设置里只留一个“网页控制台”开关（默认关），打开后显示地址。`daemon --mirror` 改为 `--console`，无窗口模式只有手机和待你处理。

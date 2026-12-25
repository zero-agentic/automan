# 网页控制台：实现计划

状态：W0–W5 已实现（2026-12-19），真机验收待做（§9）。原型：[mockups/fleet-console-v3.html](mockups/fleet-console-v3.html)。调研：[web-console-ui.md](web-console-ui.md)。

在浏览器里管理一台电脑上连着的所有手机：看手机墙、处理待你处理、发任务和看任务、跟助手对话，以及流程、定时、数据集、活动。通过 Tailscale 访问，电脑和手机浏览器都能用。它取代现在的网页投屏页和网页审批页。桌面端的界面这次不改，只把网页也要用的逻辑从 `apps/desktop/ui` 移到共享包（§4），桌面端行为不变。

## 0. 已定的决定

| | 决定 | 日期 |
|---|---|---|
| 通行密钥 | 网页端不用。能以电脑主人身份连上控制台的设备，可以做控制台里的所有操作，包括批准 | 12-17 |
| 布局 | 手机墙是首页；待你处理是收件箱式面板；对话是发任务的入口。电脑宽度用左侧栏，窄窗口（<1100）自动收起成图标栏；手机宽度（<720）用底部四个标签：手机、待你处理、任务、对话，其余在 `⋯` 里 | 12-18 |
| 对话 | 第一版只做“所有手机”的助手对话，和桌面端共用同一批对话 | 12-18 |
| D1 身份 | Automan 在自己的 tailnet 地址上监听 HTTPS，按连接的来源地址判断设备和账号 | 12-18 |
| D2 前端 | Preact + htm，ES 模块文件放进仓库，`go:embed`，不需要构建 | 12-18 |
| D3 墙的画面 | 格子里放实时视频，复用 WebCodecs 直通，只给看得到的格子开流 | 12-18 |
| D4 旧页面 | 控制台取代投屏页和审批页，不留兼容 | 12-18 |

## 1. 用户看到的行为

### 页面

和原型 v3 一致。

| 位置 | 内容 |
|---|---|
| 侧栏 | 手机（总数）、待你处理（橙色数字）、任务（运行中的数量）、对话；分组（颜色块、台数、有待你处理时加橙点）；自动化：流程、定时、数据集、活动；底部是电脑名和连接状态 |
| 顶栏 | 当前页标题。手机页还有状态筛选和缩放；右边是发任务、全部停止 |
| 手机墙 | 排序：待你处理 → 已锁定 → 需要设置 → 由你操作 → 工作中 → 空闲 → 正在连接 → 离线，同级按名字。格子标签：需要批准、请你操作、要付款、已锁定、需要设置、由你操作、离线；空闲和离线的格子变灰；有排队时显示“+N 排队”。点一下打开抽屉，双击打开大图，⌘/⇧ 或格子右上角的圆圈多选；选中后出现工具条：发任务、停止、加入分组、加标签 |
| 手机抽屉 | 实时画面，触控，返回、主屏幕、多任务三个键；按状态给出说明和按钮；任务和第几行、排队数、智能体、电量和温度（iPhone 不显示温度）、分组和标签；最近的步骤；底部是接管或交还、停止 |
| 待你处理 | 两栏：左边按“需要批准 / 请你操作 / 任务里待你决定的行 / 在电脑上处理”分组，右边是详情。合并的审批可以勾选其中几台再允许；付款等必须逐台回答的标红；倒计时。键盘：⏎ 允许、⌫ 拒绝、↓↑ 或 j/k 换一条 |
| 任务 | 待启动（助手提出的方案：开始试跑或启动、编辑、放弃）、运行中（分段进度条）、智能体在用的手机、已结束。详情页有每一行的状态，以及重试、写回、导出 CSV、暂停、继续、停止、调整并发、增减手机 |
| 发任务 | 发给（已选的手机或分组）、要做什么（用流程、从模板）、怎么分（每台都做 / 按数据分）、带回结果、更多设置；开始试跑或启动 |
| 对话 | 助手对话，回复逐字出现；方案卡片上开始试跑或启动、编辑、放弃；子任务卡片可以跳到那台手机；可以新建对话、看历史、停止（Esc 也停）。输入框和桌面端“所有手机”的一样，工具栏依次是：发给哪些手机（网页独有）、附件（图片最多 4 张；对话收文件时还有文件，长粘贴变成附件；也能拖进来、粘贴图片）、技能、推理（角上标级别）、权限模式、智能体（新对话且不止一个时）、模型（按服务商分组，可搜索，带能力、上下文和价格）、上下文用量。新对话里模型和推理改的是 Ask Automan 的设置，技能、模式、智能体跟着这条消息走；已有对话里改的是这个对话自己的；不能继续的对话发送时开一个新对话 |
| 流程 | 列表、只读大纲、运行（发给、变量或数据集、试跑） |
| 定时 | 列表、编辑、立即运行、暂停 |
| 数据集 | 只读表格，导出 CSV |
| 活动 | 列表和搜索，导出 |

文案全部进 `locales`，和桌面端共用同一份翻译。

### 权限

| 操作 | 需要 |
|---|---|
| 所有查看 | 这台电脑本身；电脑主人账号下的 tailnet 设备（D1）；打开“局域网设备也能使用”时，局域网里的任何设备 |
| 所有写操作，包括批准、操作手机 | 同上，且这台设备不是智能体正在操作、或 30 秒内操作过的手机（忙碌规则，沿用审批页的做法） |
| 智能体首次连接、手机设置、解除屏蔽、改规则、改默认权限模式 | 只能在电脑上；待你处理里显示“在电脑上处理” |

没有登录页。打开地址就能用；不满足条件时，页面只写原因：不是电脑主人的账号、这台手机正被智能体使用。

### 需要先授权的操作

启动、继续、重试、确认方案这几个操作，有时要你先授权，比如每一行都要装同一个应用（`JobSpec` 的 grant）。运行器在那里会卡住，直到你回答。网页上的这几个接口立即返回“已提交”，授权请求作为一条审批出现在待你处理里，桌面端也能回答。

### 无窗口模式

`automan daemon --console` 只有网关，没有运行器：侧栏只剩手机和待你处理，待你处理里没有任务的行。

## 2. 结构

### 包

| 包 | 内容 |
|---|---|
| `internal/webconsole`（新） | 在 tailnet 地址上监听 HTTPS、按连接查身份、`/api`、`/api/events`（SSE）、`/ws`（视频和触控）、嵌入的前端文件 |
| `internal/webconsole/web`（新） | 前端：`index.html`、`app.js`，每个页面一个模块，`vendor/` 放 Preact、hooks、htm |
| `internal/tailnet` | 补 peer 的用户和 tag、本机的 UserID；新增 `Cert`（调用 `tailscale cert`）和按地址查设备 |
| `internal/webmirror` | 删除。`codec.go`、`input.go` 移到 `webconsole` |
| `internal/webapproval` | 删除。忙碌规则和“待你决定的行”并进 `webconsole` |
| `apps/desktop/cmd/automan/console.go`（新） | 适配层：把网关、运行器、流程、数据集、定时接成 `webconsole.Options`；取代现在的 `webmirror.go` |

### 接口

在 `webconsole` 里定义，方法名和签名照现有代码：

```go
type Fleet interface { // *gateway.Gateway
	Devices() []gateway.DeviceView
	Tasks() []gateway.TaskView
	Needs() []gateway.NeedView
	Decide(needID string, d gateway.Decision, note string) error
	TakeOver(id string) error
	HandBack(id, note string) error
	Stop(id string) error
	StopAll() error
	Unlock(id string) error
	Subscribe(ctx context.Context) <-chan gateway.Event
	Groups() []gateway.GroupView
	AddMembers(ctx context.Context, group string, devices []string) error
	RemoveMembers(ctx context.Context, group string, devices []string) error
	SetTags(ctx context.Context, id string, tags []string) error
	PhoneVitals(ctx context.Context, id string) (gateway.PhoneVitals, error)
	History(ctx context.Context, q gateway.HistoryQuery) ([]gateway.TaskView, error)
	Task(ctx context.Context, id string) (gateway.TaskView, bool, error)
	Stream(ctx context.Context, id string, opt driver.StreamOptions) (driver.Stream, error)
	Touch(id string, a driver.TouchAction, p screen.Point) error
	Key(id string, k driver.Key) error
}

type Jobs interface { // *operator.Runner；无窗口模式为 nil
	Jobs() []operator.Job
	Job(id string) (operator.Job, bool)
	StartJob(cfg operator.Config, spec operator.JobSpec) (string, error)
	ConfirmJob(id string) error
	StopJob(id string) // 也用于放弃一个待启动的方案
	PauseJob(id string) error
	ResumeJob(id string) error
	ContinueJob(id string) error
	RetryRows(id string, rows []int) error
	AddPhones(id string, devices []string) error
	RemovePhone(id, device string) error
	SetConcurrency(id string, n int) error
	AcceptRow(id string, row int, values map[string]operator.Value) error
	AnswerHeld(id string, row int, allow bool) error
	WriteBack(id string, fields []string, replace bool) (dataset.Written, error)
	UndoWriteBack(ds string) error
	Queued(device string) int
	StopAll()
}

type Assistant interface { // *operator.Runner
	Conversations(hasPhone bool) []operator.Status
	Conversation(id string) (operator.Status, bool)
	Open(id string)
	Streaming(id string) (ai.AssistantMessage, bool)
	Start(cfg operator.Config, req operator.Request) (string, error)
	FollowUp(id, text string, quotes []string, x operator.Extra) (runtime.Message, error)
	Steer(id, text string, quotes []string, x operator.Extra) (runtime.Message, error)
	Stop(id string)
}
```

流程（`*store.Store`）、数据集（`*dataset.Store`）、定时（`*schedule.Store` 加移出来的 `schedule.Host`）直接用现有的类型，不另包接口。`Options` 里还有：`Config func() (operator.Config, bool)`（`Settings.PilotConfig`）、`LiveIdle func(id string) bool`、语言和字典、两个变更通知 `JobsChanged`、`Streamed` 的注册函数。

### HTTP

全部是 JSON。每个请求按所在连接的来源地址判断身份，没有会话和令牌。写操作只接受同源请求（检查 `Origin`），并要求 `Content-Type: application/json`。

| 类别 | 接口 |
|---|---|
| 身份和外壳 | `GET /api/me`（设备名、账号、能不能写和原因、有没有运行器）、`GET /api/strings` |
| 手机 | `GET /api/phones`、`GET /api/phones/{id}`（含电量、最近步骤）、`POST /api/phones/{id}/{stop,takeover,handback,unlock}`、`POST /api/phones/{id}/tags`、`POST /api/groups/{id}/members`、`POST /api/stop-all` |
| 待你处理 | `GET /api/needs`（已经按合并和逐台规则分好组，见 §4）、`GET /api/needs/{id}/shot.jpg`、`POST /api/needs/{id}/decide`（决定、备注、选中的手机） |
| 任务 | `GET /api/jobs`、`GET /api/jobs/{id}`、`GET /api/jobs/{id}/rows`、`GET /api/jobs/{id}.csv`、`POST /api/jobs`（发任务）、`POST /api/jobs/{id}/{confirm,discard,pause,resume,continue,stop,retry,concurrency,phones,writeback,undo-writeback}`、`POST /api/jobs/{id}/rows/{row}/{accept,answer}` |
| 对话 | `GET /api/chats`、`GET /api/chats/{id}`（已经组装好的消息和卡片，见 §4；`box` 是这个对话的模型、技能、模式、上下文、收不收文件）、`POST /api/chats`（新对话：文字、手机、上传的图片/文件/粘贴，加上智能体、技能、模式）、`POST /api/chats/{id}/messages`（文字、手机、上传的附件）、`POST /api/chats/{id}/{stop,model,thinking,skills,mode}` |
| 输入框 | `GET /api/composer`（Ask Automan 的模型和推理、可选的模型、开着的技能和内置技能、智能体、跟随的模式、询问规则数、上限）、`POST /api/composer/{model,thinking}`（经桌面端设置改 Ask Automan 的）、`POST /api/uploads?kind=picture\|file\|pasted&name=`（正文就是文件，`application/octet-stream`，返回 id；发出后删掉，控制台关闭时全部删掉） |
| 流程 | `GET /api/flows`、`GET /api/flows/{id}`、`POST /api/flows/{id}/run` |
| 定时 | `GET /api/schedules`、`PUT /api/schedules/{id}`、`POST /api/schedules/{id}/{run,pause}` |
| 数据集 | `GET /api/datasets`、`GET /api/datasets/{id}?offset=&limit=`、`GET /api/datasets/{id}.csv` |
| 活动 | `GET /api/activity?q=&before=`、`GET /api/activity/{id}` |

### 事件（SSE）

`GET /api/events` 只推“哪一类变了”，页面收到后重新拉对应的接口：

| 事件 | 来源 |
|---|---|
| `phones`、`tasks`、`needs` | `Gateway.Subscribe` |
| `jobs` | 运行器的 `Notify`；W3 先核对它是否覆盖任务和行的变化，不覆盖就补 |
| `chats` | 运行器的 `Notify` |
| `stream` | 运行器的 `Streamed`：直接带上正在输出的那条回复全文，最多每 100 ms 一次，只推给打开着这个对话的页面 |
| `schedules` | `schedule.Store.OnChange` |

流程和数据集没有变更通知，页面打开时拉取。

### 视频（`/ws`）

一条 WebSocket 承载这个页面所有看得到的格子和打开的抽屉：

- 页面发 `{"watch": [...]}`：当前可见格子的手机，加上抽屉或大图里那台。滚动和切换分组时重发，停留 300 ms 后才生效，免得快速滚动时反复开关流。
- 服务端每台手机一个编号。文本帧发解码配置（沿用 `codec.go` 的 `DecoderConfig`），二进制帧是“编号 + 一帧数据”。不在 `watch` 里的手机，流就关掉。
- iPhone 沿用桌面端的 `tileStill` 规则：空闲、没在跑任务、你没在操作、也没开“空闲时保持实时”时不开流，格子停在浏览器最后解出的一帧；页面刚打开时还没有画面，就只显示状态。
- 触控和按键只接受抽屉里那台，而且要满足写操作的条件。

## 3. 身份（D1）的做法

- `tailnet` 解析 `tailscale status --json` 时，保留 `Self.UserID`、每个 peer 的 `UserID`、`Tags`，以及 `User` 表里的登录名。
- 取证书：`tailscale cert --cert-file - --key-file - <MagicDNS 名>`，从输出读，只放在内存里（Mac 上 App Store 版的命令行只能写进自己的沙盒）。Tailscale 自己保存证书、快到期时自己续，Automan 每天要一次，失败后每 5 分钟再试；名字变了而新证书没拿到时报“取证书失败”，不拿旧证书顶上。
- 在本机的 tailnet IPv4 和 IPv6 地址上监听 `:7466`。地址是 `https://<MagicDNS 名>:7466`。
- 每个连接接受时，按来源地址查设备。tailscale 状态缓存 30 秒，查不到时立即刷新一次（同一地址最多每 5 秒一次）。
- 放行：设备的 `UserID` 等于本机的 `UserID`，而且没有 tag；本机自己的 tailnet 地址也放行（2026-12-20 起）。拒绝：打了 tag 的设备、查不到的地址，以及落在 Tailscale 以外某个网卡网段里的地址（局域网也用 100.64.0.0/10 时，那里的设备可以冒用 tailnet 地址）。
- 前提不满足时（Tailscale 没运行、tailnet 没开 HTTPS 证书），设置里的开关下面直接写原因，不监听；没开 HTTPS 证书时另给一个按钮，打开 Tailscale 管理后台的 DNS 页面（`tailscale cert` 此时只返回 “does not support getting TLS certs”，不给开启链接）。
- W0 第一件事：在 macOS（独立安装版和 App Store 版）、Windows、Linux 上验证能否在 tailnet 地址上监听、能否调用 `tailscale cert`。哪个平台不行，就回来重新定 D1。
- 已验证（2026-12-18，macOS 独立安装版 Tailscale 1.106.7，系统防火墙关闭）：能在 tailnet IPv4 上监听；`status --json` 有 `Self.UserID`、peer 的 `UserID` 和 `Tags`；iPhone 走 relay 连进来，来源地址就是它的 tailnet 地址；本机连进来，来源地址是本机的 tailnet 地址。2026-12-19 开启 HTTPS 证书后：`tailscale cert --cert-file - --key-file -` 从输出给出 Let's Encrypt 证书链和私钥，第一次签发约 80 秒，之后几秒内返回；控制台在 tailnet IPv4 和 IPv6 上用它监听，本机连进来被拒（`self`），用 IP 当 Host 得 421。

### 从网页投屏留下的做法

W1 的 `/ws` 沿用，原来的代码见 `189d350b:internal/webmirror/`（`codec.go`、`input.go` 和它们的测试在 W0 删掉，W1 用到时取回）：

- 视频不在电脑上重新编解码。`codec.go` 把 Annex B 包转成 WebCodecs 要的 codec 字符串（`hvc1.…`、`avc1.…`）和 `hvcC`/`avcC` 描述；每帧是“标志字节（位 0 关键帧，位 1–2 `driver.Packet.Turn`）+ 8 字节微秒时间戳 + 4 字节长度前缀的 NAL”，不含参数集和分隔符。
- 关键帧：中途加入的从网关拿到上一个关键帧以来的帧；页面解码失败或跟不上时请求关键帧（`RequestKeyFrame`），落后手机 1.5 秒以上时服务端也跳到下一个关键帧。
- 页面先用 `VideoDecoder.isConfigSupported` 检查，不支持 HEVC（iPhone）或没有 WebCodecs 时直接说明。iPhone 的画面带一圈黑边（1170×2532 的屏幕是 1184×2576），按流原样显示。
- 触控：坐标按页面上摆正后的画面 0–1 传，服务端按 `toPicture`/`turnPoint` 换算成流画面的像素。每个连接一条输入队列，不占 WebSocket 读取；排队的 move 合并，down/up 不合并；最多排 32 个，按键最多一次 4 个、之后每秒 4 个；一台手机同一时间只有一个连接能按下手指，连接断开时抬起手指。页面在取消、失去捕获、失焦、隐藏和 pagehide 时也抬起。滚轮当作手指拖动（按 `mirrorwheel.go`），右键是返回。
- 测过：假手机 H.264、iPhone 13 Pro HEVC、Pixel 8 Pro H.264，Chromium。没测过 Safari 和横屏。

## 4. 要从桌面端移出来的代码

桌面端改成调用移出来的函数，界面和行为不变；原来在 `apps/desktop/ui` 下的测试跟着搬过去。

| 内容 | 现在在 | 移到 | 谁用 |
|---|---|---|---|
| 待你处理的合并和逐台规则（`mergeNeeds`、逐台判断） | `ui/needs.go:30-80` | `internal/gateway`：`GroupNeeds([]NeedView, policy.Mode) []NeedGroup` | 桌面端待你处理、网页 `/api/needs` |
| iPhone 格子何时停在最后一帧（`tileStill`） | `ui/phone.go:746` | `internal/gateway`：`TileLive(d DeviceView, t *TaskView, liveIdle bool) bool` | 桌面端墙、网页 `/ws` |
| 发任务的规格组装（`compose.spec`） | `ui/sendtask.go:250-330` | `internal/operator`：`ComposeSpec(Compose) (JobSpec, error)`，`Compose` 是表单的纯数据 | 桌面端发任务、网页 `POST /api/jobs` |
| 流程运行的组装 | `ui/rpa_run.go:531-619`、`ui/schedules.go:263`、`operator/rpa_task.go:42`，三份 | `internal/operator`：`FlowSpec(FlowRun) (JobSpec, error)`，一份；顺带修好 `rpa_propose` 不收集 AI 步骤输出的问题 | 桌面端运行面板、定时、助手、网页 |
| 定时的检查和执行（`schedHost`） | `ui/schedules.go:112-330` | `internal/operator` 里实现 `schedule.Host` | 桌面端、网页的“立即运行” |
| 对话的组装（`buildThread` 等） | `ui/thread.go`、`threadsteps.go`、`threadstream.go` | `internal/convview`（新）：`Build(Input) []Item` | 桌面端对话、网页 `/api/chats/{id}` |

还要修一个桌面端也有的问题：定时对话框保存时丢掉 `Flow` 字段（`ui/schedules.go:790-815`）。

## 5. 切片

每片都同时做好电脑和手机两种布局，做完一片合到 main 一次。

| 片 | 内容 | 验收 |
|---|---|---|
| W0 地基 | 先做三个平台的验证（§3）。`tailnet` 补字段和取证书；`webconsole` 的监听、身份、`Origin` 检查、SSE；前端外壳（侧栏、顶栏、底部标签、空页面）；文案字典；设置里的“网页控制台”开关取代原来的投屏和审批两节；`daemon --mirror` 改为 `--console`；删除 `webapproval`、`webmirror` 的页面和令牌 | 主人的 iPhone 和笔记本能打开；别的账号、打了 tag 的设备、本机都被拒；伪造 `Tailscale-User-Login` 头没用；跨站提交被拒 |
| W1 手机 | 墙（排序、分组、筛选、缩放、多选和工具条）、`/ws` 多路视频、`TileLive` 移出、抽屉（实时画面、触控、按键、接管、交还、停止、解锁、电量）、大图、分组和标签、全部停止、忙碌规则 | 在 demo 假手机和一台真 Android、一台真 iPhone 上走一遍。实测并记下：30 台可见时 tailnet 上的带宽、iPhone Safari 和 Android Chrome 能同时解几路、不支持 HEVC 的浏览器上 iPhone 格子怎么显示。结果不行就回来商量 D3 |
| W2 待你处理 | `GroupNeeds` 移出；面板和全部事项类型（审批、合并、逐台、请你操作、解锁、待你决定的行、待核对的行、在电脑上处理）；倒计时；键盘；截图接口 | 同一条审批在桌面端和网页上，先答的为准，另一边自动消失；合并审批只允许其中两台，剩下那台留着 |
| W3 任务 | 任务列表和详情、所有任务操作、`ComposeSpec` 移出、发任务弹窗、待启动的方案（启动、编辑、放弃）、需要授权的操作改成立即返回、`jobs` 事件 | 从网页发一个按数据分的任务并试跑，再启动；需要授权时待你处理里出现审批；桌面端看到同一个任务 |
| W4 对话 | `convview` 移出；对话接口和 `stream` 事件；方案卡片、子任务卡片；发给谁；新建、历史、停止 | 网页上让助手拟一个方案并启动；桌面端打开同一个对话，内容一致 |
| W5 流程、定时、数据集、活动 | `FlowSpec` 合并、`schedule.Host` 移出、`Flow` 字段的修复；四个页面 | 从网页运行一个带数据集的流程；改一个流程定时的“发给”，桌面端读到一样的值；导出数据集和活动 |

## 6. 测试

- **Go**：
  - 身份：按来源地址判断主人、别的账号、tag、本机、查不到的地址；忽略 `Tailscale-User-Login` 等请求头；`Origin` 检查；忙碌规则。
  - 每个接口用假的 `Fleet`、`Jobs`、`Assistant` 跑一遍。
  - `/ws` 的 `watch` 增减时开关流，触控只给抽屉那台。
  - 移出来的函数带着原来的测试一起搬，桌面端原有测试全部通过。
- **页面**：在 `internal/demo` 的假手机上，用 agent-browser 走每片的主流程，电脑和手机两种宽度都截图，放进 `docs/notes/webconsole/`。
- **真机**：Pixel 和 iPhone，分别用 iPhone Safari 和 Android Chrome，通过 tailnet 打开。

## 7. 风险和接受的代价

- **智能体能在网页上批准自己的操作**（负责人接受）。主人账号下任何其他 tailnet 设备上的程序都能用控制台，包括批准付款，例如笔记本上通过远程 MCP 连进来的 Claude Code，或者一段脚本。`remote-approvals.md` 里“智能体不能自己批准自己”这条对网页端不再成立，文档要照实改写。
- **忙碌规则覆盖不全**：只对 Automan 知道 tailnet 地址的手机有效，也就是打开了“离家使用”的 Android 手机。
- **墙用实时视频**：带宽和手机浏览器解码能力在 W1 实测；一台手机只有一路流，分辨率由先打开的一方决定。
- **本机和局域网不认人**（负责人决定，2026-12-20）：这台电脑上的任何程序，包括 Automan 管着的智能体，都能通过 localhost 使用控制台，批准付款、直接点按手机；设置里不写这条风险。打开“局域网设备也能使用”后，同一网络的任何设备也一样，开关旁写明风险；正被智能体操作的手机只在 Automan 知道它局域网地址时（Wi‑Fi 连接的 Android，adb 序列号就是地址）拦下写操作。
- **前提**：tailnet 访问需要 Tailscale 在运行、tailnet 开启 HTTPS 证书；本机和局域网不需要。
- **未验证**：App Store 版 Tailscale 下能否在 tailnet 地址上监听、能否调用 `tailscale cert`（W0 第一件事）。
- 自带的 Preact 文件要手动跟进版本。

## 8. 文档

- 做完后在本文件补一节“实际实现”，记下和计划不同的地方。
- 删除 `docs/notes/webmirror.md`，有用的内容并入本文件（§2“从网页投屏留下的做法”，W0 已做）；改写 `docs/notes/remote-approvals.md`，去掉通行密钥部分，照实写 §7 的代价；`docs/away-from-home.md` 里“Automan 只读取 Tailscale 的状态”改为还会调用 `tailscale cert`。
- 更新 `docs/DESIGN.md` 的功能表。
- 每次推送都在 CHANGELOG 的 Unreleased 下写说明，中英两份。

## 9. 实际实现

和上面计划不同的地方：

- **语言**：控制台用桌面端当前的显示语言（`i18n.Locale`），不按浏览器的 `Accept-Language`。原因是网关的文字（状态行、步骤、审批标题）由 `internal/gwtext` 按显示语言给出，按浏览器语言会出现一页两种语言。`automan daemon` 没有窗口，显示英文。
- **视频的路径**是 `/api/video`，不是 `/ws`，这样身份检查和其他接口走同一处。帧前加两字节的流编号；页面切换关注的手机用“请求栈”，大图关掉后抽屉仍能操作。
- **忙碌规则**：只查正在被智能体使用（或 30 秒冷却内）的 Android 手机的 tailnet 地址（`gateway.Away`），访问设备的 Tailscale OS 是 android 才查；读不到地址时按忙碌处理，`ErrUnsupported`（不能上 tailnet 的手机）不算。页面每 10 秒和每次手机、任务变化时重新取 `/api/me`。
- **解锁**：抽屉和待你处理只在“开启了从电脑解锁，并且保存的 PIN 没被手机拒绝过，或者锁屏什么都不要（`DeviceView.LockOpen`）”时给解锁按钮（`Options.CanUnlock`），只看 `Features.Unlock` 不够。
- **待你处理的误触**：和桌面端一条规则。卡片刚出现、换了一张，或者手机增减时，右侧半秒内不收点击（`needs.js` 的 `GUARD`）；回车和退格只回答你用 ↑↓ 或点击选中的那张，打开面板时显示的第一张和自动补上来的下一张都不算，选中后按钮上才显示按键提示。焦点在别的按钮或别的卡片上时，回车归那个控件；↑↓ 会把焦点一起移到新选中的卡片。窄屏里点一行会在手指底下换成那张卡，所以点开后也等半秒。
- **需要授权的启动**：`confirm`、`resume`、`retry` 等接口等运行器返回再答复；运行器等授权时，授权请求在待你处理里，网页和桌面都能回答，按钮在此期间显示进行中。没有做成“立即返回已提交”，因为那样启动失败的原因会丢掉。
- **编辑待启动的方案**：`operator.ComposeOf` 把方案还原成发任务表单（`ComposeSpec` 的逆），表单装不下的方案（流程、安装、清数据、粘贴的数据、按列分配）不给“编辑”。
- **立即运行定时**：桌面端在调度器跑起来后通过 `ui.Options.BindRunSchedule` 把“立即运行”交给控制台，和窗口里的按钮走同一个调度器和 host，模板需要授权时同样拒绝。网页能改的只有“发给”和暂停。
- **从桌面端移出的代码**：`gateway.GroupNeeds`、`gateway.TileLive`（多了 needs 参数，交接中的 iPhone 格子保持实时）、`operator.ComposeSpec`/`ComposeOf`、`operator.FlowSpec`（三份合一，顺带修好 rpa_propose 不收集智能体步骤输出）、`operator.ScheduleHost`（operator 因此可以引用 schedule）、`internal/convview`、`operator.Job.Latest`（桌面端的 `latestSubs` 和 operator 内部的同名函数合并）、`operator.AssistantAgent`、`ui.Settings.KeepsLive`。
- **访问方式（2026-12-20 改）**：控制台开着时总在 `127.0.0.1` 和 `::1` 上用明文 HTTP 监听（`http://localhost:7466`，localhost 是安全上下文，WebCodecs 能用）；tailnet 照旧；打开“局域网设备也能使用”（`Settings.WebConsoleLAN`、`daemon --console-lan`）后，再在默认路由那块网卡的私有 IPv4 地址上用自签证书监听（没有默认路由时用所有在线网卡的私有 IPv4，排除回环、点对点和 Tailscale），只接受私有地址来的连接。身份按连接到达的本地地址分三类（`visitor.Via`）；Host 检查也按它：本机只认 localhost、`127.0.0.1`、`::1`，tailnet 只认 MagicDNS 名，局域网只认那个 IP。`Origin` 按请求的协议比较。
- **自签证书**（`lancert.go`）：ECDSA P-256，有效期 397 天，剩 30 天时换新；存在 `~/.automan/webconsole/`（0600），重启后不换，浏览器不用再确认一次；换网络时新证书保留旧地址（最多 16 个）。
- **申请证书不再挡住别的**：`tailscale cert` 放到后台单独跑，期间 Tailscale 一行显示“正在申请证书”，本机和局域网照常可用。`Server.Set(on, lan)` 不等后台退出（原来关掉时在界面线程上等 `tailscale cert`，第一次申请证书时会卡住整个窗口约一分钟）；重新打开时新的一轮等上一轮的监听关掉再开始。`tailnet.runCommand` 加了 `WaitDelay`，命令被取消后最多再等 2 秒。
- **明文和 TLS 分两个 `http.Server`**：同一个 server 先跑明文 `Serve` 再跑 `ServeTLS` 时，TLS 上协商出 h2 却不会说 HTTP/2，浏览器报协议错误。
- **TLS 地址上的明文请求**（手输地址没写 https://）：Host 是本机在这个地址上的名字时 308 跳到 https，否则 421（`upgrade.go`）。
- **关掉一个地址会结束它上面的连接**：每个地址一个 context，连接的 context 跟着它（`ConnContext`），关掉局域网后，已打开页面的事件流和视频随之断开，后续请求按身份拒绝。
- **没做**：桌面侧栏里“有浏览器在看”的标记（原 `webMirrorBadge`）；网页上的发任务没有“用流程”和“从模板”，流程从流程页运行。

### 测试和验收

- Go：`internal/webconsole` 覆盖身份、Host 和 Origin 检查、忙碌规则（含读不到地址）、`/api/video` 的开关流和触控只给关注的手机、待你处理的分组和回答限制、任务和对话接口、改定时的“发给”和暂停，`-race` 通过。移出的函数带着原测试搬走，桌面端测试全部通过。
- 页面：用 demo 假手机加假的运行器、对话、流程、数据集和定时，在 1440 和 390 宽度下走过每一片的主流程。截图没有放进 `docs/notes/webconsole/`。
- 2026-12-20：本机 `http://localhost:7466` 和局域网自签 HTTPS 在 Chrome 里都是安全上下文、有 `VideoDecoder`，假 Pixel 的实时画面在两处都能播；tailnet 上 HTTP/2 正常；用 60 秒的假 `tailscale cert` 在桌面端开关控制台，界面不再卡住（原来点“关”会让主线程停在 `webconsole.(*Server).Set` 的 `<-done` 上）。
- 待做：手机上点过自签证书的警告后能否播放（iPhone Safari、Android Chrome）；真 Android 和真 iPhone 上走一遍；实测 30 台可见时的带宽、iPhone Safari 和 Android Chrome 能同时解几路、不支持 HEVC 的浏览器上 iPhone 格子的显示。


# 改动方案：对话式右侧面板，继续任意旧任务

状态：方案，待确认。界面以 [mockups/chat-panel.html](mockups/chat-panel.html)（方向 A）为准。

## 0. 结论

[agent-harness.md](agent-harness.md) 从 pi 拿来 transcript，理由之一就是"Continue from any ended task"，但现在的代码只做到"每台手机最后一个"。这次把 **transcript 定为"对话"本身**：

- 一个对话 = 一个 transcript 文件 = 一个任务和它之后的每次继续。
- harness 按对话 id 管理任务，不再按手机只记"最后一个"。规则不变：同一台手机同一时间只跑一个任务。
- 每次继续都在「活动」里的**同一行**接着追加步骤，重启后也一样（决定 D1）。
- 右侧面板显示一个对话的完整 thread。「历史」列出这台手机的所有对话，任何一个都能打开、能继续。

## 1. 用户看到的变化（最可能要改的部分）

| 场景 | 现在 | 改后 |
| --- | --- | --- |
| 继续一个已结束的任务 | 只能继续这台手机最后一个；新任务一开始，旧的就再也打不开 | 「历史」里任何一个对话都能继续，只要它的记录还在（「活动」保留期内） |
| 重启 Automan | 每台手机只恢复最新那个没结束的任务，标为「已中断」；更早的就丢了 | 所有没结束的对话都标为「已中断」，都能继续 |
| 发出去但模型还没读的消息 | 只在内存里，重启就没了 | 写进 transcript，重启后还在，标为「未发送」，继续时一起发出 |
| 「活动」里的一行 | 只有「已中断」的行能继续 | 每一行都有「打开对话」，跳到右侧 thread；继续时这一行追加步骤 |
| 手机正在做另一个对话 | — | 输入框显示「手机正在执行「X」」，加「查看」和「停止」；不能同时继续两个 |
| 手机离线 | — | thread 能看，输入框不能用 |
| 别的智能体交来的任务 | 智能体的会话还在时可以继续 | 随时都能继续；你继续的那一段算你的请求（D2） |
| 批量任务的一行 | 不能继续 | 一样，只读，链接到批量任务 |
| 定时任务 | 继续之后算你的任务 | 一样 |
| 「关闭」(Dismiss) | 忘掉这台手机上已结束的任务 | 去掉。thread 一直留在「历史」里；「新对话」开一个空 thread |

不变的：审批永远不在聊天里回答；每次继续的步数、时间、费用限额重新计；「活动」仍然是审计记录。

## 2. 数据模型

### 对话

对话的 id 就是 transcript header 的 `id`（`s_…`）。header 不变，`Info.Tasks` 已经是每段运行的 gateway 任务 id（header 的 `task` 加上每条 `task` entry）。

`Status.ID` 改成 transcript id，不再每次 `newID()`。智能体通过 `phone_task_*` 拿到的就是这个 id；没有 transcript 的地方（手机端 core）继续用 `newID()`。

### transcript 第 2 版

新增两种 entry，对应 pi-durable 的 inbox：先写盘，界面再显示。

```jsonc
{"type":"queued","id":"m7","at":"…","text":"只要工作日","quotes":[],"from":""}   // 发出，或修改（同 id，以最后一条为准）
{"type":"unqueued","at":"…","ids":["m7"]}                                         // 撤回
```

模型读到这条消息时，照常写一条同 id 的 `message`（kind `said`）。`transcript.Load` 把"有 queued、没撤回、也没读到"的消息还原成 `Loaded.Pending`。`Info` 加上 `Pending` 数量和 `End`，「历史」列表直接用。

`Version` 改成 2，读到 v1 文件就跳过。Automan 还没发布过，不做迁移。

### 启动时

`restore()` 不再"每台手机只看最新一个"。所有没有 `end` 的 transcript（个人任务、定时任务）都补一条 `end: interrupted`，并对最后一个任务 id 调用 `MarkInterrupted`。这样启动后没有"握在手里没结束"的任务，`abandon` / `endInterrupted` 这条路径也一起删掉。智能体的任务和批量任务的行照旧不恢复。

## 3. 接口

### harness（`internal/harness`）

```go
// 列表行，来自 transcript.Info，"历史" 用
type Conversation struct {
    ID, Device, Title, By, Job string
    Started, Last              time.Time
    End                        End
    Tasks                      []string
    Steps, Pending             int
    Cost                       float64
    Continuable                bool   // 有 gateway 任务，不是批量任务的行，智能体会话还在（D3）
}

func (r *Runner) Conversations(device string) []Conversation      // 新的在前
func (r *Runner) ConversationOf(taskID string) (string, bool)     // 「活动」行 → 对话
func (r *Runner) Thread(id string) (Status, bool)                 // 在内存里的，或从文件读出来的
func (r *Runner) Active(device string) (Status, bool)             // 这台手机正在跑的
func (r *Runner) ContinueQuoting(id, text string, quotes []string) error
func (r *Runner) Steer(id, text string) (Message, error)          // Edit / Withdraw 同样改成按 id
func (r *Runner) Stop(device string)                              // 不变
// 删掉：Status(device)、Continue(device)、Dismiss(device)
```

内部结构：`runs map[string]*run` 改成按对话 id；新增 `active map[device]string`。已结束的任务在内存里最多留 8 个（带 agent snapshot），超出就丢掉，下次从文件读。继续时两条路都保留，现在也都有、都测过：在内存里就从 `agent.Snapshot()` 接着跑；不在就走现在 `restored` 那条路，从 transcript 读。手机端 core 没有 transcript 目录，所以只有第一条路，行为和现在一样。

对话索引在启动时扫一遍 transcript 建立（`restore` 本来就要扫），之后建立或结束 transcript 时更新，不再每次去扫目录。

### gateway（`internal/gateway`）

- 采用 D1-B 时删掉 `AgentInfo.Continue`、`reopenLocked`、`task.continued`，以及 `internal/mcp/server.go:295` 的 `continues`。现在只有 harness 用这条路，而且它只认内存里的 `g.ended`（最多 50 个，重启就丢）。删掉以后，每段运行都是新任务，和重启后的继续走同一条路（`operator.go:56`）。
- `api.go` 只加不改：`TasksByID(ctx, ids []string) ([]TaskView, error)`，从运行中、刚结束和历史里取，带 steps。thread 靠它显示旧对话每一段的步骤。

### UI（`ui/`）

- `ui/run.go` 的 `Pilot` 接口跟着 harness 改成按对话 id。
- 新增 `ui/thread.go`：一个纯函数 `threadOf(st harness.Status, tasks []gateway.TaskView, needs []gateway.NeedView) []item`，参考 golder `appsession` 的 Item 模型。种类有 user / steps（一段运行一组）/ reply / notice / memory / answered / pending。id 稳定（任务 id 加步骤序号），所以展开、收起的状态在刷新后还在。用表格测试，不需要 UI。
- 每种步骤一个渲染函数（参考 pi 的 `renderCall`/`renderResult`），放在 `ui/threadsteps.go`，文字仍由 `internal/gwtext` 给。
- 现在的全局 `askState` 改成按对话 id 存的草稿（正在写的、引用、继续用的文字）。
- 刷新方式不变：gateway `Subscribe` 加 harness `Notify` 触发重画。thread 的 item 按 `(对话 id, Status.Version, 任务版本)` 缓存；旧对话的 `TasksByID` 在后台读一次，不在每帧读。MyGo 是 immediate mode，不需要 golder 那种带序号的事件流。
- 新增：「历史」列表、「活动」行上的「打开对话」、方向 A 的整套面板。

## 4. 参考 pi / golder：用什么，不用什么

| 来源 | 用 | 落在哪里 |
| --- | --- | --- |
| pi `SessionManager.list/open/continueRecent` | 用 | `Conversations` / `Thread` / `ContinueQuoting(id)` |
| pi-durable：先写盘再显示，inbox 文档 | 用 | `queued` / `unqueued` entry |
| pi `AgentSessionRuntime` 切换会话 = 拆掉重建 | 用 | 不在内存的对话从 transcript 重建，不做原地修补 |
| pi 一个核心多个前端（RPC/SDK/TUI） | 用 | 窗口、MCP `phone_task_*`、`automanctl`、Android 控制 socket、iOS 都用同一套按 id 的接口 |
| pi `ToolDefinition` 旁边的 `renderCall`/`renderResult` | 用 | 每种步骤一个渲染函数 |
| golder `appsession` 的 Item 模型 | 用 | `threadOf` 纯函数 |
| golder 带序号的事件和 SessionHub | 不用 | immediate mode 每帧读快照，已经够了 |
| golder 每次追加都重写整个文件；每个前端自己接 steering；几千行的大文件 | 不用 | transcript 继续只追加；steering 只在 harness 里实现一次；一个概念一个文件 |
| pi 的树、分支、fork | 不用 | agent-harness.md 的「Not doing」里已经写了 |
| pi compaction | 这次不做 | 见风险 1 |
| pi extensions | 不用 | 理由同 agent-harness.md |

## 5. 已确认的决定（2026-12-04）

- **D1 同一行，内容追加。** 继续时 gateway 从历史数据库重新打开同一个任务，步骤接在后面；不只限于内存里最近 50 个，重启后也一样。上文里"新的一行"的写法作废。
- **D2 别的智能体交来的任务也是你的。** 区别只在三处：以谁的身份运行（智能体的名字、它被允许的 App 范围、「新智能体」审批），结果交给谁（智能体在等 `phone_task_*` 的结果），以及谁能插话（智能体也能 steer）。改后你可以继续任何对话，包括智能体会话已经不在的：你继续的那一段算你的请求，不再要求「新智能体」审批；但还是同一行，保留智能体的名字（针对它的规则照旧生效）和对话的范围（App、只读）。智能体连着的时候，它也照常能 steer 和继续。批量任务的行仍然只读，因为它的授权和密钥会过期。
- **D3 「历史」只列当前手机的对话。**
- **D4 一次做完。** 在 `feat/chat-thread` 分支上做。

## 6. 提交顺序

按 handoff.md 的做法：先把现在的行为钉住，再动代码。

1. `test(harness)`：钉住现在的继续、恢复、steer 行为，request goldens 不变。
2. `feat(transcript)`：第 2 版，加 `queued`/`unqueued`，`Loaded.Pending`，`Info.Pending/End`，不读 v1。
3. `refactor(harness)`：runs 按对话 id，加 `active`、索引、`Conversations`/`Thread`/`ConversationOf`，删 `Dismiss`、`abandon`。
4. `feat(harness)`：steer 写 `queued`；启动时所有没结束的都标中断；在内存里最多留 8 个。
5. `refactor(gateway)`：（D1-B）删 `reopenLocked`、`AgentInfo.Continue`，以及 mcp 的 `continues`；`api.go` 加 `TasksByID`。
6. `refactor`：调用方改成按 id，包括 standalone（`core.go:339/379/412/441/540`、`schedules.go:184/220/310`、`control.go:276`）、mcp 的 `phone_task_*`、`automanctl`、jobs 的就绪检查。
7. `feat(ui)`：`threadOf` 和测试、按步骤渲染、按对话存草稿。
8. `feat(ui)`：方向 A 面板分几次提交：thread、底部待处理卡片、输入框、「历史」、「活动」里的「打开对话」、定时入口。每次都带 en/zh-Hans/ja 三种语言。
9. `docs`：agent-harness.md（transcript v2、Runner）、client.md、CHANGELOG 两种语言。

最多两个 subagent，各在自己的 worktree：一个做 1–6（core），一个在 6 之后做 7–8（UI）。最后再派一个没写过代码的 subagent 审一遍。

## 7. 会受影响的测试

- `TestInterruptedTaskContinuesAfterARestart`：现在断言会出新的任务 id、一共 2 个任务；D1-B 下这个断言保留，并扩展到任何对话。
- `TestRestoreChoosesTheLastTaskOfEachPhone`：换成"所有没结束的都标中断"。
- `TestLoopContinueAndDismiss`：Dismiss 没了，改写。
- `TestActivityInterrupted`、`ui` 里 `ask_test` 的假 Pilot：跟着新接口改。
- gateway 里测 continue 的部分：D1-B 下删掉。`reopenLocked` 本来就没有直接的测试。

## 8. 风险

1. **继续很多次以后上下文会变长**：每次继续的限额重新计，费用会涨。agent 已经会清掉旧的工具结果（`clear` entry），先不做 compaction。真的不够时再按 pi 的 `CompactionEntry` 做。
2. **几天后再继续，屏幕已经不一样了**：`continueMessage` 会重新连接、读当前屏幕，模型看到的是现在的屏幕。
3. **模型、密钥或 agent 定义变了**：继续用 header 里记的模型。没有密钥就是 NoKey；定义被删了，对话就只读，并说明原因（`restore` 里已经有这个判断）。
4. **启动时扫 transcript 目录**：文件很多时会慢。索引只在启动时扫一次；做完以后在 1000 个文件上量一下。
5. **一次改动横跨三个会话负责的代码**：见 D4 后面的说明。

## 附：顺手发现的问题（不在这次范围）

- `ui/schedules.go` 的 `runText` 没有处理 `no_key`，会显示成"忙"（:284）。`SkipNoKey` 只在 `internal/standalone/schedules.go:209` 产生，桌面端会不会遇到还没确认。
- 智能体任务的 transcript 写了，但从不恢复；同一台手机上更新的智能体任务或批量任务 transcript 会挡住更早的、被中断的个人任务（`resume.go:81`）。这次的改动会顺带修掉。
- `Loaded.Unsent`、`Loaded.Lost` 没人用。第 2 步会处理：用上或者删掉。

# RPA：目标设计

RPA（`internal/rpa`）的目标设计。凡是规则，都以本文档为唯一权威表述。每个决定的来历和理由记在 [decisions.md](decisions.md)，改动决定时，同一个提交里要把结论同步到本文档。每条规则由哪个切片实现，见 [slices.md](slices.md)；代码以本文档为准。本文档取代 `docs/notes/deterministic-workflows.md`（S0 中删除）。

标记约定：除非标了 **待决定**，本文档里的内容都已确定。**待决定** 的写法是：先说问题和例子，再列选项；块里的内容都不算定论（第 17 节汇总所有待决定项）。**（沿用）** 表示当前实现里已有、v2 不改的行为，不需要新决定。

目录：1 目标与原则 · 2 概念与命名 · 3 总体架构 · 4 数据模型 · 5 指令目录 · 6 phone_batch 的 app 步骤 · 7 校验 · 8 编辑模型 · 9 执行引擎 · 10 运行时集成 · 11 AI 生成与助手工具 · 12 MCP 接口 · 13 桌面端 · 14 改名清单 · 15 测试 · 16 不做的事 · 17 待决定汇总

---

## 1. 目标与原则

RPA 把一段需要反复执行的手机操作固定成**流程**。流程按顺序执行，每一步完成后都要检查，全程受网关保护；无论成功还是失败，最后都会执行收尾。流程大多由 AI 生成（从一段描述，或从一次手机对话），用户在编辑器里审阅、微调每一个操作，然后在一台或多台手机上运行。

原则：

1. **用网关强制执行，而不是靠提示词劝导**（沿用，[DESIGN.md](../DESIGN.md)）。保护规则写进网关的策略层，不写进提示词。
2. **确定性优先**。能用固定操作完成的，不交给 AI；AI 步骤只在界面不确定时使用，并且受步数和保护规则约束。
3. **执行和评估分离**（沿用）。执行步骤的 agent 无权宣布「做完了」。完成与否由完成标志判断：L1 规则检查，或 L2 独立的只读视觉校验。
4. **只收紧、不放宽**（沿用）。流程和步骤上的保护规则只能比全局规则更严。
5. **必收尾**（沿用）。只要主流程开始过，收尾就一定执行。只有两种情况例外：「全部停止」和手机离线。
6. **AI 写，人审**。编辑器的设计目标是让人看清并掌控每一个操作，而不是让人从零开始写。
7. **不做向后兼容**。功能还没发布过，改名、改结构都直接改，不写迁移代码。

## 2. 概念与命名

| 概念 | 代码 | 中文界面 | 英文界面 | 说明 |
|---|---|---|---|---|
| 功能名 | `rpa` | RPA | RPA | 侧边栏、页面标题都用这个名字 |
| 一个 RPA 定义 | `spec.Flow` | 流程 | Flow | 存成一个 YAML 文件 |
| 步骤 | `spec.Step` | 步骤 | Step | 有四种：AI 操作、操作组、动作、交给我 |
| 操作组 | `spec.KindBatch` | 操作组 | Action group | 一组确定性操作，一次 `phone_batch` 调用执行完 |
| 操作 | `spec.Op` | 操作 | Action | 操作组里的一条 |
| 检查 | `spec.Check` | 完成标志 / 检查 | Check | 写在步骤上叫完成标志，写在开始前叫检查 |
| 保护 | `spec.Guard` | 保护 | Guard | 应用白名单、不许点、点前先问我、不点没有文字的位置 |
| 开始前 | `spec.Preflight` | 开始前检查 | Before start | 每台手机开始前确认状态干净 |
| 收尾 | `Flow.Teardown` | 收尾 | Cleanup | 无论成功失败都会执行 |
| 运行 | `engine.Run` | 运行 | Run | 一台手机上跑一行数据的一次执行 |
| 试跑 | `JobSpec.Trial` | 试跑 | Trial | 先用一台手机跑一行 |

命名规则：

- `workflow` 这个词整体留给以后的编排功能。RPA 的代码、接口、存储、文档、界面文案里都不再出现它。GitHub Actions 的 `.github/workflows/` 不受影响。
- 类型名用上表的叫法，不用 `Spec` 这种太泛的词，也不造同义词。
- 英文界面同样叫「RPA」，中英文统一。取舍：英文语境下 RPA 偏企业用语，接受这一点（D7）。

## 3. 总体架构

### 3.1 分层

借鉴 pi（`~/workspace/github/pi`）的做法：
- 包按依赖方向分层，用测试保证底层不依赖上层；
- 核心逻辑不带界面，界面只依赖核心；
- 功能通过扩展接口接入；
- 一个文件只放一个概念。

```
internal/rpa/                 纯逻辑：不依赖 gateway、operator、harness、UI
├── spec/     L0  数据结构、指令目录、YAML        → internal/policy
├── lint/     L1  校验，输出带错误码的诊断        → spec, internal/screen
├── edit/     L1  编辑模型：大纲、落点、编辑操作、撤销 → spec
├── store/    L1  流程文件的读写                  → spec
├── engine/   L2  执行状态机、Runtime 接口、检查  → spec, lint, internal/screen
└── ext/      L3  给助手用的工具（扩展工厂）       → spec, lint, edit, store, harness/extensions

集成层
├── internal/operator/rpa_*.go   实现 Runtime、批量任务、定时、AI 生成、对话内约束
└── internal/gateway/            phone_batch 的 app 步骤（gateway 不 import rpa）

界面层
├── internal/mcp/rpa.go          phone_rpa_list / phone_rpa_run
└── apps/desktop/ui/rpa_*.go     列表、新建、编辑器、运行面板、对话卡片
```

依赖规则（由 `internal/rpa/imports_test.go` 保证，写法照 `harness/imports_test.go`）：

| 包 | 可以 import |
|---|---|
| `rpa/spec` | 标准库、`internal/policy`、`go.yaml.in/yaml/v3` |
| `rpa/lint` | `spec`、`internal/screen` |
| `rpa/edit` | `spec` |
| `rpa/store` | `spec`（保存时不校验，D16） |
| `rpa/engine` | `spec`、`lint`、`internal/screen`（屏幕模型，以及文字和开关的匹配，D13）、`internal/policy` |
| `rpa/ext` | `spec`、`lint`、`edit`、`store`、`engine`、`internal/policy`、`internal/screen`、`harness/extensions`、`harness/agent`、`harness/ai`（D13） |

`internal/gateway` 不能 import `internal/rpa/...`，这条也在 `imports_test.go` 里检查。

### 3.2 各层职责

- **spec**：数据结构、YAML 读写、深拷贝、保护规则的「最严合并」、指令目录（第 5 节）。不包含任何执行逻辑。
- **lint**：静态校验。只看流程本身，加上调用方传入的数据集列名和全局规则摘要，不访问手机。
- **edit**：编辑器和助手工具共用的编辑操作，全是纯函数，不碰 UI。
- **store**：`~/.automan/rpa/<id>.yaml` 的列出、读取、保存、删除，以及 id 的生成。
- **engine**：开始前检查 → 步骤 → 收尾的状态机，以及错误分类、重试、弹窗处理、L1 检查。它通过 `engine.Runtime` 接口调用外部，不知道 MCP 和 gateway 的存在。
- **ext**：给助手注册工具的扩展工厂 `ext.New(deps)`，依赖通过 `ext.Deps` 接口传入。仿照 pi 的 `createToolSearchExtension()`。
- **operator**：实现 `engine.Runtime`（MCP 客户端、受限的 operator 子运行、交给人、视觉校验）；批量任务和定时任务里的 RPA；按描述或对话生成流程；单机对话里的「对话内约束」（第 10.4 节）。
- **gateway**：只新增 `phone_batch` 的 `app` 步骤，阶段保护（`stage.go`，沿用）保持通用，不感知 RPA。
- **界面**：MCP 工具和桌面端只调用上面这些包，自己不实现业务规则。

### 3.3 代码风格（沿用 pi 的 Chord v2 规则，按 Go 改写）

- 一个文件一个概念，文件名就是概念名，第一行注释说明这个文件做什么。按概念拆文件，不按大小拆。
- 每个导出的符号都有一行注释，说明它做什么或保证什么。行内注释只解释不明显的「为什么」。
- 状态和结果用带标签的类型：`Kind`、`Status` 都定义成常量，用 `switch` 处理，不用布尔参数切换行为。
- 只导出下一层真正需要的东西。
- 每个源文件配一个测试文件，按机制组织测试用例。

## 4. 数据模型（`rpa/spec`）

### 4.1 Flow

```go
// Flow is one RPA definition, stored as ~/.automan/rpa/<id>.yaml and
// snapshotted onto jobs when they start.
type Flow struct {
	Version       int          `yaml:"version"`                  // 1
	ID            string       `yaml:"id,omitempty"`
	Name          string       `yaml:"name"`
	Platform      string       `yaml:"platform,omitempty"`       // "" | "ios" | "android"
	Transport     string       `yaml:"transport,omitempty"`      // "" | "usb_only"
	Model         string       `yaml:"model,omitempty"`          // AI 步骤的模型，优先级：Flow > Settings > 主模型
	VerifierModel string       `yaml:"verifier_model,omitempty"` // L2 视觉校验用的模型
	Guards        Guard        `yaml:"guards,omitempty"`         // 对所有步骤生效
	Popups        []Popup      `yaml:"popups,omitempty"`
	Preflight     *Preflight   `yaml:"preflight,omitempty"`
	Steps         []Step       `yaml:"steps"`
	Teardown      []Step       `yaml:"teardown,omitempty"`
}
```

`Guard`、`Popup`、`Preflight` 沿用现在的字段（`internal/workflow/spec.go`），只改类型名：`StageGuard` → `Guard`，`PopupRule` → `Popup`，`PreflightSpec` → `Preflight`。`Guard.Merge` 的「最严合并」语义沿用：应用取交集；交集为空时，用一个不可能匹配的值占位；不许点、先问我取并集；不点没有文字的位置取「或」。

变量不需要声明：流程里任意文字写 `{{名字}}`，就是一个变量（`spec/vars.go`）。
- `Flow.VarUses()` 给出每个变量和引用它的行；`Flow.RenameVar` 把全部引用一起改名。
- `Flow.Vars(stepCols)` 是运行时要给值的变量：去掉那些只出现在绑定了数据集、且数据集有同名列的步骤里的变量。
- 运行时，每个变量的值来自任务数据集的一列，默认是同名列，或者是一个对每一行都一样的固定值（`JobSpec.Vars`）。缺值的变量在开始前报错。

### 4.2 Step

```go
type Kind string

const (
	KindAgent   Kind = "agent"   // AI 操作：受限的 operator 子运行
	KindBatch   Kind = "batch"   // 操作组：一次 phone_batch，不调用 AI
	KindAction  Kind = "action"  // 动作：调用一个网关工具，目前只用于 phone_device
	KindHandoff Kind = "handoff" // 交给我
)

type Step struct {
	ID        string   `yaml:"id"`
	Title     string   `yaml:"title,omitempty"`
	Kind      Kind     `yaml:"kind"`
	Sensitive bool     `yaml:"sensitive,omitempty"`
	Dataset   string   `yaml:"dataset,omitempty"`  // 这一步的 {{column}} 从这个数据集取值
	Guards    Guard    `yaml:"guards,omitempty"`
	Agent     *Agent   `yaml:"agent,omitempty"`    // goal, outputs
	Ops       []Op     `yaml:"batch,omitempty"`    // 操作组
	Action    *Action  `yaml:"action,omitempty"`   // tool, args
	Handoff   *Handoff `yaml:"handoff,omitempty"`  // message
	MaxSteps  int           `yaml:"max_steps,omitempty"`
	Timeout   time.Duration `yaml:"timeout,omitempty"`
	Precheck  []Check  `yaml:"precheck,omitempty"`
	Verify    []Check  `yaml:"verify,omitempty"`
	Retries   int      `yaml:"retries,omitempty"`
	OnMismatch string  `yaml:"on_batch_mismatch,omitempty"` // agent_fallback | fail | handoff
	OnFailure  string  `yaml:"on_failure,omitempty"`        // teardown | handoff | continue
}
```

YAML 里操作组的键名保持 `batch`，因为它直接对应 `phone_batch`。Go 字段名叫 `Ops`。

`KindAction` 只保留给 `phone_device`（切换屏幕、深色模式、模拟定位）。卸载、清除数据、关闭应用一律放进操作组里的 `app` 操作（D4）。

### 4.3 Op

`Op` 和 `phone_batch` 的一个步骤一一对应，YAML 键名和 `phone_batch` 的入参一致：

```go
type Op struct {
	Tool       string   `yaml:"tool"`                  // launch | app | tap | swipe | pinch | type | key | wait_for
	App        string   `yaml:"app,omitempty"`         // launch, app
	Action     string   `yaml:"action,omitempty"`      // app: stop | clear | uninstall（S1 新增）
	Language   string   `yaml:"language,omitempty"`    // launch（S1 新增）
	Find       string   `yaml:"find,omitempty"`        // tap, swipe, pinch, type
	Role       string   `yaml:"role,omitempty"`        // 和 find 一起用
	LongPress  bool     `yaml:"long_press,omitempty"`  // tap（S1 新增）
	Scale      float64  `yaml:"scale,omitempty"`       // pinch（S1 新增）
	Text       string   `yaml:"text,omitempty"`        // type 的内容；wait_for 的文字
	Any        []string `yaml:"any,omitempty"`         // wait_for
	Gone       bool     `yaml:"gone,omitempty"`        // wait_for
	TimeoutMS  int      `yaml:"timeout_ms,omitempty"`  // wait_for
	Append     bool     `yaml:"append,omitempty"`      // type：保留原有文字再追加，默认替换（D14）
	Submit     bool     `yaml:"submit,omitempty"`      // type
	Direction  string   `yaml:"direction,omitempty"`   // swipe
	Until      string   `yaml:"until,omitempty"`       // swipe
	MaxSwipes  int      `yaml:"max_swipes,omitempty"`  // swipe
	Key        string   `yaml:"key,omitempty"`         // key
	IfShown    string   `yaml:"if_shown,omitempty"`    // 执行条件，最多设一个
	IfNotShown string   `yaml:"if_not_shown,omitempty"`
	IfOn       string   `yaml:"if_on,omitempty"`
	IfOff      string   `yaml:"if_off,omitempty"`
	Intent     string   `yaml:"intent,omitempty"`
}
```

`ToMap()` 把 `Op` 转成 `phone_batch` 的步骤参数，零值字段省略。`{{var}}` 在执行前替换（沿用）。

### 4.4 Check

沿用 `CheckKind` 的 9 种：`app_foreground`、`app_installed`、`app_not_installed`、`text_shown`、`text_not_shown`、`switch_on`、`switch_off`、`transport_usb` 这 8 种属于 L1；`visual_assert` 属于 L2。字段 `app`、`text`、`any`、`role`、`prompt`、`timeout`、`capture` 也沿用。

### 4.5 存储

- 路径：`~/.automan/rpa/<id>.yaml`，由 `internal/home` 的 `Home.RPA()` 返回。
- id 从名称生成 slug（沿用 `store.go` 的规则）。
- 批量任务开始时，把 `Flow` 完整复制一份存进 `JobSpec.Flow` 作为不可变的执行快照（沿用 W1）。

## 5. 指令目录（`rpa/spec/catalog.go`）

指令目录是以下五处的唯一来源：编辑器的指令库、lint 的必填检查、AI 生成用的说明（第 11.2 节）、`phone_rpa_run` 的文档，以及编辑器每一行的显示文字。

```go
type Command struct {
	ID       string   // "tap", "hold", "app_stop", ...
	Group    Group    // GroupStep | GroupApp | GroupGesture | GroupInput | GroupWait | GroupCheck
	Op       Op       // 新建时的默认值，比如 hold = {Tool: "tap", LongPress: true}
	Required []string // 必填字段
	Match    func(Op) bool // 从一个 Op 认出它属于哪条指令
}
```

| 分组 | 指令 | Op | 必填 | 可选 |
|---|---|---|---|---|
| 步骤 | AI 操作 | 新建 `KindAgent` 步骤 | goal | 数据集、带回结果、最多步数 |
| 步骤 | 交给我 | 新建 `KindHandoff` 步骤 | message | — |
| 应用 | 打开应用 | `launch` | app | language |
| 应用 | 关闭应用 | `app` + `action: stop` | app | — |
| 应用 | 清除应用数据 | `app` + `action: clear` | app | — |
| 应用 | 卸载应用 | `app` + `action: uninstall` | app | — |
| 点击与手势 | 点击 | `tap` | find | role |
| 点击与手势 | 长按 | `tap` + `long_press` | find | role |
| 点击与手势 | 滑动 | `swipe` | direction | find（只在这个元素内滑动） |
| 点击与手势 | 滑动到出现 | `swipe` + `until` | direction、until | max_swipes（默认 10） |
| 点击与手势 | 双指缩放 | `pinch` | find、scale | 界面里「放大」对应 2，「缩小」对应 0.5 |
| 输入 | 输入文字 | `type` | text | find（不填就输入到光标所在的输入框）、append、submit |
| 输入 | 按键 | `key` | key | — |
| 等待 | 等待出现 | `wait_for` | text 或 any | timeout_ms |
| 等待 | 等待消失 | `wait_for` + `gone` | text | timeout_ms |
| 检查 | 出现文字 / 不出现文字 / 当前应用是 / 开关已打开 / 开关已关闭 / AI 看图确认 | `Check` | 按种类 | — |

- 所有操作都可以设一个执行条件：`if_shown`、`if_not_shown`、`if_on`、`if_off`。条件不满足就跳过这条操作，不算失败（沿用 gateway 的 `stepGate`）。
- `role` 的可选值来自 `gateway.RoleNames()`；`key` 的可选值来自 `gateway.KeyNames()`。spec 包不 import gateway：这两组值在 `catalog.go` 里写一份，再由 `internal/mcp` 的测试核对两边一致。
- 第三方有、这次不做的指令：固定等待几秒、循环、if/else 分支块、读取屏幕文字存成变量、截图存档、打开链接、剪贴板、拖动。原因是网关不支持，或者需要先设计数据流（第 16 节）。

## 6. `phone_batch` 的 app 步骤（`internal/gateway`）

### 6.1 接口

```json
{"tool": "app", "action": "stop" | "clear" | "uninstall", "app": "<名称或 id>"}
```

- 工具名同时接受 `app` 和 `phone_app`，跟 `launch` / `phone_launch` 的写法一致。
- 不支持 `install`（D5）：安装要从电脑上的手机文件夹里选安装包，流程在多台手机上跑时，文件路径很难保证一致。
- 可以带执行条件 `if_*`；不能带 `find`、`role`、`until`、`any`、`gone`、`area`、`timeout_ms`，`check` 里遇到会报 `invalid_argument`。

### 6.2 行为

- 和单独调用 `phone_app` 完全一致（沿用 `appchange.go`）：
  - 卸载、清除数据要先问人；清除数据每次都问；卸载可以「本次任务内允许」；
  - 只读模式下拒绝；
  - Automan 自己的应用、系统应用、金融应用、密码管理器、被屏蔽的应用一律拒绝；
  - iPhone 不能原地清除数据，改为「卸载后重新安装」，合成一步、只问一次。
  - batch 的 `app` 步骤在 iPhone 上不能清除数据（重新安装要安装包，D5），网关返回 `invalid_argument`；lint 在 `Flow.Platform == "ios"` 时报 `op_bad_value`。
- 需要人批准时，返回 `approval_pending`，后续沿用 batch 现有的续跑方式：带上这一步的 `approval_id`，从这一步开始重新调用 batch。
- 这一步和其他步骤一样记入历史，也一样受「全部停止」控制。

### 6.3 实现

- `Session.App` 拆成两层：
  - 外层负责拿手机的占用锁（`acquire` / `done`）和调用时限；
  - 内层 `g.appAct(ctx, l, c Call, req AppRequest) *Result` 从 `gate` 开始执行，直到 `finish` 之前。
- `phone_app` 和 batch 共用这个内层。
- `Action` 结构新增 `AppAction string`，batch 循环里新增一个分支：

```go
case a.Tool == "app":
	r = g.appAct(ctx, l, c, AppRequest{Call: c, Action: a.AppAction, App: a.App})
```

- `checkStep` 补充 app 步骤的参数校验。`MaxBatchSteps`、45 秒的调用时限、「出错就停下」的规则都不变。

### 6.4 MCP

- `internal/mcp/tools.go`：
  - `batchIn` 的步骤结构新增 `action` 字段；
  - `stepTools` 加上 `app`、`phone_app`；
  - `action` 的可选值限定为 `stop`、`clear`、`uninstall`；
  - 工具描述补一句 app 步骤的用法和审批行为。
- `internal/mcp/testdata/tools.json` 重新生成。
- `docs/mcp.md`、`docs/notes/apps.md` 同步更新。

## 7. 校验（`rpa/lint`）

```go
type Diagnostic struct {
	Severity Severity // error | warning
	Code     Code     // 稳定的错误码，界面按它显示本地化文案
	Ref      spec.Ref // 问题出在哪里
	Message  string   // 英文，给日志和 agent 看
}
```

- `spec.Ref` 定义在 spec 包里，lint 和 edit 共用，lint 不 import edit。形如 `{Section: flow|preflight|popups|steps|teardown, Step: i, Op: j, Check: k, Field: "find"}`，没用到的下标为 -1。
- 界面不显示 `Message`，而是按 `Code` 取本地化文案（`locales` 里的 `rpaLint<Code>`），这样就不会再出现中文界面里冒出英文报错。

错误码（现有的码沿用，S1 新增的标 ★）：

| 码 | 级别 | 触发条件 |
|---|---|---|
| `bad_version`、`missing_name`、`bad_platform`、`bad_transport`、`no_steps` | error | 流程字段不合法 |
| `bad_on_dirty`、`preflight_teardown_empty` | error | 开始前检查的配置不对 |
| `popup_no_name`、`popup_no_target`、`popup_bad_action` | error | 弹窗规则不完整 |
| `step_no_id`、`dup_step_id`、`bad_step_kind`、`bad_mismatch_policy`、`bad_failure_policy`、`bad_retries`、`disjoint_apps` | error | 步骤字段不合法 |
| `missing_goal`、`missing_handoff`、`missing_action`、`missing_batch`、`batch_op_no_tool` | error | 步骤内容是空的；S1 起 `batch_op_no_tool` 并入 `unknown_op` |
| `bad_check_kind`、`check_missing_app`、`check_missing_text`、`check_missing_switch`、`check_missing_prompt` | error | 检查不完整；S1 起后四个合并为 `check_missing_field` |
| ★ `unknown_op` | error | `tool` 不在指令目录里 |
| ★ `op_missing_field` | error | 缺少指令目录要求的必填字段，`Ref.Field` 指明是哪个字段 |
| ★ `op_bad_value` | error | 值超出范围：`scale`、`max_swipes`、`timeout_ms`、`key`、`role`、`direction`、`action` |
| ★ `op_two_conditions` | error | 同时设了多个 `if_*` |
| ★ `check_missing_field` | error | 完成标志或检查缺少内容，`Ref.Field` 指明是哪个字段 |
| `missing_teardown`、`proxy_without_usb`、`blocked_app_conflict`、`sensitive_no_verify` | warning | 沿用的风险提示 |

## 8. 编辑模型（`rpa/edit`）

编辑器（第 13 节）和助手工具（第 11 节）都通过这个包改流程。所有函数都是纯函数：输入一个 `spec.Flow`，返回一个新的 `spec.Flow` 和修改后的选中位置，不修改传入的值。

### 8.1 大纲：`Outline(flow, folds) []Line`

把流程展开成编辑器里的一行行：

| Line.Kind | 出现位置 | 可以拖动 |
|---|---|---|
| `LineTrigger` | 第一行：定时方式和手机要求 | 否 |
| `LinePreflight` | 开始前检查的标题行 | 否 |
| `LinePrecheck` | 开始前的每一项检查 | 是（只能在开始前检查里移动） |
| `LineStep` | 步骤标题行 | 是（整步连同下属的行一起移动） |
| `LineGoal` / `LineMessage` / `LineAction` | AI 步骤的目标、交给我的提示、动作步骤的调用 | 否（属于所在步骤） |
| `LineOp` | 操作组里的操作 | 是（可以跨操作组移动） |
| `LineVerify` | 完成标志 | 是（可以跨步骤移动） |
| `LineTeardown` | 收尾的分组标题行 | 否 |

- 每一行都带一个 `Ref`（第 7 节），作为它的位置标识，还带着缩进深度。
- 折叠状态 `Folds` 用步骤的 `ID` 记录，不用下标，这样步骤移动后折叠状态还在。
- 步骤的 `ID` 在编辑过程中保持稳定；新建步骤时由 `edit` 生成一个不重复的 ID。

### 8.2 落点：`Resolve(payload, line, lower) (Target, bool)`

- `payload` 是被拖动的东西：已有的步骤、操作或检查，或者从指令库新建的指令。
- `line` 是指针悬停的那一行，`lower` 表示指针在这一行的下半部分。
- 返回落点 `Target`，或者「不能放」。

| 拖动的内容 | 悬停在 | 落点 |
|---|---|---|
| 操作 | 操作组里的某个操作 | 插在这个操作的上方或下方 |
| 操作 | 操作组标题行的上半 / 下半 | 在这一组前面新建一个操作组 / 插到这一组的最前面 |
| 操作 | 操作组的完成标志 | 插到这一组的最后 |
| 操作 | AI 步骤或交给我（标题行上半） | 在这一步前面新建一个操作组 |
| 操作 | AI 步骤或交给我（其他位置） | 在这一步后面新建一个操作组 |
| 操作 | 触发行或开始前检查 | 在第一步前面新建一个操作组 |
| 操作 | 收尾标题行的上半 / 下半 | 在主流程最后 / 收尾最前面新建一个操作组 |
| 步骤 | 某一步标题行的上半 | 插到这一步前面 |
| 步骤 | 某一步的其他行 | 插到这一步后面 |
| 步骤 | 触发行或开始前检查 | 插到第一步 |
| 步骤 | 收尾标题行的上半 / 下半 | 插到主流程最后 / 收尾最前面 |
| 检查 | 某个完成标志 | 插在它的上方或下方 |
| 检查 | 某一步的其他行 | 插到这一步完成标志的最后 |
| 检查 | 开始前检查的任意一行，或触发行 | 插进开始前检查 |
| 检查 | 收尾标题行 | 不能放 |

另外有五条固定规则：
- 开始前的检查只能在开始前检查里移动（悬停在开始前检查的任意一行或触发行）；拖到其他任何位置都不能放。上表「检查」几行说的是步骤的完成标志，以及从指令库新建的检查。
- 把一个操作组里唯一的操作放到「在这一组前面或后面新建操作组」，结果和原来一样，不做任何修改，这一组的标题、设置和折叠状态都保留。
- 一个操作组的操作全被移走、并且它没有完成标志时，这个空组自动删除。
- 新建操作组的标题默认是「操作组」。
- 往折叠着的步骤里放东西，这一步会自动展开。

### 8.3 编辑操作：`ops.go`

- `Insert(flow, target, item)`、`Move(flow, from Ref, target)`、`Duplicate(flow, ref)`、`Delete(flow, ref)`、`Nudge(flow, ref, ±1)`。
- `Nudge` 就是 ⌥↑ / ⌥↓：在同一组里上下移一格；操作移到组的边界时，跳进相邻的操作组。
- `UpdateStep` / `UpdateOp` / `UpdateCheck(flow, ref, fn)` 修改选中的项，供属性面板使用。按类型区分，不用反射（D12）。
- 每个操作都返回 `(Flow, Ref)`，后者是操作完成后应该选中的那一行。

### 8.4 撤销：`history.go`

- 存的是整个 `Flow` 的快照，最多 100 步。
- 连续打字合并成一步：从输入框获得焦点后第一次输入开始，到失去焦点为止。
- 结构性的操作（插入、移动、删除）每次各算一步。

## 9. 执行引擎（`rpa/engine`）

### 9.1 状态机（沿用）

```
认领手机 → 开始前检查 ─通过─→ 步骤 1..N ─全部通过─→ 收尾 → 完成
              │                │                        │
              ├ 不通过且 on_dirty=run_teardown → 收尾 → 再检查一次
              └ 不通过且 on_dirty=fail → 跳过这台手机       └ 收尾的检查没通过 → 隔离这台手机
步骤：前置检查 → 执行 → 完成标志 ─没通过且还能重试─→ 重试
                               └ 重试用完 / 业务错误 / 策略拦截 → 收尾（主结果=失败）
```

### 9.2 错误分类（沿用）

| 类别 | 来源 | 怎么处理 |
|---|---|---|
| `system` | 手机掉线、暂停、被占用、内部错误、结果不确定 | 按这一步的 `retries` 重试 |
| `business` | 找不到元素、等不到文字、校验没通过 | 不重试，直接进入收尾 |
| `policy` | 被规则拦下、权限范围被拒、审批被拒、`fail_fast` 弹窗 | 立即熔断，进入收尾（或者按配置交给人） |
| `stopped` | 「全部停止」 | 不执行收尾，手机标记为状态不干净 |

### 9.3 各类步骤怎么执行

- **AI 操作**：在合并后的保护规则下跑一个受限的 operator 子运行，有步数和超时限制（沿用）。
- **操作组**：调用 `Runtime.RunBatch(ops)`。和预期对不上（mismatch）时，按 `on_batch_mismatch` 处理：
  - 普通步骤默认交给 AI 接着做（`agent_fallback`）；
  - 敏感步骤默认直接失败（W2，沿用）。
- **动作**：调用 `Runtime.RunAction`。
- **交给我**：调用 `Runtime.RunHandoff`，挂起，等人处理完再继续。
- **弹窗**：每一步执行前后检查屏幕上是否出现了 `Popups` 里的弹窗（沿用）。

### 9.4 Runtime 接口

```go
type Runtime interface {
	Screen(ctx) (*screen.Screen, error)
	InstalledApps(ctx) ([]App, error)    // engine 自己定义的 App，不再 import gateway
	Transport() string
	SetStage(guard *policy.StageOverride) error
	RunBatch(ctx, ops []spec.Op) (BatchResult, error)
	RunAction(ctx, tool string, args map[string]any) (ActionResult, error)
	RunAgent(ctx, step spec.Step, guard spec.Guard, note string) (AgentResult, error)
	RunHandoff(ctx, message string) (HandoffResult, error)
	VerifyVisual(ctx, prompt string, scr *screen.Screen) (Verdict, error)
	Event(ev Event)
}
```

`BatchResult` 改为结构化结果，不再靠匹配报错文字判断：

```go
type BatchResult struct {
	Status   BatchStatus // done | mismatch | failed
	Class    ErrorClass
	StoppedAt int        // 停在第几个操作（从 0 开始），done 时为 -1
	Message  string
}
```

### 9.5 校验（沿用）

- L1 检查直接读屏幕结构和已安装应用列表，不调用模型。读手机的部分是 `engine.DeviceState`，只有 `ObserveScreen`、`InstalledApps`、`Transport` 三个方法；文字和开关由 engine 直接调用 `screen.MatchElements`、`screen.CheckSwitch` 判断，规则和 `phone_wait_for`、`phone_batch` 相同（D13）。
- L2 `visual_assert` 由一个独立的只读模型判断：没有工具，只调用一次，只看截图、元素树和那一句断言，输出 `{pass, confidence, evidence}`；`confidence: low` 当作没通过。

## 10. 运行时集成（`internal/operator`）

### 10.1 文件

| 文件 | 内容 | 来源 |
|---|---|---|
| `rpa_runtime.go` | 实现 `engine.Runtime`：MCP 客户端会话、`RunBatch` 续跑、阶段保护 | `jobworkflow.go` 的 `workflowRuntime` 部分 |
| `rpa_job.go` | 批量任务的每一行：变量、按步骤取数据集、试跑、隔离、重新加入 | `jobworkflow.go` 的 `jobRun` 部分 |
| `rpa_gen.go` | 按描述或对话生成流程 | `workflow_gen.go` |
| `rpa_contract.go` | 单机对话里的约束 | `workflow_ext.go` |
| `rpa_verifier.go` | L2 视觉校验 | `visual_verifier.go` |

### 10.2 `RunBatch` 的续跑（S1 修复）

现在的 `callMCP` 遇到 `phone_batch` 返回的 `approval_pending` 时直接返回，不续跑（`jobworkflow.go:581`）。另外，判断和预期对不上靠的是匹配英文报错文字。加上 app 步骤后，卸载每次都要审批，这两处都必须改：

1. **遇到审批**：从结构化结果里读出停在第 n 步和 `approval_id`，带上 `approval_id` 从第 n 步重新调用 `phone_batch`，直到完成或被拒绝。
2. **调用时限用完**（结果里有未完成的步骤）：从第一个没做的步骤接着调用。
3. **判断失败原因**：看第 n 步的状态码，不看报错文字。
   - `not_found`、等待超时、`until` 滑到底没出现 → `mismatch`；
   - `blocked_by_policy`、`approval_denied` → `policy`；
   - `device_locked` → `locked`（见 4）；
   - 其他的按 `classifyPhoneResult` 处理。
4. **手机锁着**（2026-12-15）：batch 或 action 步骤碰到 `device_locked` 时，这一行不失败，而是等手机解锁（`Runtime.WaitUnlock`，即 gateway 的 `WaitUnlocked`）。不管是在手机上解锁还是在电脑上解锁，几秒内就会被锁屏轮询看到，然后 batch 从停下的那一步接着跑。等待用的是整个运行的 ctx，不算进步骤超时，也不算一次重试；解锁后步骤重新计时。等待期间，待你处理里会出现这部手机的解锁卡片。定时运行最多等到 `Unattended.wait()`，等不到就记为 `locked` 失败（`CauseSystem`，可以重试），之后这次运行不再等待。auto 和完全访问模式会在动作前先用保存的 PIN 自动解锁，所以只有自动解锁不了时才会等。job 的模式能自动解锁时，锁屏的手机照常领行（`Runner.unlocksIn`）；其他模式下，这一行要等手机解锁后才开始。开始前检查、步骤前置检查和校验读屏幕之前也先过这一关（`Engine.checkUnlocked`）：手机没锁时直接放行；锁着时先通过这次运行的会话读一次屏幕，模式能解锁就会解锁，否则同样等人解锁，校验的时限从解锁后重新算。每一步等了多久记在 `StepReport.LockWait`（开始前检查的记在 `Result.PreflightLockWait`），这一步里 AI 走的步数记在 `StepReport.AISteps`，运行详情的时间线会显示这两项。

停在第几步，从 MCP 结果的 Automan 元数据里读（D11）：`mcp.KeptMeta` 新增 `Steps []BatchStepMeta{Status, Error, ApprovalID, Outcome, Message}`，`Outcome` 取值为 `done`、`skipped`、`missed`、`unchanged`、`cut`、`pending`、`failed`；`Message` 只在让 batch 停下的那一步上填写；只有 `phone_batch` 的结果才填。operator 已经用 `keptOf` 读取这份元数据，所以 RPA 运行和外部 agent 走的仍是同一个 MCP 入口。

### 10.3 批量任务、定时、模型（沿用，只改名）

- `JobSpec.FlowID` 和 `JobSpec.Flow`（执行快照），JSON 键改成 `flow_id`、`flow`。
- 每一行有自己完整的状态机；每一步按 `Step.Dataset` 取对应数据集的变量；数据集只有一行时，这一行在每次运行里重复使用；可以试跑一行；收尾没通过的手机会被隔离，处理后可以重新加入。
- `schedule.Schedule.Flow`（JSON 键 `flow`）：定时运行一个流程，和 `Task`、`Template` 互斥。
- 模型的优先级：`Flow.Model` > 设置里的 RPA 模型 > 主模型。视觉校验模型同理（W3）。没有 AI 步骤、不会交给 AI 的流程不需要 AI 模型；没有视觉校验的流程不需要视觉校验模型（D18，§12）。

### 10.4 对话内约束（沿用，只改名）

在单机对话里，用户确认一个流程后，它变成这次对话的约束（`rpa_contract.go`）：
- 发起工具调用时同步阶段保护（`applyStagePolicy`）；
- 每轮结束后检查 `fail_fast` 弹窗；
- 在 `finish` 前检查完成标志：有没通过的，就拒绝结束，并把差异告诉模型。

## 11. AI 生成与助手工具

### 11.1 助手工具（`rpa/ext`）

扩展工厂 `ext.New(deps Deps) extensions.Extension`，所需的依赖通过接口传入。下面是设计时的草图，实际的接口见 `internal/rpa/ext/ext.go`（D13）：

```go
type Deps interface {
	Store() *store.Store
	DatasetColumns(id string) ([]string, bool)
	Run(id string) (RunRecord, bool)          // rpa_inspect_run 用
	Conversation(id string) (Transcript, bool) // 从对话生成流程用
	Propose(flow spec.Flow) ProposalID        // 在对话里显示流程卡片
}
```

| 工具 | 原名 | 作用 |
|---|---|---|
| `rpa_list` | `workflow_list` | 列出流程 |
| `rpa_get` | `workflow_get` | 读取一个流程的 YAML |
| `rpa_validate` | `workflow_validate` | 跑 lint，返回带错误码的诊断 |
| `rpa_save` | `workflow_save` | 保存 |
| `rpa_propose` | `workflow_propose` | 在对话里显示流程卡片，让用户确认 |
| `rpa_inspect_run` | `workflow_inspect_run` | 读取一次运行每一步的日志和失败时的屏幕 |
| `rpa_promote_step` | `workflow_promote_step` | 把一个 AI 步骤跑成功的轨迹固化成操作组；生成的操作用 `edit.Drop` 写入 |

### 11.2 生成规则（`rpa_gen.go`）

- 提示词里关于 `batch` 的部分从指令目录生成：列出每条指令的 `tool`、必填字段和可选值。不再手写 `launch|tap|type|swipe|key|wait_for`。
- 规则调整：
  - 卸载、关闭、清除数据，用操作组里的 `app` 操作；
  - 能确定的点击、输入、等待，用操作组；
  - 只有界面不确定时才用 AI 步骤；
  - 敏感步骤至少要有一个完成标志。
- 生成后必须跑一遍 lint，还有错就把诊断交回给模型修改，最多三轮（沿用）。

## 12. MCP 接口（`internal/mcp/rpa.go`）

| 工具 | 原名 | 入参 |
|---|---|---|
| `phone_rpa_list` | `phone_workflow_list` | 无 |
| `phone_rpa_run` | `phone_workflow_run` | `device`、`flow_id`、`yaml`（内联流程）、`vars` |

两个工具的描述都改用 RPA 和流程这两个词，并说明全局保护和审批对流程同样生效（沿用）。

`phone_rpa_run` 不等流程跑完（D18）：

- 先同步检查：Ask Automan 是否开着、流程能否解析或是否存在、lint、需要时有没有模型、手机能否认领。任何一项不通过，都直接返回错误。
- 检查通过后，在 Runner 的生命周期上启动流程，立刻返回一个任务 id。这个 id 和 `phone_task_run` 的任务在同一个 id 空间里，外部 agent 用 `phone_task_status`、`phone_task_wait`、`phone_task_cancel`、`phone_task_list` 跟进，不新增工具。任务只属于发起的 agent。
- 映射到 `mcp.Task`（`Kind: rpa`）：
  - `Task` 是「RPA: 流程名」；
  - 每个步骤和收尾步骤结束时记一条 `TaskStep`：`Tool` 为 `rpa`，`Intent` 为步骤标题或 id，`Status` 为步骤状态，`Note` 为说明；
  - 每次变化都递增 `Version`；
  - 交给我的步骤等人时，`Waiting` 为 `handoff`；
  - 结束时，`End` 为 `done`、`failed`（隔离也算）、`cancelled` 或 `stopped`，`Summary` 写 `outcome`、`summary`、`teardown_passed`、`quarantine_reason`。
- `phone_task_cancel` 以 `engine.ErrCancelled` 作为 context 的取消原因：步骤停下，结果为 `cancelled`。只要有步骤已经连上手机（`Runtime.ReachedPhone`），收尾照常执行；还没连上就不收尾。开始前检查的清理（`on_dirty: run_teardown`）中取消，清理跑完后直接以 `cancelled` 结束，清理的步骤不记进任务。其他取消（「全部停止」、Automan 退出）仍按 §9.1 不执行收尾。
- `phone_task_steer` 对流程返回 `unsupported`。流程里 AI 步骤的子运行不是这个 agent 的任务：不出现在 `phone_task_list` 里，也不能单独跟进或控制。

需要哪些模型由 `spec.Flow` 判断：`NeedsAgentModel()` 在有 AI 步骤、有对不上时交给 AI 的操作组（按 W2 的默认值）时为真；`NeedsVerifier()` 在任何位置（开始前检查、步骤的前置检查和完成标志、弹窗）有 `visual_assert` 时为真。试跑和批量任务（`StartJob`）、MCP 都按同一条规则（`flowConfig`）：需要的 AI 模型或视觉校验模型（按 W3 回落到 AI 模型）解析不到时拒绝（`ErrNoModel`），什么模型都不需要的流程照常运行。

## 13. 桌面端（`apps/desktop/ui`）

### 13.1 页面

| 文件 | 页面 | 改动 |
|---|---|---|
| `rpa_list.go` | 侧边栏「RPA」：流程列表、正在运行的状态 | 由 `workflows.go` 改名 |
| `rpa_new.go` | 新建：描述 / 从对话 / 空白 | 由 `workflownew.go` 改名 |
| `rpa_editor.go` 等 | 编辑器，见 13.2 | **按 v4 demo 重写** |
| `rpa_run.go` | 运行面板、运行矩阵、证据 | 由 `workflowrun.go` 改名 |
| `rpa_card.go` | 对话里的流程卡片 | 由 `workflowcard.go` 改名 |

### 13.2 编辑器

参考实现：[editor-demo.html](editor-demo.html)，用浏览器打开就能操作。下面是规格。

**布局**（从左到右，加上顶栏和底栏）：

```
┌ 顶栏 52px ────────────────────────────────────────────────────────────┐
│ ‹  流程名（点击编辑）  ● 已保存      [编辑 | 运行记录]      规则 5 │ 试跑  ▶运行 │
├─────────────┬─────────────────────────────────────┬───────────────────┤
│ 指令库 212  │ 工具栏 40：撤销 重做 │ ↑ ↓ 复制 删除   N 个步骤 · M 个操作 ⇕ │ 属性面板 340 │
│ 搜索 /      │ 指令列表（行高 32，行号，缩进参考线）                │                   │
│ 分组可折叠  │                                       │                   │
│             ├─────────────────────────────────────┤                   │
│             │ 问题 N │ 运行日志                     │                   │
└─────────────┴─────────────────────────────────────┴───────────────────┘
```

**指令列表的一行**（从左到右）：
1. 拖动把手（鼠标悬停才显示）；
2. 行号（等宽字体）；
3. 缩进参考线，每层 20px；
4. 折叠箭头，只有步骤标题行才有；
5. 22px 图标，AI 步骤用强调色的浅底；
6. 条件标签：「如果出现『…』」，灰底；
7. 动作名，加粗；
8. 参数：值用白底小框标出，变量用强调色、等宽字体；
9. 右侧附加信息，灰色小字：元素类型、数据集、敏感、带回结果；
10. 鼠标悬停时，左下角出现 ＋，在下方插入。

步骤标题行有很浅的底色，作为分组。选中的行有强调色浅底和左侧 2px 竖条。有问题的行，行号变红，没填的地方显示红字。

**属性面板**：
- 顶部是图标块、「所属步骤 · 第几个操作」和标题。下面按「基本 / 保护 / 失败处理 / 条件」分段，每种指令只显示它自己的字段。
- 输入框高 34px，标签放在输入框上方。
- 能写变量的文字框都有「插入变量」，也可以直接输入 `{{` 弹出补全：选已有变量，或用输入的名字新建。框里的变量用强调色标出。
- 列表里的变量是可点的胶囊：弹出它的来源、引用它的每一行（点了跳过去）和改名。
- 「执行条件」是下拉选择，选了之后出现文字输入框。

**指令库**：分组和指令目录一致，可以搜索，匹配的字高亮，按 / 聚焦到搜索框。

**问题栏**：列出 lint 诊断。点一条，就选中对应的行，展开所在步骤，并聚焦到属性面板里有问题的输入框。

**交互**：

| 操作 | 方式 |
|---|---|
| 添加 | 把指令库里的指令拖进列表；单击指令，插到当前选中行的下方；点某行的 ＋，或按 ⇧⏎，打开可搜索的命令面板 |
| 移动 | 拖动行，落点按 8.2 节的规则；被拖动的原行留成灰底空位，步骤下面的行变淡；插入线按落点的深度缩进，新建操作组时线上标「新建操作组」；拖到列表上下边缘时自动滚动；按 Esc 取消 |
| 右键菜单 | 在下方添加、添加 / 修改条件、上移、下移、复制、删除，每项都标出快捷键 |

**键盘**：

| 按键 | 作用 |
|---|---|
| ↑ ↓ | 换选中行 |
| ⌥↑ ⌥↓ | 移动选中项（`edit.Nudge`） |
| ← → | 折叠 / 展开步骤 |
| ⌘D | 复制 |
| ⌫ | 删除，提示里可以撤销 |
| ⌘Z / ⇧⌘Z | 撤销 / 重做 |
| ⏎ | 跳到属性面板 |
| / | 搜索指令库 |
| Esc | 关闭菜单，或者从输入框回到列表 |

**保存**：每次修改都自动保存，顶栏显示「已保存」。没有保存按钮。

**视觉规则**（D3）：
- 底色是中性灰，只用一个强调色：选中、AI 步骤、变量、主按钮的焦点。红色只表示「没填完」。不用彩色标签。
- 不写说明性文案，标签控制在 2 到 6 个字。
- 文字只用深、中、浅三档灰色。
- 间距按 4px 网格；标签、控件、行内元素严格对齐。

**用到的 MyGo 接口**：

| 用途 | 接口 |
|---|---|
| 从指令库拖出、拖动行 | `Element.Drag(value)` |
| 计算并画出插入线 | 列表容器上的 `OnDragMove[T]` |
| 落下 | `OnDrop[T]` |
| 进入 / 离开 | `OnDragOver[T]` |
| 取消拖动 | 按 Esc（MyGo 自带） |
| 拖到边缘时自动滚动 | MyGo 自带，离滚动区域边缘 32px 以内滚动；插入线在边缘 36px 以内跟着滚动刷新 |

拖动时跟随指针的是 MyGo 默认的「元素副本」（D17）。副本是从原行画出来的，所以原行不变淡，而是留成一个灰底的空位；拖动步骤时，它下面的行变淡。

## 14. 改名清单（S0）

| 现在 | 改成 |
|---|---|
| `internal/workflow/` | `internal/rpa/{spec,lint,store,engine}/`，按第 3 节拆分 |
| `workflow.Spec` / `StageGuard` / `PopupRule` / `PreflightSpec` / `BatchOp` / `StepKind` | `spec.Flow` / `Guard` / `Popup` / `Preflight` / `Op` / `Kind` |
| `workflow.Executor` / `RunResult` | `engine.Engine` / `engine.Result` |
| `internal/operator/jobworkflow.go`、`workflow_ext.go`、`workflow_gen.go`、`visual_verifier.go` | `rpa_runtime.go` + `rpa_job.go`、`rpa_contract.go`、`rpa_gen.go`、`rpa_verifier.go` |
| `internal/operator/workflowtools.go` | `internal/rpa/ext/` |
| `Runner.Workflows()`、`RunWorkflow`、`SetWorkflowModels` | `Runner.RPA()`、`RunFlow`、`SetRPAModels` |
| `ErrWorkflow`、`ErrNoWorkflow` | `ErrFlow`、`ErrNoFlow` |
| `JobSpec.WorkflowID` / `Workflow`（`workflow_id` / `workflow`） | `JobSpec.FlowID` / `Flow`（`flow_id` / `flow`） |
| `schedule.Schedule.Workflow`（`workflow`） | `schedule.Schedule.Flow`（`flow`） |
| `home.Workflows()` → `~/.automan/workflows/` | `home.RPA()` → `~/.automan/rpa/` |
| 助手工具 `workflow_*` | `rpa_*` |
| MCP `phone_workflow_list` / `phone_workflow_run`（`workflow_id`） | `phone_rpa_list` / `phone_rpa_run`（`flow_id`） |
| `internal/mcp/workflows.go` | `internal/mcp/rpa.go` |
| `apps/desktop/ui/workflow*.go`、`a.wf` | `apps/desktop/ui/rpa_*.go`、`a.rpa` |
| locales 里的 `wf*` 键 | `rpa*` 键，界面文字里的「Workflow」改为「RPA」或「流程」 |
| `internal/operator/agents/assistant.md`、`testdata/operator/assistant.txt` | 改用 RPA 和流程这两个词 |
| `docs/notes/deterministic-workflows.md` | 删除，内容已经并进本文档 |

S0 结束时用 `git grep -i workflow` 检查，除了 `.github/workflows` 和发布脚本里指 CI 的地方，不能再有任何匹配。

## 15. 测试

- `internal/rpa/imports_test.go`：每个包只能 import 第 3.1 节允许的包；gateway 不能 import rpa。
- 每个源文件配一个测试文件。重点：

| 包 | 测什么 |
|---|---|
| `spec` | YAML 能完整读写回来；`Guard.Merge` 的最严合并；`ToMap` 的每个字段；指令目录里每个默认 Op 用 `Match` 都能认回原指令 |
| `lint` | 每个错误码至少一个用例；`Ref` 指向正确的位置 |
| `edit` | 8.2 节落点表里的每一行一个用例；空操作组自动删除；`Nudge` 跨组；撤销合并连续打字 |
| `engine` | 状态机的每条路径；收尾一定执行；隔离；mismatch 的三种处理方式；`StoppedAt` 续跑 |
| `gateway` | batch 里关闭应用；卸载先审批，带 `approval_id` 续跑后完成；只读模式被拒绝；条件不满足时跳过；app 步骤带上 `find` 会报 `invalid_argument` |
| `operator` | `RunBatch` 遇到审批会续跑、调用时限用完会接着跑；失败分类不依赖报错文字 |
| `mcp` | `tools.json` 的快照；role、key 的可选值和 gateway 一致 |
| desktop | `rpa_*_test.go` 覆盖编辑器的选中、属性编辑、问题跳转；`rpa_shots_test.go` 截出编辑器、拖动中、命令面板、右键菜单，浅色和深色各一套 |

## 16. 不做的事

| 方案 | 不做的原因 |
|---|---|
| 卡片画布布局（Zapier / Power Automate 云端） | 用户主要在审阅 AI 生成的流程，指令清单看得更清楚（D1） |
| 只保留关键字段的极简属性面板（v2） | 不好看，层级太平（D1） |
| 保存时把 app 操作拆成单独的 action 步骤 | 用户看到的操作组和实际执行的不一致，失败处理和完成标志的范围会变（D4） |
| batch 里支持 install | 安装包路径没法在多台手机之间复用（D5） |
| 循环、if/else 分支块、读屏幕文字存变量 | 需要先设计变量和数据流，留给以后的 Workflows 编排功能 |
| 固定等待几秒 | 网关没有这个能力，用「等待出现 / 等待消失」代替 |

## 17. 待决定汇总

（暂无）

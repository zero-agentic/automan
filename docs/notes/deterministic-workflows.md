# 确定性受控工作流（Deterministic Guided Workflows）技术方案

> 状态：设计提案（Draft）
> 适用范围：Automan 单机通用任务、模板/定时任务、多设备批量任务（Fleet Tasks）
> 核心原则：将 Automan 在 [DESIGN.md](../DESIGN.md) 中确立的 **“Enforce, don't instruct（用网关强制执行，而非仅靠提示词劝导）”** 从“单步安全拦截”升级为“全流程合规执行”。

---

## 1. 背景与核心问题

### 1.1 现状评估

当前 Automan 已经具备业内少见的**单步安全底座**和**统一 Agent 架构**：

- **网关策略层**（`internal/policy/engine.go`、`internal/gateway/pipeline.go`）：每一步操作都会经过策略引擎裁决，支持全局/应用级 `deny`/`ask`、按元素 `label` 拦截（连坐标点击都会先做 `hitTest`）、任务级 App 白名单 `TaskApps`（`Gateway.SetTaskApps`）、付款拦截 `Payments`、密码框拦截 `RuleCredentials`、应用卸载审批 `RuleUninstall`。
- **确定性微批处理引擎**（`internal/gateway/batchstep.go`）：`phone_batch` 已内置 `find` + `role` 语义定位（0 匹配或多匹配时 fail-closed 拒绝猜测）、条件门控 `if_shown`/`if_not_shown`/`if_on`/`if_off`、`swipe until`、`wait_for` 以及开关翻转校验。
- **原生应用管理**（`internal/driver/ios/appmanage.go`、`internal/gateway/appchange.go`）：Android 与 iOS 均已支持驱动级 `install`、`uninstall`、`clear`、`stop`。
- **统一 Agent 运行时与扩展钩子**（`harness/extensions`、`internal/operator`）：内置 `assistant`（无手机，负责数据集/文件/编排批量任务）与 `operator`（单机执行），具备 `tool_call`、`tool_result`、`turn_end`、`agent_before_settle`、`agent_end` 等完整生命周期钩子；批量任务支持 `SourceDataset`、`{{column}}` 变量注入、`Outputs` 结构化回收与 `Trial` 单行试跑。

但在**多步骤、长链路、高风险任务**上，Automan 仍存在一个根本性断层：**单步安全靠代码硬拦截，但整个任务的步骤顺序、状态校验和失败清理仍几乎完全依赖自由文本 Prompt（`JobSpec.Instructions` 或单轮对话文本）**。

### 1.2 典型失控模式

无论是在单机复杂指令还是多设备批量任务中，纯 Prompt 驱动都会反复出现 5 类失控：

| 失控类型 | 具体表现 | 后果 |
| --- | --- | --- |
| **1. 顺序漂移与跳步** | 前置状态未确认生效（如代理开关未点中、页面未加载完）就进入下一步 | 触发目标平台风控、账号异常或后续全链路报错 |
| **2. 不可逆误触** | Prompt 写了“不要点升级/不要开启某项”，模型受长上下文或弹窗文案误导仍去点击 | 账号被不可逆升级/锁定、误扣款、破坏手机系统配置 |
| **3. 幻觉完工（False Done）** | 点击未生效或停留在中间态，模型自行判断“已完成”并调用 `finish(done)` | 批量任务产出脏数据，人工难以排查 |
| **4. 失败留脏状态（无 Finally）** | 中间某步失败、超时或触发步数上限，任务直接结束，收尾/登出/卸载/关代理未执行 | 手机处于脏态；批量模式下下一行任务上来直接串号或连锁失败 |
| **5. 成本与一致性失控** | 批量 10 台手机跑 100 行，每行机械步骤仍全部由 LLM 自由规划 | 速度慢、Token 成本高、不同设备上执行路径不一致 |

### 1.3 设计目标与非目标

**目标：**
1. **代码级流程约束**：由确定性状态机推进步骤，LLM 只在受控范围内解决需要动态理解屏幕的子问题，不能跳步、越权或绕过校验。
2. **网关级阶段围栏**：策略边界细化到每个步骤（Per-Step `apps` 白名单、`deny_labels` 禁点词、`ask_labels` 必审词、步数/时间上限）。
3. **执行与校验分离**：步骤是否完成、任务能否结束，不靠执行 Agent 口头自证，而由确定性断言或独立 Verifier 裁决。
4. **必执行清理与设备隔离**：任何退出路径都强制触发 `Teardown`（`finally`）；清理失败的设备自动隔离（Quarantine），绝不污染下一行任务。
5. **内置 Agent 协同配置（零脚本门槛）**：允许内置 `assistant` 协助用户把自然语言需求编排、静态检查、真机试跑、校准并固化为受控工作流，而非要求用户手写繁琐的 RPA 代码。
6. **单机与批量统一架构**：同一套工作流模型同时服务于单机复杂指令、模板/定时任务和多机批量任务，同时保持简单单机任务的零配置对话体验。

**非目标：**
- 不改变 Automan 的防滥用立场（[fleet-tasks.md](fleet-tasks.md#out-of-scope)）：不做验证码/CAPTCHA 破解、不做设备指纹伪造、不绕过系统生物识别或 App 安全检测。
- 不强制所有简单任务走工作流：简单单步/探索性任务（如“定 7 点闹钟”“帮我查一下余额”）继续走默认自由对话模式。

---

## 2. 业界调研与方法论提炼

为避免重复造轮子，调研了三代移动端/企业自动化产品的核心机制，提炼出可直接吸收的工程模式：

### 2.1 三代自动化范式对比

| 范式与代表产品 | 核心机制 | 解决得好的问题 | 固有短板 |
| --- | --- | --- | --- |
| **前 AI 声明式脚本**<br>Maestro (YAML Flows) | 声明式步骤、`assertVisible / assertNotVisible`、`extendedWaitUntil`、条件分支 `when: visible`、`subflows` 复用、**`onFlowStart` / `onFlowComplete` 必执行生命周期钩子** | 极高确定性、状态可断言、测试前后环境干净、可读可版本化 | 强依赖固定 UI 文本/ID，遇到未预见的弹窗或改版即全线失败 |
| **前 AI 企业 RPA 与手机群控**<br>UiPath REFramework、影刀 RPA、Airtest/Auto.js、GeeLark、Laixi | • **REFramework 四态机**：`Init → Get Transaction → Process → End`<br>• **异常严格二分**：System Exception（重试+重置环境）vs Business Exception（不重试、记账跳过）<br>• **弹窗守卫（Popup Guardian）**：旁路监听/规则拦截突发弹窗<br>• **强退清理**：`KillAllProcesses` / ADB 清理恢复基线 | 批量吞吐稳定、脏环境隔离清晰、异常可分类恢复、非预期弹窗有统一处理策略 | 流程编排与维护门槛高，高度依赖工程师手工适配每个 App 的界面差异 |
| **纯 AI Agent 循环**<br>早期 Computer-Use / 自由对话模式 | 感知屏幕 → 规划 → 执行单步循环 | 跨 App 泛化强、能应对动态文案与布局变化、零脚本门槛 | 长链路漂移、易误触高危按钮、幻觉完成、无 `finally` 清理、批量成本高 |
| **现代混合确定性工作流**<br>Midscene.js (`@midscene/test`)、Stagehand、Anthropic *Building Effective Agents* | • **Workflow 控制流 + Agent 节点**：代码管状态流转，LLM 只负责局部语义动作（`aiAct`）<br>• **独立校验**：`aiAssert` / Evaluator-Optimizer 执行与评估分离<br>• **轨迹固化（Auto-Caching）**：首次由 AI 探索并缓存动作序列，后续确定性回放、失配时降级 AI 修复 | 兼顾确定性与灵活性；大幅降低批量 Token 成本与延迟；支持代码/YAML 级强护栏 | 缺少针对真机硬件（iOS/Android 网关、审批、多机队列、人工接管）的原生安全隔离 |

### 2.2 对 Automan 的核心设计映射

Automan 的独特优势在于**同时拥有原生安全网关、确定性微执行引擎（`phone_batch`）和内置双 Agent（`assistant` + `operator`）**。结合调研结论，提出 **“四位一体”架构映射**：

1. **吸收 Maestro + UiPath REFramework** → 建立 `Preflight → Steps (with Verify) → Teardown (Finally)` 状态机、异常分类（System / Business / Policy）与脏设备隔离（Quarantine）。
2. **吸收影刀/Airtest 弹窗守卫** → 将弹窗规则下沉为声明式 `Popups` 守卫表（已知弹窗确定性处理，未知高危弹窗直接熔断 `fail_fast` 或 `handoff`）。
3. **吸收 Midscene.js + Anthropic 架构模式** → 区分确定性节点（`action` / `batch`）与受限智能体节点（`agent`），并引入独立校验器（L1 规则断言 + L2 只读视觉 Verifier）拦截虚假完成。
4. **吸收 Stagehand 轨迹固化 + Automan 内置 `assistant`** → 用内置 `assistant` 承担“访谈 → 生成工作流草案 → 静态审计 → `Trial` 试跑校准 → 将稳定 `agent` 步骤提炼为确定性 `batch`”的全链路编排工作，让普通用户无需手写脚本即可获得接近前 AI 脚本的确定性。

---

## 3. 总体架构设计

```mermaid
flowchart TD
    User["用户 (自然语言需求 / 批量表格)"] --> Assist["内置 Assistant (编排与校准)"]
    Assist -->|workflow_propose / validate| Linter["静态规则校验器 (Workflow Linter)"]
    Linter -->|检查变量/断言/Teardown/冲突| Spec["WorkflowSpec (YAML / JSON)"]
    Spec -->|Trial 单机试跑 + 校准| Runner["WorkflowRunner 状态机引擎"]
    Spec -->|批量正式下发| Fleet["Job 调度器 (每机每行独立状态机)"]
    Fleet --> Runner

    subgraph Execution["单机/单行受控执行闭环"]
        Runner --> Pre["1. Preflight 环境预检"]
        Pre -->|通过| Loop["2. 有序 Step 推进器 (1..N)"]
        Pre -->|脏状态| CleanOrFail["先跑 Teardown 或拒绝执行"]

        Loop --> Kind{"Step 类型分派"}
        Kind -->|action| SysCall["网关原生调用 (零LLM: launch/uninstall/clear)"]
        Kind -->|batch| BatchExec["phone_batch 确定性执行 (find/if_shown/wait_for)"]
        Kind -->|agent| ScopedAgent["受限 Operator (注入 StagePolicy + 步数/App围栏)"]
        Kind -->|handoff| Human["挂起等待人工接管 (Needs you / One by one)"]

        SysCall --> Verify["3. Post-Step Verifier (L1规则断言 + L2只读视觉校验)"]
        BatchExec -->|失配可选降级| ScopedAgent
        BatchExec --> Verify
        ScopedAgent --> Verify
        Human --> Verify

        Verify -->|Pass| NextStep["推进到下一步"]
        Verify -->|Fail / PolicyBlock / Timeout| ErrClass{"异常分类"}
        ErrClass -->|System 异常| Retry["有限次重试当前步"]
        ErrClass -->|Business / Policy 异常| Tear["4. Teardown (Finally 必执行清理)"]
        NextStep -->|全部完成| Tear
    end

    subgraph Gateway["Gateway 强制执行层 (Enforce, don't instruct)"]
        StagePol["StagePolicy 动态阶段围栏 (Apps / DenyLabels / AskLabels / DenyBlindTap)"]
        PolicyEng["policy.Engine (全局底线 + 阶段收紧，最严优先)"]
        StagePol --> PolicyEng
    end

    ScopedAgent -.->|每次调用| StagePol
    BatchExec -.->|每次调用| StagePol
    SysCall -.->|每次调用| StagePol

    Tear -->|清理并断言恢复基线| Done["标记行结果 + 释放手机"]
    Tear -->|清理断言失败| Quarantine["设备标为 Quarantine (隔离，禁止派发下一行)"]
```

---

## 4. 核心模块详细设计

### 4.1 统一工作流数据模型：`WorkflowSpec`

`WorkflowSpec` 是核心契约，既可以独立保存为可复用工作流（供单机或批量任务引用），也可以作为轻量“任务契约”内联在单次任务中。

```go
// internal/workflow/spec.go
package workflow

import (
	"time"
	"github.com/zero-agentic/automan/internal/policy"
)

type Spec struct {
	Version   int           `yaml:"version" json:"version"` // 固定为 1
	ID        string        `yaml:"id,omitempty" json:"id,omitempty"`
	Name      string        `yaml:"name" json:"name"`
	Platform  string        `yaml:"platform,omitempty" json:"platform,omitempty"` // "" | "ios" | "android"
	Transport string        `yaml:"transport,omitempty" json:"transport,omitempty"` // "" | "usb_only" (如涉及代理切换强制 USB)

	// 输入变量声明（批量任务绑定数据集列，单机任务启动前校验填值）
	Inputs []InputParam `yaml:"inputs,omitempty" json:"inputs,omitempty"`

	// 全局围栏：覆盖整个流程，只允许比全局 policy 更严格
	Guards StageGuard `yaml:"guards,omitempty" json:"guards,omitempty"`

	// 已知弹窗守卫规则
	Popups []PopupRule `yaml:"popups,omitempty" json:"popups,omitempty"`

	// 运行前环境基线预检
	Preflight *PreflightSpec `yaml:"preflight,omitempty" json:"preflight,omitempty"`

	// 有序主流程步骤
	Steps []Step `yaml:"steps" json:"steps"`

	// 无论主流程成功、失败、超时、取消（除紧急 StopAll/掉线外）都必须执行的清理步骤
	Teardown []Step `yaml:"teardown,omitempty" json:"teardown,omitempty"`
}

type InputParam struct {
	Name     string `yaml:"name" json:"name"`
	Required bool   `yaml:"required,omitempty" json:"required,omitempty"`
	Secret   bool   `yaml:"secret,omitempty" json:"secret,omitempty"` // 脱敏与日志遮罩标记
}

type StageGuard struct {
	Apps         []string `yaml:"apps,omitempty" json:"apps,omitempty"`                     // 允许触碰的 App 白名单
	DenyLabels   []string `yaml:"deny_labels,omitempty" json:"deny_labels,omitempty"`       // 物理禁止点击的元素文案（子串不区分大小写）
	AskLabels    []string `yaml:"ask_labels,omitempty" json:"ask_labels,omitempty"`         // 必须人工审批的元素文案
	DenyBlindTap bool     `yaml:"deny_blind_tap,omitempty" json:"deny_blind_tap,omitempty"` // 禁止无元素命中的裸坐标点击
}

type PopupRule struct {
	Name   string `yaml:"name" json:"name"`
	When   Check  `yaml:"when" json:"when"`                       // 触发条件（如 text_shown）
	Action string `yaml:"action" json:"action"`                   // "tap_label" | "handoff" | "fail_fast"
	Target string `yaml:"target,omitempty" json:"target,omitempty"` // action=tap_label 时的目标按钮文案
	Reason string `yaml:"reason,omitempty" json:"reason,omitempty"`
}

type PreflightSpec struct {
	Checks    []Check `yaml:"checks" json:"checks"`
	OnDirty   string  `yaml:"on_dirty,omitempty" json:"on_dirty,omitempty"` // "fail" (默认) | "run_teardown"
}
```

#### Step 定义（4 类执行器 + 前后置断言 + 异常处理）

```go
type StepKind string

const (
	StepAction  StepKind = "action"  // 确定性系统调用（零 LLM）
	StepBatch   StepKind = "batch"   // 复用 gateway.Batch 确定性 UI 宏（零 LLM）
	StepAgent   StepKind = "agent"   // 受限 Operator 智能体阶段
	StepHandoff StepKind = "handoff" // 显式人工接管点
)

type Step struct {
	ID    string   `yaml:"id" json:"id"`
	Title string   `yaml:"title" json:"title"`
	Kind  StepKind `yaml:"kind" json:"kind"`

	// 阶段独立围栏（与 Spec.Guards 取最严合并）
	Guards StageGuard `yaml:"guards,omitempty" json:"guards,omitempty"`

	// 按 Kind 填充对应执行载荷
	Action  *ActionPayload  `yaml:"action,omitempty" json:"action,omitempty"`
	Batch   []BatchOp       `yaml:"batch,omitempty" json:"batch,omitempty"`   // 直接映射 gateway.Action
	Agent   *AgentPayload   `yaml:"agent,omitempty" json:"agent,omitempty"`
	Handoff *HandoffPayload `yaml:"handoff,omitempty" json:"handoff,omitempty"`

	// 阶段限额（仅对本步生效，防止局部死循环拖垮整条任务）
	MaxSteps int           `yaml:"max_steps,omitempty" json:"max_steps,omitempty"`
	Timeout  time.Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`

	// 执行前/后置校验（不通过则不允许推进到下一步）
	Precheck []Check `yaml:"precheck,omitempty" json:"precheck,omitempty"`
	Verify   []Check `yaml:"verify,omitempty" json:"verify,omitempty"`

	// 失败策略
	Retries         int    `yaml:"retries,omitempty" json:"retries,omitempty"`                   // 仅对 System 异常或校验未达标重试
	OnBatchMismatch string `yaml:"on_batch_mismatch,omitempty" json:"on_batch_mismatch,omitempty"` // "fail" | "agent_fallback" | "handoff"
	OnFailure       string `yaml:"on_failure,omitempty" json:"on_failure,omitempty"`               // "teardown" (默认) | "handoff" | "continue" (常用于 Teardown 内部)
}

type ActionPayload struct {
	Tool string         `yaml:"tool" json:"tool"` // "phone_launch" | "phone_app" | "phone_key" | "phone_wait_for"
	Args map[string]any `yaml:"args" json:"args"` // 支持 {{var}} 模板替换
}

type AgentPayload struct {
	Goal     string   `yaml:"goal" json:"goal"`                       // 当前步的精确子目标
	DoneWhen string   `yaml:"done_when,omitempty" json:"done_when,omitempty"` // 给模型的收敛信号说明
	Outputs  []string `yaml:"outputs,omitempty" json:"outputs,omitempty"`     // 本步需要提取并写入上下文/行结果的字段
}

type HandoffPayload struct {
	Message string `yaml:"message" json:"message"` // 展示在 Needs you / 手机页面的明确指引
}
```

### 4.2 双层校验体系（Verifier）：执行与评估彻底分离

关键原则：**执行步骤的 Agent 永远没有单方面宣布“本步已完成”或“整单已完成”的最终裁判权**。

```go
type CheckKind string

const (
	// L1：确定性校验（零 LLM、毫秒级、100% 可复现，优先使用）
	CheckAppForeground   CheckKind = "app_foreground"    // 前景 App ID/名称匹配
	CheckAppInstalled    CheckKind = "app_installed"     // 设备已安装列表包含该 BundleID/Package
	CheckAppNotInstalled CheckKind = "app_not_installed" // 设备已安装列表不含该 App
	CheckTextShown       CheckKind = "text_shown"        // 复用 batchstep.matchElements（支持 role + OCR 兜底）
	CheckTextNotShown    CheckKind = "text_not_shown"
	CheckSwitchOn        CheckKind = "switch_on"         // 复用 batchstep.condNotMet 校验开关为 On
	CheckSwitchOff       CheckKind = "switch_off"        // 校验开关为 Off
	CheckTransportUSB    CheckKind = "transport_usb"     // 校验当前连接为 USB（防代理断 Wi-Fi）

	// L2：独立视觉/语义校验（仅当无障碍树无法表达时使用）
	CheckVisualAssert    CheckKind = "visual_assert"     // 独立只读 Verifier 对截图+屏幕树做布尔断言
)

type Check struct {
	Kind      CheckKind     `yaml:"kind" json:"kind"`
	App       string        `yaml:"app,omitempty" json:"app,omitempty"`
	Text      string        `yaml:"text,omitempty" json:"text,omitempty"`
	Any       []string      `yaml:"any,omitempty" json:"any,omitempty"`     // 任意一个匹配即通过（适配多语言/多文案）
	Role      string        `yaml:"role,omitempty" json:"role,omitempty"`
	Prompt    string        `yaml:"prompt,omitempty" json:"prompt,omitempty"` // CheckVisualAssert 专用断言语句
	Timeout   time.Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"` // 等待断言成立的轮询窗口
	Capture   bool          `yaml:"capture,omitempty" json:"capture,omitempty"` // 校验通过时自动留存证据截图
}
```

**为什么 L2 必须是“独立只读 Verifier”？**
- 如果让同一个 `operator` 会话自问“我做完了吗？”，受自身上下文惯性（sunk-cost bias）影响，幻觉通过率极高。
- 独立 Verifier 是一个**无工具、单轮、只看最新截图 + 元素树 + 断言语句**的轻量模型请求（可独立配置更便宜快速的视觉模型），强制输出结构化 JSON：`{"pass": bool, "confidence": "high"|"low", "evidence": "..."}`。
- `confidence == "low"` 时视为未确认，在批量任务中可自动转入 `SubReview`（复用现有 [fleet-tasks.md](fleet-tasks.md#outputs) 的 Review 机制）或人工接管。

### 4.3 网关级动态阶段围栏（Gateway-Enforced StagePolicy）

延续 [DESIGN.md](../DESIGN.md) 的安全边界：任何防偏离规则如果只写在 Prompt 里，都是“君子协定”；**写进网关策略层，才是物理围栏**。

在 `internal/gateway` 与 `internal/policy` 中新增轻量级 `StagePolicy`：

1. **只收紧、不放宽（Monotonic Tightening）**
   - 当前租约 `lease` 持有 `stagePolicy *policy.StageOverride`（在原有 `TaskApps` 基础上扩展）。
   - `policy.Engine.Evaluate(in)` 评估时，将全局 `rules.yaml`、内置规则（`Payments`、`RuleCredentials`、`RuleAutomanApps`、`Blocked`）与 `in.StageRules` 一起求**最严决策（Deny > Ask > Allow）**。
   - **硬不变量**：`StagePolicy` 只能追加 `Deny` / `Ask` 规则或缩小 `TaskApps` 集合，**绝不允许覆盖或放宽全局 `Deny`、屏蔽应用、`RuleCredentials`（凭据输入仍须由用户在 Settings › Safety 或审批卡片显式授权）或付费审批**。

2. **阶段级 `DenyLabels` 与防盲点绕过（`DenyBlindTap`）**
   - 现有 `policy.Rule.Match.Label` 已支持按点击目标元素文案匹配（`internal/policy/engine.go`），且网关对裸坐标点击也会先执行 `hitTest(cur, point)`（`internal/gateway/pipeline.go`）。
   - 补齐一个关键漏洞：如果某弹窗元素不在无障碍树中（`hitTest == nil`），模型可能退化为看图盲点坐标。当 Step 开启 `DenyBlindTap: true` 时：
     - 网关对点击坐标周边小区域做 OCR 命中校验（或直接拒绝无元素命中的裸坐标 tap，返回明确报错要求使用 `find`/`ref` 或 `phone_handoff`），从物理上堵死绕过通道。

3. **弹窗守卫的网关/运行时协同**
   - 在 `WorkflowRunner` 执行 `batch` 或 `agent` 的每轮 `tool_result` 之后（通过 `harness/extensions` 的 `tool_result` / `turn_end` 钩子），检查当前屏幕是否命中 `Spec.Popups`：
     - 命中 `action: tap_label`：由引擎直接确定性点掉无害干扰弹窗（如“稍后提醒”“暂不评价”），不浪费模型上下文。
     - 命中 `action: fail_fast`：立即 `ctx.Abort()` 终止当前 `agent` 子会话，阻止模型乱点，转入 `Teardown`。
     - 命中 `action: handoff`：立即挂起并进入 `Needs you` 等待人工处理。

### 4.4 状态机、异常分类与 `Teardown`（Finally）机制

借鉴 UiPath REFramework 与 Maestro `onFlowComplete`，将单行/单机执行收敛为严格有限状态机：

```mermaid
stateDiagram-v2
    [*] --> Preflight: 认领设备租约
    Preflight --> RunningStep: 基线干净
    Preflight --> Teardown: 脏状态且 on_dirty=run_teardown
    Preflight --> Quarantined: 脏状态且 on_dirty=fail

    RunningStep --> VerifyingStep: 执行完成 (action / batch / agent / handoff)
    VerifyingStep --> RunningStep: 通过且有下一步
    VerifyingStep --> RetryWait: 未通过 & 可重试次数 > 0
    RetryWait --> RunningStep: 重试当前步
    VerifyingStep --> Teardown: 全部步骤通过 (主结果=Done)
    VerifyingStep --> Teardown: 重试耗尽 / Business或Policy异常 (主结果=Failed)

    RunningStep --> Teardown: 超时 / 步数耗尽 / Policy熔断 / 用户Stop

    Teardown --> Completed: 清理全部校验通过
    Teardown --> Quarantined: 清理断言失败 (设备隔离，禁发下一行)

    Completed --> [*]
    Quarantined --> [*]
```

**关键工程约束：**

1. **三类异常严格区分（借鉴 REFramework）**：
   - **`SystemError`**（设备暂断、屏幕读树超时、模型 5xx）：允许按 Step 级 `Retries` 重试当前步（前提是当前步幂等或前检可确认状态）。
   - **`BusinessError`**（账号密码错误、邮箱未收到验证码、风控拒绝注册）：**不盲目重试**，记录结构化失败原因，立刻跳转 `Teardown` 恢复手机环境。
   - **`PolicyBlock / GuardrailTrip`**（连续尝试点击禁点按钮、触发 `fail_fast` 弹窗、越权切出白名单 App）：立即熔断当前步，跳转 `Teardown`（或按配置转 `handoff`）。

2. **Teardown 的刚性执行保障**：
   - 即使主流程因步数耗尽（`limits`）、超时或 `BusinessError` 终止，`WorkflowRunner` **使用独立的清理预算与独立 `context`（非已取消的主 context）** 执行 `Teardown`。
   - 只有两种情况不跑 `Teardown`：设备物理断连离线，或用户主动按下全局紧急刹车 `Stop All`（此时将设备标为 `Dirty/Quarantined`，避免下次误用）。
   - `Teardown` 内部每一步默认 `OnFailure: continue`（比如卸载 Claude 失败了，依然必须把 Shadowrocket 关掉并把 App Store 账号退出），最后统一汇总所有清理断言结果。

3. **设备隔离机制（Quarantine）**：
   - 批量任务中，若某台手机的 `Teardown` 断言未全部通过（例如代理没关掉、老账号没退掉），调度器自动将该手机移入该 Job 的隔离集（扩展 `Job.Out` 并记录 `QuarantineReason`），**停止向其派发后续行**，同时在 `Needs you` 中生成一条带当前屏幕截图的恢复卡片；人工在手机上处理干净后点击 `Rejoin`（复用现有 `Runner.Rejoin`）即可重新接单。

### 4.5 内置 Agent 介入设计：从自然语言到确定性工作流

用户不需要自己手写 YAML。充分利用 Automan 现有的内置 `assistant`（`internal/operator/agents/assistant.md`，已接入 `files`、`datasets`、`jobs`、`subagent`），构建 **4 阶段人机协同闭环**：

#### 阶段 1：结构化访谈与草案生成（Authoring）
- 用户在 All phones 右侧面板（或单机对话）直接用自然语言描述流程。
- `assistant` 识别到这是一个“多步 / 有明确禁止项 / 涉及账号或状态变更 / 需批量复用”的任务时，主动拆解并确认关键边界：
  1. 哪些步骤有不可逆风险（需要 `deny_labels` 或 `handoff`）？
  2. 哪些数据来自数据集（映射到 `Inputs` 的 `{{var}}`）？
  3. 每一步的成功标志是什么（映射到 `Verify` 断言）？
  4. 任务结束或中途失败时，手机必须恢复到什么状态（映射到 `Preflight` + `Teardown`）？
- `assistant` 调用新工具 `workflow_propose` 生成 `WorkflowSpec`，并在对话中以**可视化步骤卡片**呈现给用户审阅（每步清晰列出：执行方式、允许的 App、禁点词、校验条件、失败清理链）。

#### 阶段 2：静态规则校验器（Workflow Linter）
`workflow_validate`（代码级静态分析，无需人工肉眼排查）在草案保存或执行前自动检查：
- **变量完整性**：所有 `{{var}}` 必须在 `Inputs` 或绑定数据集列中存在。
- **高危无断言告警**：凡是涉及登录、开关切换、卸载、付费的 Step，若缺少 `Verify`，发出 Warning/Error，提示 `assistant` 补全。
- **状态污染对称性检查**：若主流程包含“登录/安装/开启代理”类步骤但 `Teardown` 为空，Linter 强制提醒补齐清理链并要求用户显式确认。
- **策略冲突检测**：检查 Step 的 `Apps` 白名单是否与全局 `rules.yaml` 的 `deny` 规则（如金融/密码管理器）冲突，提前暴露而非跑一半才报错。
- **iOS 特殊环境检查**：若工作流涉及代理/VPN 类 App 且未设 `Transport: usb_only`，Linter 强制提示走 USB 连接以防 Wi-Fi 隧道断开。

#### 阶段 3：真机 `Trial` 试跑与自动校准（Calibration）
- 复用现有 `JobSpec.Trial: true` 机制：正式批量跑之前，默认先在 1 台手机上试跑 1 行。
- 试跑过程中，每一步记录完整轨迹（实际命中的元素 `ref`/`label`/`role`、遇到的非预期弹窗、断言耗时）。
- 若某步校验失败或触发人工接管，`assistant` 可调用 `workflow_inspect_run` 读取该次试跑的步骤日志与失败点屏幕文本，主动向用户提出精确的 YAML 补丁（如补充多语言文案到 `Any`、把新发现的弹窗加入 `Popups`、调整 `Timeout`），用户确认后一键更新工作流版本。

#### 阶段 4：轨迹固化提速（Agent Step → Deterministic Batch Promotion）
- 借鉴 Stagehand 的编译缓存思想：试跑通过后，如果某个 `agent` 类型的 Step 在真实屏幕上执行的是一段清晰稳定的动作（例如打开 Shadowrocket → 找到主开关 → 如果关闭则点击打开），`assistant` 可调用 `workflow_promote_step` 将该步的成功轨迹**编译为确定性 `batch` Step**（直接生成符合 `gateway/batchstep.go` 规范的 `find` / `role` / `if_off` / `wait_for` 动作序列），并设置 `OnBatchMismatch: agent_fallback`。
- **结果**：批量跑 50~1000 行时，绝大多数步骤**零 LLM 推理、毫秒级稳定回放**；仅在 App 改版或出现未见过界面时，才在当前步的 `StagePolicy` 围栏内唤醒 `operator` 兜底修复，并标记提示用户更新工作流。

---

## 5. 通用单机场景 vs 多机批量场景适配

一套架构同时覆盖两类场景，不割裂用户体验：

| 维度 | 简单单机任务（如“定闹钟”） | 复杂单机任务（如“按我的步骤操作并清理”） | 多机批量任务（Fleet Tasks） |
| --- | --- | --- | --- |
| **入口** | 单手机对话直接发指令 | 单手机对话发复杂指令 → 自动/手动转“受控模式”或选已有 Workflow | All phones 的 `assistant` 编排或 `Send task` 选择 Workflow |
| **运行机制** | 现有自由 `operator` 循环，零额外开销 | **轻量内联 Workflow / Contract**：`workflow` extension 挂载有序 Checklist + `StagePolicy` + `agent_before_settle` 结束门禁 | 完整 `WorkflowRunner` 状态机：每机每行独立 `Preflight → Steps → Teardown` |
| **结束校验** | 模型调 `finish` 即结束 | `agent_before_settle` 钩子强制跑完 `Verify` 断言才允许 `finish(done)`；未通过则拒绝结束并反馈差异 | 每步独立 `Verify` + 最终 `Teardown` 断言 + 结构化 `Outputs` 回写数据集 |
| **失败处理** | 暂停/报错给用户 | 立即触发 `Teardown` 恢复现场，或 `phone_handoff` 交给用户 | 异常分类；`Teardown` 清理后继续下一行；清理失败则单机 `Quarantine` 隔离 |
| **沉淀复用** | 可记住 `Memory` | 跑通后可一键“保存为工作流模板” | 绑定 `Template` + `Schedule` + `Dataset` 长期复用 |

### 单机场景的轻量落地点：`finish` 门禁扩展（`workflow` extension）

对于用户直接在单手机聊天框输入的多步骤指令，即使不走重型批量页面，也可以通过 Automan 现有的 `harness/extensions` 机制实现“不偏离 + 不虚报完成”：
- 在 `before_agent_start` 阶段将任务拆解为结构化 `Checklist + StageGuard + EndChecks`（用户点确认后启动）；
- 在 `tool_call` 钩子同步推进阶段围栏（`SetStagePolicy`）；
- 在 `agent_before_settle` 钩子拦截 `finish(outcome: "done")`：**自动执行所有 `EndChecks`**，只要有任意一条断言不通过，就返回 `continue: true` 并注入明确的系统消息告知模型哪一条校验未通过（例如：“校验失败：App Store 仍处于登录状态 / Claude 仍在已安装应用列表中，禁止结束任务”），同时受步数上限约束防止死循环。

---

## 6. 端到端示例：用本方案重写 11 步高危 iPhone 任务

以下展示用户提到的真实高危链路（老号登 App Store 不升级 → 开 Shadowrocket → 浏览器登 Proton 邮件 → Claude 注册 → App Store 订阅 Pro → 退 Claude → 卸 Claude → 关代理 → 退 App Store）如何在 `WorkflowSpec` 中被锁死：

```yaml
version: 1
name: iphone-claude-pro-onboarding
platform: ios
transport: usb_only # 强制 USB，避免开启代理断掉 Wi-Fi 隧道

inputs:
  - { name: apple_id, required: true }
  - { name: apple_password, required: true, secret: true }
  - { name: proton_email, required: true }
  - { name: proton_password, required: true, secret: true }

guards:
  apps:
    - com.apple.AppStore
    - com.liguangming.Shadowrocket
    - com.apple.mobilesafari
    - com.anthropic.claude
  deny_blind_tap: true

popups:
  - name: block-apple-2fa-upgrade
    when: { kind: text_shown, any: ["升级帐户安全性", "Upgrade Account Security"] }
    action: tap_label
    target: "其他选项" # 先切到次级选项，配合下方 deny_labels 物理禁点“继续/升级”
  - name: abort-on-account-locked
    when: { kind: text_shown, any: ["此 Apple 账户已被锁定", "Apple Account has been locked", "无法验证身份"] }
    action: fail_fast
    reason: "Apple 账号风控锁定，立即中止并进入清理"

preflight:
  on_dirty: run_teardown # 若上一轮有残留，先跑一遍清理再开始
  checks:
    - { kind: transport_usb }
    - { kind: app_not_installed, app: com.anthropic.claude }

steps:
  - id: appstore-login
    title: App Store 登录老账号（严格不升级）
    kind: agent
    max_steps: 10
    timeout: 120s
    guards:
      apps: [com.apple.AppStore]
      deny_labels: ["升级", "Upgrade", "继续升级", "开启双重认证", "Turn On Two-Factor"]
    agent:
      goal: "打开 App Store 账户页，使用 {{apple_id}} 和 {{apple_password}} 登录（密码输入受 Automan 凭据策略门控）。若弹出双重认证升级提示，必须选择「其他选项」->「不升级」。"
    verify:
      - { kind: app_foreground, app: com.apple.AppStore }
      - { kind: text_shown, text: "{{apple_id}}", timeout: 15s }

  - id: enable-proxy
    title: 打开 Shadowrocket 代理（确定性批处理）
    kind: batch
    timeout: 30s
    guards:
      apps: [com.liguangming.Shadowrocket]
    batch:
      - { tool: launch, app: com.liguangming.Shadowrocket }
      - { tool: wait_for, any: ["未连接", "已连接", "Connected", "Not Connected"], timeout_ms: 8000 }
      - { tool: tap, find: "未连接", role: switch, if_off: "未连接" }
    on_batch_mismatch: agent_fallback
    verify:
      - { kind: text_shown, any: ["已连接", "Connected"], timeout: 10s }

  - id: login-proton
    title: Safari 登录 Proton Mail
    kind: agent
    max_steps: 12
    timeout: 120s
    guards:
      apps: [com.apple.mobilesafari]
    agent:
      goal: "在 Safari 打开 account.proton.me，使用 {{proton_email}} 与 {{proton_password}} 登录收件箱。如遇人机验证立即调用 phone_handoff 请求人工处理。"
    verify:
      - { kind: text_shown, any: ["Inbox", "收件箱"], timeout: 20s }

  - id: install-and-signup-claude
    title: 安装并注册登录 Claude
    kind: agent
    max_steps: 20
    timeout: 240s
    guards:
      apps: [com.apple.AppStore, com.anthropic.claude, com.apple.mobilesafari]
    agent:
      goal: "在 App Store 下载并打开 Claude，使用 {{proton_email}} 注册/登录，切回 Safari 的 Proton Mail 获取登录验证链接或验证码完成登录。"
    verify:
      - { kind: app_installed, app: com.anthropic.claude }
      - { kind: visual_assert, prompt: "Claude 应用已进入已登录的主对话界面，而非登录/注册页", capture: true }

  - id: subscribe-pro
    title: 发起 Pro 订阅并人工确认扣款
    kind: agent
    max_steps: 8
    timeout: 120s
    guards:
      apps: [com.anthropic.claude, com.apple.AppStore]
    agent:
      goal: "在 Claude 中进入升级 Pro 套餐页面并拉起 App Store 订阅确认框。到系统付款确认环节等待人工批准或调用 phone_handoff。"
    verify:
      - { kind: visual_assert, prompt: "界面显示已成功开通 Claude Pro 订阅或当前套餐为 Pro", capture: true }

# 无论上述第 1~5 步在哪一步成功或失败，均强制按序执行清理
teardown:
  - id: signout-claude
    title: 退出 Claude 账号
    kind: agent
    max_steps: 6
    timeout: 45s
    on_failure: continue
    guards:
      apps: [com.anthropic.claude]
    precheck:
      - { kind: app_installed, app: com.anthropic.claude } # 若根本没装则自动跳过
    agent:
      goal: "打开 Claude 设置页并退出当前账号。"

  - id: uninstall-claude
    title: 系统级卸载 Claude（零 LLM，不回桌面点图标）
    kind: action
    on_failure: continue
    action:
      tool: phone_app
      args: { action: uninstall, app: com.anthropic.claude, intent: "Teardown: uninstall Claude" }
    verify:
      - { kind: app_not_installed, app: com.anthropic.claude, timeout: 15s }

  - id: disable-proxy
    title: 关闭 Shadowrocket 代理
    kind: batch
    timeout: 30s
    on_failure: continue
    guards:
      apps: [com.liguangming.Shadowrocket]
    batch:
      - { tool: launch, app: com.liguangming.Shadowrocket }
      - { tool: tap, find: "已连接", role: switch, if_on: "已连接" }
    on_batch_mismatch: agent_fallback
    verify:
      - { kind: text_shown, any: ["未连接", "Not Connected"], timeout: 10s }

  - id: signout-appstore
    title: 退出 App Store 老账号
    kind: agent
    max_steps: 8
    timeout: 60s
    on_failure: continue
    guards:
      apps: [com.apple.AppStore]
    agent:
      goal: "打开 App Store 右上角账户页，滑到底部点击「退出登录」。若已处于未登录状态则直接结束。"
    verify:
      - { kind: text_shown, any: ["登录", "Sign In", "Apple 账户"], timeout: 10s }
```

**对比收益：**
- **绝对不会误点“升级”**：`deny_labels` 在网关层直接拒掉，哪怕模型幻觉也点不下去。
- **绝对不会误删其他 App**：卸载直接走 `phone_app(action: uninstall)`，彻底消灭“桌面长按找减号”的风险。
- **绝对不会留脏手机**：哪怕第 3 步 Proton 登录超时或第 5 步订阅取消，`teardown` 照样跑完“卸载 Claude → 关代理 → 退 App Store”；万一哪一步没清干净，校验失败会立刻把这台手机标为 `Quarantined`，绝不把下一行数据集发给它。
- **批量降本提速**：开/关代理、卸载、所有前/后置状态校验均为**零 LLM 推理**。

---

## 7. 与现有代码库的集成点与实施路线图

遵循 Automan 的模块化约束（`harness/` 不反向依赖 `internal/`、网关为安全唯一真相源、渐进落地无历史包袱）：

### 7.1 模块职责划分

| 模块路径 | 改动类型 | 具体职责 |
| --- | --- | --- |
| `internal/policy` | 扩展 | 新增 `StageOverride`（`Apps`、`ExtraRules`、`DenyBlindTap`），在 `Engine.Evaluate` 中按最严原则合并；新增单元测试覆盖“无法放宽全局底线”。 |
| `internal/gateway` | 扩展 | `lease` 支持 `SetStagePolicy(deviceID, *policy.StageOverride)`；`pipeline.go` 落地 `DenyBlindTap` 校验；导出 `CheckScreen`（复用 `batchstep.go` 的 `matchElements` / `condNotMet`）供断言复用；历史记录 `Step` 增加 `StageID` 标签。 |
| `internal/workflow` | **新增** | 核心数据结构（`Spec`、`Step`、`Check`）、YAML/JSON 编解码、静态校验器（`Lint`）、确定性断言引擎（`EvaluateChecks`）、状态机执行器（`Executor`）与轨迹提炼器（`PromoteToBatch`）。 |
| `internal/operator` | 扩展 | • 新增 `workflow` extension（挂载 `tool_call`、`turn_end`、`agent_before_settle` 门禁）<br>• `JobSpec` 新增可选字段 `Workflow *workflow.Spec`（或 `WorkflowID string`）；批量每行通过 `workflow.Executor` 驱动，支持 `Teardown` 与单机 `Quarantine`<br>• 新增 `workflows` extension 给 `assistant`：`workflow_propose`、`workflow_validate`、`workflow_inspect_run`、`workflow_promote_step`、`workflow_save`。 |
| `internal/mcp` | 扩展 | 按需暴露 `workflow_run` / `workflow_status`（供外部 Agent 如 Claude Code 也能调用受控工作流，复用同一套网关保护）。 |
| `apps/desktop/ui` | 扩展 | • 对话流中渲染 `WorkflowCard`（步骤清单、护栏摘要、启动/编辑按钮）<br>• 批量任务行抽屉与活动记录按 Stage 分组展示状态、断言通过证据与清理结果<br>• `Needs you` 支持显示 `Quarantined` 设备的清理失败原因与“我已手工清理，重新加入（Rejoin）”操作。 |

### 7.2 分阶段实施计划

#### Phase 1：网关阶段围栏 + 确定性断言 + 单机 `finish` 门禁（最小可用闭环）
- `internal/policy` & `internal/gateway` 实现 `StageOverride`（动态 `Apps` + `DenyLabels` + `AskLabels` + `DenyBlindTap`）。
- 抽离 `batchstep.go` 的元素/开关匹配为共享断言评估原语，补齐 `app_installed` / `app_not_installed` / `app_foreground` / `transport_usb`。
- `internal/operator` 实现 `workflow` extension，支持在单机任务中拦截未满足 `Verify` 断言的 `finish(done)`。
- **验收标准**：构造回归测试——Prompt 故意诱导点击禁点按钮被网关 `blocked_by_policy` 拦下；模型在条件未满足时调用 `finish(done)` 被 `agent_before_settle` 驳回。

#### Phase 2：`internal/workflow` 状态机 + `Preflight`/`Teardown` + 批量任务接入
- 实现 `internal/workflow` 引擎，支持 `action` / `batch` / `agent` / `handoff` 四类 Step 及重试、异常分类。
- 接入 `JobSpec` 与 `Runner`：每行运行强制经过 `Preflight → Steps → Teardown (Finally)`；`Teardown` 断言失败自动将设备置为 `Quarantined`。
- 兼容现有 `JobSpec.Install` / `ClearAfterRow`（逐步统一为 `Workflow` 的 `Preflight`/`Teardown` 语法糖，移除旧特例路径）。
- **验收标准**：在 `--fake` 演示设备上跑通模拟 5 行批量任务，注入第 2 行中途失败、第 3 行清理失败，验证第 2 行成功清理后继续第 4 行、第 3 行所在设备被隔离且不再领新行。

#### Phase 3：内置 `assistant` 工作流工具链 + Linter + `Trial` 校准与轨迹固化
- 为 `assistant` 注册 `workflows` extension（`workflow_propose`、`workflow_validate`、`workflow_inspect_run`、`workflow_promote_step`）。
- 实现静态规则 Linter（变量检查、无断言告警、状态修改无 `Teardown` 告警、iOS 代理+Wi-Fi 警告、全局策略冲突检测）。
- 在桌面端补齐工作流卡片预览、运行页按 Step 展开时间线与断言证据展示。
- **验收标准**：仅用自然语言向 `assistant` 描述一个 6 步跨 App 流程，验证 `assistant` 能产出通过 Linter 的工作流、在 `Trial` 试跑后将稳定步骤提炼为 `batch` 并零错误跑通多行。

#### Phase 4：独立视觉 Verifier + 生态打通
- 实现 `CheckVisualAssert`（独立只读模型调用 + 置信度分级 + 证据截图归档）。
- 支持将单机跑通的对话一键“提炼为 Workflow 模板”，并开放定时调度与外部 MCP 调用。

---

## 8. 关键架构决策与待确认项

在正式进入编码前，以下 5 个边界决策建议与项目负责人明确拍板：

1. **存储形态：独立 `~/.automan/workflows/*.yaml` 还是合并进 `templates.json`？**
   - 推荐：独立存放于 `~/.automan/workflows/<name>.yaml`（与 `~/.automan/skills/`、`~/.automan/agents/` 风格一致，人类可读、便于 Git 共享和 `assistant` 通过文件/工具协同编辑），`Template` 和 `JobSpec` 按 ID 引用或内联快照。
2. **`batch` 失配时是否默认开启 `agent_fallback`？**
   - 推荐：普通步骤默认 `agent_fallback`（受当前步 `StagePolicy` 围栏约束），高危敏感步骤（涉及登录/付款/账号变更）默认 `fail` 或 `handoff`，避免低估 UI 突变风险。
3. **独立视觉 Verifier 的模型配置**
   - 推荐：默认复用当前会话模型，同时在 `Settings › Agents` 允许单独指定轻量视觉模型作为 Verifier，以控制批量任务的延迟和费用。
4. **单机普通对话何时触发“受控工作流模式”？**
   - 推荐：不打断简单任务；当用户指令包含多阶段/高风险特征时，由对话界面提供“以受控步骤运行”开关或由 `assistant` 主动提议生成工作流卡片，由用户确认后启动。
5. **跨平台差异（iOS vs Android）的抽象粒度**
   - 推荐：`WorkflowSpec` 允许在单个 Step 或 `Check` 上声明 `any` 多文案，或通过 `platform` 区分专有流程；同一业务目标在 iOS 和 Android 差异较大时（如系统设置、App Store vs Play Store），鼓励拆成两份清晰的小工作流而非在单份 YAML 里写复杂嵌套分支。

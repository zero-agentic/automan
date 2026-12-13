# RPA：决定记录

按时间顺序记录和负责人一起做的决定。后面的决定会覆盖前面的；被覆盖的条目会就地标注，并指向取代它的那一条。规则的当前表述以 [design.md](design.md) 为准：新的决定先记在这里，并在同一个提交里同步到 design.md。

## 沿用的决定（2026-12-13 定稿，原 `docs/notes/deterministic-workflows.md` §8）

- **W1 存储**：每个流程单独存成一个 YAML 文件；模板和批量任务按 id 引用，开始运行时复制一份不可变的执行快照。目录随 D6 从 `~/.automan/workflows/` 改为 `~/.automan/rpa/`。
- **W2 操作组和预期对不上时的默认处理**：普通步骤默认交给 AI 接着做（`agent_fallback`），并且受这一步的保护规则和步数上限约束；敏感步骤默认直接失败，不交给 AI。
- **W3 模型优先级**：流程文件里指定的 > 设置里的 RPA 模型 > 主模型；视觉校验模型同理。
- **W4 单机对话怎么触发**：简单的单步任务照常直接跑；遇到多步或高风险的指令，先生成流程卡片，用户确认后再执行。
- **W5 落地节奏**：先完成后端（网关保护、检查、状态机、必收尾、批量隔离），再做助手工具和界面，最后做 L2 视觉校验。已全部完成。

## 2026-12-14

### D1 编辑器用「指令清单」布局

- **结论**：编辑页采用影刀 / Power Automate Desktop 那种布局：左侧指令库，中间是带行号、可以折叠的指令列表，右侧属性面板，底部问题栏。
- **理由**：流程大多由 AI 生成，用户的主要工作是审阅和微调每一个操作，指令清单最能看清每个操作的细节。
- **被否掉的方案**：
  - v1：手风琴式卡片，加右侧检查器；
  - v2：极简属性面板。用户的评价是「不好看」；
  - v3-A：卡片画布（Zapier / Power Automate 云端那种）。
- **定稿 demo**：[editor-demo.html](editor-demo.html)。

### D2 指令扩充

- **结论**：参考影刀手机指令、Power Automate Desktop、Maestro 的命令集，再按网关实际能力筛选，定为 6 组、19 条指令（design.md §5）。
- **这次不做**：循环、分支、读屏幕文字存变量、截图、打开链接、剪贴板、拖动、固定等待几秒。

### D3 视觉规则

- **结论**：
  - 只用一个强调色，不用彩色标签；
  - 不写说明性文案，文字尽量短；
  - 文字只用三档灰色；
  - 控件严格对齐到 4px 网格。
- **来源**：用户对 v1 的反馈「五颜六色让人看着就很复杂」。

### D4 扩展 `phone_batch`，加入应用操作

- **结论**：选项 1。`phone_batch` 新增 `app` 步骤（`stop`、`clear`、`uninstall`），审批行为和单独调用 `phone_app` 一致；同时给 `Op` 补上 `long_press`、`scale`、`language`。
- **否掉的选项 2**：编辑器照常显示，保存时把应用操作拆成单独的 action 步骤。问题在于用户看到的操作组和实际执行的不一致，失败处理和完成标志的生效范围也会跟着变。

### D5 batch 不支持安装

- **结论**：`app` 步骤只支持 `stop`、`clear`、`uninstall`。
- **理由**：安装要从电脑上的手机文件夹里选安装包，流程在多台手机上运行时，文件路径没法保证一致。

### D6 改名为 RPA，全量改

- **结论**：界面、Go 包、MCP 工具、助手工具、存储目录、文档、多语言文案全部从 workflow 改成 RPA 或 flow；`workflow` 这个词留给以后的编排功能。
- **理由**：这个功能还没发布过，不需要做兼容，现在改代价最小。

### D7 叫法

- **结论**：一个 RPA 定义叫 `spec.Flow`（流程），另外还有 `Step`（步骤）、`Op`（操作）、`KindBatch`（操作组）、`Run`（运行）。英文界面也叫「RPA」。
- **取舍**：英文语境下「RPA」偏企业用语，为了中英文一致，接受这一点。

### D8 按 pi 的方式拆分

- **结论**：
  - `internal/rpa/{spec,lint,edit,store,engine,ext}` 分层，用 `imports_test.go` 保证依赖方向；
  - 网关不 import rpa；
  - 编辑操作抽成纯函数包 `rpa/edit`，编辑器和助手工具共用；
  - 指令目录作为唯一来源，指令库、lint、AI 生成说明、文档都从它生成；
  - 助手工具做成扩展工厂 `ext.New(deps)`；
  - 一个文件一个概念，每个源文件配一个测试文件。
- **参考**：`~/workspace/github/pi` 的 `packages/*` 分层方式，`coding-agent/src/{core,modes,extensions}` 的分工，以及根目录 `AGENTS.md` 里 Chord v2 的代码风格。

### D9 文档和开发节奏

- **结论**：
  - 文档分四类：`design.md` 是规则的唯一权威表述，`decisions.md` 是决定记录，`slices.md` 是切片计划和 Carry-over，`slice-N.md` 是每个切片的一页规格；
  - 按纵向切片开发，每片先写规格，负责人批准后再开工，推迟的工作记进 Carry-over。
- **参考**：pi 的 `packages/chord/docs/`。

### D10 修复 `RunBatch` 不续跑的问题

- **结论**：`RunBatch` 遇到审批时，带上 `approval_id` 从停下的那一步续跑；调用时限用完时，从没做的步骤接着跑；失败的分类改为看每一步的状态码，不再匹配报错文字。
- **理由**：现在的 `callMCP` 遇到 `phone_batch` 的 `approval_pending` 不会续跑（`jobworkflow.go:581`）。加上 D4 的 `app` 步骤后，卸载每次都要审批，一碰到卸载，操作组就会失败。
- **还没定**：停在第几步怎么读出来，在 slice-1 的规格里定（design.md §10.2）。

### D11 batch 停在第几步，从元数据里读（定下 design.md §10.2）

- **结论**：选项 B。`phone_batch` 结果的 Automan 元数据（`mcp.KeptMeta`）新增 `Steps`，里面是每一步的状态、错误码和 `approval_id`。
- **理由**：
  - operator 已经通过 `keptOf` 读这份元数据，不用新开通道；
  - RPA 运行和外部 agent 走同一个 MCP 入口，审批、历史记录、`Pilot` 标记都不会出现两套行为。
- **否掉的方案**：
  - A：解析英文文本，太脆弱；
  - C：直接调用 gateway，会绕开 MCP 这一层。
- **来源**：用户授权由实现方自行决定（2026-12-14）。

### D12 属性面板用按类型区分的 Update 函数

- **结论**：`edit` 包提供 `UpdateStep`、`UpdateOp`、`UpdateCheck(flow, ref, fn)`，代替 design.md §8.3 原来写的 `Set(flow, ref, field, value)`。
- **理由**：属性面板直接修改字段，类型安全，不需要用反射，也不需要一张字段名表。

### D13 S0 实现时的调整

S0 的目标是「行为完全不变」，实现时做了以下调整，都已接受：

1. **文字和开关的匹配**：engine 不能 import gateway，所以 `engine.DeviceState` 新增 `MatchElements` 和 `CheckSwitch` 两个方法，由 operator 转调 gateway，行为不变。把匹配逻辑挪到 `internal/screen` 的工作记进 Carry-over。
2. **`engine.App`**：多了一个 `Aliases` 字段，因为「已安装」检查要按别名匹配。
3. **依赖关系**：
   - `store` 依赖 `lint`：保存前要校验；
   - `ext` 依赖 `engine`、`policy`、`screen`：分别用于运行结果、模式和屏蔽应用。
   - `imports_test.go` 精确放行这几条。
4. **`ext.Deps`**：按「助手工具能发起批量任务」的实际需要调整为 `Mode(arg)`、`ProposeParams()`、`Propose(api, Proposal)`，不再是草图里的 `Target()`。`New` 返回 `extensions.Extension`，因为 harness 里没有 `Factory` 这个类型。

另外两处：`MarshalYAMLBytes` 保留原名，否则会和 yaml 库的接口重名；新流程的 id 前缀从 `wf-` 改为 `rpa-`。

### D14 S1 实现时的调整

1. **输入文字用 `append`，去掉 `clear`**：`phone_type` 默认就会替换输入框里的文字，`phone_batch` 也不接受 `clear` 字段，所以原来带 `clear: true` 的操作都会出错。`Op.Clear` 改成 `Op.Append`，对应 batch 的 `append`。
2. **指令目录只收操作**：步骤和检查的指令留给 S3 的指令库。检查的必填字段仍由 lint 的 check 规则负责。
3. **Ref 的写法**：弹窗的下标放在 `Ref.Step`。步骤自带的开始前检查没有单独的下标，写进 `Field`，例如 `precheck[0].app`。
4. **工具名必须准确**：`phone_tap` 这类带前缀的写法报 `unknown_op`。生成说明里只用指令目录里的名字。
5. **截断续跑有上限**：同一步连续被截断 3 次，就按 system 错误失败，不会无限循环。
6. **app 操作的 `not_found` 不算对不上**：应用没装时 app 操作返回 `not_found`，按 business 失败处理，不交给 AI；只有 `missed`、`unchanged`，或按文字找元素的操作返回 `not_found`，才算 mismatch。

### D15 S2 实现时的调整

1. **`NewItem` 只接受操作指令**：指令目录仍然只收操作（D14 第 2 条），所以 `NewItem` 只生成操作；新建步骤和检查由调用方直接写 `Item{Step: …}` / `Item{Check: …}`。`NewItem` 看不到流程，没法保证 ID 不重复，所以新步骤的 ID 改由 `Drop` 用 `NewStepID` 生成（ID 为空或已被占用时）。
2. **`Unfold` 要传入流程**：签名是 `Unfold(f, folds, ref) Folds`，因为只有查流程才能从 `ref` 找到步骤 ID；返回新的 `Folds`，同时展开所在的分组（开始前检查或收尾）。

### D16 流程可以带着问题保存，运行时才拒绝

- **结论**：`store.Save` 不再做 lint 检查，只校验 id 并原子写入。`store` 也就不再依赖 `lint`，D13 第 3 条中的这一项作废。编辑器每次修改都会自动保存，问题栏列出还没填完的地方。
- **理由**：新插入的指令大多还没填完。如果保存前要求 lint 通过，自动保存几乎每次都会失败，离开页面时编辑就丢了。真正需要拦住的是运行：试跑、批量任务、MCP 的 `phone_rpa_run` 在运行前都会 lint，有错误就拒绝。助手的 `rpa_save` 和 AI 生成仍然要求先通过 lint 才保存。
- **来源**：S3 实现时发现（2026-12-14），由实现方决定。

### D17 拖动浮层用 MyGo 默认的元素副本（定下 design.md §13.2）

- **结论**：不自定义拖动浮层，跟随指针的是 MyGo 默认的元素副本（不透明度 0.75）。
- **理由**：MyGo 在窗口内拖动值（`Element.Drag` / `DragFrom`）时，没有公开的预览接口。能多画东西的 `dragShower` 是未导出的接口；`transfer.DragOptions.Preview` 只用于拖到别的应用的系统拖动（`DragData`）。
- **连带的调整**：副本是从原行画出来的，原行变淡的话副本也会跟着变淡。所以原行不变淡，而是留成灰底的空位；拖动步骤时，它下面的行变淡。
- **来源**：S4 实现时查 MyGo 源码确认（2026-12-14），由实现方按 slice-4 的规则决定。

### D18 `phone_rpa_run` 立刻返回任务 id，只在需要时要求模型（定下 design.md §12）

- **结论**：
  1. `phone_rpa_run` 做完同步检查（Ask Automan 开着、流程能解析或存在、lint、需要时有模型、手机能认领）后就启动流程，立刻返回任务 id。外部 agent 用现有的 `phone_task_status`、`phone_task_wait`、`phone_task_cancel`、`phone_task_list` 跟进，不新增工具；`phone_task_steer` 返回 `unsupported`。流程在 Runner 的生命周期上运行，不随 MCP 请求结束；任务只属于发起的 agent。取消时，只要有步骤已经连上手机，收尾照常执行；还没连上（比如 agent 第一次连接还在等人同意）就不收尾，免得再问一次。流程里 AI 步骤的子运行不算这个 agent 的任务，只能通过流程的任务跟进。
  2. 新增 `spec.Flow.NeedsAgentModel()` 和 `NeedsVerifier()`：前者在有 AI 步骤、或有按 W2 默认值或显式设置会交给 AI 的操作组时为真；后者在任何位置有 `visual_assert` 时为真。试跑、批量任务和 MCP 都按同一条规则：需要 AI 模型而它解析不到，或需要视觉校验模型而它（按 W3，最后回落到 AI 模型）解析不到时，才拒绝（`ErrNoModel`）。
- **理由**：原来要等流程跑完才答复，可能超过 MCP 客户端大约 60 秒的超时，而其他工具都在 45 秒内答复；没有模型时一律拒绝，挡住了完全确定性的流程。
- **来源**：S5 验收时发现，负责人定下方案（2026-12-14）。

### D19 新建弹窗改成「一句话开始」，不再选平台

- **结论**：新建弹窗用原型方案 A：一个输入框，加上示例、最近的对话和「空白流程」，不再分三个页签。平台不在新建时选：从对话生成时，取那次对话所用手机的平台；从描述生成时，只有描述里明确提到 iPhone / iOS 或 Android 才设置，否则是「不限」。之后可以在编辑器的「触发」面板里修改。空白流程直接新建，名字是「未命名流程」，不再先问名字。规格见 [new-dialog.md](new-dialog.md)。
- **理由**：流程大多由 AI 生成（D1），一句话描述和从对话生成都应该一步就能做到。平台大多可以推断出来，新建时选平台只是多一步。
- **来源**：负责人选定方案 A（2026-12-14）。

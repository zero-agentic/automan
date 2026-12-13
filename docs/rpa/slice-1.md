# S1：指令目录 + batch 应用操作（规格）

状态：**已批准**（负责人授权由实现方定稿，2026-12-14）。和 [slices.md](slices.md)（S1 一节）、完整的 [design.md](design.md)（重点是 §4.3、§5、§6、§7、§9.4、§10.2、§11.2）、[decisions.md](decisions.md)（D2、D4、D5、D10、D11）一起，作为开发 S1 的依据。在 S0 的基础上做。

## 做完后能做到什么

- 一个流程的操作组里写 `{tool: app, action: uninstall, app: X}`：运行时先停下等人批准，批准后接着把整组跑完。关闭应用、清除数据同理。
- 长按（`long_press`）、双指缩放（`scale`）、打开应用时指定语言（`language`）可以写进流程，并且能正确执行。
- lint 用新的错误码，每条诊断都带上 `spec.Ref`，指明问题出在哪里。
- AI 生成流程时用的说明，从指令目录自动生成。

## 分两部分开发

### A. 网关 + MCP（不依赖 S0，可以单独做）

1. **`internal/gateway/appchange.go`**：
   - `Session.App` 拆成两层：外层负责拿锁、调用时限、`finish`；内层 `(g *Gateway) appAct(ctx, l *lease, c Call, req AppRequest) *Result`，从 `gate` 开始，一直执行到返回结果为止（design.md §6.3）。
   - `phone_app` 单独调用时的行为、历史记录、报错文案都保持不变。
2. **`Action.AppAction string`**（`pipeline.go`）：
   - `check` 和 `checkStep`：`Tool == "app"` 时，`AppAction` 必须是 `stop`、`clear` 或 `uninstall`，`App` 不能为空。
   - app 步骤不能带 `find`、`role`、`until`、`max_swipes`、`any`、`gone`、`area`、`timeout_ms`、`ref`、`x`、`y`、`text`，否则报 `invalid_argument`。
   - app 步骤可以带一个 `if_*` 条件。确认 `stepGate` 对 `app` 生效：条件不满足时跳过这一步，结果为 settled + skipped，和其他工具一致。
3. **batch 循环**（`agent.go` 的 `Session.batch`）：
   - 新增 `case a.Tool == "app":`，走 `appAct`，并把它的耗时计入 `longest`。
   - 「哪些情况停下」、续跑提示的文案都沿用现有规则。
   - `batchOnly`、`MaybeSecretSteps`、`markSecret` 对 app 步骤都不需要特殊处理。核对一遍，确认它们不会误判。
4. **MCP `internal/mcp/tools.go`**：
   - 步骤结构新增 `Action string json:"action,omitempty"`，`enum` 限定为 `stop`、`clear`、`uninstall`；
   - `stepTools` 加上 `app`、`phone_app`；
   - 把 `st.Action` 映射到 `gateway.Action.AppAction`，`Tool` 去掉 `phone_` 前缀；
   - 描述里补一句：app 步骤可以关闭、清除、卸载应用，和 `phone_app` 一样会先问人，遇到 `approval_pending` 时按 batch 的规则续跑。
5. **结构化步骤结果（D11）**：
   - `internal/mcp` 的 `KeptMeta` 新增 `Steps []BatchStepMeta`，`BatchStepMeta{Status, Error, ApprovalID, Outcome string}`，按 `Result.Steps` 的顺序一一对应，只有 `phone_batch` 的结果才填。
   - `Outcome` 说明这一步具体是怎么结束的：`done`、`skipped`、`missed`（find / until / wait_for 没匹配上）、`unchanged`（点了开关但状态没变）、`cut`（被调用时限截断）、`pending`（等审批）、`failed`。
   - batch 中途被「停止」或「暂停」时，结果里仍然保留已经执行过的步骤。
   - 看 `render.go` 里写入 `MetaKey` 的地方，按同样的方式写入。注意：如果 `MetaKey` 现在只在 Pilot / kept 的情况下才写入，就改成 `phone_batch` 结果总是带上 `Steps`，同时不改变 `KeptMeta` 其他字段的现有条件。
6. **测试**：
   - `batchstep_test.go`（或新建 `batchapp_test.go`）：
     - batch 里关闭应用能完成；
     - 卸载停在 `approval_pending`，带上 `approval_id` 从这一步续跑后完成；
     - 只读模式下被拒绝；
     - `if_shown` 条件不满足时跳过；
     - app 步骤带上 `find` 时报 `invalid_argument`；
     - `action` 非法时报 `invalid_argument`。
   - `internal/mcp` 里：`Steps` 元数据的内容和顺序；重新生成 `testdata/tools.json`。
7. **文档**：
   - `docs/mcp.md` 中 `phone_batch` 的部分；
   - `docs/notes/apps.md` 加一节「在 phone_batch 里」；
   - `docs/notes/gateway.md` 如果有 batch 工具列表，一起更新。

### B. rpa / operator（依赖 S0）

1. **`rpa/spec/op.go`**：`Op` 新增 `Action`、`Language`、`LongPress`、`Scale` 四个字段；`ToMap` 写出 `action`、`language`、`long_press`、`scale`。
2. **`rpa/spec/ref.go`**：`Ref{Section Section; Step, Op, Check int; Field string}`，`Section` 取值为 `flow`、`preflight`、`popups`、`steps`、`teardown`，没用到的下标为 -1。
3. **`rpa/spec/catalog.go`**：`Command`、`Group`、`Commands()`、`CommandOf(Op)`，按 design.md §5 的表格定义。
   - 包含 `Roles` 和 `Keys` 两组可选值。
   - 在 `internal/mcp` 的测试里断言：`spec.Roles` 等于 `gateway.RoleNames()`，`spec.Keys` 等于 `gateway.KeyNames()`。spec 包本身不 import gateway。
4. **`rpa/lint`**：
   - 新增 `unknown_op`、`op_missing_field`、`op_bad_value`、`op_two_conditions`、`check_missing_field`。
   - 旧码 `batch_op_no_tool` 并入 `unknown_op`；`check_missing_app`、`check_missing_text`、`check_missing_switch`、`check_missing_prompt` 合并成 `check_missing_field`。
   - 每条 `Diagnostic` 都填上 `Ref`。
   - 错误码改成类型化的常量（`codes.go`），每个码至少一个测试用例。
   - 取值范围：`scale` 在 `gateway.MinPinchScale`–`MaxPinchScale` 之间（数值写在 catalog 里，由 mcp 的测试核对），`max_swipes` 在 1–`MaxUntilSwipes` 之间，`timeout_ms` 在 0–45000 之间。
5. **`rpa/engine`**：
   - `BatchResult{Status BatchStatus; Class ErrorClass; StoppedAt int; Message string}`，`BatchStatus` 取值为 `done`、`mismatch`、`failed`。
   - `executeOnce` 改用 `Status` 判断，不再看 `Mismatch bool`。
6. **operator `rpa_runtime.go` 的 `RunBatch`（D10）**：
   - 从 `keptOf(res).Steps` 读出每一步的结果。
     - 最后一步的 `Outcome` 是 `pending`：从这一步开始，把 `approval_id` 加到这一步上，重新调用 `phone_batch`，循环直到没有待审批的步骤。
     - 最后一步的 `Outcome` 是 `cut`：从这一步重新调用；如果最后一步是 `done`，但步骤数少于总数，就从下一步接着调用。
   - 失败分类看最后一步的 `Outcome` 和状态码：
     - `missed`、`unchanged`，或状态码 `not_found` → `mismatch`；
     - `blocked_by_policy`、`scope_denied`、`approval_denied` → `policy`；
     - 其他按 `classifyPhoneResult` 处理。
   - 删除匹配报错文字的那段代码。
   - `callMCP` 里对 `phone_batch` 的特殊处理保留：batch 的续跑由 `RunBatch` 自己负责。
   - 测试：用一个假的 MCP 客户端，覆盖续跑、时限用完后接着跑、三种失败分类。
7. **`rpa_gen.go`**：
   - 提示词里 `batch` 那一段，从 `spec.Commands()` 生成：列出每条指令的 `tool`、必填字段、可选字段、条件的写法。
   - 规则改为：卸载、关闭、清除数据，用操作组里的 `app` 操作；只有 `phone_device` 才用 `kind: action`；能确定的点击、输入、等待，用操作组。
   - 提示词测试的 golden 文件用 `-update` 重新生成。
8. **`rpa/ext` 的 `rpa_promote_step`**：生成的操作必须能通过新的 lint。

## 验收

1. `go build ./...`、`go vet ./...`、`go test ./internal/gateway/... ./internal/mcp/... ./internal/rpa/... ./internal/operator/... ./apps/desktop/...` 全部通过。
2. `TestOnboardingExampleParsesAndLints` 仍然通过：示例里的卸载如果是 `kind: action` 加 `phone_app`，改成操作组里的 `app` 操作；lint 不能有任何 error。
3. 提交信息：
   - A 部分：`feat(gateway): run app stop, clear and uninstall in phone_batch`
   - B 部分：`feat(rpa): add command catalog, op fields and batch resume`

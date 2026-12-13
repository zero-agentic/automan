# S0：改名 + 拆包（规格，待负责人批准）

状态：**已批准**（负责人，2026-12-14）。和 [slices.md](slices.md)（S0 一节）、完整的 [design.md](design.md)、[decisions.md](decisions.md)（D6、D7、D8）一起，作为开发 S0 的唯一依据。没有承接任何 Carry-over。

## 做完后能做到什么

行为完全不变，变的只是名字和包结构：

- 侧边栏显示「RPA」，页面里用「流程」这个词；
- MCP 工具变成 `phone_rpa_list` / `phone_rpa_run`；
- 流程文件存在 `~/.automan/rpa/`；
- 代码在 `internal/rpa/{spec,lint,store,engine,ext}`，由 `imports_test.go` 保证依赖方向。

不改任何业务逻辑。新的错误码、`Op` 的新字段、`rpa/edit` 包、新编辑器都不在这一片里。

## 1. 包拆分（`internal/workflow` → `internal/rpa`）

全部用 `git mv` 加小范围编辑完成，保留 git 历史。每个新文件的第一行写一句注释，说明这个文件做什么。

| 新文件 | 内容（来自） |
|---|---|
| `rpa/spec/flow.go` | `Flow`（原 `Spec`）、`Input`、`Clone`、`SpecVersion` → `Version` |
| `rpa/spec/step.go` | `Step`、`Kind`、`Agent`、`Action`、`Handoff`、`EffectiveBatchMismatch`、`Label`，以及 `OnFailure*`、`Mismatch*` 常量 |
| `rpa/spec/op.go` | `Op`（原 `BatchOp`）、`ToMap` |
| `rpa/spec/check.go` | `Check`、`CheckKind` |
| `rpa/spec/guard.go` | `Guard`（原 `StageGuard`）、`Merge`、`ToPolicy`、`dedupStrings` |
| `rpa/spec/popup.go` | `Popup`、`Preflight` 和它们的常量 |
| `rpa/spec/yaml.go` | `ParseYAML`、`MarshalYAML` |
| `rpa/lint/lint.go` | `Lint`、`Diagnostic`、`Severity`、`Options`（来自 `lint.go`；错误码保持原样，S1 再整理） |
| `rpa/store/store.go` | `Store`、`OpenStore`、`ValidID`、slug |
| `rpa/engine/engine.go` | `Engine`（原 `Executor`）、`Run`、收尾、隔离 |
| `rpa/engine/step.go` | `runStep`、`executeOnce`、`mergeAgentUsage` |
| `rpa/engine/popups.go` | `checkPopups` |
| `rpa/engine/runtime.go` | `Runtime` 接口、`DeviceState`、`App`（新增，取代 `gateway.InstalledApp`）、`VisualVerifier` |
| `rpa/engine/result.go` | `ErrorClass`、`Outcome`、`StepStatus`、各类 `*Result`、`StepReport`、`Event`、`Result`（原 `RunResult`）、`classifyErr` |
| `rpa/engine/verify.go` | `EvaluateChecks`、`EvaluateCheck`，以及匹配用的辅助函数 |
| `rpa/ext/*.go` | 见第 2 节 |
| `rpa/imports_test.go` | 依赖方向，规则见 design.md §3.1 |

**测试**：`workflow_test.go`（481 行）按被测的源文件拆到对应包里，一个源文件对应一个测试文件。`TestDocExampleYAMLParsesAndLints` 现在读的是旧文档第 6 节的示例，改为读 `rpa/lint/testdata/iphone-onboarding.yaml`（示例原样搬过去），测试名改成 `TestOnboardingExampleParsesAndLints`。

**engine 不再依赖 gateway**：`engine.App{ID, Name string}` 只包含 `verify.go` 实际用到的字段；`operator` 在 `rpa_runtime.go` 里把 `gateway.InstalledApp` 转换成 `engine.App`。

## 2. 助手工具搬进 `rpa/ext`

`operator/workflowtools.go`（571 行，`stretch` 的方法）→ `rpa/ext`：

| 文件 | 内容 |
|---|---|
| `ext.go` | `New(deps Deps) extensions.Factory`，注册 7 个工具；`Deps` 接口 |
| `list.go` | `rpa_list`、`rpa_get` |
| `validate.go` | `rpa_validate`、`rpa_save` |
| `propose.go` | `rpa_propose` |
| `inspect.go` | `rpa_inspect_run`，以及读取对话记录 |
| `promote.go` | `rpa_promote_step` |

```go
// Deps is what the RPA tools need from the conversation that loads them.
type Deps interface {
	Store() *store.Store
	Blocked() []string                              // r.opt.Blocked
	DatasetColumns(nameOrID string) ([]string, bool) // r.opt.Datasets + r.tableNamed
	Run(jobID string) (Run, bool)                   // r.Job 转成 ext.Run
	Transcript(convID string) (Transcript, bool)    // r.Conversation 转成 ext.Transcript
	Mode() policy.Mode                              // stretch.taskMode
	Target() []string                               // stretch.jobTarget
}
```

- `ext.Run`、`ext.Transcript` 只包含工具实际读到的字段。
- operator 新增 `rpa_ext.go`：用 `stretch` 实现 `Deps`，并在原来调用 `workflowsExtension` 的地方改成加载 `ext.New(...)`。
- 7 个工具的行为、参数、返回文本都不变，只改名字（design.md §11.1）。
- 工具名常量从 `toolnames.go` 移到 `rpa/ext`。

## 3. operator、gateway、policy、其他包

- `jobworkflow.go` → `rpa_runtime.go`（`workflowRuntime` → `rpaRuntime`、`callMCP`、`classifyPhoneResult`）和 `rpa_job.go`（`beginWorkflow` → `beginFlow`、`finishWorkflowLocked` → `finishFlowLocked`、`rowVars`、`stepVarsForRow`）。
- `workflow_ext.go` → `rpa_contract.go`；`workflow_gen.go` → `rpa_gen.go`；`visual_verifier.go` → `rpa_verifier.go`。
- `Runner.Workflows()` → `RPA()`，`RunWorkflow` → `RunFlow`，`SetWorkflowModels` → `SetRPAModels`，`resolveWorkflowConfig` → `resolveFlowConfig`，`opt.Workflows` → `opt.RPA`。
- `ErrWorkflow` / `ErrNoWorkflow` → `ErrFlow` / `ErrNoFlow`，错误文案改为 `invalid flow` / `no such flow`。
- `JobSpec.WorkflowID` / `Workflow` → `FlowID` / `Flow`（JSON 键 `flow_id` / `flow`）；`Title()`、`check()` 里对应的判断一起改。
- `schedule.Schedule.Workflow` → `Flow`（JSON 键 `flow`），注释和报错文案一起改。
- `home.Workflows()` → `home.RPA()`，目录 `rpa`。
- `internal/gateway`（`api.go`、`stage.go`、`state.go`）和 `internal/policy`（`appchange.go`、`policy.go`、`stage.go`）：只改注释和报错文案里的 "workflow step"，改成 "RPA step"。`Stage*` 这些名字保留，它们是网关的通用概念。
- 设置项：`options.go` 的 `WorkflowModel` → `RPAModel`（设置文件里的 JSON 键随之改变，旧值不迁移，用户需要重新选一次）；`app.go` 里对应的调用一起改。

## 4. MCP

- `internal/mcp/workflows.go` → `rpa.go`：`addWorkflowTools` → `addRPATools`，工具名改为 `phone_rpa_list` / `phone_rpa_run`，入参 `workflow_id` → `flow_id`，`yaml` 的说明里 `WorkflowSpec` → `flow`，描述里 "deterministic guided workflow" → "RPA flow"。
- `workflows_test.go` → `rpa_test.go`；重新生成 `testdata/tools.json`，用生成该快照的那个测试的更新方式。
- `server.go` 里注册的地方。

## 5. 桌面端

- 文件：`workflows.go` → `rpa_list.go`，`workflownew.go` → `rpa_new.go`，`workflowdetail.go` → `rpa_editor.go`（这一片只改名，S3 再重写），`workflowrun.go` → `rpa_run.go`，`workflowcard.go` → `rpa_card.go`，测试文件同样处理（`workflows_shots_test.go` → `rpa_shots_test.go`）。
- 标识符：`workflowsShared` → `rpaShared`，`a.wf` → `a.rpa`，`wf*` 前缀的函数、样式、路由改成 `rpa*`，`workflow.Spec` → `spec.Flow`，以此类推。
- locales（en / zh-Hans / ja）：
  - 所有 `wf*` 键改成 `rpa*`；`jobsErrWorkflow`、`jobsErrNoWorkflow`、`jobsWorkflowSteps`、`jobsWorkflowTeardown`、`settingsWorkflowModel`、`sendWorkflow`、`sendWorkflowNone` 换成对应的 `Flow` / `RPA` 名字。
  - 文案方面：
    - 侧边栏和标题：「RPA」；
    - 一个定义：中文「流程」，英文 "flow"，日文「フロー」；
    - 把中文原来的「工作流」统一改掉。
  - 用 `go tool mygo generate apps/desktop/cmd/automan` 重新生成 `catalog_gen.go`；`go test ./apps/desktop/cmd/automan/locales` 和 `go tool mygo i18n check apps/desktop/cmd/automan` 都要通过。
- `apps/desktop/cmd/automan/app.go`：`workflow.OpenStore(home.Workflows())` 等 2 处。

## 6. 提示词和文档

- `internal/operator/agents/assistant.md` 和 golden 文件 `testdata/operator/assistant.txt`：改用 RPA、流程和新的工具名。golden 文件用 `go test ./internal/operator -run <对应测试> -update` 重新生成（`harness/golden.Update`）。
- `rpa_gen.go` 的提示词：`WorkflowSpec` → `flow`，其他内容不变（S1 再改成从指令目录生成）。
- 删除 `docs/notes/deterministic-workflows.md`。它的引用只有上面那个测试，已经在第 1 节处理。

## 7. 不改的地方

下面这些「workflow」不是 RPA 功能，保持原样：

- `.github/workflows/*`，以及文档、脚本里指 GitHub Actions 的 "release workflow"、"update workflow"：`docs/RELEASING.md`、`docs/mcp.md`、`docs/notes/{platform,updates,companion,android-app,android,windows-dev,agents,iphone-app}.md`、`scripts/*.sh`、`scripts/release/*`、`Makefile`、`apps/android/companion/app/build.gradle.kts`、`internal/update/helper_test.go`、`internal/driver/android/adb/packaged_test.go`。
- iOS 快捷指令的链接协议 `workflow://`、`workflow<id>://`：`internal/policy/links.go`、`links_test.go`、`docs/notes/ios.md`、`docs/notes/gateway.md`。
- `apps/desktop/cmd/automan/automan`：这是一个被 git 跟踪的编译产物，不在这一片的范围内；要不要清理由负责人决定。

## 8. 验收

1. `go build ./...`、`go vet ./...`、`go test ./...` 全部通过；`go test ./internal/rpa/...` 里包含 `imports_test.go`。
2. 下面这条命令没有任何输出：

   ```sh
   git grep -n -i workflow -- ':!.github' ':!docs/RELEASING.md' ':!docs/mcp.md' ':!docs/notes/gateway.md' ':!docs/notes/platform.md' ':!docs/notes/updates.md' \
     ':!docs/notes/companion.md' ':!docs/notes/android-app.md' ':!docs/notes/android.md' ':!docs/notes/windows-dev.md' \
     ':!docs/notes/agents.md' ':!docs/notes/iphone-app.md' ':!docs/notes/ios.md' ':!scripts' ':!Makefile' \
     ':!apps/android' ':!internal/update' ':!internal/driver/android/adb' ':!internal/policy/links.go' \
     ':!internal/policy/links_test.go' ':!apps/desktop/cmd/automan/automan' ':!docs/rpa'
   ```

3. `AUTOMAN_SCREENSHOTS=… go test ./apps/desktop/ui -run TestRPAScreenshots`：截图和改名前逐张对比，只有文案不同，布局没有变化。截图要负责人看过。
4. 在真实应用里：打开侧边栏「RPA」，新建一个流程，保存后文件出现在 `~/.automan/rpa/`，试跑一行，运行记录正常显示。
5. 提交信息：`refactor(rpa): rename workflows to RPA and split packages`。

## 9. 风险

- **diff 很大**：约 70 个 Go 文件，另外有 3 个 locales 文件和生成的 catalog。用 `git mv` 保留历史，方便审查时按文件看出「只是改名」。
- **`rpa/ext` 是唯一一处会动结构的地方**：工具从 `stretch` 的方法改成接收 `Deps` 的函数。审查时逐个工具核对：参数、返回文本、错误分支，都要和改之前一致。
- **用户的设置会丢一项**：设置里的「工作流默认模型」会被清空（D6：不做兼容）。

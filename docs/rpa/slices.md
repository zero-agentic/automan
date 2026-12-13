# RPA：切片计划

状态：已批准（负责人，2026-12-14），持续更新。规则在 [design.md](design.md)，本文档只说明每个切片做什么，以及在「Carry-over」一节里记录各切片推迟到后面的工作。

## 为什么按切片做

按层从下往上做，下层只能去猜上层要什么，最后容易长出没有人用的通用机制。切片是一个功能穿过它需要的每一层的最薄的一条路，这样从第一行代码开始，每个接口都有真实的调用方。后面的切片会改前面写的代码：等真实需求出现再改是正常的，不要提前猜。（照搬 pi `packages/chord/docs/slices.md` 的做法。）

每个切片的流程：

1. 写一页规格 `slice-N.md`。写明做完后能做到什么，以及它承接了 Carry-over 里的哪些条目。如果 design.md 里有「待决定」块要在这一片里定下来，就在规格里给出选项和倾向。
2. 负责人批准规格。
3. 开发。
4. 审查未提交的代码：对照规格、本文件和完整的 design.md，逐条核对。
5. 修复审查发现的问题。
6. 负责人看未提交的 diff，然后提交。

开发者和审查者都要通读三份文档：切片规格、本文件、完整的 design.md。规格里引用的章节号只是为了方便定位，不代表只需要读那几节。推迟的工作，在同一个提交里写进下面的 Carry-over，放在负责完成它的那一片下面。

每片收尾都要跑：`go build ./...`、`go vet ./...`、涉及到的包的测试、`internal/rpa/imports_test.go`。界面有变化的切片还要重新生成截图（`AUTOMAN_SCREENSHOTS`），截图要人看过。

## 现状

六个切片都已完成（2026-12-14）。验收记录在 [slice-5.md](slice-5.md) 末尾。

| 切片 | 提交 |
|---|---|
| S0 改名 + 拆包 | `4ea03151` |
| S1 指令目录 + batch 应用操作 | `762a917e`、`550c5a17` |
| S2 编辑模型 | `72a68cf9`、`d647a344` |
| S3 编辑器：列表 + 属性面板 | `29516615` |
| S4 编辑器：拖拽和键盘 | `2246e30e` |
| S5 收尾 | `b281a8eb`、`1f95c45f`、`acc0d15c`，以及本次验收记录的提交 |

另外侧边栏的 RPA 图标是负责人选定的 R4「眨眼机器人」（`icRPA`），和 agent 的 `robot_line` 区分开。编辑器 demo：[editor-demo.html](editor-demo.html)。

## 切片

### S0 改名 + 拆包

**做完后能做到什么**：行为完全不变。代码、接口、存储、文案、文档里都不再出现 workflow；`internal/rpa/*` 按 design.md §3 分好层，`imports_test.go` 通过。

- 按 design.md §14 的改名清单逐项改。
- 把 `internal/workflow` 拆进 `rpa/spec`、`rpa/lint`、`rpa/store`、`rpa/engine`，一个文件一个概念。
- 去掉 engine 对 gateway 的依赖：`engine.App` 替换 `gateway.InstalledApp`，由 operator 负责转换。
- 把 `operator/workflowtools.go` 搬进 `rpa/ext`，做成扩展工厂，依赖通过 `ext.Deps` 传入。
- 删除 `docs/notes/deterministic-workflows.md`，并更新引用它的地方。
- **检查**：`git grep -i workflow` 除了 CI 相关的地方，没有任何匹配；全部测试通过；截图和改名前一致，只有文案不同。

### S1 指令目录 + batch 应用操作

**做完后能做到什么**：AI 生成的流程能在操作组里关闭、清除、卸载应用。卸载时停下等审批，批准后接着跑完整个组。长按、缩放、打开应用时指定语言都能用。lint 输出新的错误码。

- 网关：`phone_batch` 新增 `app` 步骤，`Session.App` 拆出 `appAct`（design.md §6）。
- MCP：`batchIn.action`、`stepTools`，重新生成 `tools.json`，更新 `docs/mcp.md` 和 `docs/notes/apps.md`。
- `spec`：`Op` 补 `action`、`long_press`、`scale`、`language` 四个字段；新增 `catalog.go`。
- `lint`：新增 `unknown_op`、`op_missing_field`、`op_bad_value`、`op_two_conditions`、`check_missing_field`，并合并旧的错误码；所有诊断带上 `spec.Ref`。
- `engine`：`BatchResult` 改成结构化结果，带 `StoppedAt`。
- operator：`RunBatch` 遇到审批续跑、时限用完接着跑，失败分类看状态码（D10）；AI 生成用的说明从指令目录生成。
- 这一片要定下 design.md §10.2 的「待决定」。

### S2 编辑模型

**做完后能做到什么**：`rpa/edit` 完成，测试覆盖 design.md §8.2 落点表的每一行，以及 §8.3、§8.4 的全部操作。`rpa_promote_step` 改为用 `edit.Drop` 写入。

- `outline.go`、`drop.go`、`ops.go`、`history.go`。
- 新建步骤时生成稳定的 ID；折叠状态按 ID 记录。

### S3 编辑器：列表 + 属性面板

**做完后能做到什么**：新的指令清单编辑器替换旧的 `workflowdetail.go`，可以编辑所有字段，问题栏点一条能跳到对应位置。这时还不能拖拽，但可以通过指令库单击插入、工具栏按钮和右键菜单完成全部编辑。

- `rpa_editor.go`（布局）、`rpa_library.go`、`rpa_lines.go`、`rpa_panel.go`（按指令类型分段）、`rpa_problems.go`。
- 界面上的诊断文案按错误码取 locales 里的 `rpaLint<Code>`。
- 截图：编辑器默认状态、选中一个操作、有问题时，浅色和深色各一套。

### S4 编辑器：拖拽和键盘

**做完后能做到什么**：demo 里的全部交互：指令库拖入、拖动排序（包括跨操作组）、插入线、自动滚动、命令面板、右键菜单的快捷键、design.md §13.2 键盘表的每一项、撤销/重做。

- `rpa_drag.go`（MyGo 的 `Drag`、`OnDragMove`、`OnDrop`）、`rpa_keys.go`、`rpa_palette.go`。
- 这一片要定下 design.md §13.2 的「待决定」（拖动浮层）。
- 截图：拖动中、命令面板、右键菜单。

### S5 收尾

**做完后能做到什么**：对外文档、助手提示词、AI 生成说明都和新的指令目录一致；用一个真实流程端到端跑通一遍。

- `internal/operator/agents/assistant.md` 和它的 golden 文件。
- `docs/mcp.md` 中关于 RPA 的部分。
- 人工验收：用一台真机，从一段描述生成流程，在编辑器里调整，试跑一行，再批量跑三行。

## Carry-over

各切片推迟到后面的工作，记在负责完成它的那一片下面。负责的那一片，规格和实现都要包含这里列出的每一条。

### S1

（暂无）

### S2

（暂无）

### S3

（暂无）

### S4

（暂无）

### S5

- （来自 S0）有 3 个截图测试在改名前后都失败，只在设置了 `AUTOMAN_SCREENSHOTS` 时运行。原因已查清，都是 MyGo 1.0 迁移（`9df6c6a4`）带进来的，和环境无关：
  - `TestGatewayScreenshots`：已修复（`1f95c45f`）。原来等的是全局的 `ga.history`，活动列表还在加载就点击了；现在等界面上出现对应文字。
  - `TestRemoteAgentsTailnetScreenshots`：已修复（`1f95c45f`）。原来写死了英文文案，日文下超时；现在用 `locales.RemoteTailnetCommandLabel()`。
  - `TestJobScreenshots`：已修复（负责人要求）。原因是 `writeBackBanner` 只在挂载时读一次任务，之后只在任务阶段变化时才重建，所以任务列表还没加载完就打开任务页时，写回横幅永远不会出现。现在横幅按任务 id、数据集和字段重建，`TestWriteBackFollowsTheJob` 覆盖这个场景。
- （S5 验收时发现）`phone_rpa_run` 要等整个流程跑完才返回，可能超过 MCP 客户端大约 60 秒的超时，而其他工具都在 45 秒内答复。去向：已修复（D18），立刻返回任务 id，用 `phone_task_*` 跟进。
- （S5 验收时发现）没有配置模型时，`phone_rpa_run` 一律拒绝运行，即使流程里没有 AI 步骤。去向：已修复（D18），只有 `Flow.NeedsModel()` 为真时才要求模型。

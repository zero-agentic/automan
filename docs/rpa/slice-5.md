# S5：收尾（规格）

状态：**已批准**（负责人授权由实现方定稿，2026-12-14）。依据：[slices.md](slices.md)（S5 一节）、完整的 [design.md](design.md)。在 S4 的基础上做。

## 做完后能做到什么

- 对外文档、助手提示词、AI 生成说明，都和指令目录、新的叫法一致。
- 用一个真实流程把整条链路走一遍，结果记录在本文件末尾的「验收记录」里。

## 内容

1. **`internal/operator/agents/assistant.md`**：
   - 讲清楚什么时候建议用户把任务做成 RPA 流程；
   - `rpa_*` 工具的用法；
   - 优先用操作组、只在界面不确定时用 AI 步骤；
   - 卸载、关闭、清除数据用 `app` 操作。
   - 改完后用 `-update` 重新生成 golden 文件。
2. **`docs/mcp.md`**：`phone_rpa_list` / `phone_rpa_run` 的说明，以及 `phone_batch` 的 app 步骤（S1 已经写过的，在这里核对一遍）。
3. **`docs/rpa/slices.md`**：
   - 「现状」一节改成六个切片都已完成，列出每片的提交；
   - Carry-over 中还没处理的条目，逐条写明去向。
4. **端到端验收**（能做到哪一步就做到哪一步，做不到的要写明原因）：
   1. `go build ./...`、`go vet ./...`、`go test ./...`；
   2. 启动桌面端，按 `docs/WORKING.md` / `docs/notes/client.md` 里的启动方式：打开 RPA，新建一个空白流程，在编辑器里用拖拽、命令面板、键盘加上「打开应用 → 点击 → 等待出现 → 完成标志」，保存后确认 `~/.automan/rpa/<id>.yaml` 的内容；
   3. 如果有已连接的手机（`adb devices` 或应用里的手机列表），试跑一行，确认运行记录正常；没有手机就写「未验证：没有连接的手机」；
   4. 用 `phone_rpa_list` 确认 MCP 能列出这个流程，可以用 `internal/mcp` 的测试工具，或者本地的 MCP 客户端。
5. **提交信息**：`chore(rpa): update prompts and docs for RPA`。

## 验收记录

2026-12-14，分支 `feat/workflows`，HEAD `2246e30e`。

### 1. 构建、vet、测试

- `go build ./...`：通过。`go vet ./...`：通过。
- `go test ./...`：只有 `internal/operator` 的 `TestLoopCancelMidTurn` 失败一次（`loop_test.go:381`，`t2` 的结果是 `stopped · Pixel 9 …`，不是预期的 `error: …`）。这次跑的时候机器同时在编译 e2e 版本。单独跑 `-count=200` 和整包重跑都通过，是负载下的时序问题，和 RPA 无关。
- `TestJobScreenshots` 只在设置 `AUTOMAN_SCREENSHOTS` 时运行，这次没有跑；它的产品 bug 见 [slices.md](slices.md) 的 S5 Carry-over。

### 2. 桌面端编辑器

用 `go build -tags e2e -o /tmp/automan-e2e ./apps/desktop/cmd/automan` 构建，用独立的家目录启动：`HOME=/tmp/ae2e-home MYGO_AUTOMATION=ae2e.sock /tmp/automan-e2e`。日志里 `gateway ready home=/tmp/ae2e-home/.automan`，用户自己的 `~/.automan` 没有被改动。用 `mygo-automation` 操作，截图在 `/tmp/ae2e-shots/`（不进仓库）。

- RPA › 新建 › 空白，名称「S5 验收」，平台 Android，创建后得到 `s5`（`02-new-blank.png`）。
- **拖拽**：用 `pointer down/move/up` 把指令库的「打开应用」拖到触发行，插入线标「新建操作组」（`03-drag-over.png`），放下后在第一步前面新建了操作组。
- **命令面板（⇧⏎）**：选中「打开应用」按 ⇧⏎，输入「点击」，⏎ 插入「点击」（`04-palette.png`）。
- **命令面板（行上的 ＋）**：点「点击」行的 ＋，输入「等待出现」，⏎ 插入（`05-row-plus-palette.png`）。
- **键盘**：Esc 回到列表，`/` 聚焦指令库搜索，输入「出现文字」，Tab 两次到「出现文字」，空格插入，成为这一组的完成标志（`06-library-search-keyboard.png`）。然后 Esc、↓ 选中空白流程自带的 AI 步骤，⌫ 删除，提示里有「撤销」（`07-deleted-ai-step.png`）。
- **属性面板**：打开应用填 `com.android.settings`；点击的目标填 `WLAN`，元素类型选「文字」；等待出现填 `WLAN 偏好设置`、最多等 10 秒；完成标志填 `使用 WLAN`（`08-tap-panel.png`、`09-wait-panel.png`、`10-verify-panel-saved.png`）。问题栏从 3 条变成「没有问题」。
- **自动保存**：每次修改后顶栏从「保存中…」变回「已保存」，不用手动保存（`11-final-saved.png`）。`/tmp/ae2e-home/.automan/rpa/s5.yaml`：

  ```yaml
  steps:
      - id: batch-1
        kind: batch
        batch:
          - tool: launch
            app: com.android.settings
          - tool: tap
            find: WLAN
            role: text
          - tool: wait_for
            text: WLAN 偏好设置
            timeout_ms: 10000
        verify:
          - kind: text_shown
            text: 使用 WLAN
  ```

  前面还有 `version: 1`、`id: s5`、`name: S5 验收`、`platform: android`、`guards: deny_blind_tap: true`。
- 结束时用 `HOME=/tmp/ae2e-home /tmp/automan-e2e quit` 退出，进程已不在。

顺带发现的问题（三条已修复，一条报告给负责人）：

- 空白流程自带的 AI 步骤，目标填的是字段名「要做什么」（`rpa_new.go:108` 用了 `locales.RpaFieldGoal()`），存进了 yaml，lint 也不会报没填。已修复：新建空白流程时目标留空，问题栏会提示没写要做什么。
- 「最多等」是秒数输入框，输入 `10s` 时没有任何提示，值被直接丢掉。已修复：属性面板里的数字输入框（秒、次、步数），输入的不是 0 或以上的整数时会标红，不保存；离开输入框时恢复成原来的值。
- 删除提示的无障碍 key 是 Go 结构体的打印结果（`key="&{{rpa-delete-1 …}}"`），界面上看不出来。
- `docs/mcp.md` 开头写的是 20 个工具，实际 `tools/list` 返回 29 个（和 `internal/mcp/testdata/tools.json` 一致）。已修复：去掉了这个数字，避免以后再过时。

### 3. 手机试跑

`adb devices` 没有列出设备，应用里也没有手机。未验证：没有连接的手机。

### 4. `phone_rpa_list`

应用运行时，用一个临时的 Python 脚本（`/tmp/ae2e-mcp/client.py`，不进仓库）启动 `HOME=/tmp/ae2e-home /tmp/automan-e2e mcp`，也就是 `automanctl mcp` 的 stdio 转发，连到正在运行的应用，依次发 `initialize`、`tools/list`、`tools/call phone_rpa_list`：

```
init: {"name": "automan", "title": "Automan", "version": "0.0.0-dev"}
tools: 29 ['phone_rpa_list', 'phone_rpa_run']
phone_rpa_list: 1 saved flows:
- s5 (S5 验收): 1 steps, android
```

### 没有验证的

- 在真机上试跑一行、批量跑三行（没有手机）。
- 从一段描述生成流程（隔离的家目录里没有配置模型，这次没有做）。
- `phone_rpa_run`（没有手机，也没有模型，见 S5 Carry-over）。
